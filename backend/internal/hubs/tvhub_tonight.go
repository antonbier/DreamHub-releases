package hubs

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// *Heute Abend* (N5, docs/PLAN_TV.md): what is on tonight from the guide, the
// recordings already planned, repeats of series the household follows. Facts
// and codes only; the plugin writes the words. Read-only: nothing here sets a
// timer (the TV may not, "preview and confirm").

const (
	tvTonightMax   = 40 // broadcasts on the page
	tvTonightPrime = 24 // picks besides planned and followed ones, all groups together (see tonightGroups)
	tvTonightRow   = 5  // broadcasts the start page's row carries
)

// tvBroadcast is one broadcast of the page. Kind is "planned" (a timer covers
// it), "followed" (a series the household follows, not planned yet) or
// "prime" (an evening broadcast worth a look).
type tvBroadcast struct {
	Ref     string `json:"ref"` // service reference
	ID      int64  `json:"id"`  // EPG event id
	Title   string `json:"title"`
	Service string `json:"service"`
	Start   int64  `json:"start"`
	End     int64  `json:"end"`
	Kind    string `json:"kind"`
	Planned bool   `json:"planned"`
	// Series is the followed series' name, only for Kind "followed" and for a
	// planned broadcast of a followed series.
	Series string `json:"series,omitempty"`
	// Desc is the guide's short text of the broadcast (shortened), so the TV can say what an unknown title is about.
	Desc string `json:"desc,omitempty"`
}

// tonightDescMax is the longest guide text sent per broadcast (in runes).
const tonightDescMax = 320

// guideText is the long text of the guide when there is one, else the short line.
func guideText(e webcontrol.EPGEvent) string {
	if strings.TrimSpace(e.Extended) != "" {
		return e.Extended
	}
	return e.Description
}

// shortDesc trims the guide text and cuts it at a word end with an ellipsis when it is longer than tonightDescMax.
func shortDesc(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= tonightDescMax {
		return s
	}
	cut := string(r[:tonightDescMax])
	if i := strings.LastIndex(cut, " "); i > tonightDescMax/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "\u2026"
}

// tonightWindow is from now (or 18:00 on the box's clock, if later) until 02:00
// the next morning. Between midnight and 02:00 it is still "tonight".
func tonightWindow(now time.Time, loc *time.Location) (int64, int64) {
	if loc == nil {
		loc = time.Local
	}
	l := now.In(loc)
	day := l.Add(-2 * time.Hour) // 00:00–02:00 belongs to the evening before
	from := time.Date(day.Year(), day.Month(), day.Day(), 18, 0, 0, 0, loc)
	to := time.Date(day.Year(), day.Month(), day.Day()+1, 2, 0, 0, 0, loc)
	if from.Before(now) {
		from = now
	}
	return from.Unix(), to.Unix()
}

func (h *TVHub) zone(ctx context.Context) *time.Location {
	if h.Zone != nil {
		if l := h.Zone(ctx); l != nil {
			return l
		}
	}
	return time.Local
}

