package extdecl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func adminPerms() perm.Set { return perm.Set{perm.ExtensionsManage: true} }

func newService(t *testing.T) (*Service, store.User) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.EnsureDefaultUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st}, u
}

func TestService_Lifecycle(t *testing.T) {
	ctx := context.Background()
	svc, u := newService(t)
	p := adminPerms()

	if _, err := svc.Create(ctx, u, perm.Set{}, []byte(goodManifest)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no permission: %v", err)
	}
	st, err := svc.Create(ctx, u, p, []byte(goodManifest))
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Revision != 1 || st.Manifest.ID != "soundbar-plug" || len(st.SecretsSet) != 0 {
		t.Errorf("unexpected: %+v", st)
	}
	if _, err := svc.Create(ctx, u, p, []byte(goodManifest)); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate id: %v", err)
	}
	if _, err := svc.Create(ctx, u, p, []byte(`{"manifest":1}`)); err == nil {
		t.Error("invalid manifest stored")
	}
	if l, _ := svc.List(ctx, p); len(l) != 1 {
		t.Errorf("list = %d", len(l))
	}

	// pause, resume
	if err := svc.SetEnabled(ctx, u, p, "soundbar-plug", false); err != nil {
		t.Fatal(err)
	}
	if g, _ := svc.Get(ctx, p, "soundbar-plug"); g.Enabled || g.PausedReason == "" {
		t.Errorf("not paused: %+v", g)
	}
	_ = svc.SetEnabled(ctx, u, p, "soundbar-plug", true)

	// update: rename refused; bumps revision; keeps pause state
	if _, err := svc.Update(ctx, u, p, "soundbar-plug", []byte(strings.Replace(goodManifest, `"id": "soundbar-plug"`, `"id": "other-id"`, 1))); !errors.Is(err, ErrIDChanged) {
		t.Errorf("rename: %v", err)
	}
	up, err := svc.Update(ctx, u, p, "soundbar-plug", []byte(strings.Replace(goodManifest, `"Soundbar plug"`, `"Plug"`, 1)))
	if err != nil || up.Revision != 2 || up.Manifest.Name != "Plug" {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := svc.Update(ctx, u, p, "nope", []byte(goodManifest)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}

	// delete
	if err := svc.Delete(ctx, u, p, "soundbar-plug"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, p, "soundbar-plug"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

func TestService_SecretsStayOutOfEverything(t *testing.T) {
	ctx := context.Background()
	svc, u := newService(t)
	p := adminPerms()
	if _, err := svc.Create(ctx, u, p, []byte(goodManifest)); err != nil {
		t.Fatal(err)
	}
	const value = "hunter2-very-secret"
	if err := svc.SetSecret(ctx, u, p, "soundbar-plug", "nope", value); !errors.Is(err, ErrUnknownSecret) {
		t.Errorf("undeclared secret: %v", err)
	}
	for _, bad := range []string{"", "a\nb", strings.Repeat("x", MaxSecretBytes+1)} {
		if err := svc.SetSecret(ctx, u, p, "soundbar-plug", "token", bad); !errors.Is(err, ErrBadSecret) {
			t.Errorf("bad value accepted: %q", bad)
		}
	}
	if err := svc.SetSecret(ctx, u, perm.Set{}, "soundbar-plug", "token", value); !errors.Is(err, ErrForbidden) {
		t.Errorf("no permission: %v", err)
	}
	if err := svc.SetSecret(ctx, u, p, "soundbar-plug", "token", value); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.Get(ctx, p, "soundbar-plug")
	if len(got.SecretsSet) != 1 || got.SecretsSet[0] != "token" {
		t.Errorf("SecretsSet = %v", got.SecretsSet)
	}
	if v, _ := svc.Secret(ctx, "soundbar-plug", "token"); v != value {
		t.Error("core cannot read the value back")
	}
	// the value is in no stored manifest, API-shaped struct or change-log entry
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), value) {
		t.Error("secret value in the stored view")
	}
	changes, _ := svc.Store.Changes(ctx, 50)
	if len(changes) < 2 {
		t.Fatalf("changes = %d", len(changes))
	}
	for _, c := range changes {
		if strings.Contains(c.Summary+string(c.Detail), value) {
			t.Errorf("secret value in change log: %+v", c)
		}
	}

	// an update that drops the secret name deletes its value
	noSecret := strings.NewReplacer(`"secrets": ["token"],`, ``, `"authorization": "Bearer {secret:token}"`, `"accept": "application/json"`, `, "body": "{\"t\":\"{secret:token}\"}"`, ``).Replace(goodManifest)
	if _, err := svc.Update(ctx, u, p, "soundbar-plug", []byte(noSecret)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Secret(ctx, "soundbar-plug", "token"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("dropped secret still stored: %v", err)
	}

	// removing the extension removes its secrets too
	_ = svc.SetSecret(ctx, u, p, "soundbar-plug", "token", value) // not declared now
	if err := svc.Delete(ctx, u, p, "soundbar-plug"); err != nil {
		t.Fatal(err)
	}
}

func TestService_DeleteRemovesSecrets(t *testing.T) {
	ctx := context.Background()
	svc, u := newService(t)
	p := adminPerms()
	_, _ = svc.Create(ctx, u, p, []byte(goodManifest))
	_ = svc.SetSecret(ctx, u, p, "soundbar-plug", "token", "v")
	_ = svc.Delete(ctx, u, p, "soundbar-plug")
	if _, err := svc.Secret(ctx, "soundbar-plug", "token"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("secret survived delete: %v", err)
	}
}

func TestService_Limit(t *testing.T) {
	ctx := context.Background()
	svc, u := newService(t)
	for i := 0; i < MaxExtensions; i++ {
		raw := `{"manifest":1,"id":"ext-` + string(rune('a'+i)) + `x","name":"n","hosts":[]}`
		if _, err := svc.Create(ctx, u, adminPerms(), []byte(raw)); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := svc.Create(ctx, u, adminPerms(), []byte(`{"manifest":1,"id":"one-more","name":"n","hosts":[]}`)); !errors.Is(err, ErrLimit) {
		t.Errorf("limit: %v", err)
	}
}

func TestWidening(t *testing.T) {
	old, _ := Parse([]byte(goodManifest), nil)
	if r := Widening(old, old); !r.None() {
		t.Errorf("same manifest widens: %+v", r)
	}
	wider := strings.NewReplacer(
		`"hosts": ["192.168.1.40"]`, `"hosts": ["192.168.1.40", "192.168.1.41"], "internet": true`,
		`"secrets": ["token"]`, `"secrets": ["token", "key2"]`,
		`{"notify": "Restarted"}`, `{"notify": "Restarted"}, {"wait": 1}`,
	).Replace(goodManifest)
	n, err := Parse([]byte(wider), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := Widening(old, n)
	if len(r.Hosts) != 1 || r.Hosts[0] != "192.168.1.41" || len(r.Secrets) != 1 || !r.Internet || len(r.ChangedActions) != 1 || r.ChangedActions[0] != "restart" {
		t.Errorf("widening = %+v", r)
	}
	if r := Widening(n, old); !r.None() && (len(r.Hosts) > 0 || len(r.Secrets) > 0 || r.Internet) {
		t.Errorf("shrinking reported as widening: %+v", r)
	}
}

type fakeCatalog map[string]capability.Entry

func (f fakeCatalog) Get(id string) (capability.Entry, bool) { e, ok := f[id]; return e, ok }

func TestCapabilitySource(t *testing.T) {
	cat := fakeCatalog{
		"disk.free":     {ID: "disk.free", Kind: capability.Read},
		"settings.read": {ID: "settings.read", Kind: capability.Read, Sensitive: true},
		"timer.create":  {ID: "timer.create", Kind: capability.Plan},
	}
	src := func(id string) string {
		return `{"manifest":1,"id":"ab","name":"x","hosts":[],"sources":[{"id":"s","capability":{"id":"` + id + `"},"every":30,"pick":{"v":"$.data.free"}}]}`
	}
	for id, ok := range map[string]bool{"disk.free": true, "settings.read": false, "timer.create": false, "nope": false} {
		_, err := Parse([]byte(src(id)), cat)
		if (err == nil) != ok {
			t.Errorf("%s: err=%v", id, err)
		}
	}
}

// F-041: a changed trigger threshold is visible in the summary and counted as
// a change of reach, so the preview warns about it.
func TestChangedEventThresholdIsSeenInThePreview(t *testing.T) {
	const withAbove = `{"manifest":1,"id":"meter","name":"Meter","hosts":["192.168.1.40"],"sources":[{"id":"power","every":30,"http":{"url":"http://192.168.1.40/s"},"pick":{"watts":"$.apower"}}],"events":[{"id":"hot","when":{"source":"power","field":"watts","above":50}}]}`
	old, err := Parse([]byte(withAbove), nil)
	if err != nil {
		t.Fatal(err)
	}
	next, err := Parse([]byte(strings.Replace(withAbove, `"above":50`, `"above":5`, 1)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := Widening(old, next); len(r.ChangedEvents) != 1 || r.ChangedEvents[0] != "hot" || r.None() {
		t.Fatalf("a changed threshold is not reported: %+v", r)
	}
	if r := Widening(old, old); !r.None() {
		t.Fatalf("an unchanged event is reported: %+v", r)
	}
	a, b := Describe(old)["events"], Describe(next)["events"]
	if fmt.Sprint(a) == fmt.Sprint(b) {
		t.Fatalf("both summaries read the same: %v", a)
	}
}
