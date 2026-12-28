package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/extnet"
)

type fakeResolver map[string]string

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := r[host]; ok {
		return []netip.Addr{netip.MustParseAddr(a)}, nil
	}
	return nil, errors.New("no such host")
}

// fakeLAN is a device on the "LAN": plug.lan resolves to a private address
// and every connection goes to this test server.
type fakeLAN struct {
	mu   sync.Mutex
	reqs []string
}

func (f *fakeLAN) install(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"output":true,"apower":12.5}`))
	}))
	addr := srv.Listener.Addr().String()
	testExtGuard = &extnet.Guard{
		Resolver: fakeResolver{"plug.lan": "192.168.1.40", "other.lan": "192.168.1.41"},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		RatePerMinute: 1000,
	}
	t.Cleanup(func() { srv.Close(); testExtGuard = nil })
}

func (f *fakeLAN) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

const plugManifest = `{"manifest":1,"id":"soundbar-plug","name":"Soundbar plug","hosts":["plug.lan"],"secrets":["token"],
 "sources":[{"id":"power","http":{"url":"http://plug.lan/status","headers":{"X-Token":"{secret:token}"}},"every":30,"pick":{"on":"$.output","watts":"$.apower"}}],
 "actions":[{"id":"off","title":"Switch off","steps":[{"http":{"method":"POST","url":"http://plug.lan/off"}}]}],
 "widgets":[{"type":"value","label":"Power","source":"power.watts","unit":"W"},{"type":"buttons","actions":["off"]}]}`

type planOut struct {
	Plan struct {
		ID      string `json:"id"`
		Action  string `json:"action"`
		Changes []struct {
			Type   string          `json:"type"`
			Before json.RawMessage `json:"before"`
			After  json.RawMessage `json:"after"`
		} `json:"changes"`
		Warnings []struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"warnings"`
	} `json:"plan"`
}

func manifestBody(m string) string {
	b, _ := json.Marshal(map[string]json.RawMessage{"manifest": json.RawMessage(m)})
	return string(b)
}

func changeTypes(p planOut) []string {
	var out []string
	for _, c := range p.Plan.Changes {
		out = append(out, c.Type)
	}
	return out
}

