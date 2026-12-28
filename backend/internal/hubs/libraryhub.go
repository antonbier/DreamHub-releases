package hubs

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// LibraryHub is the one hub for every media server (Plex, Jellyfin, Emby):
// the same routes for all of them under /api/v1/library, reading from the
// library index (internal/library/index) and from the servers through their
// drivers (docs/LIBRARY_MODEL.md). Nothing here branches on the kind of a
// server; what differs is a capability of the driver.
//
// This step has the reads and the compact TV view; writes and play follow
// (L1g). The old PlexHub and JellyfinHub keep serving their own routes until
// the adapters replace them (L1h).
type LibraryHub struct {
	Index     *index.Index
	Instances *instances.Registry
	// Table holds the servers' credentials (library_instances); the routes
	// that add, change and remove a server need it.
	Table *instances.TableSource
	// Images is the one picture cache of all instances, with one size cap.
	Images *enrich.ImageCache
	Now    func() time.Time
	Logger *slog.Logger

	// For the writes and playing (libraryhub_write.go).
	Store *store.Store
	Plans *plan.Service
	// MayUse overrides the per-kind right check of the multi-server writes
	// (tests); nil means the profile's rights.
	MayUse func(u store.User, kind string) bool
	WC     webcontrol.Client
	// StreamBase is how the box reaches DreamHub itself; StreamBaseFor, when
	// set, gives it per box and replaces it.
	StreamBase    string
	StreamBaseFor func(context.Context) string

	tickets libTickets

	// Recordings of the box a request is addressed to (libraryhub_box.go);
	// nil leaves the box out of the library. Markers names the series
	// SerienRecorder records on that box, BoxLookup finds a film's ids; both
	// are optional.
	Recordings BoxRecordings
	Markers    func(context.Context) []string
	// SR is SerienRecorder on the box a request is addressed to; the series
	// page reads and (with a preview) changes the series' marker through it.
	// nil leaves the marker out.
	SR        serienrecorder.Client
	BoxLookup boxmatch.Lookup
	// BoxImages serves the pictures of box entries from the database the
	// lookup named them at (TMDB); nil leaves them without a picture.
	BoxImages tmdb.Client
	// Pictures is the one TMDB picture cache of the program (the web interface's, keyed by size and TMDB
	// path); with it the box entries' pictures are read from and stored in it instead of the library's
	// own copy, which is still read (old entries) but no longer written.
	Pictures TMDBPictures
	// Plugin names pictures from the data of other plugins on the receiver (nil: none).
	Plugin *PluginPosters
	// Servers fills a media server's entry without a picture from TMDB's record for the id the server names (nil: no).
	Servers *ServerPosters
	// Outside reads the counters of what went out to other services (TMDB); nil: none to show.
	Outside func() tmdb.Counts
	boxes   boxSync
	// BoxSources lists the installation's boxes; with it every box a profile
	// may use is a source of the library (libraryhub_boxes.go), without it
	// only the box a request is addressed to is.
	BoxSources BoxSources
	// Guides gives the episode lists of the metadata sources (TMDB, TVmaze)
	// for the season grid; nil leaves the servers as the only source.
	Guides SeriesGuides
	// Seerr is the optional request manager (libraryhub_request.go); nil, or
	// no address and key in the settings, leaves requests out.
	Seerr    jellyseerr.Client
	reqMu    sync.Mutex
	reqCache map[string]reqCached
	// discCache keeps the last answer of each search outside the library.
	discCache map[string]discoverCached
	// tvDiscCache keeps the last answer of each Discover row of the TV (same lock, reqMu).
	tvDiscCache map[string]tvDiscoverCached
	// The Requests tab (libraryhub_requestlist.go): the last list read, the
	// titles named so far, the state each request had at the last watch read.
	reqListCache reqListCached
	titleCache   map[string]jellyseerr.TitleInfo
	reqSeen      map[int64]string

	// For finding a server to add (libraryhub_signin.go): Plex's code
	// sign-in needs plex.tv and DreamHub's client id, kept in a setting.
	Plex         plex.Client
	Settings     *settings.Service
	SettingsUser store.User
	signMu       sync.Mutex
	clientID     string
	pins         map[int64]*libPin

	kickOnce sync.Once
	kicked   chan struct{}

	// syncing holds the instances a person-asked sync is already queued or
	// running for, so a double click or a script makes one sweep, not a line
	// of them (each of which would read the whole server again).
	syncing sync.Map
}

