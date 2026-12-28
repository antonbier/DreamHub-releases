package extdecl

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	extw "github.com/antonbier/DreamHub/backend/internal/extension"
)

// Widgets of a declarative extension (X6, schema 4). Render turns the
// manifest's widget list plus the poller's last known state into the same
// resolved extw.Widget values a process extension sends, so the one
// frontend renderer shows both. Everything a device or webhook delivered is
// cleaned and capped here and travels only as a plain string field: the UI
// shows it as text, never as HTML or a link.

const (
	// MaxValueRunes caps any single value shown in a widget.
	MaxValueRunes = 200
	// MaxHistory is how many past events a timeline keeps per extension.
	MaxHistory = 20
	// MaxQRRunes is the longest text a code is made from.
	MaxQRRunes = 200
)

// HistoryEntry is one past event of an extension (source events only).
type HistoryEntry struct {
	At    time.Time
	Event string // the manifest's event id
	// Source is the source that raised it, so a viewer who may not read that
	// source does not see the entry either.
	Source string
	Value  string
}

// Card is one declarative extension as the UI shows it.
type Card struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Paused  bool          `json:"paused,omitempty"`
	Columns int           `json:"columns"`
	Widgets []extw.Widget `json:"widgets"`
}

// Render resolves the widgets. A widget whose showIf does not hold (or whose
// value is unknown) is left out. views are the poller's State, hist its
// event history (oldest first).
func Render(m Manifest, paused bool, views []SourceView, hist []HistoryEntry) Card {
	r := renderer{m: m, views: map[string]SourceView{}, titles: map[string]string{}}
	for _, v := range views {
		r.views[v.Source] = v
	}
	for _, a := range m.Actions {
		r.titles[a.ID] = a.Title
	}
	c := Card{ID: m.ID, Name: m.Name, Paused: paused, Columns: 1, Widgets: []extw.Widget{}}
	if m.Layout != nil && m.Layout.Columns >= 1 && m.Layout.Columns <= 3 {
		c.Columns = m.Layout.Columns
	}
	for _, w := range m.Widgets {
		if w.ShowIf != nil && !r.showIf(*w.ShowIf) {
			continue
		}
		c.Widgets = append(c.Widgets, r.widget(w, hist))
	}
	return c
}

type renderer struct {
	m      Manifest
	views  map[string]SourceView
	titles map[string]string
}

// ref looks up a "source.field" value; ok is false when it was never read.
func (r *renderer) ref(ref string) (val any, v SourceView, ok bool) {
	src, field, _ := strings.Cut(ref, ".")
	v, found := r.views[src]
	if !found {
		return nil, SourceView{Source: src, Reachable: true}, false
	}
	val, ok = v.Fields[field]
	return val, v, ok
}

func (r *renderer) showIf(s ShowIf) bool {
	val, _, ok := r.ref(s.Source)
	if !ok {
		return false
	}
	switch s.Op {
	case "eq":
		return same(val, s.Value)
	case "ne":
		return !same(val, s.Value)
	case "gt", "lt":
		a, ok1 := num(val)
		b, ok2 := num(s.Value)
		if !ok1 || !ok2 {
			return false
		}
		if s.Op == "gt" {
			return a > b
		}
		return a < b
	}
	return false
}

