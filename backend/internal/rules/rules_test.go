package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func str(max int) *capability.Schema {
	return &capability.Schema{Type: capability.String, MaxLength: max}
}

// catalog is a small registry shaped like the real one.
func catalog(t *testing.T) *capability.Registry {
	t.Helper()
	r := capability.NewRegistry()
	obj := func(p map[string]*capability.Schema) *capability.Schema {
		return &capability.Schema{Type: capability.Object, Properties: p}
	}
	r.MustRegister(capability.Entry{ID: "recording.finished", Kind: capability.Event, Hub: "timer", Perm: perm.Watch,
		Title: "Recording finished", Description: "d",
		Output: obj(map[string]*capability.Schema{"name": str(200), "service": str(200), "minutes": {Type: capability.Integer},
			"mode": {Type: capability.String, MaxLength: 10, Enum: []string{"tv", "radio"}}, "secret": {Type: capability.String, MaxLength: 5, Secret: true}})})
	r.MustRegister(capability.Entry{ID: "service.failed", Kind: capability.Event, Hub: "device", Perm: perm.System,
		Title: "Service failed", Description: "d", Output: obj(map[string]*capability.Schema{"name": str(200)})})
	r.MustRegister(capability.Entry{ID: "disk.free", Kind: capability.Read, Hub: "media", Perm: perm.Watch,
		Title: "Disk", Description: "d",
		Output: obj(map[string]*capability.Schema{"rows": {Type: capability.Array, Items: obj(map[string]*capability.Schema{
			"model": str(100), "usedPercent": {Type: capability.Number}, "nested": obj(nil)})}}),
		Read: func(context.Context, capability.Caller, capability.In) (capability.Out, error) {
			return capability.Out{}, nil
		}})
	r.MustRegister(capability.Entry{ID: "timers.next", Kind: capability.Read, Hub: "timer", Perm: perm.Watch,
		Title: "Next", Description: "d",
		Input:  obj(map[string]*capability.Schema{"within": {Type: capability.Integer, Max: capability.Num(48)}}),
		Output: obj(map[string]*capability.Schema{"data": obj(map[string]*capability.Schema{"count": {Type: capability.Integer}})}),
		Read: func(context.Context, capability.Caller, capability.In) (capability.Out, error) {
			return capability.Out{}, nil
		}})
	r.MustRegister(capability.Entry{ID: "settings.read", Kind: capability.Read, Hub: "core", Perm: perm.Watch, Sensitive: true,
		Title: "Settings", Description: "d", Output: obj(map[string]*capability.Schema{"data": obj(map[string]*capability.Schema{"x": str(5)})}),
		Read: func(context.Context, capability.Caller, capability.In) (capability.Out, error) {
			return capability.Out{}, nil
		}})
	nop := func(context.Context, capability.Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil }
	r.MustRegister(capability.Entry{ID: "adscan.run", Kind: capability.Plan, Hub: "media", Perm: perm.RecordingsManage,
		Title: "Ad scan", Description: "d", Plan: nop,
		Input: &capability.Schema{Type: capability.Object, Required: []string{"recording"}, Properties: map[string]*capability.Schema{
			"recording": str(300), "short": str(50), "level": {Type: capability.String, MaxLength: 10, Enum: []string{"a", "b"}},
			"count": {Type: capability.Integer}, "tags": {Type: capability.Array, MaxItems: 3, Items: str(10)}}}})
	return r
}

const good = `{
  "name": "Ads after a recording",
  "trigger": {"event": "recording.finished", "where": {"service": {"in": ["ZDF HD", "RTL"]}}},
  "conditions": [{"read": "disk.free", "field": "usedPercent", "op": "lt", "value": 90, "unit": "%"}],
  "actions": [{"plan": "adscan.run", "input": {"recording": "$trigger.name"}}, {"wait": 5}, {"notify": "Scanned $trigger.name"}],
  "stage": "propose",
  "limits": {"perDay": 20, "maxChanges": 5}
}`

func admin() perm.Set { return perm.For(store.User{Role: store.RoleAdmin}) }

