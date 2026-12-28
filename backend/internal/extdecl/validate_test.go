package extdecl

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const goodManifest = `{
  "manifest": 1, "id": "soundbar-plug", "name": "Soundbar plug",
  "hosts": ["192.168.1.40"], "secrets": ["token"],
  "sources": [{"id": "power", "http": {"url": "http://192.168.1.40/rpc/Switch.GetStatus?id=0",
      "headers": {"authorization": "Bearer {secret:token}"}},
    "every": 30, "pick": {"on": "$.output", "watts": "$.apower"}}],
  "events": [{"id": "plug_off", "when": {"source": "power", "field": "on", "becomes": false}, "debounce": 5}],
  "actions": [{"id": "restart", "title": "Restart", "safeToAutomate": true, "steps": [
      {"http": {"method": "GET", "url": "http://192.168.1.40/rpc/Switch.Set?id=0&on=false"}},
      {"wait": 10},
      {"http": {"method": "POST", "url": "http://192.168.1.40/rpc", "body": "{\"t\":\"{secret:token}\"}"}},
      {"notify": "Restarted"}]}],
  "widgets": [
    {"type": "toggle", "label": "Plug", "source": "power.on", "on": "restart", "tile": true},
    {"type": "value", "label": "Power", "source": "power.watts", "unit": "W", "showIf": {"source": "power.on", "op": "eq", "value": true}},
    {"type": "buttons", "actions": ["restart"]},
    {"type": "timeline", "events": ["plug_off"]}
  ]
}`

func issues(t *testing.T, raw string) []Issue {
	t.Helper()
	_, err := Parse([]byte(raw), nil)
	if err == nil {
		return nil
	}
	ve, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("not a ValidationError: %v", err)
	}
	return ve.Issues
}

// edit applies a textual replacement to the good manifest.
func edit(old, new string) string {
	if !strings.Contains(goodManifest, old) {
		panic("edit: no such text: " + old)
	}
	return strings.Replace(goodManifest, old, new, 1)
}

