package hubs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The Requests tab (docs/archive/PLAN_LIBRARY_UX4.md, X1, decisions X-D4 to X-D6):
// what the request manager knows of every request, made in DreamHub or in
// the manager's own app. Read only; asking stays `library.request` and
// withdrawing is not built.
//
// The newest requests (a bounded number) are read in one call and kept for a
// minute; the last answer is served again, marked `stale`, while the manager
// does not answer. A title is named by its TMDB id with at most
// requestTitleCap lookups per answer, remembered in a bounded cache, so a long
// list fills in over a few reads and never floods the manager.

const (
	requestTake       = 100 // newest requests read from the manager
	requestPage       = 20  // rows per page
	requestListTTL    = time.Minute
	requestTitleCap   = 12  // title lookups one answer may make
	requestTitleKeep  = 500 // titles remembered
	requestWatchEvery = 15 * time.Minute
	requestWatchFirst = 2 * time.Minute
)

// Request states the screen words. One per row, from the request's own
// status and the title's status in the manager.
const (
	ReqStateWaiting    = "waiting"    // not approved yet
	ReqStateApproved   = "approved"   // approved, nothing reported yet
	ReqStateProcessing = "processing" // approved and being fetched
	ReqStatePartial    = "partial"    // part of a series is there
	ReqStateAvailable  = "available"  // it is there
	ReqStateDeclined   = "declined"   // somebody said no
	ReqStateFailed     = "failed"     // the manager could not pass it on
)

// requestState is the one state of a row.
func requestState(r jellyseerr.Request) string {
	switch r.Status {
	case jellyseerr.ReqDeclined:
		return ReqStateDeclined
	case jellyseerr.ReqFailed:
		return ReqStateFailed
	case jellyseerr.ReqWaiting:
		return ReqStateWaiting
	}
	switch r.Media {
	case jellyseerr.Available:
		return ReqStateAvailable
	case jellyseerr.Partial:
		return ReqStatePartial
	case jellyseerr.Processing, jellyseerr.Pending:
		return ReqStateProcessing
	}
	return ReqStateApproved
}

// RequestRow is one row of the Requests tab.
type RequestRow struct {
	ID      int64    `json:"id"`
	Kind    string   `json:"kind"`
	TMDB    int64    `json:"tmdb"`
	Title   string   `json:"title,omitempty"` // empty until the title is looked up
	Year    int      `json:"year,omitempty"`
	Poster  string   `json:"poster,omitempty"`
	State   string   `json:"state"`
	Reason  string   `json:"reason,omitempty"`
	Seasons []int    `json:"seasons,omitempty"`
	At      int64    `json:"at"`
	Key     string   `json:"key,omitempty"` // the title's key, so the heart and the library page work
	Via     bool     `json:"viaDreamHub,omitempty"`
	InLib   *Where   `json:"library,omitempty"`
	IDs     []string `json:"ids"`
}

// Where is the library entry a finished request leads to.
type Where struct {
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
}

type reqListCached struct {
	rows []jellyseerr.Request
	at   time.Time
}

