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

// The TV's Discover tab (docs/PLAN_TV.md, request manager): what the request manager's own Discover page lists (trending,
// popular films, popular series, films to come, one genre) as cards with the request state on them, and the requests made so
// far. Needs the permission library.request, like every request. Not set up: `ok: false`, `configured: false` (the TV
// then shows no tab at all); not answering: the last answer of the same row with `stale: true`.

const (
	tvDiscoverTTL  = 2 * time.Minute
	tvDiscoverKeep = 40
	tvRowRequests  = "requests" // the person's own list, not a Discover row
	tvOverviewMax  = 360
)

type tvDiscoverCached struct {
	cards []tvCard
	pages int
	at    time.Time
}

// tvDiscoverCard turns a manager result into a card: the key is the request key (`film:603`), the picture a TMDB path
// (served through DreamHub by /library/image?instance=tmdb&ref=…), never a URL of another server.
func tvDiscoverCard(t jellyseerr.Result) tvCard {
	c := tvCard{K: t.Kind + ":" + itoa64(t.TMDB), T: t.Title, Y: t.Year, Ty: t.Kind, Ov: shortText(t.Overview, tvOverviewMax)}
	if t.Poster != "" && tmdbPath.MatchString(t.Poster) {
		c.I = "tmdb:" + t.Poster
	}
	if t.State != "" && t.State != jellyseerr.None {
		c.Rs = string(t.State)
	}
	return c
}

func shortText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndex(cut, " "); i > max/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

// tvDiscover answers GET /library/tv/discover?row=trending|films|series|upcoming|requests&genre=<id>&after=<page>.
func (h *LibraryHub) tvDiscover(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"v": tvVersion, "configured": false, "items": []tvCard{}, "next": ""}
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out["configured"] = true
	q := r.URL.Query()
	row := q.Get("row")
	if row == "" {
		row = jellyseerr.RowTrending
	}
	genre, _ := strconv.Atoi(q.Get("genre"))
	page, _ := strconv.Atoi(q.Get("after"))
	if page < 1 {
		page = 1
	}
	page = min(page, 20)
	if row == tvRowRequests {
		h.tvRequestsRow(w, r, c, out)
		return
	}
	ck := row + "\x00" + strconv.Itoa(genre) + "\x00" + strconv.Itoa(page)
	h.reqMu.Lock()
	e, have := h.tvDiscCache[ck]
	h.reqMu.Unlock()
	cards, pages := e.cards, e.pages
	if !have || h.now().Sub(e.at) >= tvDiscoverTTL {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		sp, err := h.Seerr.Discover(ctx, c, row, genre, page)
		cancel()
		switch {
		case err == nil:
			cards = make([]tvCard, 0, len(sp.Results))
			for _, t := range sp.Results {
				cards = append(cards, tvDiscoverCard(t))
			}
			pages = max(1, sp.TotalPages)
			h.reqMu.Lock()
			if h.tvDiscCache == nil {
				h.tvDiscCache = map[string]tvDiscoverCached{}
			}
			if len(h.tvDiscCache) >= tvDiscoverKeep {
				for k := range h.tvDiscCache { // forget an arbitrary one: the cache only saves calls
					delete(h.tvDiscCache, k)
					break
				}
			}
			h.tvDiscCache[ck] = tvDiscoverCached{cards, pages, h.now()}
			h.reqMu.Unlock()
		case have:
			out["stale"] = true
		default:
			if errors.Is(err, jellyseerr.ErrUnauthorized) {
				out["rejected"] = true
			}
			out["unreachable"] = true
			httpx.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	out["items"] = cards
	if page < pages {
		out["next"] = strconv.Itoa(page + 1)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvRequestsRow lists the requests made so far (newest change first) as cards: *Requested* (waiting), *Downloading*
// (approved and being fetched), *Available*, *Declined*.
func (h *LibraryHub) tvRequestsRow(w http.ResponseWriter, r *http.Request, c jellyseerr.Conn, out map[string]any) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	reqs, err := h.Seerr.ListRequests(ctx, c, 60)
	if err != nil {
		out["unreachable"] = true
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cards := make([]tvCard, 0, len(reqs))
	for _, q := range reqs {
		info, ok := h.nameTitle(r.Context(), c, q.Kind, q.TMDB)
		title, year, poster := q.Title, q.Year, q.Poster
		if ok {
			title, year, poster = info.Title, info.Year, info.Poster
		}
		if title == "" {
			continue
		}
		card := tvCard{K: q.Kind + ":" + itoa64(q.TMDB), T: title, Y: year, Ty: q.Kind}
		if poster != "" && tmdbPath.MatchString(poster) {
			card.I = "tmdb:" + poster
		}
		switch {
		case q.Status == jellyseerr.ReqDeclined:
			card.Rs = string(jellyseerr.Declined)
		case q.Media != "" && q.Media != jellyseerr.None:
			card.Rs = string(q.Media)
		case q.Status == jellyseerr.ReqWaiting:
			card.Rs = string(jellyseerr.Pending)
		default:
			card.Rs = string(jellyseerr.Processing)
		}
		cards = append(cards, card)
	}
	out["items"] = cards
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvDiscoverGenres answers GET /library/tv/discover/genres?kind=film|series: the manager's genres for one kind.
func (h *LibraryHub) tvDiscoverGenres(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"v": tvVersion, "configured": false, "items": []jellyseerr.Genre{}}
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out["configured"] = true
	kind := r.URL.Query().Get("kind")
	if kind != jellyseerr.Film && kind != jellyseerr.Series {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "kind is film or series")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	list, err := h.Seerr.Genres(ctx, c, kind)
	if err != nil {
		out["unreachable"] = true
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out["items"] = list
	httpx.WriteJSON(w, http.StatusOK, out)
}