// Kick asks the background round to run now instead of at its next turn: the
// choice of libraries changed, or a person asked for a sync. It never blocks;
// several kicks in a row make one round.
func (h *LibraryHub) Kick() {
	h.kickOnce.Do(func() { h.kicked = make(chan struct{}, 1) })
	select {
	case h.kicked <- struct{}{}:
	default:
	}
}

// Error codes of the library routes.
const (
	CodeLibraryNotFound    = "library_not_found"
	CodeLibraryOffline     = "library_offline"
	CodeLibraryUnauthorize = "library_unauthorized"
	CodeLibraryBadAnswer   = "library_bad_answer"
	CodeLibraryBadQuery    = "library_bad_query"
)

// Perms are the library routes' permissions beyond the hub's own. The reads
// need none; the writing routes are declared as "everyone who may watch" and
// check the right of the server's kind themselves (plex.use / jellyfin.use),
// because one route serves both kinds. No new right is introduced
// (docs/LIBRARY_MODEL.md, "The new routes").
func (h *LibraryHub) Perms() map[string]perm.Perm { return writePerms() }

// Mount registers the routes.
func (h *LibraryHub) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/library/instances", h.listInstances)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/status", h.status)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/libraries", h.libraries)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/link", h.serverLink)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}", h.item)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/children", h.children)
	mux.HandleFunc("GET /api/v1/library/items", h.items)
	mux.HandleFunc("GET /api/v1/library/facets", h.facets)
	mux.HandleFunc("GET /api/v1/library/box", h.boxInfo)
	mux.HandleFunc("GET /api/v1/library/boxes", h.boxList)
	mux.HandleFunc("GET /api/v1/library/box/items/{ref}", h.boxPage)
	mux.HandleFunc("GET /api/v1/library/box/unmatched", h.boxLeft)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/sources", h.sources)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/episodes", h.episodePresence)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/follow", h.followState)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/programme", h.programme)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/items/{ref}/marker", h.marker)
	mux.HandleFunc("GET /api/v1/library/markers/search", h.markerSearch)
	mux.HandleFunc("GET /api/v1/library/markers/channels", h.markerChannels)
	mux.HandleFunc("GET /api/v1/library/markers/{fsid}/rules", h.markerRules)
	mux.HandleFunc("GET /api/v1/library/follows", h.followList)
	mux.HandleFunc("GET /api/v1/library/watchlist", h.watchList)
	mux.HandleFunc("GET /api/v1/library/requests", h.requestStates)
	mux.HandleFunc("GET /api/v1/library/requests/list", h.requestList)
	mux.HandleFunc("GET /api/v1/library/discover", h.discover)
	mux.HandleFunc("GET /api/v1/library/continue", h.continueList)
	mux.HandleFunc("GET /api/v1/library/search", h.search)
	mux.HandleFunc("GET /api/v1/library/image", h.image)
	mux.HandleFunc("GET /api/v1/library/tv/home", h.tvHome)
	mux.HandleFunc("GET /api/v1/library/tv/rows/{id}", h.tvRow)
	mux.HandleFunc("GET /api/v1/library/tv/search", h.tvSearch)
	mux.HandleFunc("GET /api/v1/library/tv/music", h.tvMusic)
	mux.HandleFunc("GET /api/v1/library/tv/music/{key}", h.tvMusicAlbum)
	mux.HandleFunc("GET /api/v1/library/tv/title/{key}", h.tvTitle)
	mux.HandleFunc("POST /api/v1/library/tv/watched/plan", h.tvWatchedPlan)
	mux.HandleFunc("GET /api/v1/library/tv/genres", h.tvGenres)
	mux.HandleFunc("GET /api/v1/library/tv/years", h.tvYears)
	mux.HandleFunc("POST /api/v1/library/tv/play", h.tvPlay)
	mux.HandleFunc("POST /api/v1/library/tv/seen", h.tvSeen)
	mux.HandleFunc("POST /api/v1/library/tv/continue/hide", h.tvHideContinue)
	mux.HandleFunc("POST /api/v1/library/tv/trash/plan", h.tvTrashPlan)
	mux.HandleFunc("GET /api/v1/library/tv/unmatched", h.tvUnmatched)
	mux.HandleFunc("GET /api/v1/library/tv/recordings", h.tvRecordings)
	mux.HandleFunc("GET /api/v1/library/tv/folders", h.tvFolders)
	mux.HandleFunc("GET /api/v1/library/tv/recinfo", h.tvRecInfo)
	mux.HandleFunc("GET /api/v1/library/tv/discover", h.tvDiscover)
	mux.HandleFunc("GET /api/v1/library/tv/discover/genres", h.tvDiscoverGenres)
	mux.HandleFunc("GET /api/v1/library/tv/request/{key}", h.tvRequestState)
	mux.HandleFunc("POST /api/v1/library/tv/request/plan", h.tvRequestPlan)
	mux.HandleFunc("POST /api/v1/library/tv/watchlist", h.tvWatchlist)
	h.mountWrites(mux)
}

