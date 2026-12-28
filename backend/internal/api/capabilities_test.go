package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hubs"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func (e *env) caller(u store.User, sensitive bool) capability.Caller {
	return capability.Caller{Key: "test", User: u, Perms: perm.For(u), Sensitive: sensitive}
}

func (e *env) call(t *testing.T, c capability.Caller, id, in string) capability.Result {
	t.Helper()
	res, err := e.app.Capabilities.Call(context.Background(), c, id, []byte(in))
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return res
}

// The golden file lists what the catalog offers and who may use it, so a
// change shows up in review (CAPABILITIES_PLAN.md, "Tests"). UPDATE_GOLDEN=1
// rewrites it.
func TestCapabilityCatalogGolden(t *testing.T) {
	e := newEnv(t)
	type row struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		Hub       string `json:"hub"`
		Perm      string `json:"perm"`
		Sensitive bool   `json:"sensitive,omitempty"`
	}
	var rows []row
	for _, c := range e.app.Capabilities.List() {
		rows = append(rows, row{c.ID, string(c.Kind), c.Hub, string(c.Perm), c.Sensitive})
	}
	got, _ := json.MarshalIndent(rows, "", "  ")
	got = append(got, '\n')
	const path = "testdata/capabilities.golden.json"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("catalog differs from %s (UPDATE_GOLDEN=1 to accept):\n%s", path, got)
	}
}

func TestCapabilityReadsAgainstMock(t *testing.T) {
	e := newEnv(t)
	admin := e.caller(e.app.User, true)
	for _, id := range []string{"disk.free", "timers.list", "timers.next", "timers.conflicts", "series.list", "hub.status", "settings.read", "library.requests", "library.continue"} {
		res := e.call(t, admin, id, "")
		t.Logf("%s: %d rows, data=%v", id, len(res.Rows), res.Data)
	}
	if res := e.call(t, admin, "disk.free", ""); len(res.Rows) == 0 {
		t.Error("disk.free: no disks from the mock")
	}
	if res := e.call(t, admin, "timers.list", ""); len(res.Rows) == 0 {
		t.Error("timers.list: no timers from the mock")
	}
	if res := e.call(t, admin, "timers.next", ""); res.Data == nil {
		t.Error("timers.next: nothing, but the mock has timers")
	}
	if res := e.call(t, admin, "series.list", ""); len(res.Rows) == 0 {
		t.Error("series.list: no series from the mock")
	}
	if res := e.call(t, admin, "guide.search", `{"q":"tagesschau"}`); res.Rows == nil && res.Data == nil {
		t.Log("guide.search: empty (fine, depends on the mock EPG)")
	}
	// recordings.* need the recording index of the mock box's file system.
	e.call(t, admin, "recordings.search", `{"q":""}`)
	e.call(t, admin, "recordings.continue", "")
	e.call(t, admin, "library.search", `{"q":"matrix"}`)
	e.call(t, admin, "guide.similar", `{"ref":"1:0:19:283D:3FB:1:C00000:0:0:0:","event":1}`)
}

func TestCapabilityInputIsStrict(t *testing.T) {
	e := newEnv(t)
	admin := e.caller(e.app.User, true)
	for id, in := range map[string]string{
		"timers.list":       `{"x":1}`,
		"guide.search":      `{}`,
		"guide.similar":     `{"ref":"a","event":0}`,
		"recordings.search": `{"q":"` + string(make([]byte, 0)) + `","extra":true}`,
	} {
		_, err := e.app.Capabilities.Call(context.Background(), admin, id, []byte(in))
		var ce *capability.Error
		if !asCapError(err, &ce) || ce.Code != capability.CodeInvalid {
			t.Errorf("%s %s: want invalid_input, got %v", id, in, err)
		}
	}
	if _, err := e.app.Capabilities.Call(context.Background(), admin, "guide.search", []byte(`{"q":"ab"}`)); err == nil {
		t.Error("a two-letter guide search must be refused")
	}
}

func asCapError(err error, out **capability.Error) bool {
	ce, ok := err.(*capability.Error)
	*out = ce
	return ok
}