func TestParse_GoodRuleAndCanonicalForm(t *testing.T) {
	r, err := Parse([]byte(good), catalog(t), admin())
	if err != nil {
		t.Fatal(err)
	}
	if r.Stage != Propose || r.Limits.MaxItems != 5 {
		t.Errorf("defaults: stage %q maxItems %d", r.Stage, r.Limits.MaxItems)
	}
	// The canonical form validates again and is stable.
	b1, _ := json.Marshal(r)
	r2, err := Parse(b1, catalog(t), admin())
	if err != nil {
		t.Fatalf("canonical form refused: %v\n%s", err, b1)
	}
	b2, _ := json.Marshal(r2)
	if string(b1) != string(b2) {
		t.Errorf("not stable:\n%s\n%s", b1, b2)
	}
	// Stage defaults to propose.
	noStage := strings.Replace(good, `"stage": "propose",`, "", 1)
	if r, err := Parse([]byte(noStage), catalog(t), admin()); err != nil || r.Stage != Propose {
		t.Errorf("default stage: %v %q", err, r.Stage)
	}
}

// edit replaces old by new in the good rule.
func edit(old, new string) string {
	if !strings.Contains(good, old) {
		panic("test bug: " + old)
	}
	return strings.Replace(good, old, new, 1)
}

