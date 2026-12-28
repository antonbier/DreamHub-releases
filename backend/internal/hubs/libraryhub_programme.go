package hubs

import (
	"net/http"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/match"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// A series in the programme (docs/PLAN_LIBRARY.md, stage 5: "recording from
// the page"). The route only *reads*: it lists the coming broadcasts of the
// series on the box's guide and says which already have a timer. Recording
// one is the Timer hub's own two-step (POST /api/v1/timers/plan, then apply),
// so the library adds no second way to change the box, and the preview, the
// tuner-conflict check and the change log are the ones the guide uses.

// programmeMax bounds the list: the page shows what is next, not the whole
// season's schedule.
const programmeMax = 30

// ProgrammeEvent is one coming broadcast of a series. The fields a timer plan
// needs (service, begin, end, event id) are carried as they are so the page
// can send them on unchanged; times are Unix seconds, UTC.
type ProgrammeEvent struct {
	EventID          int64  `json:"eventId"`
	ServiceReference string `json:"serviceReference"`
	ServiceName      string `json:"serviceName"`
	Title            string `json:"title"`
	Description      string `json:"description,omitempty"`
	// Season and Episode are read from the guide text where it names them (0 = not named).
	Season int `json:"season,omitempty"`
	// Overview is the guide\'s description of the episode when a source knows it.
	Overview string `json:"overview,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	Begin    int64  `json:"begin"`
	End      int64  `json:"end"`
	// Timer is "planned" when a timer on the same channel covers the
	// broadcast (a disabled or ended one does not), "" otherwise.
	Timer string `json:"timer,omitempty"`
}

// coversEvent reports whether t records the broadcast e: same channel and
// the two windows overlap (the timer's window includes its margins).
func coversEvent(t webcontrol.Timer, e webcontrol.EPGEvent) bool {
	if !occupiesTuner(t) || t.JustPlay || t.ServiceReference != e.ServiceReference {
		return false
	}
	return t.Begin < e.Start+e.Duration && e.Start < t.End
}

// programmeOf is pure: the events that are broadcasts of the series, still to
// come, in time order, with the timer state.
func programmeOf(series string, events []webcontrol.EPGEvent, timers []webcontrol.Timer, now int64) []ProgrammeEvent {
	out := []ProgrammeEvent{}
	for _, e := range events {
		if e.Duration <= 0 || e.Start+e.Duration <= now || !titles.Matches(e.Title, series) {
			continue
		}
		p := ProgrammeEvent{EventID: e.ID, ServiceReference: e.ServiceReference, ServiceName: e.ServiceName, Title: e.Title, Description: e.Description, Begin: e.Start, End: e.Start + e.Duration}
		p.Season, p.Episode = match.GuessEpisode(e.Description, e.Title)
		for _, t := range timers {
			if coversEvent(t, e) {
				p.Timer = "planned"
				break
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Begin != out[j].Begin {
			return out[i].Begin < out[j].Begin
		}
		return out[i].ServiceReference < out[j].ServiceReference
	})
	if len(out) > programmeMax {
		out = out[:programmeMax]
	}
	return out
}

func (h *LibraryHub) programme(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	// A box that cannot be asked is a normal state (it may be in standby or
	// not set up): the page says so and stays usable.
	res := map[string]any{"events": []ProgrammeEvent{}, "available": false}
	if h.WC == nil || len([]rune(row.Title)) < webcontrol.MinEPGSearchQuery {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	events, err := h.WC.EPGSearch(r.Context(), row.Title)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	// The timers only mark rows; without them the list is still right.
	timers, _ := h.WC.TimerList(r.Context())
	res["available"] = true
	list := programmeOf(row.Title, events, timers, h.now().Unix())
	if h.Guides != nil && len(list) > 0 {
		user, _ := httpx.User(r.Context())
		numberFromGuide(list, h.Guides.SeriesGuide(r.Context(), user, row.Title).Episodes)
	}
	res["events"] = list
	httpx.WriteJSON(w, http.StatusOK, res)
}

// numberFromGuide gives the broadcasts the season and episode the guide
// text does not name: a broadcast's short text usually starts with the
// episode's title ("Der König des Mondes. Als …"), which the series' episode
// list knows. Only an exact (folded) title that one episode carries counts;
// an episode the text already numbered is left alone.
func numberFromGuide(events []ProgrammeEvent, eps []naming.EpisodeInfo) {
	byName := map[string][]naming.EpisodeInfo{}
	for _, e := range eps {
		if k := titles.Normalize(e.Name); k != "" && e.Season > 0 && e.Number > 0 {
			byName[k] = append(byName[k], e)
		}
	}
	for i := range events {
		ev := &events[i]
		if ev.Season > 0 && ev.Episode > 0 {
			continue
		}
		for _, cand := range episodeNameCandidates(ev.Description) {
			if hit := byName[titles.Normalize(cand)]; len(hit) == 1 {
				ev.Season, ev.Episode, ev.Overview = hit[0].Season, hit[0].Number, hit[0].Overview
				break
			}
		}
	}
}

// episodeNameCandidates are the pieces of a short text that may be an
// episode title: all of it, and what stands before the first full stop, line
// break or " - ".
func episodeNameCandidates(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	out := []string{text}
	for _, sep := range []string{"\n", ". ", " - ", ": "} {
		if i := strings.Index(text, sep); i > 0 {
			out = append(out, strings.TrimSpace(text[:i]))
		}
	}
	return out
}