func TestCapabilityPermissionsAndSensitive(t *testing.T) {
	e := newEnv(t)
	viewer := store.User{ID: 999, Role: store.RoleUser}
	c := e.caller(viewer, false)
	e.call(t, c, "timers.list", "")
	for _, id := range []string{"recordings.continue", "settings.read"} {
		if _, err := e.app.Capabilities.Call(context.Background(), c, id, nil); err == nil {
			t.Errorf("%s: a caller without the sensitive opt-in got an answer", id)
		}
	}
	// A profile without the permission gets nothing, whatever the opt-in.
	none := capability.Caller{Key: "n", Sensitive: true}
	for _, ent := range e.app.Capabilities.List() {
		if _, err := e.app.Capabilities.Call(context.Background(), none, ent.ID, nil); err == nil {
			t.Errorf("%s answered a caller without permissions", ent.ID)
		}
	}
}

func TestSettingsReadHasNoSecrets(t *testing.T) {
	e := newEnv(t)
	if resp, body := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"sekrit-key-123456"}}`, nil); resp.StatusCode >= 300 {
		t.Skipf("could not set a secret: %s", body)
	}
	res := e.call(t, e.caller(e.app.User, true), "settings.read", "")
	b, _ := json.Marshal(res)
	if len(res.Rows) == 0 {
		t.Fatal("no settings")
	}
	if strings.Contains(string(b), "ekrit-key") {
		t.Errorf("settings.read leaked a secret: %s", b)
	}
}

// Events published on the bus reach capability subscribers under their
// stable catalog id (K3).
func TestEventCapabilityFedFromBus(t *testing.T) {
	e := newEnv(t)
	ch := make(chan capability.Occurrence, 1)
	cancel, err := e.app.Capabilities.Subscribe("recording.finished", func(o capability.Occurrence) { ch <- o })
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go hubs.FeedCapabilities(ctx, e.app.Events, e.app.Capabilities)
	deadline := time.After(3 * time.Second)
	for {
		e.app.Events.Publish(ctx, "recording.finished", map[string]any{"name": "Tatort", "service": "Das Erste"})
		select {
		case o := <-ch:
			if o.ID != "recording.finished" || o.Params["name"] != "Tatort" {
				t.Fatalf("event = %+v", o)
			}
			return
		case <-time.After(50 * time.Millisecond): // the feeder may not have subscribed yet
		case <-deadline:
			t.Fatal("event never arrived")
		}
	}
}

// Plan capabilities return a pending plan and nothing else: the mock box is
// unchanged until a person applies the plan through the REST route.
func TestPlanCapabilitiesPreviewWithoutApplying(t *testing.T) {
	e := newEnv(t)
	admin := e.caller(e.app.User, true)
	ctx := context.Background()
	timerCount := func() int { return len(e.call(t, admin, "timers.list", "").Rows) }
	recCount := func() int { return len(e.call(t, admin, "recordings.search", "").Rows) }
	timers, recs := timerCount(), recCount()
	if timers == 0 || recs == 0 {
		t.Fatalf("the mock should have timers (%d) and recordings (%d)", timers, recs)
	}

	begin := time.Now().Add(3 * time.Hour).Unix()
	create := fmt.Sprintf(`{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","serviceName":"Das Erste HD","name":"Plan test","begin":%d,"end":%d}`, begin, begin+1800)
	pl, err := e.app.Capabilities.Plan(ctx, admin, "timer.create", []byte(create))
	if err != nil {
		t.Fatal(err)
	}
	if pl.ID == "" || pl.Action != "timer.create" || len(pl.Changes) != 1 || pl.Changes[0].Type != "timer.create" {
		t.Errorf("plan = %+v", pl)
	}
	if n := timerCount(); n != timers {
		t.Errorf("a plan capability changed the timers: %d -> %d", timers, n)
	}

	first := e.call(t, admin, "timers.list", "").Rows[0].(map[string]any)
	ref := fmt.Sprintf(`{"serviceReference":%q,"begin":%d,"end":%d`, first["serviceReference"], int64(first["begin"].(float64)), int64(first["end"].(float64)))
	del, err := e.app.Capabilities.Plan(ctx, admin, "timer.delete", []byte(ref+`}`))
	if err != nil || del.Action != "timer.delete" {
		t.Fatalf("timer.delete: %+v, %v", del, err)
	}
	if first["disabled"] != true {
		off, err := e.app.Capabilities.Plan(ctx, admin, "timer.set_enabled", []byte(ref+`,"enabled":false}`))
		if err == nil && off.Action != "timer.disable" {
			t.Errorf("timer.set_enabled = %+v", off)
		}
		if err != nil {
			t.Logf("timer.set_enabled: %v (a running mock timer cannot be disabled)", err)
		}
	}
	if n := timerCount(); n != timers {
		t.Errorf("planning changed the timers: %d -> %d", timers, n)
	}

	path := e.call(t, admin, "recordings.search", "").Rows[0].(map[string]any)["path"].(string)
	trash, err := e.app.Capabilities.Plan(ctx, admin, "recordings.trash", []byte(fmt.Sprintf(`{"paths":[%q]}`, path)))
	if err != nil || trash.Action != "media.trash" || len(trash.Changes) != 1 {
		t.Fatalf("recordings.trash: %+v, %v", trash, err)
	}
	if n := recCount(); n != recs {
		t.Errorf("planning moved recordings: %d -> %d", recs, n)
	}

	// The plan is a normal pending plan: the owner applies it in DreamHub.
	if resp, body := e.do(t, "POST", "/api/v1/plans/"+del.ID+"/apply", "", nil); resp.StatusCode >= 300 {
		t.Fatalf("apply: %d %s", resp.StatusCode, body)
	}
	if n := timerCount(); n != timers-1 {
		t.Errorf("after apply: %d timers, want %d", n, timers-1)
	}
}

