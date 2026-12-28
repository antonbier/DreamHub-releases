package hubs

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/immich"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

// Photos on the TV (N11, docs/PLAN_TV.md stage 7): the albums of an Immich
// server and the pictures of one album as slideshow data. Read-only. The
// plugin never talks to Immich (it has no key): the box's backend reads the
// server and serves the resized pictures, with the login of the TV's profile.
// Immich is not always on, so the last good answers are kept in memory and
// shown (`ok: false`, `code` says why) while the server is silent.

const (
	tvPhotosPage     = 50   // pictures a page of the slideshow data
	tvTimelinePage   = 100  // pictures a page of the timeline
	tvPhotosMax      = 1000 // pictures of one album the slideshow takes
	tvPhotosAlbums   = 200  // albums on the page
	tvPhotosCached   = 12   // albums whose pictures are kept
	tvPhotosTimeout  = 12 * time.Second
	tvPhotosImageTTL = 3600
	tvCoverW         = 420 // the side panel's cover: a square this many pixels wide
	tvCoverMinW      = 120
	tvCoverMaxW      = 720
	tvPhotosCovers   = 40 // covers kept
)

// CodeTVPhotoUnknown: no such album or picture.
const CodeTVPhotoUnknown = "tv_photo_unknown"

// photoCache is the last good reads. A mutex guards it: the routes run in
// parallel.
type photoCache struct {
	mu     sync.Mutex
	albums []immich.Album
	at     time.Time
	byID   map[string]cachedAlbum
	order  []string
	covers map[string][]byte // "album/width" -> the cover JPEG
	corder []string
}

func (c *photoCache) getCover(key string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.covers[key]
}

func (c *photoCache) putCover(key string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.covers == nil {
		c.covers = map[string][]byte{}
	}
	if _, ok := c.covers[key]; !ok {
		c.corder = append(c.corder, key)
		if len(c.corder) > tvPhotosCovers { // the oldest one goes
			delete(c.covers, c.corder[0])
			c.corder = c.corder[1:]
		}
	}
	c.covers[key] = b
}

type cachedAlbum struct {
	album  immich.Album
	assets []immich.Asset
	at     time.Time
}

func (c *photoCache) putAlbums(a []immich.Album, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.albums, c.at = a, now
}

func (c *photoCache) getAlbums() ([]immich.Album, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.albums, c.at
}