func TestParse_RefusalsWithExactPaths(t *testing.T) {
	cases := []struct{ name, rule, path, msg string }{
		{"not json", `{`, "$", "not valid JSON"},
		{"trailing", good + `{}`, "$", "trailing"},
		{"top level not object", `[]`, "$", "expected an object"},
		{"unknown top-level field", edit(`"stage"`, `"shell": "rm -rf /", "stage"`), "$.shell", "unknown field"},
		{"no name", edit(`"name": "Ads after a recording",`, ``), "$.name", "required"},
		{"empty name", edit(`"Ads after a recording"`, `"  "`), "$.name", "1-100"},
		{"control char in name", edit(`"Ads after a recording"`, `"a\u0000b"`), "$.name", "control"},
		{"no trigger", edit(`"trigger": {"event": "recording.finished", "where": {"service": {"in": ["ZDF HD", "RTL"]}}},`, ``), "$.trigger", "required"},
		{"unknown event", edit(`"event": "recording.finished"`, `"event": "no.such"`), "$.trigger.event", "unknown event"},
		{"read as event", edit(`"event": "recording.finished"`, `"event": "disk.free"`), "$.trigger.event", "not an event"},
		{"two trigger kinds", edit(`"event": "recording.finished",`, `"event": "recording.finished", "time": "03:00",`), "$.trigger", "exactly one"},
		{"webhook", `{"name":"x","trigger":{"webhook":"a.b"},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`, "$.trigger.webhook", "declarative extension"},
		{"bad time", `{"name":"x","trigger":{"time":"25:00"},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`, "$.trigger.time", "time of day"},
		{"where on time", `{"name":"x","trigger":{"time":"03:00","where":{}},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`, "$.trigger.where", "only an event"},
		{"where unknown param", edit(`"service": {"in"`, `"channel": {"in"`), "$.trigger.where.channel", "no parameter"},
		{"where secret param", edit(`"service": {"in"`, `"secret": {"in"`), "$.trigger.where.secret", "no parameter"},
		{"where wrong type", edit(`"service": {"in": ["ZDF HD", "RTL"]}`, `"minutes": "ten"`), "$.trigger.where.minutes", "whole number"},
		{"where enum", edit(`"service": {"in": ["ZDF HD", "RTL"]}`, `"mode": "video"`), "$.trigger.where.mode", "one of tv, radio"},
		{"where in empty", edit(`["ZDF HD", "RTL"]`, `[]`), "$.trigger.where.service.in", "list of 1"},
		{"where in item type", edit(`["ZDF HD", "RTL"]`, `["a", 3]`), "$.trigger.where.service.in[1]", "text"},
		{"where contains on number", edit(`"service": {"in": ["ZDF HD", "RTL"]}`, `"minutes": {"contains": "1"}`), "$.trigger.where.minutes.contains", "text parameters"},
		{"where two operators", edit(`{"in": ["ZDF HD", "RTL"]}`, `{"in": ["a"], "contains": "b"}`), "$.trigger.where.service", "exactly one"},
		{"where regex-ish operator", edit(`{"in": ["ZDF HD", "RTL"]}`, `{"matches": ".*"}`), "$.trigger.where.service", "exactly one of in or contains"},
		{"too many where", edit(`"where": {"service": {"in": ["ZDF HD", "RTL"]}}`, `"where": {"name":"a","service":"b","minutes":1,"mode":"tv","secret":"x","extra":"y"}`), "$.trigger.where", "at most 5"},
		{"unknown read", edit(`"read": "disk.free"`, `"read": "no.such"`), "$.conditions[0].read", "unknown read"},
		{"plan as read", edit(`"read": "disk.free"`, `"read": "adscan.run"`), "$.conditions[0].read", "not a read"},
		{"sensitive read", edit(`"read": "disk.free", "field": "usedPercent"`, `"read": "settings.read", "field": "x"`), "$.conditions[0].read", "sensitive"},
		{"unknown field in condition", edit(`"unit": "%"`, `"expr": "a+b"`), "$.conditions[0].expr", "unknown field"},
		{"nested all", edit(`[{"read": "disk.free"`, `[{"all": [], "read": "disk.free"`), "$.conditions[0].all", "nested conditions are not allowed"},
		{"nested any", `{"name":"x","trigger":{"time":"03:00"},"conditions":[{"any":[{"read":"disk.free","field":"usedPercent","op":"lt","value":1}]}],"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`, "$.conditions[0].any", "nested conditions are not allowed"},
		{"conditions not list", edit(`"conditions": [{"read": "disk.free", "field": "usedPercent", "op": "lt", "value": 90, "unit": "%"}]`, `"conditions": {}`), "$.conditions", "expected a list"},
		{"too many conditions", edit(`"conditions": [`, `"conditions": [`+strings.Repeat(`{"read":"disk.free","field":"usedPercent","op":"lt","value":1},`, 10)), "$.conditions", "at most 10"},
		{"unknown field value", edit(`"field": "usedPercent"`, `"field": "nope"`), "$.conditions[0].field", "no value called"},
		{"field is object", edit(`"field": "usedPercent"`, `"field": "nested"`), "$.conditions[0].field", "not a single value"},
		{"bad op", edit(`"op": "lt"`, `"op": "matches"`), "$.conditions[0].op", "must be one of"},
		{"gt on text", edit(`"field": "usedPercent", "op": "lt", "value": 90`, `"field": "model", "op": "gt", "value": "a"`), "$.conditions[0].op", "works on numbers"},
		{"value type", edit(`"value": 90`, `"value": "ninety"`), "$.conditions[0].value", "expected a number"},
		{"value missing", edit(`"value": 90, `, ``), "$.conditions[0].value", "required"},
		{"in needs list", edit(`"op": "lt", "value": 90`, `"op": "in", "value": 90`), "$.conditions[0].value", "list of 1"},
		{"read input wrong", edit(`"field": "usedPercent"`, `"input": {"x": 1}, "field": "usedPercent"`), "$.conditions[0].input", "x"},
		{"read input bound", `{"name":"x","trigger":{"time":"03:00"},"conditions":[{"read":"timers.next","input":{"within":99},"field":"count","op":"gt","value":0}],"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`, "$.conditions[0].input", "within"},
		{"unit too long", edit(`"unit": "%"`, `"unit": "`+strings.Repeat("u", 21)+`"`), "$.conditions[0].unit", "20"},
		{"no actions", edit(`"actions": [{"plan": "adscan.run", "input": {"recording": "$trigger.name"}}, {"wait": 5}, {"notify": "Scanned $trigger.name"}]`, `"actions": []`), "$.actions", "one to 5"},
		{"actions missing", edit(`"actions": [{"plan": "adscan.run", "input": {"recording": "$trigger.name"}}, {"wait": 5}, {"notify": "Scanned $trigger.name"}],`, ``), "$.actions", "required"},
		{"six actions", edit(`"actions": [`, `"actions": [`+strings.Repeat(`{"wait":1},`, 5)), "$.actions", "one to 5"},
		{"action shell", edit(`{"wait": 5}`, `{"shell": "reboot"}`), "$.actions[1].shell", "unknown field"},
		{"action two kinds", edit(`{"wait": 5}`, `{"wait": 5, "notify": "x"}`), "$.actions[1]", "exactly one"},
		{"action none", edit(`{"wait": 5}`, `{}`), "$.actions[1]", "exactly one"},
		{"unknown plan", edit(`"plan": "adscan.run"`, `"plan": "packages.install"`), "$.actions[0].plan", "unknown plan"},
		{"read as plan", edit(`"plan": "adscan.run"`, `"plan": "disk.free"`), "$.actions[0].plan", "not a plan"},
		{"plan input unknown", edit(`"input": {"recording": "$trigger.name"}`, `"input": {"recording": "$trigger.name", "force": true}`), "$.actions[0].input.force", "no input"},
		{"plan input required", edit(`"input": {"recording": "$trigger.name"}`, `"input": {}`), "$.actions[0].input.recording", "required"},
		{"plan input literal bad", edit(`"recording": "$trigger.name"`, `"recording": 5`), "$.actions[0].input.recording", "string"},
		{"ref unknown param", edit(`"recording": "$trigger.name"`, `"recording": "$trigger.nope"`), "$.actions[0].input.recording", "no parameter"},
		{"ref secret param", edit(`"recording": "$trigger.name"`, `"recording": "$trigger.secret"`), "$.actions[0].input.recording", "no parameter"},
		{"ref malformed", edit(`"recording": "$trigger.name"`, `"recording": "$trigger."`), "$.actions[0].input.recording", "looks like"},
		{"ref too long for slot", edit(`"recording": "$trigger.name"`, `"recording": "$trigger.name", "short": "$trigger.name"`), "$.actions[0].input.short", "longer"},
		{"ref wrong type", edit(`"recording": "$trigger.name"`, `"recording": "$trigger.minutes"`), "$.actions[0].input.recording", "integer"},
		{"ref into enum", edit(`"recording": "$trigger.name"`, `"recording": "$trigger.name", "level": "$trigger.mode"`), "$.actions[0].input.level", "fixed set"},
		{"ref without event", `{"name":"x","trigger":{"time":"03:00"},"actions":[{"plan":"adscan.run","input":{"recording":"$trigger.name"}}],"limits":{"perDay":1,"maxChanges":1}}`, "$.actions[0].input.recording", "needs an event trigger"},
		{"notify ref unknown", edit(`Scanned $trigger.name`, `Scanned $trigger.nope`), "$.actions[2].notify", "no parameter"},
		{"notify too long", edit(`Scanned $trigger.name`, strings.Repeat("a", 201)), "$.actions[2].notify", "1 to 200"},
		{"wait zero", edit(`{"wait": 5}`, `{"wait": 0}`), "$.actions[1].wait", "1 to 120"},
		{"wait float", edit(`{"wait": 5}`, `{"wait": 1.5}`), "$.actions[1].wait", "1 to 120"},
		{"waits add up", edit(`{"wait": 5}`, `{"wait": 100}, {"wait": 100}`), "$.actions", "add up to 200"},
		{"input on notify", edit(`{"notify": "Scanned $trigger.name"}`, `{"notify": "x", "input": {}}`), "$.actions[2].input", "only a plan"},
		{"bad stage", edit(`"propose"`, `"yolo"`), "$.stage", "notify, propose or run"},
		{"stage not text", edit(`"propose"`, `3`), "$.stage", "notify, propose or run"},
		{"no limits", edit(`,
  "limits": {"perDay": 20, "maxChanges": 5}`, ``), "$.limits", "required"},
		{"no perDay", edit(`"perDay": 20, `, ``), "$.limits.perDay", "required"},
		{"no maxChanges", edit(`, "maxChanges": 5`, ``), "$.limits.maxChanges", "required"},
		{"perDay zero", edit(`"perDay": 20`, `"perDay": 0`), "$.limits.perDay", "1 to 1000"},
		{"perDay huge", edit(`"perDay": 20`, `"perDay": 5000`), "$.limits.perDay", "1 to 1000"},
		{"limits unknown", edit(`"maxChanges": 5`, `"maxChanges": 5, "unlimited": true`), "$.limits.unlimited", "unknown field"},
		{"maxItems range", edit(`"maxChanges": 5`, `"maxChanges": 5, "maxItems": 51`), "$.limits.maxItems", "1 to 50"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.rule), catalog(t), admin())
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("got %v, want a ValidationError", err)
			}
			for _, is := range ve.Issues {
				if is.Path == tc.path && strings.Contains(is.Message, tc.msg) {
					return
				}
			}
			t.Errorf("no issue %q at %s in: %v", tc.msg, tc.path, ve)
		})
	}
}

