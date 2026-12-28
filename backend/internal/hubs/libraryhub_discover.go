package hubs

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
)

// Search outside the library (docs/PLAN_LIBRARY_UX3.md, V5, decision D4): a
// name is also looked up in the request manager (TMDB), so the library's
// search can offer "Not in your library". Each result carries the request
// state. The last answer of a search is kept in memory; when the manager does
// not answer, that answer is served again with `stale: true`.

const (
	discoverTTL  = time.Minute
	discoverKeep = 30 // searches kept for the offline case
	discoverMaxQ = 120
)

type discoverCached struct {
	page jellyseerr.SearchPage
	at   time.Time
}

// DiscoverItem is one title found outside the library.
type DiscoverItem struct {
	jellyseerr.Result
	// Key is the watchlist key of the title (the same one the index gives it
	// once it is in the library), so the heart works on it.
	Key string `json:"key"`
	// IDs names the title for the watchlist and for a request.
	IDs []string `json:"ids"`
}

// discover answers GET /api/v1/library/discover?q=&page=: configured, whether
// the manager answered (or the answer is an old one: stale), and the titles
// that are not in the library yet.
func (h *LibraryHub) discover(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"configured": false, "available": false, "stale": false, "page": 1, "totalPages": 1, "items": []DiscoverItem{}}
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["configured"] = true
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	if page > 20 {
		page = 20
	}
	if len([]rune(q)) < 2 || len(q) > discoverMaxQ {
		res["available"] = true
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	ck := strings.ToLower(q) + "\x00" + strconv.Itoa(page)
	var sp jellyseerr.SearchPage
	h.reqMu.Lock()
	e, have := h.discCache[ck]
	h.reqMu.Unlock()
	switch {
	case have && h.now().Sub(e.at) < discoverTTL:
		sp = e.page
		res["available"] = true
	default:
		got, err := h.searchSeerr(r, c, q, page)
		switch {
		case err == nil:
			sp = got
			res["available"] = true
			h.reqMu.Lock()
			if h.discCache == nil {
				h.discCache = map[string]discoverCached{}
			}
			if len(h.discCache) >= discoverKeep {
				h.dropOldDiscover()
			}
			h.discCache[ck] = discoverCached{got, h.now()}
			h.reqMu.Unlock()
		case have:
			sp = e.page
			res["stale"] = true
		default:
			if errors.Is(err, jellyseerr.ErrUnauthorized) {
				res["rejected"] = true
			}
			httpx.WriteJSON(w, http.StatusOK, res)
			return
		}
	}
	res["page"], res["totalPages"] = sp.Page, max(1, sp.TotalPages)
	items := make([]DiscoverItem, 0, len(sp.Results))
	scope := h.boxScopes(r.Context())
	for _, t := range sp.Results {
		ids := []string{"tmdb:" + itoa64(t.TMDB)}
		key := watchKey(t.Kind, t.Title, t.Year, ids)
		if rows, err := h.Index.ByKey(r.Context(), key, scope); err == nil && len(rows) > 0 {
			continue // it is in the library: the library's own results show it
		}
		if t.Poster != "" && !tmdbPath.MatchString(t.Poster) {
			t.Poster = "" // only a TMDB picture path is ever passed on
		}
		items = append(items, DiscoverItem{Result: t, Key: key, IDs: ids})
	}
	res["items"] = items
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *LibraryHub) searchSeerr(r *http.Request, c jellyseerr.Conn, q string, page int) (jellyseerr.SearchPage, error) {
	ctx, cancel := contextWithTimeout(r, 8*time.Second)
	defer cancel()
	return h.Seerr.Search(ctx, c, q, page)
}

// dropOldDiscover forgets the oldest kept search (reqMu held).
func (h *LibraryHub) dropOldDiscover() {
	var oldK string
	var oldAt time.Time
	for k, v := range h.discCache {
		if oldK == "" || v.at.Before(oldAt) {
			oldK, oldAt = k, v.at
		}
	}
	delete(h.discCache, oldK)
}

func contextWithTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