func TestDeclExt_CreateProbeChangePauseRemove(t *testing.T) {
	lan := &fakeLAN{}
	lan.install(t)
	e := newEnv(t)
	const base = "/api/v1/declarative-extensions"

	// Probe before anything is stored: sources are read once, nothing is saved.
	var probe struct {
		Sources []struct {
			Source    string         `json:"source"`
			Reachable bool           `json:"reachable"`
			Code      string         `json:"code"`
			Fields    map[string]any `json:"fields"`
		} `json:"sources"`
	}
	e.json(t, "POST", base+"/dry-run", manifestBody(plugManifest), nil, 200, &probe)
	if len(probe.Sources) != 1 || probe.Sources[0].Reachable || probe.Sources[0].Code == "" {
		t.Fatalf("a probe with the secret missing should report it unreachable: %+v", probe)
	}
	var list struct {
		Extensions []map[string]any `json:"extensions"`
	}
	e.json(t, "GET", base, "", nil, 200, &list)
	if len(list.Extensions) != 0 {
		t.Fatalf("a probe stored something: %+v", list)
	}

	// Create: plan lists hosts, actions and secrets; the secret warning shows.
	var create planOut
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &create)
	if got := changeTypes(create); len(got) != 1 || got[0] != "extension.add" {
		t.Fatalf("create changes: %v", got)
	}
	if len(create.Plan.Warnings) != 1 || create.Plan.Warnings[0].Code != "extension.secretMissing" {
		t.Fatalf("warnings: %+v", create.Plan.Warnings)
	}
	var after struct {
		Hosts   []string `json:"hosts"`
		Secrets []string `json:"secrets"`
		Actions []struct {
			ID    string           `json:"id"`
			Steps []map[string]any `json:"steps"`
		} `json:"actions"`
	}
	json.Unmarshal(create.Plan.Changes[0].After, &after)
	if len(after.Hosts) != 1 || after.Hosts[0] != "plug.lan" || len(after.Secrets) != 1 || len(after.Actions) != 1 || after.Actions[0].Steps[0]["host"] != "plug.lan" {
		t.Fatalf("create preview: %+v", after)
	}
	e.json(t, "POST", "/api/v1/plans/"+create.Plan.ID+"/apply", "", nil, 200, nil)

	// The secret is set through a plan; the value is not in the preview.
	var sec planOut
	e.json(t, "POST", base+"/soundbar-plug/secrets/token/plan", `{"value":"hunter2-secret"}`, nil, 200, &sec)
	if raw, _ := json.Marshal(sec); strings.Contains(string(raw), "hunter2") {
		t.Fatalf("the secret value is in the plan: %s", raw)
	}
	e.json(t, "POST", "/api/v1/plans/"+sec.Plan.ID+"/apply", "", nil, 200, nil)
	noSecretInLog(t, e, "hunter2-secret")
	var one map[string]any
	resp, b := e.do(t, "GET", base+"/soundbar-plug", "", nil)
	if resp.StatusCode != 200 || strings.Contains(string(b), "hunter2") {
		t.Fatalf("get: %d %s", resp.StatusCode, b)
	}
	json.Unmarshal(b, &one)
	if sc := one["secrets"].([]any)[0].(map[string]any); sc["set"] != true {
		t.Fatalf("secret not marked set: %v", one["secrets"])
	}

	// The probe now has the secret (same hosts) and shows the values.
	e.json(t, "POST", base+"/dry-run", manifestBody(plugManifest), nil, 200, &probe)
	if !probe.Sources[0].Reachable || probe.Sources[0].Fields["watts"] != 12.5 {
		t.Fatalf("probe: %+v", probe.Sources)
	}

	// The card shows in the Extensions list, with its action routed to the
	// capability, as a preview that runs nothing.
	var cards struct {
		Extensions []struct {
			ID          string `json:"id"`
			Declarative bool   `json:"declarative"`
			Paused      bool   `json:"paused"`
			Columns     int    `json:"columns"`
			Widgets     []struct {
				Type     string `json:"type"`
				ActionID string `json:"actionId"`
			} `json:"widgets"`
		} `json:"extensions"`
	}
	e.json(t, "GET", "/api/v1/extensions", "", nil, 200, &cards)
	var found bool
	for _, c := range cards.Extensions {
		if c.ID == "soundbar-plug" {
			found = c.Declarative && !c.Paused && len(c.Widgets) > 0
		}
	}
	if !found {
		t.Fatalf("declarative card missing: %+v", cards)
	}
	before := len(lan.seen())
	var press planOut
	e.json(t, "POST", "/api/v1/extensions/soundbar-plug/actions/off/plan", "", nil, 200, &press)
	if got := changeTypes(press); len(got) != 1 || got[0] != "extension.http" {
		t.Fatalf("action plan: %v", got)
	}
	for _, r := range lan.seen()[before:] {
		if strings.HasPrefix(r, "POST") {
			t.Fatalf("previewing the action sent it: %v", lan.seen())
		}
	}
	e.json(t, "POST", "/api/v1/plans/"+press.Plan.ID+"/apply", "", nil, 200, nil)
	if got := lan.seen(); got[len(got)-1] != "POST /off" {
		t.Fatalf("the confirmed action was not sent: %v", got)
	}

	// Change: a new host and a new action show as a diff that widens reach.
	changed := strings.Replace(plugManifest, `"hosts":["plug.lan"]`, `"hosts":["plug.lan","other.lan"]`, 1)
	changed = strings.Replace(changed, `"actions":[`, `"actions":[{"id":"on","title":"Switch on","steps":[{"http":{"method":"POST","url":"http://other.lan/on"}}]},`, 1)
	var change planOut
	e.json(t, "POST", base+"/plan", manifestBody(changed), nil, 200, &change)
	if got := changeTypes(change); len(got) != 2 || got[0] != "extension.change" || got[1] != "extension.reach" {
		t.Fatalf("change plan: %v", got)
	}
	var reach struct {
		Hosts   []string `json:"hosts"`
		Actions []string `json:"actions"`
	}
	json.Unmarshal(change.Plan.Changes[1].After, &reach)
	if len(reach.Hosts) != 1 || reach.Hosts[0] != "other.lan" || len(reach.Actions) != 1 || reach.Actions[0] != "on" {
		t.Fatalf("reach: %+v", reach)
	}
	// A probe of a widened manifest does not send the stored secret anywhere new.
	n := len(lan.seen())
	e.json(t, "POST", base+"/dry-run", manifestBody(changed), nil, 200, &probe)
	if probe.Sources[0].Reachable {
		t.Fatalf("a probe of a widened manifest used a stored secret: %+v", probe.Sources)
	}
	if len(lan.seen()) != n {
		t.Fatalf("the probe reached the device without its secret: %v", lan.seen()[n:])
	}
	e.json(t, "POST", "/api/v1/plans/"+change.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "GET", base+"/soundbar-plug", "", nil, 200, &one)
	if one["revision"].(float64) != 2 {
		t.Fatalf("revision: %v", one["revision"])
	}

	// A plan that went stale (the extension changed after the preview) is refused.
	var stale planOut
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &stale)
	var other planOut
	e.json(t, "POST", base+"/plan", manifestBody(strings.Replace(plugManifest, "Soundbar plug", "Soundbar", 1)), nil, 200, &other)
	e.json(t, "POST", "/api/v1/plans/"+other.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", "/api/v1/plans/"+stale.Plan.ID+"/apply", "", nil, 409, nil)

	// Pause, and remove.
	var pause planOut
	e.json(t, "POST", base+"/soundbar-plug/enabled/plan", `{"enabled":false}`, nil, 200, &pause)
	e.json(t, "POST", "/api/v1/plans/"+pause.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "GET", "/api/v1/extensions", "", nil, 200, &cards)
	for _, c := range cards.Extensions {
		if c.ID == "soundbar-plug" && !c.Paused {
			t.Fatalf("the card is not paused: %+v", c)
		}
	}
	e.json(t, "POST", "/api/v1/extensions/soundbar-plug/actions/off/plan", "", nil, 409, nil)
	var rm planOut
	e.json(t, "POST", base+"/soundbar-plug/remove/plan", "", nil, 200, &rm)
	if got := changeTypes(rm); len(got) != 1 || got[0] != "extension.remove" {
		t.Fatalf("remove plan: %v", got)
	}
	e.json(t, "POST", "/api/v1/plans/"+rm.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "GET", base, "", nil, 200, &list)
	if len(list.Extensions) != 0 {
		t.Fatalf("not removed: %+v", list)
	}
	e.json(t, "POST", "/api/v1/extensions/soundbar-plug/actions/off/plan", "", nil, 404, nil)
}

