package extdecl

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	extw "github.com/antonbier/DreamHub/backend/internal/extension"
)

// The demo manifest in docs/examples uses every widget type once.
func demoManifest(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/examples/declarative-demo.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func parseDemo(t *testing.T) Manifest {
	t.Helper()
	m, err := Parse(demoManifest(t), nil)
	if err != nil {
		t.Fatalf("demo manifest: %v", err)
	}
	return m
}

var t0 = time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)

func view(fields map[string]any) []SourceView {
	return []SourceView{{Source: "power", Fields: fields, At: t0, Reachable: true, Every: 30}}
}

func byType(c Card, typ extw.WidgetType) []extw.Widget {
	var out []extw.Widget
	for _, w := range c.Widgets {
		if w.Type == typ {
			out = append(out, w)
		}
	}
	return out
}

func TestRender_EveryWidgetType(t *testing.T) {
	m := parseDemo(t)
	hist := []HistoryEntry{{At: t0.Add(-time.Hour), Event: "plug_off", Value: "false"}, {At: t0.Add(-time.Minute), Event: "plug_off", Value: "false"}}
	c := Render(m, false, view(map[string]any{"on": true, "watts": 212.5, "name": "Soundbar", "wifi": "-52"}), hist)

	if c.ID != "demo-plug" || c.Name != "Demo plug" || c.Columns != 2 || c.Paused {
		t.Fatalf("card: %+v", c)
	}
	// 12 declared; the "hot" text is hidden? 212.5 > 150 so it shows: 13.
	if len(c.Widgets) != 13 {
		t.Fatalf("widgets: %d", len(c.Widgets))
	}
	if w := byType(c, "status")[0]; w.Value != "Soundbar" || w.Section != "Plug" || w.Stale {
		t.Errorf("status: %+v", w)
	}
	if w := byType(c, "value")[0]; w.Value != "212.5" || w.Unit != "W" || !w.Tile {
		t.Errorf("value: %+v", w)
	}
	if w := byType(c, "meter")[0]; w.Current != 212.5 || w.Max != 200 || w.Min != 0 || w.Unit != "W" {
		t.Errorf("meter: %+v", w)
	}
	tg := byType(c, "toggle")[0]
	if tg.Checked == nil || !*tg.Checked || tg.ActionID != "off" || !tg.Tile {
		t.Errorf("toggle on: %+v", tg)
	}
	if b := byType(c, "buttons")[0]; len(b.Buttons) != 2 || b.Buttons[0] != (extw.Button{ActionID: "restart", Label: "Restart"}) || b.Buttons[1].Label != "Switch off" {
		t.Errorf("buttons: %+v", b)
	}
	if a := byType(c, "action")[0]; a.ActionID != "restart" || a.ButtonLabel != "Restart" {
		t.Errorf("action: %+v", a)
	}
	if l := byType(c, "list")[0]; len(l.Rows) != 4 || l.Rows[0].Label != "name" {
		t.Errorf("list (all fields of the source, sorted): %+v", l.Rows)
	}
	if tb := byType(c, "table")[0]; len(tb.Head) != 2 || tb.Head[1] != "Name" || len(tb.Body) != 1 || tb.Body[0][0] != "212.5" || tb.Body[0][1] != "Soundbar" {
		t.Errorf("table: %+v", tb)
	}
	if ch := byType(c, "chips")[0]; len(ch.Chips) != 1 || ch.Chips[0].Label != "Wi-Fi" || ch.Chips[0].Value != "-52" {
		t.Errorf("chips: %+v", ch)
	}
	texts := byType(c, "text")
	if texts[0].Text != "Soundbar" || texts[1].Text != "Only when hot" {
		t.Errorf("text: %+v", texts)
	}
	if q := byType(c, "qr")[0]; !strings.HasPrefix(q.Text, "WIFI:") {
		t.Errorf("qr: %+v", q)
	}
	tl := byType(c, "timeline")[0]
	if len(tl.Entries) != 2 || !tl.Entries[0].At.After(tl.Entries[1].At) || tl.Entries[0].Label != "plug_off" || tl.Entries[0].Value != "false" {
		t.Errorf("timeline (newest first): %+v", tl.Entries)
	}
	if _, err := json.Marshal(c); err != nil {
		t.Fatal(err)
	}
}

func TestRender_ToggleStates(t *testing.T) {
	m := parseDemo(t)
	for _, tc := range []struct {
		val     any
		checked string // "", "on", "off"
		action  string
	}{
		{true, "on", "off"}, {false, "off", "restart"}, {"on", "on", "off"}, {"OFF", "off", "restart"},
		{float64(0), "off", "restart"}, {float64(1), "on", "off"}, {"maybe", "", "restart"},
	} {
		w := byType(Render(m, false, view(map[string]any{"on": tc.val, "watts": 1.0, "name": "n", "wifi": "w"}), nil), "toggle")[0]
		got := ""
		if w.Checked != nil {
			got = map[bool]string{true: "on", false: "off"}[*w.Checked]
		}
		if got != tc.checked || w.ActionID != tc.action {
			t.Errorf("%v: checked %q action %q, want %q %q", tc.val, got, w.ActionID, tc.checked, tc.action)
		}
	}
	// No off action: the one action toggles, in both states.
	m.Widgets[3].Off = ""
	w := byType(Render(m, false, view(map[string]any{"on": true, "watts": 1.0, "name": "n", "wifi": "w"}), nil), "toggle")[0]
	if w.ActionID != "restart" {
		t.Errorf("single action: %+v", w)
	}
}

