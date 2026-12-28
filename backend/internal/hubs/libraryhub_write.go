package hubs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The writes and playing of the library hub, one set for every server kind
// (docs/LIBRARY_MODEL.md, "The new routes"):
//
//   - watched: one film or episode directly (undone with the inverse call,
//     logged), a series or season by preview and confirm;
//   - play on the box: a ticket and DreamHub's own stream route, which the
//     box's player fetches (loopback only, no key in the service reference);
//   - scan: ask a server to look for new files.
//
// Every write needs the server to answer: nothing is queued. The right is the
// kind's (plex.use, jellyfin.use) and is checked here, per instance, because
// one route serves both kinds.

// Error codes of the writes.
const (
	CodeLibraryPlayUnavailable = "library_play_unavailable"
	CodeLibraryNoFile          = "library_no_file"
	CodeLibraryNeedsPreview    = "library_needs_preview"
	CodeLibraryNothingToChange = "library_nothing_to_change"
)

// writePerms are the declared rights of the writing routes. They only say
// "not admin-only": the right of the server's kind is checked in the handler.
func writePerms() map[string]perm.Perm {
	return map[string]perm.Perm{
		"POST /api/v1/library/instances/{id}/items/{ref}/watched":      perm.Watch,
		"POST /api/v1/library/instances/{id}/items/{ref}/watched/plan": perm.Watch,
		"POST /api/v1/library/instances/{id}/items/{ref}/watched/all":  perm.Watch,
		"POST /api/v1/library/instances/{id}/items/{ref}/play":         perm.Watch,
		"POST /api/v1/library/instances/{id}/items/{ref}/web-play":     perm.Watch,
		"POST /api/v1/library/tv/watched/plan":                         perm.Watch,
		"POST /api/v1/library/tv/play":                                 perm.Watch,
		"POST /api/v1/library/tv/seen":                                 perm.Watch,
		"POST /api/v1/library/tv/continue/hide":                        perm.Watch,
		"POST /api/v1/library/tv/trash/plan":                           perm.RecordingsManage,
		"GET /api/v1/library/tv/discover":                              perm.LibraryRequest,
		"GET /api/v1/library/tv/discover/genres":                       perm.LibraryRequest,
		"GET /api/v1/library/tv/request/{key}":                         perm.LibraryRequest,
		"POST /api/v1/library/tv/request/plan":                         perm.LibraryRequest,
		"POST /api/v1/library/tv/watchlist":                            perm.Watch,
		"POST /api/v1/library/box/seen":                                perm.Watch,
		"POST /api/v1/library/boxes/{id}/show":                         perm.SettingsGlobal,
		"POST /api/v1/library/instances/{id}/scan":                     perm.Watch,
		"GET /api/v1/library/instances/{id}/settings":                  perm.SettingsGlobal,
		"POST /api/v1/library/instances/{id}/accounts":                 perm.SettingsGlobal,
		"POST /api/v1/library/instances/{id}/sync":                     perm.Watch,
		"POST /api/v1/library/signin/plex":                             perm.SettingsGlobal,
		"GET /api/v1/library/signin/plex/{id}":                         perm.SettingsGlobal,
		"POST /api/v1/library/signin/plex/{id}/plan":                   perm.SettingsGlobal,
		"POST /api/v1/library/signin/accounts":                         perm.SettingsGlobal,
		"POST /api/v1/library/instances/plan":                          perm.SettingsGlobal,
		"POST /api/v1/library/instances/{id}/plan":                     perm.SettingsGlobal,
		"POST /api/v1/library/links/plan":                              perm.SettingsGlobal,
		"PUT /api/v1/library/instances/{id}/items/{ref}/follow":        perm.Watch,
		"DELETE /api/v1/library/instances/{id}/items/{ref}/follow":     perm.Watch,
		"POST /api/v1/library/instances/{id}/items/{ref}/marker/plan":  perm.TimersPlan,
		"GET /api/v1/library/markers/search":                           perm.TimersPlan,
		"POST /api/v1/library/markers/plan":                            perm.TimersPlan,
		"POST /api/v1/library/markers/remove/plan":                     perm.TimersPlan,
		"POST /api/v1/library/markers/{fsid}/rules/plan":               perm.TimersPlan,
		"POST /api/v1/library/watchlist":                               perm.Watch,
		"POST /api/v1/library/requests/plan":                           perm.LibraryRequest,
		"GET /api/v1/library/requests/seasons":                         perm.LibraryRequest,
		"POST /api/v1/library/requests/test":                           perm.SettingsGlobal,
		"DELETE /api/v1/library/watchlist":                             perm.Watch,
	}
}

