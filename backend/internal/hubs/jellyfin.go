package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Jellyfin is the Jellyfin / Emby hub: the films and series of one of those
// servers (internal/jellyfin), their watched state (read and set in the
// server itself) and, from J3 on, films played on the box straight from the
// server's file. It is built like PlexHub (plex.go) and, like it, keeps
// everything it reads in the store (jellyfin_cache) and serves it from
// there while the server does not answer: then nothing can be marked or
// played, and the answer says so (online: false, syncedAt).
//
// Jellyfin and Emby are one hub: the dialect lives in Conn.Kind (setting
// jellyfin.kind), which the hub only passes on and never branches on.
type Jellyfin struct {
	Client   jellyfin.Client
	Settings *settings.Service
	Store    *store.Store
	Plans    *plan.Service
	// Library answers the picture route (and is the one picture cache).
	Library *LibraryHub
	// WC is the box that plays a film (J3).
	WC webcontrol.Client
	// User reads the (global) settings for the background sync.
	User store.User
	// StreamBase is how the box reaches DreamHub itself, e.g.
	// "http://127.0.0.1:8765" — set only when DreamHub runs on the box;
	// empty means films can't be played there. StreamBaseFor, when set,
	// gives it per box and replaces StreamBase.
	StreamBase    string
	StreamBaseFor func(context.Context) string
	Now           func() time.Time
	Logger        *slog.Logger
	// OnChange: see Plex.OnChange.
	OnChange func()

	mu      sync.Mutex
	tickets map[string]jfTicket
	lastTry time.Time
	lastErr error
	server  jellyfin.ServerInfo
	// detected is the dialect found out when the setting could not be
	// written; the setting wins when it is there.
	detected string
	// syncDone is open while a sync runs and closed when it ends; syncErr is
	// that sync's outcome, for the callers that waited.
	syncDone chan struct{}
	syncErr  error
}

// Error codes.
const (
	CodeJellyfinNotConfigured = "jellyfin_not_configured"
	CodeJellyfinOffline       = "jellyfin_offline"
	CodeJellyfinUnauthorized  = "jellyfin_unauthorized"
	CodeJellyfinNotFound      = "jellyfin_not_found"
	CodeJellyfinBadAnswer     = "jellyfin_bad_answer"
)

// Perms are the hub's route permissions beyond the hub's own (internal/perm).
func (h *Jellyfin) Perms() map[string]perm.Perm {
	return map[string]perm.Perm{
		"POST /api/v1/jellyfin/items/{id}/watched":      perm.JellyfinUse,
		"POST /api/v1/jellyfin/items/{id}/watched/plan": perm.JellyfinUse,
		"POST /api/v1/jellyfin/items/{id}/play":         perm.JellyfinUse,
		"POST /api/v1/jellyfin/sync":                    perm.JellyfinUse,
		"PUT /api/v1/jellyfin/libraries":                perm.SettingsGlobal,
		"GET /api/v1/jellyfin/users":                    perm.SettingsGlobal,
	}
}

func (h *Jellyfin) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/jellyfin/status", h.status)
	mux.HandleFunc("POST /api/v1/jellyfin/sync", h.syncNow)
	mux.HandleFunc("GET /api/v1/jellyfin/users", h.users)
	mux.HandleFunc("GET /api/v1/jellyfin/libraries", h.libraries)
	mux.HandleFunc("PUT /api/v1/jellyfin/libraries", h.selectLibraries)
	mux.HandleFunc("GET /api/v1/jellyfin/libraries/{id}/items", h.items)
	mux.HandleFunc("GET /api/v1/jellyfin/items/{id}", h.item)
	mux.HandleFunc("GET /api/v1/jellyfin/continue", h.continueWatching)
	mux.HandleFunc("GET /api/v1/jellyfin/image", h.image)
	mux.HandleFunc("POST /api/v1/jellyfin/items/{id}/watched", h.setWatched)
	mux.HandleFunc("POST /api/v1/jellyfin/items/{id}/watched/plan", h.planWatched)
	mux.HandleFunc("POST /api/v1/jellyfin/items/{id}/play", h.play)
}

// jellyfinConfig is what the settings say right now.
type jellyfinConfig struct {
	conn      jellyfin.Conn
	libraries map[string]bool // nil: every film and series library
	playOnBox bool
}

// reachable: address and key are there, which is enough to list the
// server's accounts; configured also needs the chosen account.
func (c jellyfinConfig) reachable() bool  { return c.conn.URL != "" && c.conn.APIKey != "" }
func (c jellyfinConfig) configured() bool { return c.reachable() && c.conn.UserID != "" }