func TestParse_Good(t *testing.T) {
	m, err := Parse([]byte(goodManifest), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "soundbar-plug" || len(m.Sources) != 1 || len(m.Actions[0].Steps) != 4 || m.Sources[0].HTTP.Headers["Authorization"] == "" {
		t.Errorf("unexpected canonical form: %+v", m)
	}
	// canonical output parses again to the same thing
	b, _ := json.Marshal(m)
	m2, err := Parse(b, nil)
	if err != nil {
		t.Fatalf("canonical form does not parse: %v\n%s", err, b)
	}
	b2, _ := json.Marshal(m2)
	if string(b) != string(b2) {
		t.Errorf("not idempotent:\n%s\n%s", b, b2)
	}
}

func TestParse_Hostile(t *testing.T) {
	many := func(n int, item string) string { return strings.TrimSuffix(strings.Repeat(item+",", n), ",") }
	cases := []struct{ name, raw, path, msg string }{
		{"extra root field", edit(`"id": "soundbar-plug"`, `"id": "soundbar-plug", "run": "rm -rf /"`), "$.run", "unknown field"},
		{"extra source field", edit(`"every": 30`, `"every": 30, "script": "x"`), "$.sources[0].script", "unknown field"},
		{"extra step field", edit(`{"wait": 10}`, `{"wait": 10, "shell": "ls"}`), "$.actions[0].steps[1]", "exactly one"},
		{"secret values inline", edit(`"secrets": ["token"]`, `"secrets": {"token": "hunter2"}`), "$.secrets", "names only"},
		{"inline credential header", edit(`Bearer {secret:token}`, `Bearer hunter2`), "$.sources[0].http.headers.authorization", "secret reference"},
		{"X-Api-Key literal", edit(`"authorization": "Bearer {secret:token}"`, `"X-Api-Key": "abc123"`), "$.sources[0].http.headers.X-Api-Key", "secret reference"},
		{"credentials in URL", edit(`http://192.168.1.40/rpc/Switch.GetStatus`, `http://admin:pw@192.168.1.40/rpc/Switch.GetStatus`), "$.sources[0].http.url", "no credentials"},
		{"secret in URL", edit(`Switch.GetStatus?id=0`, `Switch.GetStatus?k={secret:token}`), "$.sources[0].http.url", "only allowed in header"},
		{"undeclared secret", edit(`Bearer {secret:token}`, `Bearer {secret:other}`), "$.sources[0].http.headers.authorization", "not declared"},
		{"url to unlisted host", edit(`http://192.168.1.40/rpc/Switch.Set?id=0&on=false`, `http://192.168.1.41/x`), "$.actions[0].steps[0].http.url", "not in \"hosts\""},
		{"userinfo host trick", edit(`http://192.168.1.40/rpc/Switch.Set?id=0&on=false`, `http://192.168.1.40@10.0.0.9/x`), "$.actions[0].steps[0].http.url", "credentials"},
		{"file scheme", edit(`http://192.168.1.40/rpc/Switch.Set?id=0&on=false`, `file:///etc/passwd`), "$.actions[0].steps[0].http.url", "http://"},
		{"host header", edit(`"authorization"`, `"Host": "x", "authorization"`), "$.sources[0].http.headers.Host", "not allowed"},
		{"source posts", edit(`"http": {"url": "http://192.168.1.40/rpc/Switch.GetStatus?id=0",`, `"http": {"method": "POST", "url": "http://192.168.1.40/rpc/Switch.GetStatus?id=0",`), "$.sources[0].http.method", "GET"},
		{"DELETE method", edit(`"method": "POST"`, `"method": "DELETE"`), "$.actions[0].steps[2].http.method", "GET, POST or PUT"},
		{"poll too fast", edit(`"every": 30`, `"every": 1`), "$.sources[0].every", "from 10"},
		{"too many sources", edit(`"sources": [`, `"sources": [`+many(8, `{"id":"a","http":{"url":"http://192.168.1.40/"},"every":30,"pick":{"x":"$.x"}}`)+`,`), "$.sources", "at most 8"},
		{"too many steps", edit(`{"notify": "Restarted"}`, `{"notify": "a"},{"notify": "b"},{"notify": "c"}`), "$.actions[0].steps", "at most 5"},
		{"wait too long", edit(`{"wait": 10}`, `{"wait": 61}`), "$.actions[0].steps[1].wait", "from 1 to 60"},
		{"unknown widget", edit(`"type": "buttons"`, `"type": "iframe"`), "$.widgets[2].type", "unknown widget"},
		{"widget refs missing source", edit(`"source": "power.watts"`, `"source": "power.nothing"`), "$.widgets[1].source", "does not pick"},
		{"widget refs missing action", edit(`"on": "restart"`, `"on": "reboot"`), "$.widgets[0].on", "no such action"},
		{"tile on buttons", edit(`{"type": "buttons",`, `{"type": "buttons", "tile": true,`), "$.widgets[2].tile", "cannot be a start-page tile"},
		{"manifest version", edit(`"manifest": 1`, `"manifest": 2`), "$.manifest", "required: 1"},
		{"bad id", edit(`"soundbar-plug"`, `"../etc"`), "$.id", "lowercase"},
		{"duplicate event vs webhook", edit(`"events": [`, `"webhook": {"event": "plug_off"}, "events": [`), "$.events[0].id", "used twice"},
		{"event two conditions", edit(`"becomes": false`, `"becomes": false, "above": 3`), "$.events[0].when", "exactly one"},
		{"body on GET", edit(`"method": "GET", "url": "http://192.168.1.40/rpc/Switch.Set?id=0&on=false"`, `"method": "GET", "body": "x", "url": "http://192.168.1.40/rpc/Switch.Set?id=0&on=false"`), "$.actions[0].steps[0].http.body", "only POST and PUT"},
		{"bad path", edit(`"$.apower"`, `"$..apower"`), "$.sources[0].pick.watts", "not a valid key"},
		{"trailing data", goodManifest + `{}`, "$", "trailing"},
		{"not an object", `[]`, "$", "expected an object"},
		{"too big", `{"manifest":1,"name":"` + strings.Repeat("x", MaxManifestBytes) + `"}`, "$", "larger than"},
		{"unknown capability source", `{"manifest":1,"id":"ab","name":"x","hosts":[],"sources":[{"id":"s","capability":{"id":"x"},"every":10,"pick":{"v":"$.a"}}],"sneaky":1}`, "$.sneaky", "unknown field"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			is := issues(t, c.raw)
			for _, i := range is {
				if i.Path == c.path && strings.Contains(i.Message, c.msg) {
					return
				}
			}
			t.Errorf("want %s ~ %q, got %v", c.path, c.msg, is)
		})
	}
}