func (h *LibraryHub) mountWrites(mux httpx.Mux) {
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/watched", h.setWatched)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/watched/plan", h.planWatched)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/watched/all", h.planWatchedAll)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/play", h.play)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/web-play", h.webPlay)
	mux.HandleFunc("POST /api/v1/library/box/seen", h.boxSeen)
	mux.HandleFunc("POST /api/v1/library/boxes/{id}/show", h.boxShow)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/scan", h.scan)
	mux.HandleFunc("GET /api/v1/library/instances/{id}/settings", h.instanceSettingsRoute)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/accounts", h.accountsOf)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/sync", h.syncNow)
	mux.HandleFunc("POST /api/v1/library/signin/plex", h.plexStart)
	mux.HandleFunc("GET /api/v1/library/signin/plex/{id}", h.plexCheck)
	mux.HandleFunc("POST /api/v1/library/signin/plex/{id}/plan", h.plexPlan)
	mux.HandleFunc("POST /api/v1/library/signin/accounts", h.accountsNew)
	mux.HandleFunc("POST /api/v1/library/instances/plan", h.planInstanceAdd)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/plan", h.planInstance)
	mux.HandleFunc("POST /api/v1/library/links/plan", h.planLink)
	mux.HandleFunc("PUT /api/v1/library/instances/{id}/items/{ref}/follow", h.followSet)
	mux.HandleFunc("DELETE /api/v1/library/instances/{id}/items/{ref}/follow", h.followStop)
	mux.HandleFunc("POST /api/v1/library/instances/{id}/items/{ref}/marker/plan", h.planMarker)
	mux.HandleFunc("POST /api/v1/library/markers/plan", h.planMarkerCreate)
	mux.HandleFunc("POST /api/v1/library/markers/remove/plan", h.planMarkerRemove)
	mux.HandleFunc("POST /api/v1/library/markers/{fsid}/rules/plan", h.planMarkerRules)
	mux.HandleFunc("POST /api/v1/library/watchlist", h.watchAdd)
	mux.HandleFunc("POST /api/v1/library/requests/plan", h.planRequest)
	mux.HandleFunc("GET /api/v1/library/requests/seasons", h.requestSeasons)
	mux.HandleFunc("POST /api/v1/library/requests/test", h.requestTest)
	mux.HandleFunc("DELETE /api/v1/library/watchlist", h.watchRemove)
}

// kindRight is the right to use a server of this kind.
func kindRight(kind string) perm.Perm {
	if kind == "plex" {
		return perm.PlexUse
	}
	return perm.JellyfinUse
}

// writeTarget finds the instance a write names and checks the right for its
// kind; it answers the error itself otherwise.
func (h *LibraryHub) writeTarget(w http.ResponseWriter, r *http.Request) (instances.Instance, library.Driver, library.Conn, bool) {
	i, ok := h.instance(w, r)
	if !ok {
		return i, nil, library.Conn{}, false
	}
	user, _ := httpx.User(r.Context())
	need := kindRight(i.Kind)
	if !perm.For(user).Has(need) {
		httpx.WriteErrorDetails(w, r, http.StatusForbidden, "forbidden", "this profile may not do this",
			map[string]httpx.FieldError{"permission": {Code: string(need)}})
		return i, nil, library.Conn{}, false
	}
	if i.Pending {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryOffline, "the media server has not answered yet; nothing was changed")
		return i, nil, library.Conn{}, false
	}
	d, c, err := h.conn(r.Context(), i)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return i, nil, c, false
	}
	return i, d, c, true
}