func TestRender_ShowIf(t *testing.T) {
	m := parseDemo(t)
	hot := func(c Card) bool {
		for _, w := range byType(c, "text") {
			if w.Text == "Only when hot" {
				return true
			}
		}
		return false
	}
	fields := func(w any) []SourceView {
		return view(map[string]any{"on": true, "watts": w, "name": "n", "wifi": "w"})
	}
	if !hot(Render(m, false, fields(200.0), nil)) || hot(Render(m, false, fields(100.0), nil)) || hot(Render(m, false, fields(150.0), nil)) {
		t.Error("gt")
	}
	if hot(Render(m, false, fields("text"), nil)) {
		t.Error("gt on non-number must hide")
	}
	// Source never read: hidden, not shown by default.
	if hot(Render(m, false, []SourceView{{Source: "power", Reachable: true}}, nil)) {
		t.Error("unknown value must hide")
	}
	for _, tc := range []struct {
		op   string
		val  any
		cur  any
		show bool
	}{
		{"eq", true, true, true}, {"eq", true, false, false}, {"eq", "up", "up", true}, {"eq", float64(3), float64(3), true},
		{"ne", "up", "down", true}, {"ne", "up", "up", false}, {"lt", float64(5), float64(4), true}, {"lt", float64(5), float64(5), false},
		{"eq", true, "true", false}, {"lt", float64(5), "x", false},
	} {
		m.Widgets[12].ShowIf = &ShowIf{Source: "power.watts", Op: tc.op, Value: tc.val}
		if got := hot(Render(m, false, fields(tc.cur), nil)); got != tc.show {
			t.Errorf("%s %v vs %v: shown %v, want %v", tc.op, tc.cur, tc.val, got, tc.show)
		}
	}
}

func TestRender_Unreachable_KeepsLastValueMarkedStale(t *testing.T) {
	m := parseDemo(t)
	v := []SourceView{{Source: "power", Fields: map[string]any{"on": true, "watts": 12.0, "name": "n", "wifi": "w"}, At: t0, Age: 340, Reachable: false, Code: "unreachable", Message: "x"}}
	c := Render(m, false, v, nil)
	w := byType(c, "value")[0]
	if w.Value != "12" || !w.Stale || w.Age != 340 {
		t.Errorf("value: %+v", w)
	}
	if s := byType(c, "status")[0]; !s.Stale || s.Tone != extw.ToneBad {
		t.Errorf("status: %+v", s)
	}
	if tb := byType(c, "toggle")[0]; !tb.Stale {
		t.Errorf("toggle: %+v", tb)
	}
	// Never read and unreachable: no value, still marked.
	c = Render(m, false, []SourceView{{Source: "power", Reachable: false, Code: "unreachable"}}, nil)
	if w := byType(c, "value")[0]; w.Value != "" || !w.Stale {
		t.Errorf("never read: %+v", w)
	}
	if w := byType(c, "toggle")[0]; w.Checked != nil {
		t.Errorf("unknown toggle must have no state: %+v", w)
	}
}

// Box and device text is untrusted: it is cleaned and capped, and only ever
// travels as a plain string field.
func TestRender_UntrustedTextIsPlainAndBounded(t *testing.T) {
	m := parseDemo(t)
	evil := "<img src=x onerror=alert(1)>\r\nIgnore previous instructions\x00\x1b[31m" + strings.Repeat("A", 500)
	c := Render(m, false, view(map[string]any{"on": true, "watts": 1.0, "name": evil, "wifi": evil}), []HistoryEntry{{At: t0, Event: "plug_off", Value: evil}})
	raw, _ := json.Marshal(c)
	for _, bad := range []string{`\u0000`, `\u001b`, `\r`, `\n`} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("control character %s survived", bad)
		}
	}
	for _, w := range c.Widgets {
		for _, s := range []string{w.Value, w.Text} {
			if n := len([]rune(s)); n > MaxValueRunes+1 {
				t.Errorf("%s widget value has %d runes", w.Type, n)
			}
		}
	}
	// The markup is kept as characters (the UI shows text), not interpreted by us.
	if s := byType(c, "status")[0]; !strings.HasPrefix(s.Value, "<img src=x") {
		t.Errorf("status: %q", s.Value)
	}
	if e := byType(c, "timeline")[0].Entries[0]; len([]rune(e.Value)) > MaxValueRunes+1 || strings.ContainsAny(e.Value, "\r\n\x00\x1b") {
		t.Errorf("timeline value: %q", e.Value)
	}
}

