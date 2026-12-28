package extdecl

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// A manifest with a switch action, parameters, and a TV switch page.
const valueManifest = `{
  "manifest": 1, "id": "desk-plug", "name": "Desk plug", "hosts": ["192.168.1.40"],
  "sources": [{"id": "st", "http": {"url": "http://192.168.1.40/status"}, "every": 30, "pick": {"on": "$.output", "watts": "$.apower"}}],
  "actions": [
    {"id": "set", "title": "Switch", "preview": "The plug is switched {value}.", "params": {"ch": "0", "mode": "fast-1"},
     "value": {"kind": "switch"},
     "steps": [{"http": {"method": "POST", "url": "http://192.168.1.40/rpc?id={param:ch}&to={value}", "headers": {"X-Mode": "{param:mode}"}, "body": "{\"on\":\"{value}\"}"}}]},
    {"id": "dim", "title": "Dim", "value": {"kind": "number", "min": 0, "max": 100, "step": 5, "unit": "%"},
     "steps": [{"http": {"method": "POST", "url": "http://192.168.1.40/dim?v={value}"}}]},
    {"id": "scene", "title": "Scene", "value": {"kind": "choice", "choices": ["day", "night"]},
     "steps": [{"http": {"method": "POST", "url": "http://192.168.1.40/scene?s={value}"}}]}
  ],
  "tv": {"title": {"en": "Desk plug"}, "block": "switch", "source": "st", "start": true, "status": "st.watts",
         "switch": {"action": "set", "state": "st.on"}, "measures": [{"label": "Power", "source": "st.watts", "unit": "W"}]}
}`

func TestValue_ManifestIsValid(t *testing.T) {
	m, err := Parse([]byte(valueManifest), nil)
	if err != nil {
		t.Fatal(err)
	}
	set := m.Actions[0]
	if set.Value == nil || set.Value.Kind != ValueSwitch || set.Params["ch"] != "0" || set.Preview == "" {
		t.Fatalf("set: %+v", set)
	}
	if dim := m.Actions[1]; dim.Value.Kind != ValueNumber || *dim.Value.Max != 100 || *dim.Value.Step != 5 || dim.Value.Unit != "%" {
		t.Errorf("dim: %+v", dim.Value)
	}
	if sc := m.Actions[2]; sc.Value.Kind != ValueChoice || len(sc.Value.Choices) != 2 {
		t.Errorf("scene: %+v", sc.Value)
	}
	if m.TV == nil || !m.TV.Start || m.TV.Switch.Action != "set" || len(m.TV.Measures) != 1 || m.TV.Status != "st.watts" {
		t.Errorf("tv: %+v", m.TV)
	}
}

func TestValue_ManifestRefusals(t *testing.T) {
	cases := []struct{ name, from, to, want string }{
		{"switch with a range", `"value": {"kind": "switch"}`, `"value": {"kind": "switch", "min": 1}`, "a switch has no min"},
		{"unknown kind", `"value": {"kind": "switch"}`, `"value": {"kind": "dial"}`, "switch, number or choice"},
		{"number without range", `"value": {"kind": "number", "min": 0, "max": 100, "step": 5, "unit": "%"}`, `"value": {"kind": "number"}`, "min and max"},
		{"one choice", `"choices": ["day", "night"]`, `"choices": ["day"]`, "at least two choices"},
		{"undeclared parameter", `{param:ch}`, `{param:zz}`, "is not declared"},
		{"parameter with a path in it", `"ch": "0"`, `"ch": "0/../../x"`, "letters, digits"},
		{"value without a value kind", `"steps": [{"http": {"method": "POST", "url": "http://192.168.1.40/dim?v={value}"}}]`, `"steps": [{"http": {"method": "POST", "url": "http://192.168.1.40/dim?v={value}"}}]`, ""},
		{"switch page needs a switch action", `"switch": {"action": "set"`, `"switch": {"action": "dim"`, "value kind"},
		{"switch page names a field", `"state": "st.on"`, `"state": "st.nope"`, "does not pick a field"},
		{"status names a field", `"status": "st.watts"`, `"status": "st.nope"`, "does not pick a field"},
	}
	for _, c := range cases {
		raw := strings.Replace(valueManifest, c.from, c.to, 1)
		if raw == valueManifest && c.want != "" {
			t.Fatalf("%s: the manifest was not changed", c.name)
		}
		is := issues(t, raw)
		if c.want == "" {
			if len(is) != 0 {
				t.Errorf("%s: %v", c.name, is)
			}
			continue
		}
		var all []string
		for _, i := range is {
			all = append(all, i.Message)
		}
		if !strings.Contains(strings.Join(all, " | "), c.want) {
			t.Errorf("%s: want %q in %v", c.name, c.want, all)
		}
	}
	// {value} on an action that takes none.
	bad := strings.Replace(valueManifest, `"value": {"kind": "switch"},`, ``, 1)
	if is := issues(t, bad); len(is) == 0 || !strings.Contains(is[0].Message+is[len(is)-1].Message, "needs a") {
		t.Errorf("{value} without a value: %v", is)
	}
	// A reference in the host could redirect the request.
	host := strings.Replace(valueManifest, `"url": "http://192.168.1.40/rpc?id={param:ch}&to={value}"`, `"url": "http://{param:ch}.lan/rpc"`, 1)
	if is := issues(t, host); len(is) == 0 {
		t.Error("a parameter in the host was accepted")
	}
}