func (h *LibraryHub) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// --- instances ---------------------------------------------------------

type capsView struct {
	Dialect         string `json:"dialect"`
	SignInByCode    bool   `json:"signInByCode,omitempty"`
	PickAccount     bool   `json:"pickAccount,omitempty"`
	MultiAddress    bool   `json:"multiAddress,omitempty"`
	ScanPerSection  bool   `json:"scanPerSection,omitempty"`
	ServerLink      bool   `json:"serverLink,omitempty"`
	Guids           bool   `json:"guids,omitempty"`
	ReportsDuration bool   `json:"reportsDuration,omitempty"`
}

// instanceView is one server as the screens see it. The key and the
// addresses of the settings are not part of it.
type instanceView struct {
	ID        string   `json:"id"`
	Pending   bool     `json:"pending,omitempty"`
	Slot      string   `json:"slot"`
	Kind      string   `json:"kind"`
	Dialect   string   `json:"dialect,omitempty"`
	Name      string   `json:"name"`
	Caps      capsView `json:"caps"`
	Online    bool     `json:"online"`
	Error     string   `json:"error,omitempty"`
	PlayOnBox bool     `json:"playOnBox,omitempty"`
	Items     int      `json:"items"`
	SyncedAt  int64    `json:"syncedAt,omitempty"`
	// Index problem ("too_large", or the last probe's failure).
	IndexError string `json:"indexError,omitempty"`
}

func (h *LibraryHub) view(ctx context.Context, i instances.Instance) instanceView {
	v := instanceView{ID: i.ID, Pending: i.Pending, Slot: i.Slot, Kind: i.Kind, Dialect: i.Dialect, Name: i.Name,
		Online: i.Online, Error: i.Err, PlayOnBox: i.PlayOnBox,
		Caps: capsView{Dialect: i.Caps.Dialect, SignInByCode: i.Caps.SignInByCode, PickAccount: i.Caps.PickAccount,
			MultiAddress: i.Caps.MultiAddress, ScanPerSection: i.Caps.ScanPerSection, ServerLink: i.Caps.ServerLink,
			Guids: i.Caps.Guids, ReportsDuration: i.Caps.ReportsDuration}}
	if i.ID != "" {
		if st, err := h.Index.State(ctx, i.ID); err == nil {
			v.Items, v.SyncedAt, v.IndexError = st.Items, st.LastSweepAt, st.Error
		}
	}
	return v
}

// identifyPending asks the servers whose id is not known yet (never answered
// since the upgrade or since they were set up), at most once a backoff.
func (h *LibraryHub) identifyPending(ctx context.Context) {
	list, err := h.Instances.List(ctx)
	if err != nil {
		return
	}
	for _, i := range list {
		if i.Pending && h.Instances.WorthTrying(i.Slot) {
			ictx, cancel := context.WithTimeout(ctx, 6*time.Second)
			_, _ = h.Instances.Identify(ictx, i.Slot)
			cancel()
		}
	}
}

