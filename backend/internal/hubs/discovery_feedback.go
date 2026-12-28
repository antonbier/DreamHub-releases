package hubs

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// "Not for me" (UX_PLAN.md, U5): a title the user does not want proposed
// again. It is a per-user preference, not a change to recordings, timers or
// the box, so it is one call and not plan/apply. The stored key is the
// normalised series part of the title, so one click covers every episode
// ("Tatort: X" and "Tatort: Y" are both "Tatort"). There is no genre in the
// EPG data DreamHub reads, so feedback is by title only. These routes are
// not on any assistant-token allow-list.

// maxNotForMe caps what one user can store.
const maxNotForMe = 200

func feedbackKey(title string) string { return normalizeTitle(titles.SeriesPart(title)) }

// notForMe is the user's set of keys; a read error means "nothing hidden".
func (h *Discovery) notForMe(ctx context.Context, userID int64) map[string]bool {
	list, _ := h.Store.DiscoveryNotForMe(ctx, userID)
	out := make(map[string]bool, len(list))
	for _, f := range list {
		out[f.Key] = true
	}
	return out
}

func dropNotForMe(recs []ai.Recommendation, hidden map[string]bool) []ai.Recommendation {
	if len(hidden) == 0 {
		return recs
	}
	out := make([]ai.Recommendation, 0, len(recs))
	for _, r := range recs {
		if !hidden[feedbackKey(r.Title)] {
			out = append(out, r)
		}
	}
	return out
}

type feedbackItem struct {
	Title string `json:"title"`
}

func (h *Discovery) listFeedback(w http.ResponseWriter, r *http.Request) {
	user, _ := httpx.User(r.Context())
	list, err := h.Store.DiscoveryNotForMe(r.Context(), user.ID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read feedback")
		return
	}
	items := make([]feedbackItem, 0, len(list))
	for _, f := range list {
		items = append(items, feedbackItem{Title: f.Label})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"notForMe": items})
}

func (h *Discovery) addFeedback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req feedbackItem
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "the request must be JSON with a title")
		return
	}
	label := strings.TrimSpace(titles.SeriesPart(strings.TrimSpace(req.Title)))
	key := feedbackKey(req.Title)
	if key == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "title is required")
		return
	}
	if len(label) > 200 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "title is too long (200 bytes at most)")
		return
	}
	if list, _ := h.Store.DiscoveryNotForMe(ctx, user.ID); len(list) >= maxNotForMe && !hasKey(list, key) {
		httpx.WriteError(w, r, http.StatusConflict, "too_many", "too many titles are hidden already")
		return
	}
	if err := h.Store.AddDiscoveryNotForMe(ctx, user.ID, key, label, h.Now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save feedback")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, feedbackItem{Title: label})
}

func hasKey(list []store.DiscoveryFeedback, key string) bool {
	for _, f := range list {
		if f.Key == key {
			return true
		}
	}
	return false
}

func (h *Discovery) removeFeedback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	key := feedbackKey(r.URL.Query().Get("title"))
	if key == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "title is required")
		return
	}
	if err := h.Store.RemoveDiscoveryNotForMe(ctx, user.ID, key); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save feedback")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// continueWindow is how far ahead "series to continue" looks.
const continueWindow = 72 * time.Hour

type seriesNextItem struct {
	Title            string `json:"title"`
	ServiceReference string `json:"serviceReference"`
	ServiceName      string `json:"serviceName"`
	Start            int64  `json:"start"`
	Duration         int64  `json:"duration"`
	// Source says why the series counts: "followed" (SerienRecorder marker
	// or AutoTimer) or "recorded" (you have recordings of it).
	Source   string `json:"source"`
	HasTimer bool   `json:"hasTimer"`
}

// continueSeries lists, per followed or recorded series, its next broadcast
// in the bouquet within three days. It needs no AI and works with the
// provider unset; it only reads the box.
func (h *Discovery) continueSeries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	bouquet := strings.TrimSpace(r.URL.Query().Get("bouquet"))
	if bouquet == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "bouquet is required")
		return
	}
	now := h.Now()
	events, err := h.WC.EPGMulti(ctx, bouquet, now.Unix(), now.Add(continueWindow).Unix())
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	t := h.taste(ctx)
	source := map[string]string{}
	for _, s := range t.Recordings {
		source[normalizeTitle(s)] = "recorded"
	}
	for _, s := range append(append([]string{}, t.Series...), t.AutoTimers...) {
		source[normalizeTitle(s)] = "followed"
	}
	hidden := h.notForMe(ctx, user.ID)
	timers, _ := h.WC.TimerList(ctx)
	out := nextBroadcasts(events, now.Unix(), source, hidden, timers)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

// nextBroadcasts picks, per series in source, its earliest broadcast that has
// not started yet. The box lists events channel by channel, so the first
// match in list order is not the next one in time.
func nextBroadcasts(events []webcontrol.EPGEvent, now int64, source map[string]string, hidden map[string]bool, timers []webcontrol.Timer) []seriesNextItem {
	at := map[string]int{}
	out := []seriesNextItem{}
	for _, e := range events {
		if e.Start < now { // over, or already running: the next one counts
			continue
		}
		key := feedbackKey(e.Title)
		src, ok := source[key]
		if !ok || hidden[key] {
			continue
		}
		item := seriesNextItem{
			Title: titles.SeriesPart(e.Title), ServiceReference: e.ServiceReference, ServiceName: e.ServiceName,
			Start: e.Start, Duration: e.Duration, Source: src, HasTimer: coveredByTimer(e, timers),
		}
		if i, seen := at[key]; seen {
			if e.Start < out[i].Start {
				out[i] = item
			}
			continue
		}
		at[key] = len(out)
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
