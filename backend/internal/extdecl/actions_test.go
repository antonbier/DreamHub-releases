package extdecl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extnet"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

const secretValue = "s3cr3t-T0KEN-value"

// lan is a fake LAN device that records every request it receives.
type lan struct {
	mu     sync.Mutex
	reqs   []seen
	status map[string]int // path -> status (default 200)
	srv    *httptest.Server
}

type seen struct{ Method, Path, Query, Token, Body string }

func newLAN(t *testing.T) *lan {
	d := &lan{status: map[string]int{}}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.reqs = append(d.reqs, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Token"), string(b)})
		st := d.status[r.URL.Path]
		d.mu.Unlock()
		if st == 0 {
			st = 200
		}
		w.WriteHeader(st)
		// A device that echoes what it got: the value must never be copied
		// into logs or errors from here.
		fmt.Fprint(w, "echo "+r.Header.Get("X-Token")+string(b))
	}))
	t.Cleanup(d.srv.Close)
	return d
}

func (d *lan) seen() []seen { d.mu.Lock(); defer d.mu.Unlock(); return append([]seen(nil), d.reqs...) }

type actRig struct {
	*rig
	act    *Actions
	plans  *plan.Service
	lan    *lan
	user   store.User
	sleeps []time.Duration
	notes  []map[string]any
	wols   []string
}

const restartJSON = `{
  "manifest": 1, "id": "soundbar-plug", "name": "Soundbar plug", "hosts": ["plug.lan", "evil.lan"],
  "secrets": ["token"],
  "actions": [
    {"id": "restart", "title": "Restart", "safeToAutomate": true, "steps": [
      {"http": {"method": "POST", "url": "http://plug.lan/rpc/off?id=0", "headers": {"X-Token": "{secret:token}"}, "body": "{\"auth\":\"{secret:token}\"}"}},
      {"wait": 10},
      {"wol": {"mac": "AA:BB:CC:DD:EE:FF"}},
      {"http": {"url": "http://plug.lan/rpc/on?id=0", "headers": {"X-Token": "{secret:token}"}}},
      {"notify": "Soundbar restarted"}
    ]},
    {"id": "reboot", "title": "Reboot", "permission": "system", "steps": [
      {"http": {"url": "http://plug.lan/rpc/reboot"}}
    ]},
    {"id": "bad", "title": "Bad", "steps": [
      {"http": {"url": "http://evil.lan/x"}}
    ]}
  ]
}`

func newActRig(t *testing.T) *actRig {
	t.Helper()
	svc, u := newService(t)
	clk := &clock{t: time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)}
	d := newLAN(t)
	addr := d.srv.Listener.Addr().String()
	g := &extnet.Guard{
		Resolver: resolver{"plug.lan": "192.168.1.40", "evil.lan": "127.0.0.1"},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var nd net.Dialer
			return nd.DialContext(ctx, network, addr)
		},
		Now: clk.now, RatePerMinute: 1000,
	}
	caps := capability.NewRegistry()
	svc.Catalog = caps
	plans := plan.NewService(svc.Store, clk.now)
	r := &actRig{rig: &rig{svc: svc, caps: caps, clk: clk, ctx: context.Background()}, plans: plans, lan: d, user: u}
	r.act = &Actions{
		Service: svc, Guard: g, Catalog: caps, Plans: plans,
		Sleep:   func(_ context.Context, d time.Duration) error { r.sleeps = append(r.sleeps, d); return nil },
		Publish: func(_ context.Context, key string, p any) { r.notes = append(r.notes, p.(map[string]any)) },
		WOL: func(_ context.Context, mac net.HardwareAddr, _ netip.Addr) error {
			r.wols = append(r.wols, mac.String())
			return nil
		},
	}
	if _, err := svc.Create(r.ctx, u, adminPerms(), []byte(restartJSON)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSecret(r.ctx, u, adminPerms(), "soundbar-plug", "token", secretValue); err != nil {
		t.Fatal(err)
	}
	r.act.Sync(r.ctx)
	return r
}