// call runs one request against the server and records how it went. Unlike a
// read it does not wait out the backoff: the person asked for it now.
func (h *LibraryHub) call(ctx context.Context, i instances.Instance, d time.Duration, f func(context.Context) error) error {
	cctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	err := f(cctx)
	h.Instances.Note(i.Slot, err)
	return err
}

func (h *LibraryHub) writeWriteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, library.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item on the media server")
	case errors.Is(err, library.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryUnauthorize, "the media server rejected the key")
	case errors.Is(err, library.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryOffline, "the media server doesn't answer; nothing was changed")
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryBadAnswer, "the media server's answer couldn't be used")
	}
}

// --- watched -------------------------------------------------------------

type libWatchedBody struct {
	Watched bool `json:"watched"`
}

// displayTitle of an item: "Dark S01E02 · Title" for an episode.
func libDisplayTitle(it library.Item) string {
	switch it.Type {
	case "episode":
		return fmt.Sprintf("%s S%02dE%02d · %s", it.ShowTitle, it.ParentIndex, it.Index, it.Title)
	case "season":
		return it.ShowTitle + " · " + it.Title
	case "track":
		if it.ShowTitle != "" {
			return it.ShowTitle + " · " + it.Title
		}
	}
	return it.Title
}

func libWatchedSummary(i instances.Instance, it library.Item, watched bool) string {
	what := "Marked as not watched on "
	if watched {
		what = "Marked as watched on "
	}
	return what + i.Name + ": " + libDisplayTitle(it)
}