// tonightBroadcasts reads the evening of the first TV bouquet. A box that does
// not answer gives (nil, false); the page then says "box offline" by the
// status, never an error.
func (h *TVHub) tonightBroadcasts(ctx context.Context) ([]tvBroadcast, bool) {
	if h.WC == nil {
		return []tvBroadcast{}, false
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	bqs, err := h.WC.Bouquets(cctx)
	if err != nil || len(bqs) == 0 {
		return []tvBroadcast{}, false
	}
	loc := h.zone(ctx)
	from, to := tonightWindow(h.now(), loc)
	events, err := h.WC.EPGMulti(cctx, bqs[0].ServiceReference, from, to)
	if err != nil {
		return []tvBroadcast{}, false
	}
	timers, _ := h.WC.TimerList(cctx)
	var live []webcontrol.Timer
	for _, t := range timers {
		if !t.Disabled && !t.JustPlay && t.State != webcontrol.TimerEnded {
			live = append(live, t)
		}
	}
	var followed []string
	if h.SR != nil {
		if ms, err := h.SR.Markers(cctx); err == nil {
			for _, m := range ms {
				if m.Active {
					followed = append(followed, m.Name)
				}
			}
		}
	}
	return pickTonight(events, live, followed, loc, h.now().Unix()), true
}

// The groups the page shows besides the planned and followed broadcasts, each
// with its own quota so that none of them is empty while the guide has
// something for it: what is on now, what starts before 20:15, from 20:15 and
// from 22:00 on. The plugin groups by the same times. One pick per channel
// and group, the earliest first.
const (
	groupNow = iota
	groupEarly
	groupPrime
	groupLate
)

var tonightGroups = map[int]int{groupNow: 6, groupEarly: 4, groupPrime: 8, groupLate: 6}

func tonightGroup(start, now int64, loc *time.Location) int {
	if start <= now {
		return groupNow
	}
	hr := time.Unix(start, 0).In(loc)
	minutes := hr.Hour()*60 + hr.Minute()
	switch {
	case hr.Hour() < 2: // after midnight still belongs to the late evening
		return groupLate
	case minutes < 20*60+15:
		return groupEarly
	case minutes < 22*60:
		return groupPrime
	}
	return groupLate
}

// pickTonight keeps what is worth a line: every planned broadcast, every
// broadcast of a followed series, and a few picks per group (tonightGroups).
// Sorted by start, then channel; ended ones are out.
func pickTonight(events []webcontrol.EPGEvent, timers []webcontrol.Timer, followed []string, loc *time.Location, now int64) []tvBroadcast {
	var main []tvBroadcast
	cands := map[int][]tvBroadcast{}
	seen := map[[2]any]bool{}
	for _, e := range events {
		if e.Duration <= 0 || e.Start+e.Duration <= now || e.Title == "" {
			continue
		}
		k := [2]any{e.ServiceReference, e.Start}
		if seen[k] {
			continue
		}
		seen[k] = true
		b := tvBroadcast{Ref: e.ServiceReference, ID: e.ID, Title: e.Title, Service: e.ServiceName,
			Start: e.Start, End: e.Start + e.Duration, Planned: coveredByTimer(e, timers), Desc: shortDesc(guideText(e))}
		for _, name := range followed {
			if matchesSeries(e.Title, name) {
				b.Series = name
				break
			}
		}
		switch {
		case b.Planned:
			b.Kind = "planned"
			main = append(main, b)
		case b.Series != "":
			b.Kind = "followed"
			main = append(main, b)
		default:
			g := tonightGroup(e.Start, now, loc)
			b.Kind = "prime"
			cands[g] = append(cands[g], b)
		}
	}
	var picked []tvBroadcast
	for g, list := range cands {
		sortBroadcasts(list)
		seenChannel := map[string]bool{}
		n := 0
		for _, b := range list {
			if n < tonightGroups[g] && !seenChannel[b.Ref] {
				seenChannel[b.Ref] = true
				picked = append(picked, b)
				n++
			}
		}
	}
	out := append(main, picked...)
	sortBroadcasts(out)
	if len(out) > tvTonightMax {
		out = out[:tvTonightMax]
	}
	if out == nil {
		out = []tvBroadcast{}
	}
	return out
}

func sortBroadcasts(list []tvBroadcast) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Start != list[j].Start {
			return list[i].Start < list[j].Start
		}
		return list[i].Service < list[j].Service
	})
}

// tonight answers the page: `{v, from, to, box, items}`. `box` false means the
// box did not answer (the list is empty then, the page shows the state).
func (h *TVHub) tonight(w http.ResponseWriter, r *http.Request) {
	items, box := h.tonightBroadcasts(r.Context())
	from, to := tonightWindow(h.now(), h.zone(r.Context()))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "from": from, "to": to, "box": box, "items": items})
}