func TestParse_Permissions(t *testing.T) {
	user := perm.For(store.User{Role: store.RoleUser}) // no RecordingsManage, no System
	_, err := Parse([]byte(good), catalog(t), user)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got %v", err)
	}
	found := false
	for _, is := range ve.Issues {
		if is.Path == "$.actions[0].plan" && strings.Contains(is.Message, "may not use adscan.run") {
			found = true
		}
	}
	if !found {
		t.Errorf("owner without the plan's permission: %v", ve)
	}
	sys := `{"name":"x","trigger":{"event":"service.failed"},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`
	if _, err := Parse([]byte(sys), catalog(t), user); err == nil {
		t.Error("a profile without System may not trigger on service.failed")
	}
	if _, err := Parse([]byte(sys), catalog(t), admin()); err != nil {
		t.Error(err)
	}
	if _, err := Parse([]byte(sys), catalog(t), nil); err != nil {
		t.Errorf("nil perms skip the check: %v", err)
	}
}

func TestParse_ReportsEveryProblemAtOnce(t *testing.T) {
	bad := `{"name":"","trigger":{"event":"no.such"},"conditions":[{"read":"x"}],"actions":[],"limits":{}}`
	_, err := Parse([]byte(bad), catalog(t), admin())
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Issues) < 5 {
		t.Fatalf("want several issues, got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "invalid rule: $.name") {
		t.Errorf("error text: %v", err)
	}
}