func (h *LibraryHub) setWatched(w http.ResponseWriter, r *http.Request) {
	i, d, c, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	var body libWatchedBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"watched": true|false}`)
		return
	}
	ref := r.PathValue("ref")
	var it library.Item
	err := h.call(r.Context(), i, 10*time.Second, func(ctx context.Context) (err error) {
		it, err = d.Item(ctx, c, ref)
		return err
	})
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	if it.Type != "movie" && it.Type != "episode" {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryNeedsPreview, "a series or season is marked through …/watched/plan")
		return
	}
	if err := h.call(r.Context(), i, 10*time.Second, func(ctx context.Context) error {
		return d.SetWatched(ctx, c, ref, body.Watched)
	}); err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	user, _ := httpx.User(r.Context())
	_ = h.Store.AppendChange(r.Context(), store.ChangeEntry{UserID: user.ID, Action: "library.watched", Summary: libWatchedSummary(i, it, body.Watched)})
	updated := h.refreshAfterWatched(r.Context(), i, d, c, it)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"item": viewOf(i.ID, updated)})
}

// leaves are the films or episodes under an item: itself, or every episode of
// a season or series.
func (h *LibraryHub) leaves(ctx context.Context, d library.Driver, c library.Conn, it library.Item) ([]library.Item, error) {
	if it.Type == "movie" || it.Type == "episode" {
		return []library.Item{it}, nil
	}
	kids, err := d.Children(ctx, c, it.Ref)
	if err != nil {
		return nil, err
	}
	var out []library.Item
	for _, k := range kids {
		sub, err := h.leaves(ctx, d, c, k)
		if err != nil {
			return nil, err
		}
		out = append(out, sub...)
	}
	return out, nil
}

func (h *LibraryHub) planWatched(w http.ResponseWriter, r *http.Request) {
	i, d, c, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	var body libWatchedBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"watched": true|false}`)
		return
	}
	ref := r.PathValue("ref")
	var it library.Item
	var leaves []library.Item
	err := h.call(r.Context(), i, 60*time.Second, func(ctx context.Context) (err error) {
		if it, err = d.Item(ctx, c, ref); err != nil {
			return err
		}
		leaves, err = h.leaves(ctx, d, c, it)
		return err
	})
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	var changes []plan.Change
	for _, ep := range leaves {
		if ep.Watched() == body.Watched {
			continue
		}
		changes = append(changes, plan.Change{Type: "library.watched",
			Before: map[string]any{"title": libDisplayTitle(ep), "server": i.Name, "watched": !body.Watched},
			After:  map[string]any{"title": libDisplayTitle(ep), "server": i.Name, "watched": body.Watched}})
	}
	if len(changes) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNothingToChange, "every episode is already marked so")
		return
	}
	fingerprint := func(ctx context.Context) (string, error) {
		fresh, err := d.Item(ctx, c, ref)
		if err != nil {
			return "", err
		}
		return strconv.Itoa(fresh.ViewedLeafCount) + "/" + strconv.Itoa(fresh.ViewCount), nil
	}
	fp, _ := fingerprint(r.Context())
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.watched",
		Changes:     changes,
		Summary:     fmt.Sprintf("%s (%d episodes)", libWatchedSummary(i, it, body.Watched), len(changes)),
		Fingerprint: fp,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			if err := h.call(ctx, i, 30*time.Second, func(c2 context.Context) error {
				return d.SetWatched(c2, c, ref, body.Watched)
			}); err != nil {
				if errors.Is(err, library.ErrUnreachable) {
					return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryOffline, Message: "the media server doesn't answer; nothing was changed", Err: err}
				}
				return err
			}
			h.refreshAfterWatched(context.WithoutCancel(ctx), i, d, c, it)
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// refreshAfterWatched brings the index up to date after a change: the item,
// the lists it appears in (its season's episodes, its series' seasons, the
// list rows of films and series) and "continue watching". Best effort — a
// failure only leaves the index a sweep behind. It returns the item as the
// server now has it.
func (h *LibraryHub) refreshAfterWatched(ctx context.Context, i instances.Instance, d library.Driver, c library.Conn, it library.Item) library.Item {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	updated := it
	var patch []library.Item
	if fresh, err := d.Item(ctx, c, it.Ref); err == nil {
		updated = fresh
		_ = h.Index.PutDetail(ctx, i.ID, fresh)
		patch = append(patch, fresh)
	}
	refresh := func(ref string) {
		if ref == "" {
			return
		}
		if kids, err := d.Children(ctx, c, ref); err == nil {
			_ = h.Index.PutChildren(ctx, i.ID, ref, kids)
		}
		if fresh, err := d.Item(ctx, c, ref); err == nil {
			_ = h.Index.PutDetail(ctx, i.ID, fresh)
			patch = append(patch, fresh)
		}
	}
	switch it.Type {
	case "show":
		refresh(it.Ref)
		// The seasons of a series marked as a whole.
		if seasons, _, ok, _ := h.Index.Children(ctx, i.ID, it.Ref); ok {
			for _, s := range seasons {
				if kids, err := d.Children(ctx, c, s.Ref); err == nil {
					_ = h.Index.PutChildren(ctx, i.ID, s.Ref, kids)
				}
			}
		}
	case "season":
		refresh(it.Ref)
		refresh(it.ShowRef)
	case "episode":
		refresh(it.SeasonRef)
		refresh(it.ShowRef)
	}
	_ = h.Index.Patch(ctx, i.ID, patch)
	if cont, err := d.Continue(ctx, c); err == nil {
		_ = h.Index.PutContinue(ctx, i.ID, cont)
	}
	return updated
}

// --- play ----------------------------------------------------------------

// ticket lets the box fetch one file for a while, without credentials. The
// duration and size let the stream proxy turn the box's Range requests into
// an approximate playback position for the server's progress report.
type libTicket struct {
	instance string
	slot     string
	driver   library.Driver
	conn     library.Conn
	version  library.VersionRef
	expires  time.Time
	duration int64
	size     int64
	// lastReportAt throttles progress reports; started is set once the
	// server was told playback began.
	lastReportAt time.Time
	started      bool
	// tvReported is set once the TV plugin's observer reports the real
	// position (POST /tv/progress): the byte-offset guess of the stream route
	// then stays quiet, it would only overwrite a better number.
	tvReported bool
	// web marks a ticket made for the person's browser (web-play): the file
	// may be fetched from any address, the ticket in the path is the credential.
	// Without it only the box itself (loopback) may.
	web bool
	// boxPath and boxEntry mark a ticket of a box recording (the TV, N2): there is
	// no server to report to; the box's own player keeps the position.
	boxPath, boxEntry string
}