func TestValue_WithValueFillsParametersAndTheValue(t *testing.T) {
	m, err := Parse([]byte(valueManifest), nil)
	if err != nil {
		t.Fatal(err)
	}
	a := withValue(m.Actions[0], "off")
	h := a.Steps[0].HTTP
	if h.URL != "http://192.168.1.40/rpc?id=0&to=off" || h.Headers["X-Mode"] != "fast-1" || h.Body != `{"on":"off"}` || a.Preview != "The plug is switched off." {
		t.Fatalf("filled: %+v preview %q", h, a.Preview)
	}
	if strings.Contains(m.Actions[0].Steps[0].HTTP.URL, "off") {
		t.Error("the manifest's own action was changed")
	}
}

func TestValue_CheckValue(t *testing.T) {
	m, _ := Parse([]byte(valueManifest), nil)
	set, dim, scene := m.Actions[0], m.Actions[1], m.Actions[2]
	if checkValue(set, "on") != nil || checkValue(set, "off") != nil {
		t.Error("a switch takes on and off")
	}
	for _, v := range []string{"", "ON", "1", "on;x"} {
		if checkValue(set, v) == nil {
			t.Errorf("switch value %q was accepted", v)
		}
	}
	for _, act := range []Action{dim, scene} {
		err := checkValue(act, "50")
		if err == nil || !strings.Contains(err.Error(), CodeValueUnsupported) {
			t.Errorf("%s: a number or choice must be refused, got %v", act.ID, err)
		}
	}
	if checkValue(Action{ID: "plain"}, "") != nil || checkValue(Action{ID: "plain"}, "on") == nil {
		t.Error("an action without a value takes none")
	}
}

// Through the catalog: the value goes into the plan; a number is refused; a
// plan with a value fills the request but still sends nothing.
func TestValue_PlanThroughTheCatalog(t *testing.T) {
	r := newActRig(t)
	raw := strings.ReplaceAll(valueManifest, "192.168.1.40", "plug.lan")
	if _, err := r.svc.Create(r.ctx, r.user, adminPerms(), []byte(raw)); err != nil {
		t.Fatal(err)
	}
	r.act.Sync(r.ctx)
	c := r.caller(perm.Control)
	e, ok := r.caps.Get("ext.desk_plug.set")
	if !ok || e.Input == nil || e.Input.Properties["value"] == nil || len(e.Input.Properties["value"].Enum) != 2 {
		t.Fatalf("input schema: %+v", e.Input)
	}
	pl, err := r.caps.Plan(r.ctx, c, "ext.desk_plug.set", []byte(`{"value":"off"}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(pl)
	if !strings.Contains(string(b), "to=off") || pl.Summary != "The plug is switched off." {
		t.Errorf("plan: %s", b)
	}
	if n := len(r.lan.seen()); n != 0 {
		t.Fatalf("a plan sent %d request(s)", n)
	}
	if _, err := r.act.Plans.Apply(r.ctx, r.user, pl.ID); err != nil {
		t.Fatal(err)
	}
	if s := r.lan.seen(); len(s) != 1 || s[0].Path != "/rpc" || s[0].Query != "id=0&to=off" || s[0].Body != `{"on":"off"}` {
		t.Fatalf("sent: %+v", s)
	}
	for _, in := range []string{`{}`, `{"value":"maybe"}`, `{"value":"on","x":1}`} {
		if _, err := r.caps.Plan(r.ctx, c, "ext.desk_plug.set", []byte(in)); err == nil {
			t.Errorf("input %s was accepted", in)
		}
	}
	_, err = r.caps.Plan(r.ctx, c, "ext.desk_plug.dim", []byte(`{"value":"50"}`))
	if err == nil || !strings.Contains(err.Error(), CodeValueUnsupported) {
		t.Errorf("a number action must be refused, got %v", err)
	}
}