func TestParse_TextSourceRegex(t *testing.T) {
	src := func(re string) string {
		return fmt.Sprintf(`{"manifest":1,"id":"pihole","name":"x","hosts":["pi.local"],"sources":[{"id":"s","format":"text","http":{"url":"http://pi.local/x"},"every":60,"pick":{"n":%q}}]}`, re)
	}
	if is := issues(t, src(`blocked: (\d+)`)); is != nil {
		t.Errorf("good regex refused: %v", is)
	}
	for _, re := range []string{`(a)(b)`, `no group`, `(`, strings.Repeat("a", 201)} {
		if is := issues(t, src(re)); len(is) == 0 {
			t.Errorf("regex %q accepted", re)
		}
	}
}

func TestCheckHost(t *testing.T) {
	ok := []string{"192.168.1.40", "10.0.0.1", "172.16.5.5", "nas.local", "pi", "fd00::1", "my-plug.fritz.box"}
	for _, h := range ok {
		if msg := checkHost(h, false); msg != "" {
			t.Errorf("%s refused: %s", h, msg)
		}
	}
	bad := []string{"", "127.0.0.1", "127.1.2.3", "0.0.0.0", "::1", "::", "169.254.169.254", "fe80::1", "224.0.0.1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:169.254.1.1", "localhost", "foo.localhost", "2130706433", "0x7f.0.0.1", "0x7f000001", "017700000001",
		"127.1", "1.1.1.1", "8.8.8.8", "[::1]", "http://nas", "nas:80", "nas/x", "user@nas", "nas?x", "a b", "fe80::1%eth0", "-bad.local", "a..b"}
	for _, h := range bad {
		if msg := checkHost(h, false); msg == "" {
			t.Errorf("%q accepted", h)
		}
	}
	if msg := checkHost("1.1.1.1", true); msg != "" {
		t.Errorf("public IP with internet flag refused: %s", msg)
	}
	for _, h := range []string{"127.0.0.1", "::1", "169.254.169.254", "localhost", "::ffff:127.0.0.1"} {
		if msg := checkHost(h, true); msg == "" {
			t.Errorf("%q accepted even with internet", h)
		}
	}
}

func TestParsePathEval(t *testing.T) {
	var doc any
	dec := json.NewDecoder(strings.NewReader(`{"a":{"b":[{"c":5},"x"]},"t":true}`))
	dec.UseNumber()
	_ = dec.Decode(&doc)
	for p, want := range map[string]any{"$.a.b[0].c": json.Number("5"), "$.a.b[1]": "x", "$.t": true} {
		pp, err := ParsePath(p)
		if err != nil {
			t.Fatal(p, err)
		}
		got, ok := pp.Eval(doc)
		if !ok || got != want {
			t.Errorf("%s = %v, %v", p, got, ok)
		}
	}
	for _, p := range []string{"$.a", "$.a.b[5]", "$.zz", "$.t.x"} {
		pp, _ := ParsePath(p)
		if _, ok := pp.Eval(doc); ok {
			t.Errorf("%s found", p)
		}
	}
	for _, p := range []string{"a.b", "$.", "$..a", "$.a[", "$.a[-1]", "$.a[01]", "$.a[1000]", "$.a b", "$.a.b.c.d.e.f.g.h.i", "$['a']", "$.a[*]"} {
		if _, err := ParsePath(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}