// requestRowsRead is the newest requests, from the cache when fresh, else from
// the manager; on a failure the last answer, `stale`. err is only set when
// there is nothing to show.
func (h *LibraryHub) requestRowsRead(ctx context.Context, c jellyseerr.Conn, fresh bool) (rows []jellyseerr.Request, stale bool, err error) {
	h.reqMu.Lock()
	e := h.reqListCache
	h.reqMu.Unlock()
	if !fresh && e.rows != nil && h.now().Sub(e.at) < requestListTTL {
		return e.rows, false, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	got, err := h.Seerr.ListRequests(cctx, c, requestTake)
	if err != nil {
		if e.rows != nil {
			return e.rows, true, nil
		}
		return nil, false, err
	}
	if got == nil {
		got = []jellyseerr.Request{}
	}
	h.reqMu.Lock()
	h.reqListCache = reqListCached{got, h.now()}
	h.reqMu.Unlock()
	return got, false, nil
}

func (h *LibraryHub) titleCached(kind string, id int64) (jellyseerr.TitleInfo, bool) {
	h.reqMu.Lock()
	defer h.reqMu.Unlock()
	t, ok := h.titleCache[store.RequestLogKey(kind, id)]
	return t, ok
}

// nameTitle looks one title up and remembers it; false when it could not.
func (h *LibraryHub) nameTitle(ctx context.Context, c jellyseerr.Conn, kind string, id int64) (jellyseerr.TitleInfo, bool) {
	if t, ok := h.titleCached(kind, id); ok {
		return t, true
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	t, err := h.Seerr.Title(cctx, c, kind, id)
	if err != nil || t.Title == "" {
		return jellyseerr.TitleInfo{}, false
	}
	if t.Poster != "" && !tmdbPath.MatchString(t.Poster) {
		t.Poster = ""
	}
	h.reqMu.Lock()
	if h.titleCache == nil {
		h.titleCache = map[string]jellyseerr.TitleInfo{}
	}
	if len(h.titleCache) >= requestTitleKeep {
		for k := range h.titleCache { // forget an arbitrary one: the cache only saves lookups
			delete(h.titleCache, k)
			break
		}
	}
	h.titleCache[store.RequestLogKey(kind, id)] = t
	h.reqMu.Unlock()
	return t, true
}

// requestList answers GET /api/v1/library/requests/list?filter=all|dreamhub&page=.
func (h *LibraryHub) requestList(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"configured": false, "available": false, "stale": false, "page": 1, "totalPages": 1, "total": 0, "items": []RequestRow{}}
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["configured"] = true
	rows, stale, err := h.requestRowsRead(r.Context(), c, false)
	if err != nil {
		if errors.Is(err, jellyseerr.ErrUnauthorized) {
			res["rejected"] = true
		}
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["available"], res["stale"] = !stale, stale
	via := map[string]bool{}
	if h.Store != nil {
		if via, err = h.Store.RequestLogKeys(r.Context()); err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the requests")
			return
		}
	}
	onlyMine := r.URL.Query().Get("filter") == "dreamhub"
	picked := make([]jellyseerr.Request, 0, len(rows))
	for _, q := range rows {
		if !onlyMine || via[store.RequestLogKey(q.Kind, q.TMDB)] {
			picked = append(picked, q)
		}
	}
	total := len(picked)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pages := max(1, (len(picked)+requestPage-1)/requestPage)
	page = min(max(page, 1), pages)
	lo := (page - 1) * requestPage
	picked = picked[min(lo, len(picked)):min(len(picked), lo+requestPage)]
	items := make([]RequestRow, 0, len(picked))
	lookups := 0
	scope := h.boxScopes(r.Context())
	for _, q := range picked {
		k := store.RequestLogKey(q.Kind, q.TMDB)
		row := RequestRow{ID: q.ID, Kind: q.Kind, TMDB: q.TMDB, State: requestState(q), Reason: q.Reason, Seasons: q.Seasons, At: q.At,
			Via: via[k], IDs: []string{"tmdb:" + itoa64(q.TMDB)}}
		t, have := h.titleCached(q.Kind, q.TMDB)
		if !have && !stale && lookups < requestTitleCap {
			lookups++
			t, have = h.nameTitle(r.Context(), c, q.Kind, q.TMDB)
		}
		if have {
			row.Title, row.Year, row.Poster = t.Title, t.Year, t.Poster
			row.Key = watchKey(q.Kind, t.Title, t.Year, row.IDs)
			if (row.State == ReqStateAvailable || row.State == ReqStatePartial) && h.Index != nil {
				if rs, err := h.Index.ByKey(r.Context(), row.Key, scope); err == nil {
					for _, x := range rs {
						if !index.IsBox(x.Instance) {
							row.InLib = &Where{Instance: x.Instance, Ref: x.Ref}
							break
						}
					}
				}
			}
		}
		items = append(items, row)
	}
	res["page"], res["totalPages"], res["total"], res["items"] = page, pages, total, items
	httpx.WriteJSON(w, http.StatusOK, res)
}

// WatchRequests runs until ctx is done; meant for its own goroutine. About
// every 15 minutes it reads the requests and gives one inbox note for each
// that has arrived or been declined since the last read (X-D5). The first
// read only records the state and sends nothing. Notification only: nothing
// is changed anywhere.
func (h *LibraryHub) WatchRequests(ctx context.Context, bus Publisher, logger *slog.Logger) {
	timer := time.NewTimer(requestWatchFirst)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			h.requestWatchStep(ctx, bus, logger)
			timer.Reset(requestWatchEvery)
		}
	}
}

// requestWatchStep is one read of the watch.
func (h *LibraryHub) requestWatchStep(ctx context.Context, bus Publisher, logger *slog.Logger) {
	c, ok := h.seerrConn(ctx)
	if !ok {
		return
	}
	rows, _, err := h.requestRowsRead(ctx, c, true)
	if err != nil {
		if logger != nil {
			logger.Debug("library: request watch read failed", "err", err)
		}
		return
	}
	h.reqMu.Lock()
	first := h.reqSeen == nil
	if first {
		h.reqSeen = map[int64]string{}
	}
	seen := h.reqSeen
	h.reqMu.Unlock()
	lookups := 0
	for _, q := range rows {
		st := requestState(q)
		h.reqMu.Lock()
		old, had := seen[q.ID]
		h.reqMu.Unlock()
		if had && old == st {
			continue
		}
		key := ""
		switch st {
		case ReqStateAvailable:
			key = events.LibraryRequestAvailable
		case ReqStateDeclined:
			key = events.LibraryRequestDeclined
		}
		if !first && key != "" && bus != nil {
			// The note names the title; without a name it waits for the next read.
			t, have := h.titleCached(q.Kind, q.TMDB)
			if !have && lookups < requestTitleCap {
				lookups++
				t, have = h.nameTitle(ctx, c, q.Kind, q.TMDB)
			}
			if !have {
				continue
			}
			bus.Publish(ctx, key, map[string]any{"title": t.Title, "kind": q.Kind, "tmdb": q.TMDB})
		}
		h.reqMu.Lock()
		seen[q.ID] = st
		h.reqMu.Unlock()
	}
	if len(rows) > 0 || first {
		h.pruneSeen(rows)
	}
}

// pruneSeen forgets requests that dropped out of the newest ones, so the
// record stays as small as one read.
func (h *LibraryHub) pruneSeen(rows []jellyseerr.Request) {
	live := make(map[int64]bool, len(rows))
	for _, q := range rows {
		live[q.ID] = true
	}
	h.reqMu.Lock()
	defer h.reqMu.Unlock()
	for id := range h.reqSeen {
		if !live[id] {
			delete(h.reqSeen, id)
		}
	}
}
