package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Apps on the TV (E2): an extension with a `tv` block is a tile with a status
// line, may have a start tile, and a switch is changed through an action the
// page names, with a preview first.

const tvPlugManifest = `{"manifest":1,"id":"desk-plug","name":"Desk plug","hosts":["plug.lan"],
 "sources":[{"id":"st","http":{"url":"http://plug.lan/status"},"every":10,"pick":{"on":"$.output","watts":"$.apower"}}],
 "actions":[
  {"id":"set","title":"Switch","preview":"The plug is switched {value}.","params":{"ch":"0"},"value":{"kind":"switch"},
   "steps":[{"http":{"method":"POST","url":"http://plug.lan/rpc?id={param:ch}&to={value}"}}]},
  {"id":"reboot","title":"Reboot","steps":[{"http":{"method":"POST","url":"http://plug.lan/reboot"}}]},
  {"id":"dim","title":"Dim","value":{"kind":"number","min":0,"max":100},"steps":[{"http":{"method":"POST","url":"http://plug.lan/dim?v={value}"}}]}],
 "tv":{"title":{"en":"Desk plug","de":"Schreibtisch"},"icon":"plug","block":"switch","source":"st","start":true,
  "switch":{"action":"set","state":"st.on"},"measures":[{"label":"Power","source":"st.watts","unit":"W"}]}}`

type tvAppPages struct {
	Pages []struct {
		ID, Block, Source string
		Rights            []string
		App               *struct {
			Status struct {
				Code, Text string
				At         int64
			}
			Start bool
		}
	}
}

type tvSwitchesAnswer struct {
	V        int
	Block    string
	OK       bool
	Code     string
	Titles   map[string]string
	Switches []struct {
		Action, Label, Kind string
		On                  *bool
		Measures            []struct{ Label, Value string }
	}
}

type tvActionAnswer struct {
	V    int
	Noop bool
	Plan struct {
		ID      string
		Summary string
		Changes []struct {
			Type  string
			After json.RawMessage
		}
	}
}

func (a tvAppPages) find(id string) int {
	for i, p := range a.Pages {
		if p.ID == id {
			return i
		}
	}
	return -1
}

const withSwitch = tvHandshake + ",month,switch"