func (r *actRig) caller(p ...perm.Perm) capability.Caller {
	set := perm.Set{}
	for _, x := range p {
		set[x] = true
	}
	return capability.Caller{User: r.user, Perms: set, Key: "test"}
}

func (r *actRig) plan(t *testing.T, id string, c capability.Caller) plan.Plan {
	t.Helper()
	pl, err := r.caps.Plan(r.ctx, c, id, []byte(`{}`))
	if err != nil {
		t.Fatalf("plan %s: %v", id, err)
	}
	return pl
}

func (r *actRig) changeLog(t *testing.T) string {
	t.Helper()
	cs, err := r.svc.Store.Changes(r.ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, c := range cs {
		sb.WriteString(c.Action + " | " + c.Summary + " | " + string(c.Detail) + "\n")
	}
	return sb.String()
}

func TestActions_IDsPermissionsAndSafeToAutomate(t *testing.T) {
	r := newActRig(t)
	e, ok := r.caps.Get("ext.soundbar_plug.restart")
	if !ok || e.Kind != capability.Plan || e.Perm != perm.Control || !e.SafeToAutomate {
		t.Fatalf("restart: %+v %v", e, ok)
	}
	if e, _ := r.caps.Get("ext.soundbar_plug.reboot"); e.Perm != perm.System || e.SafeToAutomate {
		t.Errorf("reboot: %+v", e)
	}
	if ActionID("soundbar-plug", "restart") != "ext.soundbar_plug.restart" {
		t.Error("id mapping")
	}
	// the permission is checked by the catalog
	if _, err := r.caps.Plan(r.ctx, r.caller(perm.Control), "ext.soundbar_plug.reboot", []byte(`{}`)); err == nil {
		t.Error("control may not plan a system action")
	}
	if _, err := r.caps.Plan(r.ctx, r.caller(perm.Watch), "ext.soundbar_plug.restart", []byte(`{}`)); err == nil {
		t.Error("watch may not plan a control action")
	}
}

func TestActions_PlanSendsNothingAndMasksSecrets(t *testing.T) {
	r := newActRig(t)
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	if n := len(r.lan.seen()); n != 0 {
		t.Fatalf("a plan sent %d request(s)", n)
	}
	if len(r.sleeps)+len(r.wols)+len(r.notes) != 0 {
		t.Error("a plan waited, woke or notified")
	}
	if len(pl.Changes) != 5 {
		t.Fatalf("changes = %d, want one per step", len(pl.Changes))
	}
	b, _ := json.Marshal(pl)
	out := string(b)
	for _, want := range []string{`"method":"POST"`, `"host":"plug.lan"`, `"path":"/rpc/off?id=0"`, `"extension.wait"`, `AA:BB:CC:DD:EE:FF`, "Soundbar restarted"} {
		if !strings.Contains(strings.ReplaceAll(out, `\u0026`, "&"), want) && !strings.Contains(out, strings.ToLower(want)) {
			t.Errorf("preview lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, secretValue) || strings.Contains(out, "{secret:") {
		t.Errorf("secret reference or value in the preview:\n%s", out)
	}
	if !strings.Contains(out, "•••(token)") {
		t.Errorf("masked marker missing:\n%s", out)
	}
	if len(pl.Warnings) != 0 {
		t.Errorf("warnings: %+v", pl.Warnings)
	}
	if strings.Contains(r.changeLog(t), "extension.action") {
		t.Error("planning wrote a run to the change log")
	}
}

func TestActions_ApplyRunsStepsThroughTheGuardAndLogs(t *testing.T) {
	r := newActRig(t)
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	if _, err := r.plans.Apply(r.ctx, r.user, pl.ID); err != nil {
		t.Fatal(err)
	}
	got := r.lan.seen()
	if len(got) != 2 || got[0].Method != "POST" || got[0].Path != "/rpc/off" || got[0].Query != "id=0" ||
		got[0].Token != secretValue || !strings.Contains(got[0].Body, secretValue) || got[1].Path != "/rpc/on" || got[1].Token != secretValue {
		t.Fatalf("device saw %+v", got)
	}
	if len(r.sleeps) != 1 || r.sleeps[0] != 10*time.Second || len(r.wols) != 1 || r.wols[0] != "aa:bb:cc:dd:ee:ff" {
		t.Errorf("wait/wol: %v %v", r.sleeps, r.wols)
	}
	if len(r.notes) != 1 || r.notes[0]["text"] != "Soundbar restarted" || r.notes[0]["extension"] != "soundbar-plug" {
		t.Errorf("notify: %+v", r.notes)
	}
	log := r.changeLog(t)
	if !strings.Contains(log, "extension.action.run") || !strings.Contains(log, `"extension":"soundbar-plug"`) ||
		!strings.Contains(log, `"host":"plug.lan"`) || !strings.Contains(log, `"result":"ok"`) {
		t.Errorf("change log:\n%s", log)
	}
	if strings.Contains(log, secretValue) {
		t.Errorf("secret value in the change log:\n%s", log)
	}
	// single use
	if _, err := r.plans.Apply(r.ctx, r.user, pl.ID); !errors.Is(err, plan.ErrNotFound) {
		t.Errorf("second apply: %v", err)
	}
}

func TestActions_MissingSecretSendsNothing(t *testing.T) {
	r := newActRig(t)
	if err := r.svc.ClearSecret(r.ctx, r.user, adminPerms(), "soundbar-plug", "token"); err != nil {
		t.Fatal(err)
	}
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	if len(pl.Warnings) != 1 || pl.Warnings[0].Code != "extension.secretMissing" {
		t.Fatalf("warnings: %+v", pl.Warnings)
	}
	_, err := r.plans.Apply(r.ctx, r.user, pl.ID)
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeActionSecret {
		t.Fatalf("apply: %v", err)
	}
	if len(r.lan.seen())+len(r.sleeps)+len(r.wols)+len(r.notes) != 0 {
		t.Error("something ran although a secret was missing")
	}
	if log := r.changeLog(t); !strings.Contains(log, "extension.action.failed") || !strings.Contains(log, "secret_missing") {
		t.Errorf("no failed-run entry:\n%s", log)
	}
}

func TestActions_FailureStopsAndLeaksNothing(t *testing.T) {
	r := newActRig(t)
	r.lan.status["/rpc/off"] = 503
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	_, err := r.plans.Apply(r.ctx, r.user, pl.ID)
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeActionFailed {
		t.Fatalf("apply: %v", err)
	}
	if len(r.lan.seen()) != 1 || len(r.sleeps) != 0 || len(r.notes) != 0 {
		t.Errorf("later steps ran after a failure: %v %v %v", r.lan.seen(), r.sleeps, r.notes)
	}
	text := err.Error() + f.Message + fmt.Sprint(f.Details) + r.changeLog(t)
	if strings.Contains(text, secretValue) || strings.Contains(text, "plug.lan/rpc") {
		t.Errorf("secret or url in error/log:\n%s", text)
	}
	if log := r.changeLog(t); !strings.Contains(log, "extension.action.failed") || !strings.Contains(log, `"host":"plug.lan"`) || !strings.Contains(log, "http_status") {
		t.Errorf("failed entry:\n%s", log)
	}
}

func TestActions_ForbiddenAddressIsRefusedByTheGuard(t *testing.T) {
	r := newActRig(t)
	pl := r.plan(t, "ext.soundbar_plug.bad", r.caller(perm.Control))
	_, err := r.plans.Apply(r.ctx, r.user, pl.ID)
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeActionFailed || fmt.Sprint(f.Details) != "map[code:address_forbidden step:1]" {
		t.Fatalf("apply: %v (%+v)", err, f)
	}
	if n := len(r.lan.seen()); n != 0 {
		t.Errorf("request reached the device: %d", n)
	}
}

func TestActions_LiteralSecretValueIsScrubbed(t *testing.T) {
	r := newActRig(t)
	// A manifest author pasted the value itself into a body.
	m := strings.Replace(restartJSON, `"url": "http://plug.lan/rpc/reboot"`, `"url": "http://plug.lan/rpc/reboot", "method": "POST", "body": "key=`+secretValue+`"`, 1)
	if _, err := r.svc.Update(r.ctx, r.user, adminPerms(), "soundbar-plug", []byte(m)); err != nil {
		t.Fatal(err)
	}
	r.act.Sync(r.ctx)
	pl := r.plan(t, "ext.soundbar_plug.reboot", r.caller(perm.System))
	b, _ := json.Marshal(pl)
	if strings.Contains(string(b), secretValue) {
		t.Errorf("literal value in the preview: %s", b)
	}
	if _, err := r.plans.Apply(r.ctx, r.user, pl.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.changeLog(t), secretValue) {
		t.Error("literal value in the change log")
	}
}

func TestActions_StalePausedAndGone(t *testing.T) {
	r := newActRig(t)
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	m := strings.Replace(restartJSON, `"title": "Restart"`, `"title": "Restart it"`, 1)
	if _, err := r.svc.Update(r.ctx, r.user, adminPerms(), "soundbar-plug", []byte(m)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.plans.Apply(r.ctx, r.user, pl.ID); !errors.Is(err, plan.ErrStale) {
		t.Errorf("manifest changed after the preview: %v", err)
	}
	if len(r.lan.seen()) != 0 {
		t.Error("stale plan sent requests")
	}

	pl = r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	if err := r.svc.SetEnabled(r.ctx, r.user, adminPerms(), "soundbar-plug", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.plans.Apply(r.ctx, r.user, pl.ID); !errors.Is(err, plan.ErrStale) {
		t.Errorf("paused after the preview: %v", err)
	}
	if _, err := r.caps.Plan(r.ctx, r.caller(perm.Control), "ext.soundbar_plug.restart", []byte(`{}`)); err == nil {
		t.Error("planned an action of a paused extension")
	}

	if err := r.svc.Delete(r.ctx, r.user, adminPerms(), "soundbar-plug"); err != nil {
		t.Fatal(err)
	}
	r.act.Sync(r.ctx)
	if _, ok := r.caps.Get("ext.soundbar_plug.restart"); ok {
		t.Error("action capability outlived its extension")
	}
	if len(r.lan.seen()) != 0 {
		t.Error("requests sent")
	}
}

func TestActions_SyncIsStableAndFollowsTheManifest(t *testing.T) {
	r := newActRig(t)
	e1, _ := r.caps.Get("ext.soundbar_plug.restart")
	r.act.Sync(r.ctx)
	e2, _ := r.caps.Get("ext.soundbar_plug.restart")
	if e1.Title != e2.Title {
		t.Error("entry changed without a manifest change")
	}
	m := strings.Replace(restartJSON, `"safeToAutomate": true`, `"safeToAutomate": false`, 1)
	if _, err := r.svc.Update(r.ctx, r.user, adminPerms(), "soundbar-plug", []byte(m)); err != nil {
		t.Fatal(err)
	}
	r.act.Sync(r.ctx)
	if e, _ := r.caps.Get("ext.soundbar_plug.restart"); e.SafeToAutomate {
		t.Error("safeToAutomate not updated")
	}
}

func TestActions_WithoutSenderWOLFailsCleanly(t *testing.T) {
	r := newActRig(t)
	r.act.WOL = nil
	pl := r.plan(t, "ext.soundbar_plug.restart", r.caller(perm.Control))
	_, err := r.plans.Apply(r.ctx, r.user, pl.ID)
	var f *plan.Failure
	if !errors.As(err, &f) || !strings.Contains(fmt.Sprint(f.Details), CodeWOLUnavailable) {
		t.Fatalf("apply: %v", err)
	}
}

func TestValidate_ActionAndEventIDsDoNotCollide(t *testing.T) {
	raw := `{"manifest":1,"id":"x-ext","name":"X","hosts":["plug.lan"],
	 "sources":[{"id":"s","http":{"url":"http://plug.lan/a"},"every":30,"pick":{"on":"$.on"}}],
	 "events":[{"id":"restart","when":{"source":"s","field":"on","becomes":true}}],
	 "actions":[{"id":"restart","title":"R","steps":[{"wait":1}]}]}`
	if _, _, err := (&Service{}).check([]byte(raw)); err == nil {
		t.Fatal("an action and an event with one id were accepted")
	}
}