const (
	// libTicketLife covers a long film with pauses.
	libTicketLife = 12 * time.Hour
	// libMaxTickets bounds the table; the oldest go first.
	libMaxTickets = 20
	// libResumeMargin: close to the start or the end isn't worth resuming for.
	libResumeMargin = 30_000 // ms
)

type libTickets struct {
	mu sync.Mutex
	m  map[string]libTicket
}

type libPlayRequest struct {
	Media int `json:"media"`
	Part  int `json:"part"`
	// Start is where to begin, in milliseconds: absent resumes where this
	// server left off, 0 plays from the start, a number begins there (the
	// position another source has, which the person chose).
	Start *int64 `json:"start,omitempty"`
}

// streamBase is how the box the request is about reaches this DreamHub; ""
// when films can't be played there.
func (h *LibraryHub) streamBase(ctx context.Context) string {
	if h.StreamBaseFor != nil {
		return h.StreamBaseFor(ctx)
	}
	if box.Remote(ctx) {
		return ""
	}
	return h.StreamBase
}

func (h *LibraryHub) play(w http.ResponseWriter, r *http.Request) {
	i, d, c, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	base := h.streamBase(r.Context())
	if !i.PlayOnBox || base == "" || h.WC == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryPlayUnavailable, "playing on the box needs DreamHub on the box and Settings → the server → play on the box")
		return
	}
	var req libPlayRequest
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {} or {"media": <index>, "part": <index>}`)
			return
		}
	}
	ref := r.PathValue("ref")
	var it library.Item
	if err := h.call(r.Context(), i, 10*time.Second, func(ctx context.Context) (err error) {
		it, err = d.Item(ctx, c, ref)
		return err
	}); err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	if it.Type != "movie" && it.Type != "episode" && it.Type != "track" {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoFile, "nothing playable: not a film, episode or song")
		return
	}
	if req.Media < 0 || req.Media >= len(it.Versions) {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoFile, "no such version of this item")
		return
	}
	ver := it.Versions[req.Media]
	if req.Part < 0 || req.Part >= len(ver.Parts) {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoFile, "no such part of this item")
		return
	}
	part := ver.Parts[req.Part]
	// Resume where the server left off, the first part only — a server keeps
	// one position per item, not per part; a later part starts at its own
	// beginning.
	var startMs int64
	if req.Part == 0 && it.ViewOffset > libResumeMargin && it.ViewOffset < it.Duration-libResumeMargin {
		startMs = it.ViewOffset
	}
	if req.Start != nil {
		startMs = max(0, *req.Start)
		if it.Duration > 0 {
			startMs = min(startMs, max(0, it.Duration-libResumeMargin))
		}
	}
	id := h.newTicket(libTicket{instance: i.ID, slot: i.Slot, driver: d, conn: c,
		version: library.VersionRef{ItemRef: it.Ref, VersionID: ver.ID, PartRef: part.Ref},
		expires: h.now().Add(libTicketLife), duration: it.Duration, size: part.Size})
	ext := part.Container
	if ext == "" {
		ext = "mkv"
	}
	name := libDisplayTitle(it)
	sref := serviceRefForURL(base+"/api/v1/library/stream/"+id+"/file."+ext, name)
	// The movie player (seeking, pause) through DreamHub's TV plugin; an older
	// plugin falls back to a plain zap, without resume.
	err := h.WC.PlayMovie(r.Context(), sref, name, startMs)
	if errors.Is(err, webcontrol.ErrNotFound) {
		err = h.WC.Zap(r.Context(), sref)
	}
	if err != nil {
		writeControlError(w, r, "play", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"playing": name, "ticket": id, "duration": it.Duration, "start": startMs})
}

func (h *LibraryHub) newTicket(t libTicket) string {
	h.tickets.mu.Lock()
	defer h.tickets.mu.Unlock()
	if h.tickets.m == nil {
		h.tickets.m = map[string]libTicket{}
	}
	now := h.now()
	for id, old := range h.tickets.m {
		if now.After(old.expires) {
			delete(h.tickets.m, id)
		}
	}
	for len(h.tickets.m) >= libMaxTickets {
		var oldest string
		for id, old := range h.tickets.m {
			if oldest == "" || old.expires.Before(h.tickets.m[oldest].expires) {
				oldest = id
			}
		}
		delete(h.tickets.m, oldest)
	}
	id := randomHex(24)
	h.tickets.m[id] = t
	return id
}

// Stream passes one ticket's file on to the box's player. Public route (no
// DreamHub login: the box's player has none) but only for requests from the
// machine itself, with a valid ticket.
func (h *LibraryHub) Stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("ticket")
	h.tickets.mu.Lock()
	t, ok := h.tickets.m[id]
	h.tickets.mu.Unlock()
	if ok && !t.web {
		// A box ticket: only the machine itself may fetch it.
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "only the box itself plays from here")
			return
		}
	}
	h.tickets.mu.Lock()
	t, ok = h.tickets.m[id]
	report := ok && !t.tvReported && h.now().Sub(t.lastReportAt) > progressThrottle
	first := report && !t.started
	if report {
		t.lastReportAt, t.started = h.now(), true
		h.tickets.m[id] = t
	}
	h.tickets.mu.Unlock()
	if !ok || h.now().After(t.expires) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "unknown or expired ticket")
		return
	}
	if report {
		h.reportProgress(id, t, first, r.Header.Get("Range"))
	}
	// A range that starts at or after the last byte is the end of the file: answered here, as a file server
	// does, so a player that seeks to the end stops instead of asking again (E1: the 502 loop at the end of a film).
	if start := rangeStart(r.Header.Get("Range")); t.size > 0 && start >= t.size {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(t.size, 10))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	resp, err := t.driver.Open(r.Context(), t.conn, t.version, r.Header.Get("Range"))
	if err != nil {
		if r.Context().Err() != nil { // the player went away: nobody to answer, and not a failure of the server
			return
		}
		h.Instances.Note(t.slot, err)
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryOffline, "the media server doesn't answer")
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		copyUntilStall(w, resp.Body, streamStallTimeout)
	}
}

// reportProgress turns the byte offset the box just asked for into an
// approximate playback position (constant-bitrate assumption) and tells the
// server, so its "continue watching" follows. Fire-and-forget: a server that
// went away mid-film must not slow down or break the stream. The box never
// says playback ended, so no "stopped" is sent.
func (h *LibraryHub) reportProgress(ticketID string, t libTicket, first bool, rangeHeader string) {
	if t.size <= 0 || t.duration <= 0 || t.version.ItemRef == "" {
		return
	}
	start := rangeStart(rangeHeader)
	if start < 0 {
		start = 0 // no Range: the box opened the file from the very start
	}
	pos := int64(float64(start) / float64(t.size) * float64(t.duration))
	if pos > t.duration {
		pos = t.duration
	}
	state := "progress"
	if first {
		state = "start"
	}
	ev := library.PlayEvent{ItemRef: t.version.ItemRef, Version: t.version, SessionID: ticketID, State: state, PositionMs: pos, DurationMs: t.duration}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = t.driver.Report(ctx, t.conn, ev)
	}()
}

// --- scan ----------------------------------------------------------------

type libScanBody struct {
	// Section names one library; empty asks for everything the server allows.
	Section string `json:"section"`
}

// scanTimeoutLib bounds each call to a server.
const scanTimeoutLib = 8 * time.Second

func (h *LibraryHub) scan(w http.ResponseWriter, r *http.Request) {
	i, _, _, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	var body libScanBody
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {} or {"section": "<id>"}`)
			return
		}
	}
	if body.Section != "" && !i.Caps.ScanPerSection {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "this server scans everything at once")
		return
	}
	if err := h.Scan(r.Context(), i.ID, body.Section); err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"scanned": i.ID, "name": i.Name})
}