func (c *photoCache) putAlbum(a immich.Album, as []immich.Asset, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID == nil {
		c.byID = map[string]cachedAlbum{}
	}
	if _, ok := c.byID[a.ID]; !ok {
		c.order = append(c.order, a.ID)
		if len(c.order) > tvPhotosCached { // the oldest one goes
			delete(c.byID, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.byID[a.ID] = cachedAlbum{a, as, now}
}

func (c *photoCache) getAlbum(id string) (cachedAlbum, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.byID[id]
	return v, ok
}

// immichConn is the server the settings name (Configured() false without).
func (h *TVHub) immichConn(ctx context.Context) immich.Conn {
	if h.Settings == nil {
		return immich.Conn{}
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		return immich.Conn{}
	}
	return immich.Conn{URL: v.String(tv.KeyImmichURL), APIKey: v.String(tv.KeyImmichAPIKey)}
}

// immichAlbumSet is the albums the settings chose (nil: every album).
func (h *TVHub) immichAlbumSet(ctx context.Context) map[string]bool {
	if h.Settings == nil {
		return nil
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		return nil
	}
	var set map[string]bool
	if strings.TrimSpace(v.String(tv.KeyImmichAlbums)) == "none" {
		return map[string]bool{} // an explicit choice of no album
	}
	for _, id := range strings.Split(v.String(tv.KeyImmichAlbums), ",") {
		if id = strings.TrimSpace(id); immich.ValidID(id) {
			if set == nil {
				set = map[string]bool{}
			}
			set[id] = true
		}
	}
	return set
}

// immichScopeLibrary says whether the timeline reads the whole library (the explicit choice) and not only the
// albums the settings chose.
func (h *TVHub) immichScopeLibrary(ctx context.Context) bool {
	if h.Settings == nil {
		return false
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	return err == nil && v.String(tv.KeyImmichScope) == "library"
}

// photoAlbumsForSettings answers `GET /tv/photo-albums`: every album of the server with whether the TV shows it
// (the list the settings page chooses from).
func (h *TVHub) photoAlbumsForSettings(w http.ResponseWriter, r *http.Request) {
	conn := h.immichConn(r.Context())
	out := map[string]any{"configured": conn.Configured(), "ok": false, "albums": []map[string]any{}}
	if !conn.Configured() {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	albums, err := conn.Albums(cctx)
	if err != nil {
		out["code"] = photoCode(err)
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	chosen := h.immichAlbumSet(r.Context())
	list := make([]map[string]any, 0, len(albums))
	for _, a := range albums {
		list = append(list, map[string]any{"id": a.ID, "name": a.Name, "count": a.Count, "selected": chosen == nil || chosen[a.ID]})
	}
	scope := "albums"
	if h.immichScopeLibrary(r.Context()) {
		scope = "library"
	}
	out["ok"], out["albums"], out["scope"] = true, list, scope
	httpx.WriteJSON(w, http.StatusOK, out)
}

// immichInterval is the seconds a picture stays (3 to 60, default 8).
func (h *TVHub) immichInterval(ctx context.Context) int64 {
	if h.Settings != nil {
		if v, err := h.Settings.Values(ctx, h.SettingsUser); err == nil {
			if n := v.Int(tv.KeyImmichInterval); n >= 3 && n <= 60 {
				return n
			}
		}
	}
	return 8
}

// photoCode is the plain code the plugin words: `unconfigured`, `key`
// (refused), `offline`.
func photoCode(err error) string {
	switch {
	case errors.Is(err, immich.ErrNotConfigured):
		return "unconfigured"
	case errors.Is(err, immich.ErrUnauthorized):
		return "key"
	default:
		return "offline"
	}
}

func photoURL(id, size string) string {
	return "/api/v1/tv/photos/asset/" + id + "?size=" + size
}

type tvAlbumOut struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Cover string `json:"cover,omitempty"`
	Start int64  `json:"start,omitempty"`
	End   int64  `json:"end,omitempty"`
}

// tvPhotos answers `GET /tv/photos`: `{v, ok, code?, age, interval, items[{id,
// name, count, cover, start, end}]}`. `ok` false: Immich did not answer; the
// items are the last known ones (none at the first ask) and `code` says why.
func (h *TVHub) tvPhotos(w http.ResponseWriter, r *http.Request) {
	conn := h.immichConn(r.Context())
	out := map[string]any{"v": tv.Version, "ok": false, "age": 0, "interval": h.immichInterval(r.Context()), "items": []tvAlbumOut{}}
	if !conn.Configured() {
		out["code"] = "unconfigured"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	albums, err := conn.Albums(cctx)
	at := h.now()
	if err != nil {
		out["code"] = photoCode(err)
		albums, at = h.photos.getAlbums()
		if !at.IsZero() {
			out["age"] = int64(h.now().Sub(at).Seconds())
		}
	} else {
		h.photos.putAlbums(albums, at)
		out["ok"] = true
	}
	if chosen := h.immichAlbumSet(r.Context()); chosen != nil {
		kept := albums[:0:0]
		for _, a := range albums {
			if chosen[a.ID] {
				kept = append(kept, a)
			}
		}
		albums = kept
	}
	if len(albums) > tvPhotosAlbums {
		albums = albums[:tvPhotosAlbums]
	}
	items := make([]tvAlbumOut, 0, len(albums))
	for _, a := range albums {
		o := tvAlbumOut{ID: a.ID, Name: a.Name, Count: a.Count, Start: a.Start, End: a.End}
		if a.Cover != "" {
			o.Cover = photoURL(a.Cover, immich.SizeThumbnail)
		}
		items = append(items, o)
	}
	out["items"] = items
	httpx.WriteJSON(w, http.StatusOK, out)
}

type tvPhotoOut struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Taken int64  `json:"taken,omitempty"`
	URL   string `json:"url"`
}

// tvPhotoAlbum answers `GET /tv/photos/{id}?after=`: `{v, ok, code?, id,
// name, count, interval, items[{id, title, taken, url}], next}`, 50 a page,
// at most 1000 pictures of the album; `url` is the resized picture on this
// backend (`GET /tv/photos/asset/{id}`).
func (h *TVHub) tvPhotoAlbum(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	conn := h.immichConn(r.Context())
	out := map[string]any{"v": tv.Version, "ok": false, "id": id, "name": "", "count": 0, "interval": h.immichInterval(r.Context()), "items": []tvPhotoOut{}}
	if !immich.ValidID(id) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no such album")
		return
	}
	if !conn.Configured() {
		out["code"] = "unconfigured"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	// The first page reads the server; the next ones use that read, so the
	// album does not change under a running slideshow.
	var al immich.Album
	var assets []immich.Asset
	cached, have := h.photos.getAlbum(id)
	if after := pageAfter(r); after > 0 && have {
		al, assets = cached.album, cached.assets
		out["ok"] = true
	} else {
		var err error
		al, assets, err = conn.Album(cctx, id)
		switch {
		case errors.Is(err, immich.ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no such album")
			return
		case err != nil:
			out["code"] = photoCode(err)
			if have {
				al, assets = cached.album, cached.assets
			}
		default:
			if len(assets) > tvPhotosMax {
				assets = assets[:tvPhotosMax]
			}
			al.Count = len(assets)
			h.photos.putAlbum(al, assets, h.now())
			out["ok"] = true
		}
	}
	out["name"], out["count"] = al.Name, len(assets)
	from := min(pageAfter(r), len(assets))
	to := min(from+tvPhotosPage, len(assets))
	items := make([]tvPhotoOut, 0, to-from)
	for _, a := range assets[from:to] {
		items = append(items, tvPhotoOut{ID: a.ID, Title: a.Title, Taken: a.Taken, URL: photoURL(a.ID, immich.SizePreview)})
	}
	out["items"] = items
	if to < len(assets) {
		out["next"] = strconv.Itoa(to)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// timelineScope is the album ids the timeline reads (nil: the whole library, explicit setting). The albums
// scope reads the chosen albums, or every album when none is chosen; "none" gives an empty, non-nil list.
func (h *TVHub) timelineScope(ctx context.Context, conn immich.Conn) ([]string, error) {
	if h.immichScopeLibrary(ctx) {
		return nil, nil
	}
	chosen := h.immichAlbumSet(ctx)
	if chosen != nil {
		ids := make([]string, 0, len(chosen))
		for id := range chosen {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return ids, nil
	}
	albums, err := conn.Albums(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(albums))
	for _, a := range albums {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// tvPhotoTimeline answers `GET /tv/photos/timeline?after=`: single pictures newest first, 100 a page, `{v, ok,
// code?, scope, interval, items[{id, title, taken, url, thumb}], next}`. `scope` is `albums` (the albums the
// settings chose, every album when none is chosen) or `library` (every picture of the server; an explicit
// setting, so a shared TV never shows more than the albums unless the owner says so). `after` is the cursor
// `next` gave (the Unix second the page before ended on; a picture on the cut can come twice). Photos are read from the server on every page; a silent server gives `ok` false and a code.
func (h *TVHub) tvPhotoTimeline(w http.ResponseWriter, r *http.Request) {
	conn := h.immichConn(r.Context())
	scope := "albums"
	if h.immichScopeLibrary(r.Context()) {
		scope = "library"
	}
	out := map[string]any{"v": tv.Version, "ok": false, "scope": scope, "interval": h.immichInterval(r.Context()), "items": []tvPhotoOut{}}
	if !conn.Configured() {
		out["code"] = "unconfigured"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	var before int64 // the cursor: the day the page before ended on (Unix seconds)
	if n, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64); err == nil && n > 0 {
		before = n
	}
	ids, err := h.timelineScope(cctx, conn)
	var assets []immich.Asset
	var next int64
	if err == nil {
		assets, next, err = conn.Timeline(cctx, ids, before, tvTimelinePage)
	}
	if err != nil {
		out["code"] = photoCode(err)
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	items := make([]tvPhotoOut, 0, len(assets))
	for _, a := range assets {
		items = append(items, tvPhotoOut{ID: a.ID, Title: a.Title, Taken: a.Taken, URL: photoURL(a.ID, immich.SizePreview)})
	}
	out["ok"], out["items"] = true, items
	if next > 0 {
		out["next"] = strconv.FormatInt(next, 10)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvPhotoAsset serves the resized picture of one asset (`size` = `preview`
// or `thumbnail`), read from Immich with the key the plugin never sees.
func (h *TVHub) tvPhotoAsset(w http.ResponseWriter, r *http.Request) {
	conn := h.immichConn(r.Context())
	if !conn.Configured() {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no photo server")
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	b, ct, err := conn.Image(cctx, r.PathValue("id"), r.URL.Query().Get("size"))
	switch {
	case errors.Is(err, immich.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no such picture")
		return
	case err != nil:
		httpx.WriteError(w, r, http.StatusBadGateway, "tv_photo_"+photoCode(err), "the photo server did not give the picture")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(tvPhotosImageTTL))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// tvPhotoCover answers `GET /tv/photo-cover/{album}?w=`: the album's key picture as a small square JPEG (`w`
// pixels, 420 by default, 120 to 720), for the side panel of the album list. The box cannot decode the
// server's WebP thumbnails and should not decode a 1440 px picture for a corner of the screen, so the
// backend reads the preview once, crops and scales it, and keeps the result.
func (h *TVHub) tvPhotoCover(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !immich.ValidID(id) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no such album")
		return
	}
	width := tvCoverW
	if n, err := strconv.Atoi(r.URL.Query().Get("w")); err == nil {
		width = min(max(n, tvCoverMinW), tvCoverMaxW)
	}
	key := id + "/" + strconv.Itoa(width)
	send := func(b []byte) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(tvPhotosImageTTL))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
	}
	if b := h.photos.getCover(key); b != nil {
		send(b)
		return
	}
	conn := h.immichConn(r.Context())
	if !conn.Configured() {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no photo server")
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), tvPhotosTimeout)
	defer cancel()
	fail := func(err error) {
		if errors.Is(err, immich.ErrNotFound) {
			httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "no such picture")
			return
		}
		httpx.WriteError(w, r, http.StatusBadGateway, "tv_photo_"+photoCode(err), "the photo server did not give the picture")
	}
	asset := ""
	if r.URL.Query().Get("asset") == "1" { // a picture of the timeline: the id is the asset itself
		asset = id
	} else if albums, _ := h.photos.getAlbums(); len(albums) > 0 {
		asset = coverAsset(albums, id)
	}
	if asset == "" {
		albums, err := conn.Albums(cctx)
		if err != nil {
			fail(err)
			return
		}
		h.photos.putAlbums(albums, h.now())
		asset = coverAsset(albums, id)
	}
	if asset == "" {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPhotoUnknown, "this album has no picture")
		return
	}
	b, _, err := conn.Image(cctx, asset, immich.SizePreview)
	if err != nil {
		fail(err)
		return
	}
	out, ok := squareFit(b, width, width)
	if !ok {
		httpx.WriteError(w, r, http.StatusBadGateway, "tv_photo_bad", "the picture could not be made smaller")
		return
	}
	h.photos.putCover(key, out)
	send(out)
}

// coverAsset is the key picture of album id in albums ("" when there is none).
func coverAsset(albums []immich.Album, id string) string {
	for _, a := range albums {
		if a.ID == id {
			return a.Cover
		}
	}
	return ""
}
