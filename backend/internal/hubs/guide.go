package hubs

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Guide is GuideHub: a TV-magazine-style timeline grid, per bouquet and time
// window — several events per channel, not just now/next, so the frontend
// can render an actual schedule grid (switchable bouquet and window).
type Guide struct {
	WC  webcontrol.Client
	Now func() time.Time
	// PiconDirs are searched for channel logos (guide_views.go); nil
	// means DefaultPiconDirs.
	PiconDirs []string
	// Library flags broadcasts already in a connected library (#32), from
	// its own cache; nil (none set up) just means the flag is never set.
	Library Library
}

// maxGuideResults caps the search provider's answer; the palette shows a
// handful per hub anyway.
const maxGuideResults = 10

// Search implements hub.SearchProvider over the box's own EPG title search
// (/web/epgsearch), upcoming and running programmes only, soonest first.
// A result links into the grid at that programme's start (?at=).
func (h *Guide) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	upcoming, err := h.upcomingMatches(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]hub.SearchResult, 0, len(upcoming))
	for _, e := range upcoming {
		out = append(out, hub.SearchResult{Title: e.Title, Subtitle: e.ServiceName, Path: EventPath(e),
			Kind: "programme", Actions: []hub.SearchAction{{ID: "record", Perm: perm.TimersPlan, Params: map[string]any{
				"serviceReference": e.ServiceReference, "serviceName": e.ServiceName, "name": e.Title,
				"description": e.Description, "begin": e.Start, "end": e.Start + e.Duration, "eventId": e.ID}}}})
	}
	return out, nil
}

// EventPath is the guide's address of one programme: the grid at its time,
// and the programme itself, so its details open even when the channel is in
// none of the bouquets shown (the box's search covers every channel).
func EventPath(e webcontrol.EPGEvent) string {
	v := url.Values{}
	v.Set("at", strconv.FormatInt(e.Start, 10))
	v.Set("ref", e.ServiceReference)
	v.Set("ch", e.ServiceName)
	v.Set("title", e.Title)
	v.Set("dur", strconv.FormatInt(e.Duration, 10))
	if e.ID > 0 {
		v.Set("id", strconv.FormatInt(e.ID, 10))
	}
	if d := e.Description; d != "" && len(d) <= 300 {
		v.Set("desc", d)
	}
	return "/guide?" + v.Encode()
}

// upcomingMatches is the box's EPG title search, upcoming and running
// programmes only, soonest first, at most maxGuideResults. A query too short
// to search safely answers nothing.
func (h *Guide) upcomingMatches(ctx context.Context, query string) ([]webcontrol.EPGEvent, error) {
	// A short query makes the box serialize its whole EPG (ARCHITECTURE.md,
	// "/web/epgsearch has no result cap"), blocking enigma2 for seconds.
	if len([]rune(strings.TrimSpace(query))) < webcontrol.MinEPGSearchQuery {
		return nil, nil
	}
	// The box matches a substring only, so "law order" would find nothing in
	// "Law & Order": a query of several words asks for its longest word and
	// keeps the programmes that carry every word.
	ask, several := query, len(strings.Fields(query)) > 1
	if several {
		if w := longestWord(query); len([]rune(w)) >= webcontrol.MinEPGSearchQuery {
			ask = w
		} else {
			several = false
		}
	}
	events, err := h.WC.EPGSearch(ctx, ask)
	if err != nil {
		return nil, err
	}
	now := h.Now().Unix()
	upcoming := events[:0]
	for _, e := range events {
		if several && !foldContains(e.Title, query) {
			continue
		}
		if e.Start+e.Duration > now {
			upcoming = append(upcoming, e)
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool { return upcoming[i].Start < upcoming[j].Start })
	if len(upcoming) > maxGuideResults {
		upcoming = upcoming[:maxGuideResults]
	}
	return upcoming, nil
}

// Mount registers GuideHub's routes.
func (h *Guide) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/guide/bouquets", h.bouquets)
	mux.HandleFunc("GET /api/v1/guide/grid", h.grid)
	mux.HandleFunc("GET /api/v1/guide/nownext", h.nowNext)
	mux.HandleFunc("GET /api/v1/guide/similar", h.similar)
	mux.HandleFunc("GET /api/v1/guide/picon", h.picon)
}

func (h *Guide) bouquets(w http.ResponseWriter, r *http.Request) {
	bouquets, err := h.WC.Bouquets(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"bouquets": visibleBouquets(r.Context(), bouquets)})
}