// ScanTargets are the libraries of an instance a scan would ask: the shown
// series libraries when shows is set, the shown film libraries when movies
// is. It asks the server itself (not the index), so an answer means the
// server is there.
func (h *LibraryHub) ScanTargets(ctx context.Context, instanceID string, shows, movies bool) ([]library.Section, error) {
	i, ok, err := h.Instances.ByID(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	if !ok || i.Pending {
		return nil, library.ErrNotFound
	}
	if !h.Instances.WorthTrying(i.Slot) {
		return nil, library.ErrUnreachable
	}
	d, c, err := h.conn(ctx, i)
	if err != nil {
		return nil, err
	}
	var secs []library.Section
	err = h.call(ctx, i, scanTimeoutLib, func(ctx context.Context) (err error) {
		secs, err = d.Sections(ctx, c)
		return err
	})
	if err != nil {
		return nil, err
	}
	var out []library.Section
	for _, s := range secs {
		if i.Libraries != nil && !i.Libraries[s.ID] {
			continue
		}
		if (s.Kind == "show" && shows) || (s.Kind == "movie" && movies) {
			out = append(out, s)
		}
	}
	return out, nil
}

// Scan asks one instance to look for new files: one library when sectionID is
// set, otherwise everything the server allows in one go.
func (h *LibraryHub) Scan(ctx context.Context, instanceID, sectionID string) error {
	i, ok, err := h.Instances.ByID(ctx, instanceID)
	if err != nil {
		return err
	}
	if !ok || i.Pending {
		return library.ErrNotFound
	}
	d, c, err := h.conn(ctx, i)
	if err != nil {
		return err
	}
	return h.call(ctx, i, scanTimeoutLib*4, func(ctx context.Context) error {
		return d.Scan(ctx, c, sectionID)
	})
}

// webPlay makes a link the person's browser can play (U4): a ticket for one
// file of the server, fetched through DreamHub (Range works, so the player
// can seek). Nothing is converted: whether picture and sound play depends on
// the browser and the file. The server's progress follows as it does for the
// box. Reads the server only.
func (h *LibraryHub) webPlay(w http.ResponseWriter, r *http.Request) {
	i, d, c, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	var req libPlayRequest
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {} or {"media": <index>, "part": <index>}`)
			return
		}
	}
	ref := r.PathValue("ref")
	var it library.Item
	if err := h.call(r.Context(), i, 10*time.Second, func(ctx context.Context) (err error) {
		it, err = d.Item(ctx, c, ref)
		return err
	}); err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	if it.Type != "movie" && it.Type != "episode" {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoFile, "nothing playable: not a film or episode")
		return
	}
	if req.Media < 0 || req.Media >= len(it.Versions) || req.Part < 0 || req.Part >= len(it.Versions[req.Media].Parts) {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoFile, "no such version or part of this item")
		return
	}
	ver := it.Versions[req.Media]
	part := ver.Parts[req.Part]
	var startMs int64
	if req.Part == 0 && it.ViewOffset > libResumeMargin && it.ViewOffset < it.Duration-libResumeMargin {
		startMs = it.ViewOffset
	}
	if req.Start != nil {
		startMs = max(0, *req.Start)
	}
	id := h.newTicket(libTicket{instance: i.ID, slot: i.Slot, driver: d, conn: c,
		version: library.VersionRef{ItemRef: it.Ref, VersionID: ver.ID, PartRef: part.Ref},
		expires: h.now().Add(libTicketLife), duration: it.Duration, size: part.Size, web: true})
	ext := part.Container
	if ext == "" {
		ext = "mkv"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"url": "/api/v1/library/stream/" + id + "/file." + ext, "container": ext, "title": libDisplayTitle(it),
		"startMs": startMs, "videoCodec": ver.VideoCodec, "audioCodec": ver.AudioCodec,
	})
}