func (h *LibraryHub) listInstances(w http.ResponseWriter, r *http.Request) {
	h.identifyPending(r.Context())
	list, err := h.Instances.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	out := make([]instanceView, 0, len(list))
	for _, i := range list {
		out = append(out, h.view(r.Context(), i))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"instances": out})
}

// instance finds the instance a request names, or answers 404.
func (h *LibraryHub) instance(w http.ResponseWriter, r *http.Request) (instances.Instance, bool) {
	id := r.PathValue("id")
	i, ok, err := h.Instances.ByID(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return i, false
	}
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such media server")
	}
	return i, ok
}

func (h *LibraryHub) status(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	// A cheap live check when it is worth one, so the page opens with the
	// server's real state.
	if h.Instances.WorthTrying(i.Slot) {
		ictx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		_, _ = h.Instances.Identify(ictx, i.Slot)
		cancel()
		if fresh, ok, _ := h.Instances.ByID(r.Context(), i.ID); ok {
			i = fresh
		}
	}
	httpx.WriteJSON(w, http.StatusOK, h.view(r.Context(), i))
}

func (h *LibraryHub) libraries(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	secs, err := h.Index.Sections(r.Context(), i.ID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if secs == nil {
		secs = []index.Section{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"libraries": secs})
}

// --- the shell around a driver ----------------------------------------

// conn is what a driver call needs for an instance.
func (h *LibraryHub) conn(ctx context.Context, i instances.Instance) (library.Driver, library.Conn, error) {
	d := h.Instances.Drivers[i.Kind]
	if d == nil {
		return nil, library.Conn{}, library.ErrBadAnswer
	}
	secret, err := h.Instances.Secret(ctx, i.Slot)
	if err != nil {
		return nil, library.Conn{}, err
	}
	return d, i.Conn(secret), nil
}

// fetch asks the server when it is worth asking and records how it went; the
// caller falls back to the index when fresh is false.
func fetch[T any](ctx context.Context, h *LibraryHub, i instances.Instance, call func(context.Context, library.Driver, library.Conn) (T, error)) (v T, err error) {
	if !h.Instances.WorthTrying(i.Slot) {
		return v, library.ErrUnreachable
	}
	d, c, err := h.conn(ctx, i)
	if err != nil {
		return v, err
	}
	fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	v, err = call(fctx, d, c)
	h.Instances.Note(i.Slot, err)
	if errors.Is(err, library.ErrUnreachable) && i.Caps.MultiAddress {
		h.Instances.FailoverSoon(i.Slot)
	}
	return v, err
}

func (h *LibraryHub) writeReadError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, library.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item on the media server")
	case errors.Is(err, library.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryUnauthorize, "the media server rejected the key")
	case errors.Is(err, library.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryOffline, "the media server doesn't answer and nothing is stored yet")
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryBadAnswer, "the media server's answer couldn't be used")
	}
}

// libItemView is an item as the web and the plugin read it: the common item with
// its server and the one flag everyone computes the same way.
type libItemView struct {
	library.Item
	Instance string `json:"instance"`
	Watched  bool   `json:"watched,omitempty"`
	// Also is the same title's position on other servers (one merged
	// *Continue* entry); empty on every other list.
	Also []libAlso `json:"also,omitempty"`
}

func viewOf(instance string, it library.Item) libItemView {
	return libItemView{Item: it, Instance: instance, Watched: it.Watched()}
}

type answerMeta struct {
	Online   bool  `json:"online"`
	SyncedAt int64 `json:"syncedAt,omitempty"`
}

func (h *LibraryHub) meta(i instances.Instance, at int64) answerMeta {
	cur, ok, _ := h.Instances.ByID(context.Background(), i.ID)
	if !ok {
		cur = i
	}
	return answerMeta{Online: cur.Online, SyncedAt: at}
}

// readItem is one item from the server, or from the index while the server
// is off.
func (h *LibraryHub) readItem(ctx context.Context, i instances.Instance, ref string) (library.Item, int64, error) {
	it, err := fetch(ctx, h, i, func(c context.Context, d library.Driver, cn library.Conn) (library.Item, error) {
		return d.Item(c, cn, ref)
	})
	if err == nil {
		_ = h.Index.PutDetail(ctx, i.ID, it)
		return it, h.now().Unix(), nil
	}
	if errors.Is(err, library.ErrNotFound) {
		return it, 0, err
	}
	if cached, at, ok, cerr := h.Index.Detail(ctx, i.ID, ref); cerr == nil && ok {
		return cached, at, nil
	}
	return it, 0, err
}