func (h *Jellyfin) config(ctx context.Context) (jellyfinConfig, error) {
	v, err := h.Settings.Values(ctx, h.User)
	if err != nil {
		return jellyfinConfig{}, err
	}
	c := jellyfinConfig{
		conn: jellyfin.Conn{
			URL:    strings.TrimRight(v.String(connector.KeyJellyfinURL), "/"),
			APIKey: v.String(connector.KeyJellyfinAPIKey),
			UserID: v.String(connector.KeyJellyfinUserID),
			Kind:   v.String(connector.KeyJellyfinKind),
		},
		playOnBox: v.Bool(connector.KeyJellyfinPlayOnBox),
	}
	if c.conn.Kind == "" {
		h.mu.Lock()
		c.conn.Kind = h.detected
		h.mu.Unlock()
	}
	if ids := strings.TrimSpace(v.String(connector.KeyJellyfinLibraries)); ids != "" {
		c.libraries = map[string]bool{}
		for _, id := range strings.Split(ids, ",") {
			if id = strings.TrimSpace(id); id != "" {
				c.libraries[id] = true
			}
		}
	}
	return c, nil
}

// detectKind finds out which server answers at the address when the dialect
// is not set (an empty jellyfin.kind) and stores it, so the next start does
// not have to ask again. The setting stays changeable by hand.
func (h *Jellyfin) detectKind(ctx context.Context, c *jellyfinConfig) error {
	if c.conn.Kind != "" {
		return nil
	}
	info, err := h.Client.PublicInfo(ctx, c.conn.URL)
	if err != nil {
		return err
	}
	c.conn.Kind = info.Kind
	h.mu.Lock()
	h.detected = info.Kind
	h.mu.Unlock()
	raw, _ := json.Marshal(info.Kind)
	if err := h.Settings.Update(ctx, h.User, map[string]json.RawMessage{connector.KeyJellyfinKind: raw}); err != nil && h.Logger != nil {
		h.Logger.Warn("jellyfin: could not store the detected server kind", "err", err)
	}
	return nil
}

// kick tells the library hub that something changed.
func (h *Jellyfin) kick() {
	if h.OnChange != nil {
		h.OnChange()
	}
}

// --- online state -------------------------------------------------------

// note records how the last request to the server went. Only "no
// connection" and "key refused" mean offline: anything else came from a
// server that is there and is logged, not taken for offline (that would send
// every read to the cache for a minute).
func (h *Jellyfin) note(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastTry = h.Now()
	if err != nil && !errors.Is(err, jellyfin.ErrUnreachable) && !errors.Is(err, jellyfin.ErrUnauthorized) {
		if !errors.Is(err, jellyfin.ErrNotFound) && h.Logger != nil {
			h.Logger.Warn("jellyfin answer not usable", "err", err)
		}
		err = nil
	}
	h.lastErr = err
}

// worthTrying reports whether to ask the server now, or go straight to the
// cache because it just failed.
func (h *Jellyfin) worthTrying() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr == nil || h.Now().Sub(h.lastTry) > offlineBackoff
}

func (h *Jellyfin) online() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.lastTry.IsZero() && h.lastErr == nil
}

// errState names the last failure for clients: "", "unreachable" or
// "unauthorized".
func (h *Jellyfin) errState() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.lastErr == nil:
		return ""
	case errors.Is(h.lastErr, jellyfin.ErrUnauthorized):
		return "unauthorized"
	default:
		return "unreachable"
	}
}

// --- cache --------------------------------------------------------------

func (h *Jellyfin) cacheGet(ctx context.Context, key string, out any) (int64, bool) {
	data, at, ok, err := h.Store.JellyfinCache(ctx, key)
	if err != nil || !ok || json.Unmarshal([]byte(data), out) != nil {
		return 0, false
	}
	return at, true
}

func (h *Jellyfin) cachePut(ctx context.Context, key string, v any) int64 {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	at := h.Now().Unix()
	if err := h.Store.PutJellyfinCache(ctx, key, string(b), at); err != nil && h.Logger != nil {
		h.Logger.Warn("jellyfin cache write failed", "key", key, "err", err)
	}
	return at
}

