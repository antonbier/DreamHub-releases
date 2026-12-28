package hubs

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The hook (N8, docs/PLAN_TV.md stage 4): the entry the plugin adds to the
// context menus of the EPG and the recording list asks one question about the
// thing under the cursor: seen? recorded? planned? on again? Facts and codes
// only, the plugin writes the words. Read-only: nothing is planned here.

const (
	tvHookRepeats   = 5 // later broadcasts named at most
	tvHookMaxTitle  = 200
	CodeTVHookRef   = "tv_hook_ref"
	CodeTVHookTitle = "tv_hook_title"
)

// tvRepeat is a later broadcast of the same title.
type tvRepeat struct {
	Ref     string `json:"ref"`
	Service string `json:"service"`
	Start   int64  `json:"start"`
	End     int64  `json:"end"`
}

// tvHookAnswer: Kind is "broadcast" or "recording"; Codes lists the facts that
// are true, in a fixed order (`seen`, `recorded`, `planned`, `repeat`,
// `library`), so the plugin may show them as they come.
type tvHookAnswer struct {
	V     int    `json:"v"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Seen: the person marked a recording of this title as seen.
	Seen bool `json:"seen"`
	// Recorded: a recording of this title is on the box (for a recording: a
	// second one besides this).
	Recorded int `json:"recorded"` // number of recordings, this one excluded
	// Planned: a timer covers this broadcast (broadcasts only).
	Planned bool `json:"planned"`
	// Library: the title is in a media server's library as a film.
	Library bool       `json:"library"`
	Repeats []tvRepeat `json:"repeats"`
	Codes   []string   `json:"codes"`
	// Box is false when the box did not answer; the facts are then partial.
	Box bool `json:"box"`
}

// recordingPath is the file path inside a recording's service reference
// ("1:0:0:0:0:0:0:0:0:0:/hdd/movie/x.ts"), "" for a broadcast's reference.
func recordingPath(ref string) string {
	i := strings.Index(ref, ":/")
	if i < 0 {
		return ""
	}
	return ref[i+1:]
}

// hook answers `GET /tv/hook?ref=…&begin=…&title=…`. A recording: `ref` is the
// recording's reference (it ends in the file path); the title is read from the
// box and `title` is only the fallback. A broadcast: `ref` is the service,
// `begin` the start (UTC seconds) and `title` are needed.
func (h *TVHub) hook(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ref := q.Get("ref")
	if ref == "" || len(ref) > 600 || strings.ContainsAny(ref, "\r\n") {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeTVHookRef, "send ref=<service or recording reference>")
		return
	}
	path := recordingPath(ref)
	title := strings.TrimSpace(q.Get("title"))
	var begin int64
	if path == "" {
		var err error
		begin, err = strconv.ParseInt(q.Get("begin"), 10, 64)
		if err != nil || begin <= 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeTVHookRef, "a broadcast needs begin=<unix seconds>")
			return
		}
	}
	ctx := r.Context()
	out := tvHookAnswer{V: tv.Version, Kind: "broadcast", Repeats: []tvRepeat{}, Codes: []string{}}
	var movies []webcontrol.Movie
	if h.WC != nil {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if m, err := h.WC.MovieList(cctx); err == nil {
			movies, out.Box = m, true
		}
		if path != "" {
			out.Kind = "recording"
			for _, m := range movies {
				if m.ServiceReference == ref || (m.Filename != "" && m.Filename == path) {
					title = m.Title
					break
				}
			}
		}
	}
	if title == "" || len(title) > tvHookMaxTitle {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeTVHookTitle, "send title=<the title>")
		return
	}
	if path != "" {
		out.Kind = "recording"
	}
	out.Title = title
	norm := normalizeTitle(title)

	// Recorded and seen: the box's recordings of this title.
	var marks map[string]bool
	if h.Store != nil && h.Library != nil {
		marks, _ = h.Store.BoxSeen(ctx, h.Library.boxScope(ctx))
	}
	for _, m := range movies {
		own := m.ServiceReference == ref || (path != "" && m.Filename == path)
		if normalizeTitle(m.Title) != norm {
			continue
		}
		if marks[m.Filename] {
			out.Seen = true
		}
		if !own {
			out.Recorded++
		}
	}
	if path != "" && marks[path] {
		out.Seen = true
	}
	if h.Library != nil && h.Library.Index != nil {
		out.Library = h.Library.Index.HasFilm(ctx, title)
	}

	// Planned and repeats: only a broadcast has a timer; both kinds can have
	// the title on again later.
	if h.WC != nil && out.Box {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		now := h.now().Unix()
		if path == "" {
			if timers, err := h.WC.TimerList(cctx); err == nil {
				var live []webcontrol.Timer
				for _, t := range timers {
					if !t.Disabled && !t.JustPlay && t.State != webcontrol.TimerEnded {
						live = append(live, t)
					}
				}
				for _, t := range live {
					if t.ServiceReference == ref && t.Begin <= begin+60 && t.End >= begin+60 {
						out.Planned = true
					}
				}
			}
		}
		if len(norm) >= webcontrol.MinEPGSearchQuery {
			if evs, err := h.WC.EPGSearch(cctx, title); err == nil {
				out.Repeats = laterBroadcasts(evs, norm, ref, begin, now)
			}
		}
	}

	if out.Seen {
		out.Codes = append(out.Codes, "seen")
	}
	if out.Recorded > 0 {
		out.Codes = append(out.Codes, "recorded")
	}
	if out.Planned {
		out.Codes = append(out.Codes, "planned")
	}
	if len(out.Repeats) > 0 {
		out.Codes = append(out.Codes, "repeat")
	}
	if out.Library {
		out.Codes = append(out.Codes, "library")
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// laterBroadcasts keeps the events of exactly this title that start after now,
// are not the broadcast itself (same channel and start), in time order.
func laterBroadcasts(evs []webcontrol.EPGEvent, norm, ref string, begin, now int64) []tvRepeat {
	out := []tvRepeat{}
	seen := map[[2]any]bool{}
	for _, e := range evs {
		if e.Start <= now || e.Duration <= 0 || normalizeTitle(e.Title) != norm {
			continue
		}
		if e.ServiceReference == ref && e.Start == begin {
			continue
		}
		k := [2]any{e.ServiceReference, e.Start}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, tvRepeat{Ref: e.ServiceReference, Service: e.ServiceName, Start: e.Start, End: e.Start + e.Duration})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	if len(out) > tvHookRepeats {
		out = out[:tvHookRepeats]
	}
	return out
}