func TestPlanCapabilitiesRefuseWhatTheyShould(t *testing.T) {
	e := newEnv(t)
	admin := e.caller(e.app.User, true)
	ctx := context.Background()
	wantCode := func(c capability.Caller, id, in, code string) {
		t.Helper()
		_, err := e.app.Capabilities.Plan(ctx, c, id, []byte(in))
		var ce *capability.Error
		if !asCapError(err, &ce) || ce.Code != code {
			t.Errorf("%s %s: want %s, got %v", id, in, code, err)
		}
	}
	wantCode(admin, "timer.create", `{"name":"x"}`, capability.CodeInvalid)
	wantCode(admin, "timer.create", `{"serviceReference":"a","name":"x","begin":1,"end":2,"extra":1}`, capability.CodeInvalid)
	wantCode(admin, "timer.create", `{"serviceReference":"a","name":"x","begin":1,"end":2}`, capability.CodeInvalid) // in the past
	wantCode(admin, "timer.delete", `{"serviceReference":"1:0:1:0:0:0:0:0:0:0:","begin":5,"end":9}`, capability.CodeConflict)
	wantCode(admin, "recordings.trash", `{"paths":[]}`, capability.CodeInvalid)
	if _, err := e.app.Capabilities.Plan(ctx, admin, "recordings.trash", []byte(`{"paths":["/etc/passwd"]}`)); err == nil {
		t.Error("a path outside the recording folders was planned")
	}
	wantCode(admin, "timers.list", ``, capability.CodeNotCallable)
	wantCode(capability.Caller{Key: "n", Sensitive: true}, "timer.delete", `{"serviceReference":"a","begin":1,"end":2}`, capability.CodeForbidden)
	// A plain profile may plan timers but not touch recordings.
	user := e.caller(store.User{ID: 999, Role: store.RoleUser}, false)
	wantCode(user, "recordings.trash", `{"paths":["/media/hdd/movie/x.ts"]}`, capability.CodeForbidden)
	// Plain read calls refuse plan capabilities.
	if _, err := e.app.Capabilities.Call(ctx, admin, "timer.create", nil); err == nil {
		t.Error("a plan capability ran as a read")
	}
}