// jfRead answers from the server when it's worth trying (and caches the
// answer under key), else — or when it fails — from the cache. syncedAt is
// when the data was read from the server.
func jfRead[T any](ctx context.Context, h *Jellyfin, c jellyfinConfig, key string, fetch func(context.Context) (T, error)) (data T, syncedAt int64, err error) {
	if h.worthTrying() {
		fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		v, ferr := fetch(fctx)
		cancel()
		h.note(ferr)
		if ferr == nil {
			return v, h.cachePut(ctx, key, v), nil
		}
		if errors.Is(ferr, jellyfin.ErrNotFound) {
			return data, 0, ferr
		}
		err = ferr
	}
	if at, ok := h.cacheGet(ctx, key, &data); ok {
		return data, at, nil
	}
	if err == nil {
		err = jellyfin.ErrUnreachable
	}
	return data, 0, err
}

// --- sync ---------------------------------------------------------------

// Sync reads the libraries, every chosen library's films/series and
// "continue watching" into the cache. A different server than last time (its
// id) starts the cache over. A second call while one runs waits for it.
func (h *Jellyfin) Sync(ctx context.Context) (err error) {
	c, err := h.config(ctx)
	if err != nil {
		return err
	}
	if !c.configured() {
		return errNotConfigured
	}
	h.mu.Lock()
	if running := h.syncDone; running != nil {
		h.mu.Unlock()
		select {
		case <-running:
		case <-ctx.Done():
			return ctx.Err()
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.syncErr
	}
	done := make(chan struct{})
	h.syncDone = done
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.syncErr = err
		h.syncDone = nil
		h.mu.Unlock()
		close(done)
	}()
	return h.sync(ctx, c)
}

func (h *Jellyfin) sync(ctx context.Context, c jellyfinConfig) error {
	if err := h.detectKind(ctx, &c); err != nil {
		h.note(err)
		return err
	}
	srv, err := h.Client.Server(ctx, c.conn)
	h.note(err)
	if err != nil {
		return err
	}
	var known string
	if _, ok := h.cacheGet(ctx, "machine", &known); ok && known != srv.ID {
		if err := h.Store.ClearJellyfinCache(ctx); err != nil {
			return err
		}
	}
	h.cachePut(ctx, "machine", srv.ID)
	h.mu.Lock()
	h.server = srv
	h.mu.Unlock()
	h.cachePut(ctx, "server", srv)

	libs, err := h.Client.Libraries(ctx, c.conn)
	h.note(err)
	if err != nil {
		return err
	}
	h.cachePut(ctx, "libraries", libs)
	for _, l := range libs {
		if !jfShown(l, c) {
			continue
		}
		items, err := h.Client.Items(ctx, c.conn, l.ID)
		h.note(err)
		if err != nil {
			return err
		}
		h.cachePut(ctx, "items:"+l.ID, items)
	}
	cont, err := h.Client.Continue(ctx, c.conn)
	h.note(err)
	if err == nil {
		h.cachePut(ctx, "continue", cont)
	}
	return err
}

// jfShown reports whether a library is shown: films and series only, and
// only the chosen ones when there's a choice.
func jfShown(l jellyfin.Library, c jellyfinConfig) bool {
	if l.Kind != jellyfin.KindMovies && l.Kind != jellyfin.KindSeries {
		return false
	}
	return c.libraries == nil || c.libraries[l.ID]
}

// Watch syncs shortly after start and then every syncEvery, as long as the
// server is set up. Reading only — nothing on the server changes.
func (h *Jellyfin) Watch(ctx context.Context) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if err := h.Sync(ctx); err != nil && !errors.Is(err, errNotConfigured) && h.Logger != nil {
			h.Logger.Info("jellyfin sync failed", "err", err)
		}
		timer.Reset(syncEvery)
	}
}

// --- read endpoints -----------------------------------------------------

type jellyfinMeta struct {
	Online   bool  `json:"online"`
	SyncedAt int64 `json:"syncedAt,omitempty"` // Unix seconds
}

func (h *Jellyfin) meta(syncedAt int64) jellyfinMeta {
	return jellyfinMeta{Online: h.online(), SyncedAt: syncedAt}
}

// requireConfig answers 409 jellyfin_not_configured when the server isn't
// set up (address, key and account).
func (h *Jellyfin) requireConfig(w http.ResponseWriter, r *http.Request) (jellyfinConfig, bool) {
	c, err := h.config(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return c, false
	}
	if !c.configured() {
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinNotConfigured, "Jellyfin / Emby isn't set up (Settings → Services)")
		return c, false
	}
	return c, true
}