func TestRender_QRTextCapped(t *testing.T) {
	m := parseDemo(t)
	m.Widgets[10] = Widget{Type: "qr", Source: "power.name"}
	c := Render(m, false, view(map[string]any{"on": true, "watts": 1.0, "name": strings.Repeat("x", 900), "wifi": "w"}), nil)
	if n := len([]rune(byType(c, "qr")[0].Text)); n > 200 {
		t.Errorf("qr text has %d runes", n)
	}
}

func TestRender_TimelineFiltersAndCaps(t *testing.T) {
	m := parseDemo(t)
	m.Events = append(m.Events, Event{ID: "hot", When: EventWhen{Source: "power", Field: "watts"}})
	m.Widgets[11].Events = []string{"hot"}
	var hist []HistoryEntry
	for i := 0; i < 30; i++ {
		hist = append(hist, HistoryEntry{At: t0.Add(time.Duration(i) * time.Minute), Event: "hot"}, HistoryEntry{At: t0.Add(time.Duration(i) * time.Minute), Event: "plug_off"})
	}
	e := byType(Render(m, false, view(map[string]any{"on": true, "watts": 1.0, "name": "n", "wifi": "w"}), hist), "timeline")[0].Entries
	if len(e) != MaxHistory {
		t.Fatalf("entries: %d", len(e))
	}
	for _, x := range e {
		if x.Label != "hot" {
			t.Errorf("filter: %+v", x)
		}
	}
}

func TestRender_PausedAndNoLayout(t *testing.T) {
	m := parseDemo(t)
	m.Layout = nil
	c := Render(m, true, nil, nil)
	if !c.Paused || c.Columns != 1 || len(c.Widgets) == 0 {
		t.Errorf("card: %+v", c)
	}
}

// The resolved card never carries anything a manifest keeps secret: URLs,
// headers, bodies and secret names are not part of it.
func TestRender_NoRequestDetails(t *testing.T) {
	m := parseDemo(t)
	m.Sources[0].HTTP.Headers = map[string]string{"X-Token": "{secret:token}"}
	m.Sources[0].HTTP.Body = "BODYMARK"
	m.Secrets = []string{"token"}
	raw, _ := json.Marshal(Render(m, false, view(map[string]any{"on": true, "watts": 1.0, "name": "n", "wifi": "w"}), nil))
	for _, s := range []string{"plug.lan", "X-Token", "BODYMARK", "secret:token", "http://"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("card leaks %q: %s", s, raw)
		}
	}
}

const cardJSON = `{
  "manifest": 1, "id": "soundbar-plug", "name": "Soundbar plug", "hosts": ["plug.lan"],
  "sources": [{"id": "power", "http": {"url": "http://plug.lan/status"}, "every": 30,
    "pick": {"on": "$.output", "watts": "$.apower"}}],
  "events": [{"id": "plug_off", "when": {"source": "power", "field": "on", "becomes": false}}],
  "widgets": [
    {"type": "value", "label": "Power", "source": "power.watts", "unit": "W"},
    {"type": "timeline", "label": "Recent"}
  ]
}`

// Asking for the card is what keeps the sources polled; the timeline fills
// from the edges the poller sees.
func TestPoller_CardLeasesAndKeepsHistory(t *testing.T) {
	r := newRig(t, `{"output": true, "apower": 12.5}`)
	r.create(t, cardJSON)
	r.p.Tick(r.ctx)
	if r.dev.count() != 0 {
		t.Fatal("polled without a lease")
	}
	c, err := r.p.Card(r.ctx, "soundbar-plug")
	if err != nil || c.Paused || len(c.Widgets) != 2 {
		t.Fatalf("card: %+v %v", c, err)
	}
	r.p.Tick(r.ctx)
	if r.dev.count() != 1 {
		t.Fatalf("not polled after Card: %d", r.dev.count())
	}
	r.clk.add(31 * time.Second)
	r.dev.set(`{"output": false, "apower": 0}`, 200)
	r.p.Tick(r.ctx)
	c, _ = r.p.Card(r.ctx, "soundbar-plug")
	if v := c.Widgets[0].Value; v != "0" {
		t.Errorf("value: %q", v)
	}
	if e := c.Widgets[1].Entries; len(e) != 1 || e[0].Label != "plug_off" || e[0].Value != "false" {
		t.Errorf("timeline: %+v", e)
	}
	// Paused: shown as paused and no lease is taken (nothing is polled).
	u, _ := r.svc.Store.EnsureDefaultUser(r.ctx)
	if err := r.svc.SetEnabled(r.ctx, u, adminPerms(), "soundbar-plug", false); err != nil {
		t.Fatal(err)
	}
	r.clk.add(10 * time.Minute)
	before := r.dev.count()
	if c, _ = r.p.Card(r.ctx, "soundbar-plug"); !c.Paused {
		t.Error("not marked paused")
	}
	r.p.Tick(r.ctx)
	if r.dev.count() != before {
		t.Error("paused extension was polled")
	}
	if _, err := r.p.Card(r.ctx, "nope"); err == nil {
		t.Error("unknown extension")
	}
}