func (h *LibraryHub) readChildren(ctx context.Context, i instances.Instance, ref string) ([]library.Item, int64, error) {
	kids, err := fetch(ctx, h, i, func(c context.Context, d library.Driver, cn library.Conn) ([]library.Item, error) {
		return d.Children(c, cn, ref)
	})
	if err == nil {
		_ = h.Index.PutChildren(ctx, i.ID, ref, kids)
		return kids, h.now().Unix(), nil
	}
	if errors.Is(err, library.ErrNotFound) {
		return nil, 0, err
	}
	if cached, at, ok, cerr := h.Index.Children(ctx, i.ID, ref); cerr == nil && ok {
		return cached, at, nil
	}
	return nil, 0, err
}

func (h *LibraryHub) item(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	it, at, err := h.readItem(r.Context(), i, r.PathValue("ref"))
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"item": viewOf(i.ID, it), "meta": h.meta(i, at)})
}

func (h *LibraryHub) children(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	kids, at, err := h.readChildren(r.Context(), i, r.PathValue("ref"))
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	out := make([]libItemView, len(kids))
	for n, k := range kids {
		out[n] = viewOf(i.ID, k)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out, "meta": h.meta(i, at)})
}

// --- lists -------------------------------------------------------------

func (h *LibraryHub) items(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lim, _ := strconv.Atoi(q.Get("limit"))
	h.refreshBoxes(r.Context())
	list := func(key string) []string {
		var out []string
		for _, v := range strings.Split(q.Get(key), ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	yearFrom, _ := strconv.Atoi(q.Get("yearFrom"))
	yearTo, _ := strconv.Atoi(q.Get("yearTo"))
	ratingMin, _ := strconv.ParseFloat(q.Get("ratingMin"), 64)
	// "places" are instance ids; a box is asked for by the id the filter bar shows.
	places := list("places")
	for i, p := range places {
		places[i] = h.boxParam(r.Context(), p)
	}
	page, err := h.Index.List(r.Context(), index.Query{
		Tab: q.Get("tab"), Instance: h.boxParam(r.Context(), q.Get("instance")), Sort: q.Get("sort"), After: q.Get("after"),
		Limit: lim, Genre: q.Get("genre"), Watched: q.Get("watched"), Q: q.Get("q"), Merge: true, Multi: q.Get("multi") == "1", Boxes: h.boxScopes(r.Context()),
		Genres: list("genres"), Instances: places, Ages: list("ages"), Runtimes: list("runtimes"), RatingMin: ratingMin, Added: q.Get("added"),
		YearFrom: yearFrom, YearTo: yearTo,
	})
	if err != nil {
		if errors.Is(err, index.ErrBadQuery) {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadQuery, "the list can't be read with these filters")
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if page.Items == nil {
		page.Items = []index.Row{}
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// facets answers GET /api/v1/library/facets?tab=: the counts behind the filter chips.
func (h *LibraryHub) facets(w http.ResponseWriter, r *http.Request) {
	h.refreshBoxes(r.Context())
	f, err := h.Index.Facets(r.Context(), r.URL.Query().Get("tab"), h.boxScopes(r.Context()))
	if err != nil {
		if errors.Is(err, index.ErrBadQuery) {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadQuery, "unknown tab")
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, f)
}

func (h *LibraryHub) search(w http.ResponseWriter, r *http.Request) {
	lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := h.Index.Search(r.Context(), r.URL.Query().Get("q"), min(lim, 50), h.boxScopes(r.Context()))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if rows == nil {
		rows = []index.Row{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": rows})
}

// continueItems merges the servers' "continue watching" lists, the most
// recently viewed first.
func (h *LibraryHub) continueItems(ctx context.Context, limit int) ([]libItemView, int64, error) {
	list, err := h.Instances.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	var out []libItemView
	var oldest int64
	for _, i := range list {
		if i.ID == "" {
			continue
		}
		items, at, err := h.Index.Continue(ctx, i.ID)
		if err != nil {
			return nil, 0, err
		}
		if at != 0 && (oldest == 0 || at < oldest) {
			oldest = at
		}
		for _, it := range items {
			out = append(out, viewOf(i.ID, it))
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].LastViewedAt > out[b].LastViewedAt })
	out = h.mergeContinue(ctx, out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, oldest, nil
}

func (h *LibraryHub) continueList(w http.ResponseWriter, r *http.Request) {
	items, at, err := h.continueItems(r.Context(), 40)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if items == nil {
		items = []libItemView{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "syncedAt": at})
}

// --- pictures ----------------------------------------------------------

// imageWidths are the sizes the screens and the TV plugin ask for.
var libraryImageWidths = map[int]bool{120: true, 240: true, 270: true, 360: true, 720: true, 1280: true}

// image serves a picture, scaled by its server, from the one disk cache once
// fetched: the browser never talks to the server and pictures stay while it is
// off. A picture is named by instance, kind and ref; the TV plugin names the
// card instead (k).
func (h *LibraryHub) image(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	width, _ := strconv.Atoi(q.Get("w"))
	if !libraryImageWidths[width] {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "not a picture size")
		return
	}
	if rc := q.Get("rc"); rc != "" { // one recording's own cover file (the TV's Recordings page)
		h.serveRecordingCover(w, r, rc, width)
		return
	}
	instance, kind, ref := q.Get("instance"), q.Get("kind"), q.Get("ref")
	wide := false
	cover := q.Get("fit") == "cover" // the TV asks for exactly a poster's shape: a wide picture is cropped to it
	if e := q.Get("e"); e != "" {
		// An episode's still (the TV plugin): named by instance and the driver's own ref, not
		// by the index (episodes are not in it); the driver approves the ref. Landscape.
		var ok bool
		if instance, ref, ok = splitKey(e); !ok {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
			return
		}
		kind, wide = "poster", true
	} else if k := q.Get("k"); k != "" {
		var ok bool
		if instance, ref, ok = splitKey(k); !ok {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
			return
		}
		row, found, err := h.Index.Get(r.Context(), instance, ref)
		if err != nil || !found {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
			return
		}
		if kind == "" {
			kind = "poster"
		}
		// The cover file next to a box film's recording comes first: the person's own, no request outside.
		if kind == "poster" && index.IsBox(instance) && h.serveLocalCover(w, r, row, width) {
			return
		}
		ref = map[string]string{"poster": row.Poster, "backdrop": row.Backdrop, "logo": row.Logo}[kind]
	}
	if instance == "tmdb" { // a title outside the library (libraryhub_discover.go)
		h.serveBoxImage(w, r, instance, ref, width)
		return
	}
	if index.IsBox(instance) {
		h.serveBoxImage(w, r, instance, ref, width)
		return
	}
	if rest, ok := strings.CutPrefix(ref, tmdbIDPoster); ok { // a server entry without a picture of its own: TMDB's, by id
		h.serveBoxImage(w, r, instance, rest, width)
		return
	}
	inst, ok, err := h.Instances.ByID(r.Context(), instance)
	if err != nil || !ok || ref == "" {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
		return
	}
	if wide {
		h.serveImageSized(w, r, inst, kind, ref, width, width*9/16)
		return
	}
	if cover && kind == "poster" {
		h.serveImageSized(w, r, inst, "poster+cover", ref, width, width*3/2)
		return
	}
	h.serveImage(w, r, inst, kind, ref, width)
}

// serveImage answers with one picture of an instance from the one disk cache,
// fetched from the server (scaled by it) when it is not stored yet. The ref is
// the driver's to approve.
func (h *LibraryHub) serveImage(w http.ResponseWriter, r *http.Request, inst instances.Instance, kind, ref string, width int) {
	height := width * 3 / 2 // posters
	switch kind {
	case "backdrop":
		height = width * 9 / 16
	case "logo":
		height = width * 3 / 8
	}
	h.serveImageSized(w, r, inst, kind, ref, width, height)
}

// serveImageSized is serveImage with the height named (an episode's still is landscape).
func (h *LibraryHub) serveImageSized(w http.ResponseWriter, r *http.Request, inst instances.Instance, kind, ref string, width, height int) {
	fit := false
	if kind == "poster+cover" { // a poster cropped to its shape (the TV's `fit=cover`)
		kind, fit = "poster", true
	}
	d, c, err := h.conn(r.Context(), inst)
	img := library.ImageRef{Kind: kind, Ref: ref}
	if err != nil || !d.ValidImageRef(img) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "not a picture of this server")
		return
	}
	size := "w" + strconv.Itoa(width)
	sum := sha1.Sum([]byte(kind + "\x00" + ref + "\x00" + strconv.Itoa(height) + "\x00" + strconv.FormatBool(fit)))
	key := "/" + inst.ID + "/" + hex.EncodeToString(sum[:]) + ".img"
	if h.Images != nil {
		if b, _, ok := h.Images.Get(size, key); ok {
			writeImage(w, b, http.DetectContentType(b))
			return
		}
	}
	if !h.Instances.WorthTrying(inst.Slot) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryOffline, "the media server is off and the picture isn't stored")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	b, _, err := d.Image(ctx, c, img, width, height)
	if err != nil {
		if !errors.Is(err, library.ErrNotFound) {
			h.Instances.Note(inst.Slot, err)
		}
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
		return
	}
	ctype := http.DetectContentType(b)
	if !isPictureType(ctype) {
		// Not a picture (a server's error page, a made-up document): not
		// stored, not served.
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
		return
	}
	if fit {
		if cropped, ok := coverFit(b, width, height); ok {
			b, ctype = cropped, "image/jpeg"
		}
	}
	if h.Images != nil {
		h.Images.Put(size, key, b)
	}
	writeImage(w, b, ctype)
}

// splitKey reads a card key: "<instance>:<ref>". An instance id never has a
// colon; a ref may.
func splitKey(k string) (instance, ref string, ok bool) {
	instance, ref, ok = strings.Cut(k, ":")
	return instance, ref, ok && instance != "" && ref != ""
}

// --- "already in a library" -------------------------------------------

// InLibrary implements Library (the guide and the picks flag a film that is
// already there): from the index, one title at a time.
func (h *LibraryHub) InLibrary(ctx context.Context) func(title string) bool {
	if h == nil || h.Index == nil {
		return func(string) bool { return false }
	}
	return func(title string) bool { return h.Index.HasFilm(ctx, title) }
}

// --- keeping the index up to date --------------------------------------

const libraryWatchEvery = 5 * time.Minute

// Watch takes over the old caches once, then keeps every server's index up to
// date: it asks who answers, probes the libraries' sizes and sweeps when
// something changed or the interval is over (index.Refresh decides). Reading
// only.
func (h *LibraryHub) Watch(ctx context.Context) {
	if _, err := h.Index.ImportLegacy(ctx); err != nil && h.Logger != nil {
		h.Logger.Warn("library: import of the old caches failed", "err", err)
	}
	h.kickOnce.Do(func() { h.kicked = make(chan struct{}, 1) })
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-h.kicked:
		}
		h.Refresh(ctx)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(libraryWatchEvery)
	}
}

// Refresh runs one round for every configured server.
func (h *LibraryHub) Refresh(ctx context.Context) {
	list, err := h.Instances.List(ctx)
	if err != nil {
		return
	}
	// The old per-box favourites become library favourites as soon as their
	// server is known (store.MigrateFavourites); the loop below binds them.
	if h.Store != nil {
		defer func() { _ = h.Store.MigrateFavourites(ctx) }()
	}
	for _, i := range list {
		if !h.Instances.WorthTrying(i.Slot) && !i.Pending {
			continue
		}
		cur, err := h.Instances.Identify(ctx, i.Slot)
		if err != nil || cur.ID == "" {
			continue
		}
		d, c, err := h.conn(ctx, cur)
		if err != nil {
			continue
		}
		_, err = h.Index.Refresh(ctx, index.Instance{ID: cur.ID, Driver: d, Conn: c, Selection: cur.Libraries}, false)
		h.Instances.Note(cur.Slot, err)
		if err != nil && h.Logger != nil && !library.Offline(err) {
			h.Logger.Info("library: refresh failed", "instance", cur.ID, "err", err)
		}
	}
}