// requireID answers 404 for an id that can't be one: ids from the outside
// end up in request paths.
func requireJellyfinID(w http.ResponseWriter, r *http.Request, id string) bool {
	if !jellyfin.ValidID(id) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeJellyfinNotFound, "no such item on the server")
		return false
	}
	return true
}

func (h *Jellyfin) writeReadError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, jellyfin.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeJellyfinNotFound, "no such item on the server")
	case errors.Is(err, jellyfin.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinUnauthorized, "the server rejected the API key")
	case errors.Is(err, jellyfin.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinOffline, "the server doesn't answer and nothing is cached yet")
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinBadAnswer, "the server's answer couldn't be used: "+err.Error())
	}
}

func (h *Jellyfin) status(w http.ResponseWriter, r *http.Request) {
	c, err := h.config(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	out := map[string]any{"configured": c.configured(), "canPlay": c.playOnBox && h.streamBase(r.Context()) != ""}
	// Address and key without an account chosen yet: the settings panel
	// offers the server's accounts next.
	out["needsUser"] = c.reachable() && !c.configured()
	if c.reachable() {
		// A cheap live check when it's worth one, so the page opens with the
		// server's real state; it also finds out the dialect the first time.
		if h.worthTrying() {
			sctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			err := h.detectKind(sctx, &c)
			var srv jellyfin.ServerInfo
			if err == nil {
				srv, err = h.Client.Server(sctx, c.conn)
			}
			cancel()
			h.note(err)
			if err == nil {
				h.mu.Lock()
				h.server = srv
				h.mu.Unlock()
				h.cachePut(r.Context(), "server", srv)
			}
		}
		var srv jellyfin.ServerInfo
		h.cacheGet(r.Context(), "server", &srv)
		_, syncedAt, _, _ := h.Store.JellyfinCache(r.Context(), "libraries")
		h.mu.Lock()
		out["syncing"] = h.syncDone != nil
		h.mu.Unlock()
		out["online"] = h.online()
		out["error"] = h.errState()
		out["server"] = srv
		out["syncedAt"] = syncedAt
		out["url"] = c.conn.URL
		out["kind"] = jellyfin.NormalizeKind(c.conn.Kind)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Jellyfin) syncNow(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireConfig(w, r); !ok {
		return
	}
	// A manual sync tries the server even right after a failure.
	h.mu.Lock()
	h.lastErr = nil
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	h.kick()
	if err := h.Sync(ctx); err != nil {
		h.writeReadError(w, r, err)
		return
	}
	h.status(w, r)
}

// users lists the server's accounts, for choosing the one whose watched
// state is read and written. Needs address and key only.
func (h *Jellyfin) users(w http.ResponseWriter, r *http.Request) {
	c, err := h.config(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	if !c.reachable() {
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinNotConfigured, "enter the server's address and an API key first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := h.detectKind(ctx, &c); err != nil {
		h.note(err)
		h.writeReadError(w, r, err)
		return
	}
	users, err := h.Client.Users(ctx, c.conn)
	h.note(err)
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	if users == nil {
		users = []jellyfin.User{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": users, "kind": jellyfin.NormalizeKind(c.conn.Kind)})
}

// jfLibraryView is a library as the hub lists it.
type jfLibraryView struct {
	jellyfin.Library
	Count    int  `json:"count"`
	Selected bool `json:"selected"`
}

func (h *Jellyfin) libraries(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	libs, at, err := jfRead(r.Context(), h, c, "libraries", func(ctx context.Context) ([]jellyfin.Library, error) {
		return h.Client.Libraries(ctx, c.conn)
	})
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	out := []jfLibraryView{}
	for _, l := range libs {
		if l.Kind != jellyfin.KindMovies && l.Kind != jellyfin.KindSeries {
			continue
		}
		v := jfLibraryView{Library: l, Selected: jfShown(l, c)}
		var items []jellyfin.Item
		if _, ok := h.cacheGet(r.Context(), "items:"+l.ID, &items); ok {
			v.Count = len(items)
		}
		out = append(out, v)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"libraries": out, "meta": h.meta(at)})
}

// selectLibraries saves which libraries are shown — DreamHub's own setting,
// so directly, like any other setting (and logged).
func (h *Jellyfin) selectLibraries(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Selected []string `json:"selected"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Selected) == 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"selected": [library IDs, at least one]}`)
		return
	}
	for _, id := range body.Selected {
		if !jellyfin.ValidID(id) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "not a library id: "+id)
			return
		}
	}
	var libs []jellyfin.Library
	h.cacheGet(r.Context(), "libraries", &libs)
	all := true
	for _, l := range libs {
		if (l.Kind == jellyfin.KindMovies || l.Kind == jellyfin.KindSeries) && !contains(body.Selected, l.ID) {
			all = false
		}
	}
	value := strings.Join(body.Selected, ",")
	if all {
		value = "" // every library, including ones added later
	}
	raw, _ := json.Marshal(value)
	user, _ := httpx.User(r.Context())
	if err := h.Settings.Update(r.Context(), user, map[string]json.RawMessage{connector.KeyJellyfinLibraries: raw}); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "validation_failed", err.Error())
		return
	}
	_ = h.Store.AppendChange(r.Context(), store.ChangeEntry{UserID: user.ID, Action: "jellyfin.libraries", Summary: "Jellyfin / Emby libraries shown: " + strings.Join(body.Selected, ", ")})
	go h.Sync(context.WithoutCancel(r.Context()))
	h.kick()
	h.libraries(w, r)
}