func TestTV_AppSwitchDeclarative(t *testing.T) {
	var lan fakeLAN
	lan.install(t)
	e := newEnv(t)
	var create planOut
	e.json(t, "POST", "/api/v1/declarative-extensions/plan", manifestBody(tvPlugManifest), nil, 200, &create)
	e.json(t, "POST", "/api/v1/plans/"+create.Plan.ID+"/apply", "", nil, 200, nil)

	// A plugin without the switch block is not offered the app.
	var pages tvAppPages
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &pages)
	if pages.find("ext-desk-plug") >= 0 {
		t.Fatalf("offered to a plugin without the switch block: %+v", pages)
	}
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withSwitch), 200, &pages)
	i := pages.find("ext-desk-plug")
	if i < 0 {
		t.Fatalf("no app page: %+v", pages)
	}
	if p := pages.Pages[i]; p.Block != "switch" || p.Source != "/api/v1/tv/ext/desk-plug" || p.App == nil || !p.App.Start {
		t.Fatalf("page: %+v", p)
	}
	// The first ask has nothing read yet; the page route reads the source.
	var a tvSwitchesAnswer
	e.json(t, "GET", "/api/v1/tv/ext/desk-plug", "", nil, 200, &a)
	if a.V != 1 || !a.OK || a.Block != "switch" || a.Titles["de"] != "Schreibtisch" || len(a.Switches) != 1 {
		t.Fatalf("answer: %+v", a)
	}
	sw := a.Switches[0]
	if sw.Action != "set" || sw.Kind != "switch" || sw.On == nil || !*sw.On || len(sw.Measures) != 1 || sw.Measures[0].Label != "Power" || sw.Measures[0].Value != "12.5 W" {
		t.Fatalf("switch: %+v", sw)
	}
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withSwitch), 200, &pages)
	if st := pages.Pages[pages.find("ext-desk-plug")].App.Status; st.Code != "on" || st.Text != "12.5 W" {
		t.Errorf("status line: %+v", st)
	}

	// Already on: nothing to do, nothing planned.
	var act tvActionAnswer
	e.json(t, "POST", "/api/v1/tv/ext/desk-plug/action", `{"action":"set","value":"on"}`, nil, 200, &act)
	if !act.Noop || act.Plan.ID != "" {
		t.Fatalf("on while on: %+v", act)
	}
	before := len(lan.seen())

	// Off: a plan with the preview; nothing is sent until it is applied.
	e.json(t, "POST", "/api/v1/tv/ext/desk-plug/action", `{"action":"set","value":"off"}`, nil, 200, &act)
	if act.Noop || act.Plan.ID == "" || act.Plan.Summary != "The plug is switched off." || len(act.Plan.Changes) != 1 {
		t.Fatalf("plan: %+v", act)
	}
	if after := string(act.Plan.Changes[0].After); !strings.Contains(after, "id=0") || !strings.Contains(after, "to=off") {
		t.Errorf("the preview does not show the request with its value and parameter: %s", after)
	}
	for _, r := range lan.seen()[before:] {
		if strings.HasPrefix(r, "POST") {
			t.Fatalf("a plan sent a request: %v", lan.seen())
		}
	}
	e.json(t, "POST", "/api/v1/plans/"+act.Plan.ID+"/apply", "", nil, 200, nil)
	var posted bool
	for _, r := range lan.seen() {
		posted = posted || r == "POST /rpc"
	}
	if !posted {
		t.Fatalf("applying sent nothing: %v", lan.seen())
	}

	// Refusals: the TV runs only the switch of its page, with a switch value.
	var er struct{ Error struct{ Code string } }
	for _, c := range []struct {
		body, code string
		status     int
	}{
		{`{"action":"reboot","value":"on"}`, "tv_action_not_allowed", 403},
		{`{"action":"dim","value":"on"}`, "tv_action_not_allowed", 403},
		{`{"action":"nope","value":"on"}`, "tv_action_not_allowed", 403},
		{`{"action":"set","value":"50"}`, "tv_action_value", 400},
		{`{"action":"set"}`, "tv_action_value", 400},
		{`{"value":"on"}`, "invalid_body", 400},
		{`{"action":"set; rm -rf /","value":"on"}`, "tv_action_not_allowed", 403},
	} {
		er.Error.Code = ""
		e.json(t, "POST", "/api/v1/tv/ext/desk-plug/action", c.body, nil, c.status, &er)
		if er.Error.Code != c.code {
			t.Errorf("%s: code %q, want %q", c.body, er.Error.Code, c.code)
		}
	}
	e.json(t, "POST", "/api/v1/tv/ext/none/action", `{"action":"set","value":"on"}`, nil, 404, &er)

	// Start page B: the built-in tiles and the app's, in the default order.
	var h struct {
		Parts []string
		Tiles []struct {
			ID, Kind, Page string
			Status         struct{ Code, Text string }
			Titles         map[string]string
		}
		Rows []struct{ ID string }
	}
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	var ids []string
	for _, tl := range h.Tiles {
		ids = append(ids, tl.ID)
	}
	if strings.Join(h.Parts, ",") != "continue,tiles,new" || !strings.HasPrefix(strings.Join(ids, ","), "recording,evening,app-") || len(h.Rows) != 4 {
		t.Fatalf("home: parts %v tiles %v rows %d", h.Parts, ids, len(h.Rows))
	}
	var plug int = -1
	for i, tl := range h.Tiles {
		if tl.ID == "app-desk-plug" {
			plug = i
		}
	}
	if plug < 0 || h.Tiles[plug].Kind != "app" || h.Tiles[plug].Page != "ext-desk-plug" || h.Tiles[plug].Titles["de"] != "Schreibtisch" {
		t.Fatalf("app tile: %+v", h.Tiles)
	}

	// What the web may offer as tiles.
	var choices struct {
		Tiles []struct {
			ID, Kind string
			Titles   map[string]string
		}
	}
	e.json(t, "GET", "/api/v1/tv/start-tiles", "", nil, 200, &choices)
	if len(choices.Tiles) < 3 || choices.Tiles[0].ID != "recording" || choices.Tiles[1].ID != "evening" || choices.Tiles[2].Kind != "app" {
		t.Fatalf("start tiles: %+v", choices)
	}

	// The person's setting: order and on/off of the parts and the tiles.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.home.parts":"new, continue,bogus","tv.home.tiles":"app-desk-plug,recording"}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	ids = nil
	for _, tl := range h.Tiles {
		ids = append(ids, tl.ID)
	}
	if strings.Join(h.Parts, ",") != "new,continue" || strings.Join(ids, ",") != "app-desk-plug,recording" {
		t.Fatalf("setting: parts %v tiles %v", h.Parts, ids)
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.home.parts":""}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	if len(h.Parts) != 0 {
		t.Fatalf("every part off: %v", h.Parts)
	}

	// The *Open on your phone* tile is the last of the offered ones and off by default; the setting can leave it out.
	var phone struct {
		Tiles []struct {
			ID       string `json:"id"`
			Optional bool   `json:"optional"`
		}
	}
	e.json(t, "GET", "/api/v1/tv/start-tiles", "", nil, 200, &phone)
	if last := phone.Tiles[len(phone.Tiles)-1]; last.ID != "phone" || !last.Optional {
		t.Fatalf("the phone tile is not offered last, or not marked optional (off by default; the web would show it ticked): %+v", phone.Tiles)
	}
	for _, tl := range phone.Tiles[:len(phone.Tiles)-1] {
		if tl.Optional {
			t.Fatalf("only the phone tile is optional: %+v", phone.Tiles)
		}
	}
	var home2 struct {
		Tiles []struct {
			ID, Kind, URL string
		}
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.home.tiles":""}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &home2)
	for _, tl := range home2.Tiles {
		if tl.Kind == "phone" {
			t.Fatalf("the phone tile is off by default (BLUE reaches it): %+v", home2.Tiles)
		}
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.home.tiles":"recording,evening"}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &home2)
	for _, tl := range home2.Tiles {
		if tl.Kind == "phone" {
			t.Fatalf("a setting without the phone tile still shows it: %+v", home2.Tiles)
		}
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.home.tiles":"recording,phone","tv.home.phoneUrl":" https://dreamhub.example.org "}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &home2)
	if len(home2.Tiles) != 2 || home2.Tiles[1].Kind != "phone" || home2.Tiles[1].URL != "https://dreamhub.example.org" {
		t.Fatalf("the phone tile: %+v", home2.Tiles)
	}
}

// A registered extension that registered with `tv` is an app without any
// manifest: its status widget's `checked` and its action widget are the
// switch, its list widgets the figures. The mock socket of mock mode is one.
func TestTV_AppSwitchRegisteredExtension(t *testing.T) {
	e := newEnv(t)
	var pages tvAppPages
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withSwitch), 200, &pages)
	i := pages.find("ext-demo.socket")
	if i < 0 || pages.Pages[i].Block != "switch" || pages.Pages[i].App == nil || pages.Pages[i].App.Status.Code != "on" {
		t.Fatalf("the demo socket is not an app: %+v", pages)
	}
	var a tvSwitchesAnswer
	e.json(t, "GET", "/api/v1/tv/ext/demo.socket", "", nil, 200, &a)
	if !a.OK || len(a.Switches) != 1 || a.Switches[0].Action != "toggle" || a.Switches[0].On == nil || !*a.Switches[0].On {
		t.Fatalf("answer: %+v", a)
	}
	if m := a.Switches[0].Measures; len(m) != 3 || m[0].Label != "Power" || m[0].Value != "212.5 W" {
		t.Fatalf("measures: %+v", m)
	}
	var act tvActionAnswer
	e.json(t, "POST", "/api/v1/tv/ext/demo.socket/action", `{"action":"toggle","value":"on"}`, nil, 200, &act)
	if !act.Noop {
		t.Fatalf("on while on: %+v", act)
	}
	e.json(t, "POST", "/api/v1/tv/ext/demo.socket/action", `{"action":"toggle","value":"off"}`, nil, 200, &act)
	if act.Noop || act.Plan.ID == "" || act.Plan.Summary != "Turning the socket off." {
		t.Fatalf("plan: %+v", act)
	}
	e.json(t, "POST", "/api/v1/plans/"+act.Plan.ID+"/apply", "", nil, 200, nil)
	time.Sleep(10 * time.Millisecond)
	// The widgets are cached for 5 s per extension: the next read is fresh once
	// the cache is passed; the state is read from the extension, not remembered.
	var er struct{ Error struct{ Code string } }
	e.json(t, "POST", "/api/v1/tv/ext/demo.socket/action", `{"action":"restart","value":"on"}`, nil, 403, &er)
	if er.Error.Code != "tv_action_not_allowed" {
		t.Errorf("an action the page does not show: %+v", er)
	}
}