// maxSimilar caps the other airings shown for one programme.
const maxSimilar = 20

// similar lists other airings of one programme (?ref=&event=), the ones not
// over yet, soonest first. {available: false} when the box has no such call.
func (h *Guide) similar(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	id, err := strconv.ParseInt(r.URL.Query().Get("event"), 10, 64)
	if ref == "" || err != nil || id <= 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_request", "ref and event are required")
		return
	}
	upcoming, err := h.similarUpcoming(r.Context(), ref, id)
	switch {
	case errors.Is(err, webcontrol.ErrNotFound):
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "events": []webcontrol.EPGEvent{}})
		return
	case err != nil:
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": true, "events": upcoming})
}

// similarUpcoming is the list behind GET /api/v1/guide/similar and the
// guide.similar capability. webcontrol.ErrNotFound: the box has no such call.
func (h *Guide) similarUpcoming(ctx context.Context, ref string, id int64) ([]webcontrol.EPGEvent, error) {
	events, err := h.WC.SimilarEvents(ctx, ref, id)
	if err != nil {
		return nil, err
	}
	now := h.Now().Unix()
	upcoming := []webcontrol.EPGEvent{}
	for _, e := range events {
		if e.Start+e.Duration > now {
			upcoming = append(upcoming, e)
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool { return upcoming[i].Start < upcoming[j].Start })
	if len(upcoming) > maxSimilar {
		upcoming = upcoming[:maxSimilar]
	}
	return upcoming, nil
}

// ChannelSchedule is one channel's events within the requested window.
type ChannelSchedule struct {
	ServiceReference string         `json:"serviceReference"`
	ServiceName      string         `json:"serviceName"`
	Events           []EPGEventView `json:"events"`
}

// EPGEventView is one broadcast with whether it's already in Plex (#32).
type EPGEventView struct {
	webcontrol.EPGEvent
	// InLibrary: the film is already in a connected library. InPlex is the
	// old name of the same flag, kept until the old routes go.
	InLibrary bool `json:"inLibrary,omitempty"`
	InPlex    bool `json:"inPlex,omitempty"`
}

// inLibrary is the library check, never nil.
func (h *Guide) inLibrary(ctx context.Context) func(string) bool {
	if h.Library == nil {
		return func(string) bool { return false }
	}
	return h.Library.InLibrary(ctx)
}

// groupByChannel turns epgmulti's flat event list into one entry per
// channel, preserving each channel's first-seen order and each channel's
// own chronological event order (epgmulti already returns events in start
// order per channel — confirmed live, ARCHITECTURE.md).
func (h *Guide) groupByChannel(ctx context.Context, events []webcontrol.EPGEvent) []ChannelSchedule {
	var order []string
	byChannel := map[string]*ChannelSchedule{}
	inPlex := h.inLibrary(ctx)
	for i := range events {
		e := events[i]
		ch, ok := byChannel[e.ServiceReference]
		if !ok {
			ch = &ChannelSchedule{ServiceReference: e.ServiceReference, ServiceName: e.ServiceName}
			byChannel[e.ServiceReference] = ch
			order = append(order, e.ServiceReference)
		}
		in := inPlex(e.Title)
		ch.Events = append(ch.Events, EPGEventView{EPGEvent: e, InLibrary: in, InPlex: in})
	}
	out := make([]ChannelSchedule, 0, len(order))
	for _, ref := range order {
		out = append(out, *byChannel[ref])
	}
	return out
}

func (h *Guide) grid(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bouquet := q.Get("bouquet")
	start, errStart := strconv.ParseInt(q.Get("start"), 10, 64)
	end, errEnd := strconv.ParseInt(q.Get("end"), 10, 64)
	if bouquet == "" || errStart != nil || errEnd != nil || end <= start {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "bouquet, start and end (Unix seconds, end after start) are required")
		return
	}
	events, err := h.WC.EPGMulti(r.Context(), bouquet, start, end)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	// ?service= narrows the answer to one channel (the channel view): the
	// box is still asked for the bouquet, but the browser gets one row.
	if svc := q.Get("service"); svc != "" {
		kept := events[:0]
		for _, e := range events {
			if e.ServiceReference == svc {
				kept = append(kept, e)
			}
		}
		events = kept
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"channels": h.groupByChannel(r.Context(), events)})
}
