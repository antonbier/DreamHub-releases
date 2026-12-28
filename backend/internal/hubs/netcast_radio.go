package hubs

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// Radio titles (docs/IPTV_REWORK.md §2): a radio tile shows the song the
// station plays now, where the stream names it (ICY StreamTitle). Only on
// request and only for the tiles in view: the page asks for a handful of
// stations, the backend opens each stream for a moment through the fetcher's
// host rules and keeps the answer for a short while, so scrolling back and
// forth does not open the streams again. Nothing is written anywhere.

const (
	radioTitleMax      = 24 // stations per request
	radioTitleParallel = 6
	radioTitleEach     = 5 * time.Second
	radioTitleKeep     = 45 * time.Second
	radioTitleKeepNone = 5 * time.Minute // a station that names nothing is not asked again soon
	radioTitleCacheMax = 512
)

type radioTitle struct {
	title string
	named bool // the stream sent metadata at all
	at    time.Time
}

type radioTitleCache struct {
	mu sync.Mutex
	m  map[string]radioTitle
}

func (c *radioTitleCache) get(url string, now time.Time) (radioTitle, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[url]
	if !ok {
		return radioTitle{}, false
	}
	keep := radioTitleKeep
	if !v.named {
		keep = radioTitleKeepNone
	}
	if now.Sub(v.at) > keep {
		delete(c.m, url)
		return radioTitle{}, false
	}
	return v, true
}

func (c *radioTitleCache) put(url string, v radioTitle) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= radioTitleCacheMax {
		c.m = map[string]radioTitle{}
	}
	c.m[url] = v
}

type radioTitleOut struct {
	ID    int    `json:"id"`
	Title string `json:"title,omitempty"`
}

// radioTitles: POST {token, ids} → {titles: [{id, title}]} for the radio
// stations among the ids; a station with no title is left out of the answer.
func (h *Netcast) radioTitles(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		IDs   []int  `json:"ids"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"token", "ids": [...]}`)
		return
	}
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	sess, found := h.Channels.iptvSession(req.Token, user)
	if !found {
		httpx.WriteError(w, r, http.StatusGone, CodeIPTVSessionGone, "the list was read too long ago; read it again")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > radioTitleMax {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "no stations asked for", map[string]httpx.FieldError{"ids": {Code: "invalid"}})
		return
	}
	type job struct {
		id  int
		url string
	}
	var jobs []job
	for _, id := range req.IDs {
		if id < 0 || id >= len(sess.pl.Entries) || sess.hidden(id) {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "no stations asked for", map[string]httpx.FieldError{"ids": {Code: "invalid"}})
			return
		}
		if e := sess.pl.Entries[id]; e.Radio {
			jobs = append(jobs, job{id, e.URL})
		}
	}
	f := h.Channels.fetcher()
	now := h.Channels.now()
	titles := make([]radioTitleOut, len(jobs))
	sem := make(chan struct{}, radioTitleParallel)
	var wg sync.WaitGroup
	for i, j := range jobs {
		titles[i].ID = j.id
		if v, ok := h.radio.get(j.url, now); ok {
			titles[i].Title = v.title
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, j job) {
			defer func() { <-sem; wg.Done() }()
			c, cancel := context.WithTimeout(ctx, radioTitleEach)
			defer cancel()
			title, err := f.StreamTitle(c, j.url)
			if err != nil {
				return // not kept: the next look tries again
			}
			h.radio.put(j.url, radioTitle{title: title, named: title != "", at: now})
			titles[i].Title = title
		}(i, j)
	}
	wg.Wait()
	out := make([]radioTitleOut, 0, len(titles))
	for _, t := range titles {
		if t.Title != "" {
			out = append(out, t)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"titles": out})
}