// jfItemView is an item with its watched state worked out.
type jfItemView struct {
	jellyfin.Item
	Watched bool `json:"watched"`
}

func jfViews(items []jellyfin.Item) []jfItemView {
	out := make([]jfItemView, len(items))
	for i, it := range items {
		out[i] = jfItemView{Item: it, Watched: it.Watched()}
	}
	return out
}

func (h *Jellyfin) items(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !requireJellyfinID(w, r, id) {
		return
	}
	items, at, err := jfRead(r.Context(), h, c, "items:"+id, func(ctx context.Context) ([]jellyfin.Item, error) {
		return h.Client.Items(ctx, c.conn, id)
	})
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": jfViews(items), "meta": h.meta(at)})
}

// item is one film, series, season or episode; a series lists its seasons,
// a season its episodes.
func (h *Jellyfin) item(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !requireJellyfinID(w, r, id) {
		return
	}
	it, at, err := jfRead(r.Context(), h, c, "item:"+id, func(ctx context.Context) (jellyfin.Item, error) {
		return h.Client.Item(ctx, c.conn, id)
	})
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	out := map[string]any{"item": jfItemView{Item: it, Watched: it.Watched()}}
	if it.Type == jellyfin.TypeSeries || it.Type == jellyfin.TypeSeason {
		children, cat, err := jfRead(r.Context(), h, c, "children:"+id, func(ctx context.Context) ([]jellyfin.Item, error) {
			return h.Client.Children(ctx, c.conn, id)
		})
		if err == nil {
			out["children"] = jfViews(children)
			at = min(at, cat)
		} else {
			out["children"] = []jfItemView{}
		}
	}
	out["meta"] = h.meta(at)
	httpx.WriteJSON(w, http.StatusOK, out)
}

// continueWatching is "continue watching": started films and episodes, then
// the next episode of series in progress.
func (h *Jellyfin) continueWatching(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	items, at, err := jfRead(r.Context(), h, c, "continue", func(ctx context.Context) ([]jellyfin.Item, error) {
		return h.Client.Continue(ctx, c.conn)
	})
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": jfViews(items), "meta": h.meta(at)})
}

// imageKinds are the pictures the proxy serves, by the name the frontend
// asks with.
var imageKinds = map[string]string{
	"primary":  "poster",
	"backdrop": "backdrop",
	"logo":     "logo",
}

// image serves an item's picture, scaled by the server, from DreamHub's
// disk cache once fetched — the browser never talks to the server, and
// pictures stay visible while it is off. The id is checked as an id and the
// kind and width against fixed lists, so the proxy reaches nothing but an
// item's own pictures.
func (h *Jellyfin) image(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("id")
	width, _ := strconv.Atoi(q.Get("w"))
	kind, kindOK := imageKinds[strings.ToLower(q.Get("kind"))]
	if q.Get("kind") == "" {
		kind, kindOK = "poster", true
	}
	if !jellyfin.ValidID(id) || !kindOK || !imageWidths[width] {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not a picture of the server")
		return
	}
	// The picture comes from the library hub's one cache (internal/library).
	LibrarySlot{Hub: h.Library, Slot: "jellyfin"}.Image(w, r, kind, id, width)
}

// streamBase is how the box the request is about reaches this DreamHub; ""
// when films can't be played there.
func (h *Jellyfin) streamBase(ctx context.Context) string {
	if h.StreamBaseFor != nil {
		return h.StreamBaseFor(ctx)
	}
	if box.Remote(ctx) {
		return ""
	}
	return h.StreamBase
}