func (r *renderer) widget(w Widget, hist []HistoryEntry) extw.Widget {
	out := extw.Widget{Type: extw.WidgetType(w.Type), Label: w.Label, Section: w.Section, Tile: w.Tile, Unit: w.Unit}
	// stale: any source the widget reads that cannot be read now.
	var refs []string
	if w.Source != "" {
		refs = append(refs, w.Source)
	}
	for _, it := range w.Items {
		refs = append(refs, it.Source)
	}
	for _, ref := range refs {
		if _, v, _ := r.ref(ref); !v.Reachable {
			out.Stale = true
			if v.Age > out.Age {
				out.Age = v.Age
			}
		}
	}

	switch w.Type {
	case "status":
		val, _, ok := r.ref(w.Source)
		if ok {
			out.Value = shown(val)
		}
		switch {
		case out.Stale:
			out.Tone = extw.ToneBad
		case ok && val == true:
			out.Tone = extw.ToneGood
		}
	case "value":
		if val, _, ok := r.ref(w.Source); ok {
			out.Value = shown(val)
		}
	case "meter":
		if val, _, ok := r.ref(w.Source); ok {
			out.Current, _ = num(val)
		}
		if w.Min != nil {
			out.Min = *w.Min
		}
		if w.Max != nil {
			out.Max = *w.Max
		}
	case "list":
		src, _, _ := strings.Cut(w.Source, ".")
		fields := r.views[src].Fields
		names := make([]string, 0, len(fields))
		for k := range fields {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			out.Rows = append(out.Rows, extw.ListRow{Label: k, Value: shown(fields[k])})
		}
	case "toggle":
		val, _, ok := r.ref(w.Source)
		var on *bool
		if ok {
			on = truth(val)
		}
		out.Checked = on
		out.ActionID = w.On
		if on != nil && *on && w.Off != "" {
			out.ActionID = w.Off
		}
	case "buttons":
		for _, id := range w.Actions {
			out.Buttons = append(out.Buttons, extw.Button{ActionID: id, Label: r.titles[id]})
		}
	case "action":
		if len(w.Actions) == 1 {
			out.ActionID, out.ButtonLabel = w.Actions[0], r.titles[w.Actions[0]]
		}
	case "table":
		row := make([]string, 0, len(w.Items))
		for _, it := range w.Items {
			out.Head = append(out.Head, it.Label)
			val, _, ok := r.ref(it.Source)
			if ok {
				row = append(row, shown(val))
			} else {
				row = append(row, "")
			}
		}
		out.Body = [][]string{row}
	case "chips":
		for _, it := range w.Items {
			c := extw.Chip{Label: it.Label}
			if val, _, ok := r.ref(it.Source); ok {
				c.Value = shown(val)
			}
			out.Chips = append(out.Chips, c)
		}
	case "text", "qr":
		out.Text = w.Text
		if w.Source != "" {
			if val, _, ok := r.ref(w.Source); ok {
				out.Text = shown(val)
			}
		}
		if w.Type == "qr" {
			out.Text = clipRunes(out.Text, MaxQRRunes)
		}
	case "timeline":
		want := map[string]bool{}
		for _, e := range w.Events {
			want[e] = true
		}
		for i := len(hist) - 1; i >= 0 && len(out.Entries) < MaxHistory; i-- {
			h := hist[i]
			if len(want) > 0 && !want[h.Event] {
				continue
			}
			out.Entries = append(out.Entries, extw.TimelineEntry{At: h.At, Label: h.Event, Value: clean(h.Value, MaxValueRunes)})
		}
	}
	return out
}

// truth reads an on/off state: a bool, a number (non-zero is on) or the
// words on/off/true/false/1/0. Anything else is unknown.
func truth(v any) *bool {
	t, f := true, false
	switch x := normalize(v).(type) {
	case bool:
		return &x
	case float64:
		if x != 0 {
			return &t
		}
		return &f
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "on", "true", "1":
			return &t
		case "off", "false", "0":
			return &f
		}
	}
	return nil
}

func shown(v any) string { return clean(text(v), MaxValueRunes) }

// clean makes box or device text safe to carry: control characters (line
// breaks, escapes, NUL) become spaces or vanish, runs of spaces collapse, and
// the result is cut at max runes with an ellipsis. It does not touch markup:
// the UI never interprets text.
func clean(s string, max int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == '\r' || r == '\n' || r == '\t' || r == ' ':
			space = true
			continue
		case unicode.IsControl(r) || r == utf8.RuneError || unicode.Is(unicode.Cf, r):
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return clipRunes(b.String(), max)
}

func clipRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}