func TestParse_BoundedInput(t *testing.T) {
	big := `{"name":"` + strings.Repeat("a", MaxRuleBytes) + `"}`
	if _, err := Parse([]byte(big), catalog(t), admin()); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("oversized rule: %v", err)
	}
	many := `{"name":"x","trigger":{"time":"03:00"},"conditions":[` + strings.Repeat(`{"nope":1},`, 100) + `{}],"actions":[],"limits":{}}`
	_, err := Parse([]byte(many), catalog(t), admin())
	var ve *ValidationError
	if errors.As(err, &ve) && len(ve.Issues) > maxIssues {
		t.Errorf("issues not capped: %d", len(ve.Issues))
	}
}

func TestParse_TimeAndEqualityTriggers(t *testing.T) {
	ok := []string{
		`{"name":"n","trigger":{"time":"03:30"},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`,
		`{"name":"n","trigger":{"event":"recording.finished","where":{"minutes":5,"mode":"tv","name":{"contains":"News"}}},"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`,
		`{"name":"n","trigger":{"time":"00:00"},"conditions":[{"read":"timers.next","input":{"within":2},"field":"count","op":"in","value":[0,1]}],"actions":[{"notify":"hi"}],"limits":{"perDay":1,"maxChanges":1}}`,
	}
	for _, s := range ok {
		if _, err := Parse([]byte(s), catalog(t), admin()); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func newService(t *testing.T) (*Service, store.User, store.User) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	a, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateUser(ctx, store.User{Name: "other", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Catalog: catalog(t)}, a, b
}

func TestService_CreateGetUpdateDelete(t *testing.T) {
	ctx := context.Background()
	svc, a, b := newService(t)
	p := admin()

	created, err := svc.Create(ctx, a, p, []byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if !created.Enabled || created.Rule.Name != "Ads after a recording" || created.Rule.Limits.PerDay != 20 {
		t.Errorf("created: %+v", created)
	}
	got, err := svc.Get(ctx, a, p, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := got.Rule.Conditions[0].Value.(json.Number); v.String() != "90" {
		t.Errorf("number lost its form: %#v", got.Rule.Conditions[0].Value)
	}
	if m := got.Rule.Trigger.Where["service"]; len(m.In) != 2 {
		t.Errorf("where lost: %+v", got.Rule.Trigger.Where)
	}

	// Another profile cannot see, change or delete it; it looks like it
	// does not exist.
	if _, err := svc.Get(ctx, b, p, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other profile get: %v", err)
	}
	if err := svc.Delete(ctx, b, p, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other profile delete: %v", err)
	}
	if err := svc.SetEnabled(ctx, b, p, created.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other profile pause: %v", err)
	}
	if l, _ := svc.List(ctx, b, p); len(l) != 0 {
		t.Errorf("other profile lists %d rules", len(l))
	}

	// Edit: the confirmation goes, the pause state stays.
	if err := svc.Store.SetRuleEnvelope(ctx, created.ID, "abc"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetEnabled(ctx, a, p, created.ID, false); err != nil {
		t.Fatal(err)
	}
	up, err := svc.Update(ctx, a, p, created.ID, []byte(edit(`"perDay": 20`, `"perDay": 3`)))
	if err != nil {
		t.Fatal(err)
	}
	if up.Envelope != "" || up.Rule.Limits.PerDay != 3 || up.Enabled || up.PausedReason == "" {
		t.Errorf("after update: %+v", up)
	}
	if err := svc.SetEnabled(ctx, a, p, created.ID, true); err != nil {
		t.Fatal(err)
	}
	if g, _ := svc.Get(ctx, a, p, created.ID); !g.Enabled || g.PausedReason != "" {
		t.Errorf("resume: %+v", g)
	}

	// Stage changes go through the service; run is refused.
	lowered, err := svc.SetStage(ctx, a, p, created.ID, Notify)
	if err != nil || lowered.Rule.Stage != Notify {
		t.Errorf("lower: %v %+v", err, lowered)
	}
	if _, err := svc.SetStage(ctx, a, p, created.ID, Run); !errors.Is(err, ErrStageRun) {
		t.Errorf("raise to run: %v", err)
	}

	if err := svc.Delete(ctx, a, p, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, a, p, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

func TestService_RefusalsLeaveNothingBehind(t *testing.T) {
	ctx := context.Background()
	svc, a, _ := newService(t)
	p := admin()

	// The run stage is not available through create or update.
	if _, err := svc.Create(ctx, a, p, []byte(edit(`"propose"`, `"run"`))); !errors.Is(err, ErrStageRun) {
		t.Errorf("create at run: %v", err)
	}
	// An invalid rule is not stored.
	var ve *ValidationError
	if _, err := svc.Create(ctx, a, p, []byte(edit(`"perDay": 20, `, ``))); !errors.As(err, &ve) {
		t.Errorf("invalid: %v", err)
	}
	// automation.manage is required for everything.
	noAuto := perm.Set{perm.Watch: true, perm.RecordingsManage: true}
	if _, err := svc.Create(ctx, a, noAuto, []byte(good)); !errors.Is(err, ErrForbidden) {
		t.Errorf("without automation.manage: %v", err)
	}
	if _, err := svc.List(ctx, a, noAuto); !errors.Is(err, ErrForbidden) {
		t.Errorf("list without automation.manage: %v", err)
	}
	if l, _ := svc.Store.Rules(ctx, 0); len(l) != 0 {
		t.Errorf("%d rules stored after refusals", len(l))
	}
	// A normal viewer profile does not have the permission.
	if perm.For(store.User{Role: store.RoleUser}).Has(perm.AutomationManage) {
		t.Error("viewer has automation.manage")
	}
	if !admin().Has(perm.AutomationManage) {
		t.Error("admin lacks automation.manage")
	}
}

func TestService_RuleCapPerProfile(t *testing.T) {
	ctx := context.Background()
	svc, a, b := newService(t)
	// Different limits, so no rule is the twin of another.
	nth := func(i int) []byte { return []byte(edit(`"perDay": 20`, fmt.Sprintf(`"perDay": %d`, i))) }
	for i := 1; i <= MaxRulesPerUser; i++ {
		if _, err := svc.Create(ctx, a, admin(), nth(i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Create(ctx, a, admin(), nth(MaxRulesPerUser+1)); !errors.Is(err, ErrLimit) {
		t.Errorf("over the cap: %v", err)
	}
	if _, err := svc.Create(ctx, b, admin(), []byte(good)); err != nil {
		t.Errorf("the cap is per profile: %v", err)
	}
}

// A second rule that differs from an existing one only in its name would fire
// together with it and propose or notify twice.
func TestService_ARuleTwinIsRefused(t *testing.T) {
	ctx := context.Background()
	svc, a, b := newService(t)
	first, err := svc.Create(ctx, a, admin(), []byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, a, admin(), []byte(edit(`"Ads after a recording"`, `"Another name"`))); !errors.Is(err, ErrDuplicate) {
		t.Errorf("a twin under another name: %v, want ErrDuplicate", err)
	}
	if _, err := svc.Create(ctx, a, admin(), []byte(edit(`"perDay": 20`, `"perDay": 21`))); err != nil {
		t.Errorf("a rule with another limit is not a twin: %v", err)
	}
	if _, err := svc.Create(ctx, b, admin(), []byte(good)); err != nil {
		t.Errorf("another profile's rule is not a twin: %v", err)
	}
	// Saving a rule unchanged (or renamed) is not a twin of itself.
	if _, err := svc.Update(ctx, a, admin(), first.ID, []byte(edit(`"Ads after a recording"`, `"Renamed"`))); err != nil {
		t.Errorf("renaming a rule: %v", err)
	}
	// An edit that makes it the twin of another is refused.
	other, _ := svc.List(ctx, a, admin())
	var second int64
	for _, r := range other {
		if r.ID != first.ID {
			second = r.ID
		}
	}
	if _, err := svc.Update(ctx, a, admin(), second, []byte(good)); !errors.Is(err, ErrDuplicate) {
		t.Errorf("an edit into a twin: %v, want ErrDuplicate", err)
	}
}

func TestStore_RunsDedupeCountPruneAndCascade(t *testing.T) {
	ctx := context.Background()
	svc, a, _ := newService(t)
	st := svc.Store
	r, err := svc.Create(ctx, a, admin(), []byte(good))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.AddRuleRun(ctx, store.RuleRun{RuleID: r.ID, EventKey: "ev1", Result: "notified"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddRuleRun(ctx, store.RuleRun{RuleID: r.ID, EventKey: "ev1", Result: "notified"}); !errors.Is(err, store.ErrRuleRunDuplicate) {
		t.Errorf("same event twice: %v", err)
	}
	// Runs without an event key (time triggers) never collide.
	for i := 0; i < 3; i++ {
		if _, err := st.AddRuleRun(ctx, store.RuleRun{RuleID: r.ID, Result: "notified"}); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := st.CountRuleRunsSince(ctx, r.ID, time.Now().Add(-time.Hour)); n != 4 {
		t.Errorf("runs today: %d", n)
	}
	if n, _ := st.CountRuleRunsSince(ctx, r.ID, time.Now().Add(time.Hour)); n != 0 {
		t.Errorf("runs in the future: %d", n)
	}
	runs, _ := st.RuleRuns(ctx, r.ID, 10)
	if len(runs) != 4 || runs[0].Result != "notified" {
		t.Errorf("runs newest first: %+v", runs)
	}

	if n, err := st.PruneRuleRuns(ctx, 2, time.Hour); err != nil || n != 2 {
		t.Errorf("prune keep 2: %d %v", n, err)
	}
	if runs, _ = st.RuleRuns(ctx, r.ID, 10); len(runs) != 2 {
		t.Errorf("after prune: %d", len(runs))
	}
	if n, _ := st.PruneRuleRuns(ctx, 50, -time.Hour); n != 2 {
		t.Errorf("prune by age: %d", n)
	}

	// Failures: three in a row, a success resets.
	for i := 1; i <= 2; i++ {
		if n, _ := st.RecordRuleOutcome(ctx, r.ID, false); n != i {
			t.Errorf("failures %d, want %d", n, i)
		}
	}
	if n, _ := st.RecordRuleOutcome(ctx, r.ID, true); n != 0 {
		t.Errorf("reset: %d", n)
	}

	// Deleting the profile deletes its rules and their runs.
	if _, err := st.AddRuleRun(ctx, store.RuleRun{RuleID: r.ID, Result: "ok"}); err != nil {
		t.Fatal(err)
	}
	b, _ := st.CreateUser(ctx, store.User{Name: "gone", Role: store.RoleAdmin})
	if _, err := svc.Create(ctx, b, admin(), []byte(good)); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Rules(ctx, b.ID); len(l) != 0 {
		t.Errorf("rules of a deleted profile: %d", len(l))
	}
	if err := st.DeleteRule(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if runs, _ = st.RuleRuns(ctx, r.ID, 10); len(runs) != 0 {
		t.Errorf("runs outlive their rule: %d", len(runs))
	}
}