func TestDeclExt_InvalidManifestIsRefusedWithIssues(t *testing.T) {
	e := newEnv(t)
	resp, b := e.do(t, "POST", "/api/v1/declarative-extensions/plan", manifestBody(`{"manifest":1,"id":"x","name":"x","hosts":["127.0.0.1"]}`), nil)
	if resp.StatusCode != 422 || errorCode(b) != "invalid_extension" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	resp, _ = e.do(t, "POST", "/api/v1/declarative-extensions/plan", `{"nope":1}`, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("missing manifest: %d", resp.StatusCode)
	}
}

func TestDeclExt_WebhookSecretIsShownOnce(t *testing.T) {
	e := newEnv(t)
	const base = "/api/v1/declarative-extensions"
	const m = `{"manifest":1,"id":"door-bell","name":"Doorbell","hosts":["bell.lan"],"webhook":{"event":"rang","params":["who"]}}`
	var p planOut
	e.json(t, "POST", base+"/plan", manifestBody(m), nil, 200, &p)
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", base+"/door-bell/webhook/plan", "", nil, 200, &p)
	var res struct {
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, &res)
	if !strings.HasPrefix(res.Data.Path, "/api/v1/hooks/door-bell/") || len(res.Data.Path) < 60 {
		t.Fatalf("path: %q", res.Data.Path)
	}
	secret := strings.TrimPrefix(res.Data.Path, "/api/v1/hooks/door-bell/")
	// The URL works...
	resp, b := hook(t, e, res.Data.Path, `{"who":"Anna"}`, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") })
	if resp.StatusCode >= 300 {
		t.Fatalf("hook: %d %s", resp.StatusCode, b)
	}
	// ...and nothing readable shows it again: not the view, not the change log.
	_, b = e.do(t, "GET", base+"/door-bell", "", nil)
	if strings.Contains(string(b), secret) {
		t.Fatalf("the view repeats the secret: %s", b)
	}
	noSecretInLog(t, e, secret)
}

func TestDeclExt_AssistantTokensCannotReachTheRoutes(t *testing.T) {
	e := newEnv(t)
	for _, kind := range []string{"mcp", "agent"} {
		secret, _ := newKindToken(t, e, kind, "")
		for _, c := range []struct{ method, path, body string }{
			{"GET", "/api/v1/declarative-extensions", ""},
			{"POST", "/api/v1/declarative-extensions/plan", manifestBody(plugManifest)},
			{"POST", "/api/v1/declarative-extensions/dry-run", manifestBody(plugManifest)},
			{"POST", "/api/v1/declarative-extensions/x/remove/plan", ""},
		} {
			resp, b := e.do(t, c.method, c.path, c.body, bearer(secret))
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s %s %s: %d %s", kind, c.method, c.path, resp.StatusCode, b)
			}
		}
	}
}

func noSecretInLog(t *testing.T, e *env, secret string) {
	t.Helper()
	rows, err := e.store.Changes(context.Background(), 200)
	if err != nil || len(rows) == 0 {
		t.Fatalf("change log: %d rows, %v", len(rows), err)
	}
	for _, r := range rows {
		if strings.Contains(r.Summary, secret) || strings.Contains(string(r.Detail), secret) {
			t.Fatalf("the change log holds a secret: %s", r.Summary)
		}
	}
}

// QA R1: a secret value the store would refuse (here a C1 control character)
// must be refused when the plan is made, not only after the person confirmed.
func TestDeclExt_SecretPlanRefusesControlCharactersUpFront(t *testing.T) {
	e := newEnv(t)
	const base = "/api/v1/declarative-extensions"
	var p planOut
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &p)
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", base+"/soundbar-plug/secrets/token/plan", `{"value":"abc\u0085def"}`, nil, 422, nil)
	e.json(t, "POST", base+"/soundbar-plug/secrets/token/plan", `{"value":"abc\u007fdef"}`, nil, 422, nil)
}

// Pausing a paused extension (or resuming a running one) is not a change, so
// it gets no plan.
func TestDeclExt_EnabledPlanRefusesTheStateItAlreadyHas(t *testing.T) {
	e := newEnv(t)
	const base = "/api/v1/declarative-extensions"
	var p planOut
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &p)
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", base+"/soundbar-plug/enabled/plan", `{"enabled":true}`, nil, 409, nil)
	var pause planOut
	e.json(t, "POST", base+"/soundbar-plug/enabled/plan", `{"enabled":false}`, nil, 200, &pause)
	e.json(t, "POST", "/api/v1/plans/"+pause.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", base+"/soundbar-plug/enabled/plan", `{"enabled":false}`, nil, 409, nil)
}
