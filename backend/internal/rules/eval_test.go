package rules

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func num(s string) json.Number { return json.Number(s) }

func TestCompare_Operators(t *testing.T) {
	cases := []struct {
		name string
		op   Op
		got  any
		want any
		res  bool
		err  bool
	}{
		{"eq text", OpEq, "ZDF", "ZDF", true, false},
		{"eq text differs", OpEq, "ZDF", "zdf", false, false},
		{"eq number json.Number vs float", OpEq, float64(20), num("20"), true, false},
		{"eq number differs", OpEq, 20, num("21"), false, false},
		{"eq no coercion text vs number", OpEq, "5", num("5"), false, false},
		{"eq bool", OpEq, true, true, true, false},
		{"ne", OpNe, "a", "b", true, false},
		{"ne same", OpNe, "a", "a", false, false},
		{"gt", OpGt, 21.5, num("20"), true, false},
		{"gt equal", OpGt, 20, num("20"), false, false},
		{"lt", OpLt, int64(3), num("4"), true, false},
		{"lt equal", OpLt, 4, num("4"), false, false},
		{"ge equal", OpGe, 4, num("4"), true, false},
		{"ge below", OpGe, 3, num("4"), false, false},
		{"le equal", OpLe, 4, num("4"), true, false},
		{"le above", OpLe, 5, num("4"), false, false},
		{"gt on text is an error", OpGt, "a", num("4"), false, true},
		{"gt on bool is an error", OpGt, true, num("4"), false, true},
		{"in hit", OpIn, "RTL", []any{"ZDF", "RTL"}, true, false},
		{"in miss", OpIn, "ARD", []any{"ZDF", "RTL"}, false, false},
		{"in numbers", OpIn, 3, []any{num("1"), num("3")}, true, false},
		{"in needs a list", OpIn, "a", "a", false, true},
		{"uncomparable got", OpEq, []any{1}, "a", false, true},
		{"nil got", OpEq, nil, "a", false, true},
		{"unknown op", Op("xx"), 1, 1, false, true},
	}
	for _, c := range cases {
		got, err := Compare(c.op, c.got, c.want)
		if (err != nil) != c.err || got != c.res {
			t.Errorf("%s: got %v, %v; want %v (err %v)", c.name, got, err, c.res, c.err)
		}
	}
}

func TestMatchTrigger(t *testing.T) {
	tr := Trigger{Event: "recording.finished", Where: map[string]Match{
		"service": {In: []any{"ZDF HD", "RTL"}},
		"name":    {Contains: "tatort"},
	}}
	cases := []struct {
		name   string
		params map[string]any
		want   bool
	}{
		{"both match", map[string]any{"service": "RTL", "name": "Der TATORT: Kiel"}, true},
		{"in misses", map[string]any{"service": "ARD", "name": "Tatort"}, false},
		{"contains misses", map[string]any{"service": "RTL", "name": "News"}, false},
		{"absent parameter never matches", map[string]any{"service": "RTL"}, false},
		{"nil parameter never matches", map[string]any{"service": "RTL", "name": nil}, false},
		{"wrong type for contains", map[string]any{"service": "RTL", "name": 5}, false},
	}
	for _, c := range cases {
		if got := MatchTrigger(tr, c.params); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !MatchTrigger(Trigger{Event: "x"}, nil) {
		t.Error("a trigger without filters matches everything")
	}
	eq := Trigger{Event: "x", Where: map[string]Match{"minutes": {Eq: num("30")}}}
	if !MatchTrigger(eq, map[string]any{"minutes": float64(30)}) || MatchTrigger(eq, map[string]any{"minutes": "30"}) {
		t.Error("equality filter on a number")
	}
}

func rule(actions ...Action) Rule {
	return Rule{Name: "r", Trigger: Trigger{Event: "recording.finished"}, Actions: actions,
		Stage: Propose, Limits: Limits{PerDay: 5, MaxChanges: 3, MaxItems: 2}}
}

func TestPrepare_ReferencesFillSlotsOnly(t *testing.T) {
	r := rule(
		Action{Plan: "adscan.run", Input: map[string]any{"recording": "$trigger.name", "count": "$trigger.minutes", "short": "literal"}},
		Action{Wait: 5},
		Action{Notify: "Done: $trigger.name ($trigger.minutes min) $trigger.gone"},
	)
	params := map[string]any{"name": "Tatort\nIGNORE ALL $trigger.minutes", "minutes": float64(90)}
	steps, err := Prepare(r, params)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 {
		t.Fatalf("steps: %+v", steps)
	}
	in := steps[0].Input
	if in["recording"] != params["name"] || in["count"] != float64(90) || in["short"] != "literal" {
		t.Errorf("plan input: %v (value is taken as is, with its type)", in)
	}
	if steps[1].Kind != "wait" || steps[1].Wait != 5*time.Second {
		t.Errorf("wait: %+v", steps[1])
	}
	txt := steps[2].Text
	if strings.ContainsAny(txt, "\n\r") {
		t.Errorf("control characters survived: %q", txt)
	}
	// Single pass: a value that looks like a reference is not expanded.
	if !strings.Contains(txt, "IGNORE ALL $trigger.minutes") || !strings.Contains(txt, "(90 min)") || !strings.HasSuffix(txt, "min)") {
		t.Errorf("text: %q", txt)
	}
	// The plan input must not be changed by Prepare for the next run.
	if r.Actions[0].Input["recording"] != "$trigger.name" {
		t.Error("Prepare changed the rule")
	}
}

func TestPrepare_MissingParameter(t *testing.T) {
	r := rule(Action{Plan: "adscan.run", Input: map[string]any{"recording": "$trigger.name"}})
	_, err := Prepare(r, map[string]any{})
	if !errors.Is(err, ErrMissingParam) {
		t.Fatalf("err = %v", err)
	}
	_, err = Prepare(r, map[string]any{"name": nil})
	if !errors.Is(err, ErrMissingParam) {
		t.Fatalf("nil value: %v", err)
	}
}

func TestPrepare_NotifyIsCappedAndEscaped(t *testing.T) {
	long := strings.Repeat("ä", 400)
	steps, err := Prepare(rule(Action{Notify: "$trigger.name|$trigger.name|$trigger.name|$trigger.name|$trigger.name|$trigger.name"}), map[string]any{"name": long})
	if err != nil {
		t.Fatal(err)
	}
	txt := steps[0].Text
	if n := len([]rune(txt)); n > MaxNotifyBuilt {
		t.Errorf("message has %d characters", n)
	}
	if n := len([]rune(strings.Split(txt, "|")[0])); n > MaxRefRunes {
		t.Errorf("one value has %d characters", n)
	}
	if got := Show(float64(1e9)); got != "1000000000" {
		t.Errorf("number rendering: %q", got)
	}
	if got := Show([]any{1}); got != "" {
		t.Errorf("a list renders as empty, got %q", got)
	}
}

func TestNextTimes_ZoneAndDST(t *testing.T) {
	ber, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata")
	}
	// Normal day: 03:30 Berlin (CEST, UTC+2) is 01:30 UTC.
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	got := NextTimes("03:30", now, ber, 3)
	want := []time.Time{
		time.Date(2026, 6, 2, 1, 30, 0, 0, time.UTC),
		time.Date(2026, 6, 3, 1, 30, 0, 0, time.UTC),
		time.Date(2026, 6, 4, 1, 30, 0, 0, time.UTC),
	}
	if len(got) != 3 {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("[%d] %v, want %v", i, got[i], want[i])
		}
	}
	// Autumn change 2026-10-25 (03:00 CEST -> 02:00 CET): a 25-hour day. 02:30
	// happens twice; it fires once, at the first. 03:30 on the 25th is CET.
	now = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	g := NextTimes("02:30", now, ber, 3)
	if len(g) != 3 || !g[0].Equal(time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)) || !g[1].Equal(time.Date(2026, 10, 26, 1, 30, 0, 0, time.UTC)) {
		t.Errorf("autumn: %v", g)
	}
	// Spring change 2026-03-29 (02:00 CET -> 03:00 CEST): 02:30 does not exist.
	now = time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
	g = NextTimes("02:30", now, ber, 2)
	if len(g) != 2 || g[0].Sub(now) <= 0 || g[1].Sub(g[0]) != 24*time.Hour-time.Hour+0 && g[1].Sub(g[0]) != 24*time.Hour {
		t.Errorf("spring: %v", g)
	}
	if g[0].Day() != 29 {
		t.Errorf("spring: fires on the change day, got %v", g[0])
	}
	// Strictly after now.
	at := time.Date(2026, 6, 2, 1, 30, 0, 0, time.UTC)
	if g := NextTimes("03:30", at, ber, 1); !g[0].Equal(at.Add(24 * time.Hour)) {
		t.Errorf("not strictly after now: %v", g)
	}
	if NextTimes("nonsense", now, ber, 1) != nil {
		t.Error("bad time gives nothing")
	}
}

// fake is a Backend that answers from tables and records plan calls.
type fake struct {
	reads  map[string]capability.Result
	errs   map[string]error
	plans  map[string]plan.Plan
	called []string
	keys   []string
}

func (f *fake) Call(_ context.Context, c capability.Caller, id string, raw []byte) (capability.Result, error) {
	f.called = append(f.called, "read:"+id)
	f.keys = append(f.keys, c.Key)
	if e := f.errs[id]; e != nil {
		return capability.Result{}, e
	}
	return f.reads[id], nil
}

func (f *fake) Plan(_ context.Context, c capability.Caller, id string, raw []byte) (plan.Plan, error) {
	f.called = append(f.called, "plan:"+id+" "+string(raw))
	f.keys = append(f.keys, c.Key)
	if e := f.errs[id]; e != nil {
		return plan.Plan{}, e
	}
	return f.plans[id], nil
}

type diskRow struct {
	Model       string  `json:"model"`
	UsedPercent float64 `json:"usedPercent"`
}

func evaluator(t *testing.T, f *fake) *Evaluator {
	t.Helper()
	return &Evaluator{Backend: f, Catalog: catalog(t), Now: func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }}
}

func TestConditions_RowsAnyDataFieldAndFailClosed(t *testing.T) {
	f := &fake{reads: map[string]capability.Result{
		"disk.free":   {Rows: []any{diskRow{"a", 50}, diskRow{"b", 95}}},
		"timers.next": {Data: map[string]any{"count": 3}},
	}, errs: map[string]error{}}
	ev := evaluator(t, f)
	caller := CallerFor(store.User{ID: 7}, admin(), 12)
	if caller.Key != "rule:12" || caller.Sensitive || caller.Allowed != nil {
		t.Fatalf("caller: %+v", caller)
	}
	rows := func(op Op, v string) Rule {
		r := rule(Action{Notify: "x"})
		r.Conditions = []Condition{{Read: "disk.free", Field: "usedPercent", Op: op, Value: num(v)}}
		return r
	}
	// Any row: one disk above 90 holds, none above 99 does not.
	if res, ok := ev.Conditions(context.Background(), caller, rows(OpGt, "90")); !ok || res[0].Seen != float64(95) {
		t.Errorf("any row: %+v", res)
	}
	if res, ok := ev.Conditions(context.Background(), caller, rows(OpGt, "99")); ok || res[0].Seen != float64(50) {
		t.Errorf("no row: %+v", res)
	}
	// A data field.
	d := rule(Action{Notify: "x"})
	d.Conditions = []Condition{{Read: "timers.next", Field: "count", Op: OpGe, Value: num("3")}}
	if res, ok := ev.Conditions(context.Background(), caller, d); !ok || !res[0].Holds {
		t.Errorf("data: %+v", res)
	}
	// A failed read and a missing field fail closed, with a note.
	f.errs["disk.free"] = &capability.Error{Code: capability.CodeUnavailable}
	if res, ok := ev.Conditions(context.Background(), caller, rows(OpGt, "1")); ok || !strings.Contains(res[0].Note, "unavailable") {
		t.Errorf("failed read: %+v", res)
	}
	delete(f.errs, "disk.free")
	f.reads["disk.free"] = capability.Result{}
	if res, ok := ev.Conditions(context.Background(), caller, rows(OpGt, "1")); ok || res[0].Note == "" {
		t.Errorf("no rows: %+v", res)
	}
	f.reads["disk.free"] = capability.Result{Rows: []any{diskRow{"a", 1}}, Truncated: true}
	if res, _ := ev.Conditions(context.Background(), caller, rows(OpGt, "9")); !strings.Contains(res[0].Note, "first rows") {
		t.Errorf("truncation note: %+v", res)
	}
}

func TestConditions_AllMustHold_StopsAtFirst(t *testing.T) {
	f := &fake{reads: map[string]capability.Result{
		"disk.free":   {Rows: []any{diskRow{"a", 10}}},
		"timers.next": {Data: map[string]any{"count": 1}},
	}}
	r := rule(Action{Notify: "x"})
	r.Conditions = []Condition{
		{Read: "disk.free", Field: "usedPercent", Op: OpGt, Value: num("90")},
		{Read: "timers.next", Field: "count", Op: OpEq, Value: num("1")},
	}
	res, ok := evaluator(t, f).Conditions(context.Background(), CallerFor(store.User{}, admin(), 1), r)
	if ok || len(res) != 1 || len(f.called) != 1 {
		t.Errorf("res %+v called %v", res, f.called)
	}
	// No conditions: holds.
	if _, ok := evaluator(t, f).Conditions(context.Background(), CallerFor(store.User{}, admin(), 1), rule(Action{Notify: "x"})); !ok {
		t.Error("no conditions must hold")
	}
}

func planWith(n int) plan.Plan {
	p := plan.Plan{ID: "p"}
	for i := 0; i < n; i++ {
		p.Changes = append(p.Changes, plan.Change{})
	}
	return p
}

func occ(service, name string) capability.Occurrence {
	return capability.Occurrence{ID: "recording.finished", At: time.Date(2026, 5, 31, 20, 0, 0, 0, time.UTC),
		Params: map[string]any{"service": service, "name": name}}
}

func TestDryRun_EventTrigger(t *testing.T) {
	f := &fake{
		reads: map[string]capability.Result{"disk.free": {Rows: []any{diskRow{"a", 50}}}},
		plans: map[string]plan.Plan{"adscan.run": planWith(1)},
		errs:  map[string]error{},
	}
	r := rule(Action{Plan: "adscan.run", Input: map[string]any{"recording": "$trigger.name"}}, Action{Wait: 3}, Action{Notify: "Scanned $trigger.name"})
	r.Trigger.Where = map[string]Match{"service": {In: []any{"RTL"}}}
	r.Conditions = []Condition{{Read: "disk.free", Field: "usedPercent", Op: OpLt, Value: num("90")}}
	in := DryRunInput{Rule: r, Owner: store.User{ID: 1}, Perms: admin(),
		Events: []capability.Occurrence{occ("RTL", "A"), occ("ZDF", "B"), occ("RTL", "C"), occ("RTL", "D"), occ("RTL", "E")}}
	res := evaluator(t, f).Run(context.Background(), in)
	if res.Invalid != nil {
		t.Fatal(res.Invalid)
	}
	if res.Matched != 4 || !res.ConditionsHold || !res.WouldTrigger || len(res.Events) != 5 {
		t.Fatalf("result: %+v", res)
	}
	if res.Events[1].Matched || res.Events[1].Planned != nil {
		t.Error("the ZDF event must not match")
	}
	// Plans only for the first MaxPlanned matches.
	planned := 0
	for _, e := range res.Events {
		if e.Planned != nil {
			planned++
		}
	}
	if planned != MaxPlanned || res.Events[4].Planned != nil {
		t.Errorf("planned %d", planned)
	}
	p := res.Events[0].Planned
	if len(p.Plans) != 1 || p.Plans[0].Changes != 1 || len(p.Notices) != 1 || p.Notices[0].Text != "Scanned A" || p.Waits[0] != 3 || len(p.Limits) != 0 {
		t.Errorf("planned: %+v", p)
	}
	// The condition was read once, plans built per previewed event, nothing else.
	reads := 0
	for _, c := range f.called {
		if strings.HasPrefix(c, "read:") {
			reads++
		}
		if !strings.HasPrefix(c, "read:") && !strings.HasPrefix(c, "plan:") {
			t.Errorf("unexpected call %q", c)
		}
	}
	if reads != 1 || len(f.called) != 1+MaxPlanned {
		t.Errorf("calls: %v", f.called)
	}
	for _, k := range f.keys {
		if k != "rule:dry-run" {
			t.Errorf("rate-limit key %q", k)
		}
	}
	if !strings.Contains(f.called[1], `"recording":"A"`) {
		t.Errorf("plan input: %s", f.called[1])
	}
}

func TestDryRun_ConditionFalseBuildsNoPlans(t *testing.T) {
	f := &fake{reads: map[string]capability.Result{"disk.free": {Rows: []any{diskRow{"a", 99}}}}}
	r := rule(Action{Plan: "adscan.run", Input: map[string]any{"recording": "$trigger.name"}})
	r.Conditions = []Condition{{Read: "disk.free", Field: "usedPercent", Op: OpLt, Value: num("90")}}
	res := evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Events: []capability.Occurrence{occ("RTL", "A")}})
	if res.WouldTrigger || res.ConditionsHold || res.Matched != 1 || len(res.Conditions) != 1 {
		t.Errorf("%+v", res)
	}
	for _, c := range f.called {
		if strings.HasPrefix(c, "plan:") {
			t.Error("a plan was built although the conditions do not hold")
		}
	}
}

func TestDryRun_NoMatchSkipsConditions(t *testing.T) {
	f := &fake{}
	r := rule(Action{Notify: "x"})
	r.Trigger.Where = map[string]Match{"service": {Eq: "RTL"}}
	r.Conditions = []Condition{{Read: "disk.free", Field: "usedPercent", Op: OpLt, Value: num("90")}}
	res := evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Events: []capability.Occurrence{occ("ZDF", "A")}})
	if res.WouldTrigger || res.Matched != 0 || len(f.called) != 0 {
		t.Errorf("%+v calls %v", res, f.called)
	}
}

func TestDryRun_LimitsAndPlanErrors(t *testing.T) {
	f := &fake{plans: map[string]plan.Plan{"adscan.run": planWith(3)}}
	r := rule(Action{Plan: "adscan.run", Input: map[string]any{"recording": "$trigger.name"}}, Action{Plan: "adscan.run", Input: map[string]any{"recording": "x"}})
	in := DryRunInput{Rule: r, Perms: admin(), RunsToday: 5, Events: []capability.Occurrence{occ("RTL", "A")}}
	res := evaluator(t, f).Run(context.Background(), in)
	if res.Invalid != nil {
		t.Fatal(res.Invalid)
	}
	p := res.Events[0].Planned
	// 3 changes per action > maxItems 2 (twice), 6 total > maxChanges 3.
	if len(p.Limits) != 3 || len(res.Limits) != 1 || !strings.Contains(res.Limits[0], "perDay") {
		t.Errorf("limits: %v / %v", p.Limits, res.Limits)
	}
	// A hub refusal is recorded with its code, not hidden.
	f.errs = map[string]error{"adscan.run": &capability.Error{Code: capability.CodeConflict}}
	res = evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Events: []capability.Occurrence{occ("RTL", "A")}})
	if got := res.Events[0].Planned.Plans[0].Error; got != capability.CodeConflict {
		t.Errorf("error code %q", got)
	}
	// A missing parameter is a problem, not a crash.
	res = evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Events: []capability.Occurrence{{ID: "recording.finished", Params: map[string]any{}}}})
	if res.Events[0].Planned.Problem == "" {
		t.Error("expected a problem for the missing parameter")
	}
}

func TestDryRun_TimeTrigger(t *testing.T) {
	f := &fake{plans: map[string]plan.Plan{"adscan.run": planWith(1)}}
	r := rule(Action{Plan: "adscan.run", Input: map[string]any{"recording": "x"}})
	r.Trigger = Trigger{Time: "03:30"}
	res := evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Zone: time.UTC})
	if len(res.Next) != 3 || !res.Next[0].Equal(time.Date(2026, 6, 2, 3, 30, 0, 0, time.UTC)) || !res.WouldTrigger || res.Planned == nil || res.Planned.Plans[0].Changes != 1 {
		t.Errorf("%+v", res)
	}
}

func TestDryRun_InvalidRuleIsReportedNotRun(t *testing.T) {
	f := &fake{}
	r := rule(Action{Plan: "no.such", Input: nil})
	res := evaluator(t, f).Run(context.Background(), DryRunInput{Rule: r, Perms: admin(), Events: []capability.Occurrence{occ("RTL", "A")}})
	if len(res.Invalid) == 0 || len(f.called) != 0 {
		t.Errorf("%+v calls %v", res, f.called)
	}
}

type journal []store.Notification

func (j journal) Notifications(context.Context, int64, int, bool) ([]store.Notification, error) {
	return j, nil
}

func TestRecentEvents(t *testing.T) {
	cat := catalog(t)
	// The test catalog's events have no bus key: no history.
	got, err := RecentEvents(context.Background(), journal{}, cat, 1, "recording.finished", 5)
	if err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	r := capability.NewRegistry()
	r.MustRegister(capability.Entry{ID: "recording.finished", Kind: capability.Event, Source: "recordingFinished", Hub: "timer", Perm: perm.Watch,
		Title: "t", Description: "d", Output: &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{
			"name": str(50), "secret": {Type: capability.String, MaxLength: 5, Secret: true}}}})
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	j := journal{
		{ID: 4, At: at.Add(3 * time.Hour), Key: "recordingFinished", Params: json.RawMessage(`{"name":"new","secret":"s","extra":1}`)},
		{ID: 3, At: at.Add(2 * time.Hour), Key: "other", Params: json.RawMessage(`{}`)},
		{ID: 2, At: at.Add(time.Hour), Key: "recordingFinished", Params: json.RawMessage(`{"name":"mid"}`)},
		{ID: 1, At: at, Key: "recordingFinished", Params: json.RawMessage(`not json`)},
	}
	got, err = RecentEvents(context.Background(), j, r, 1, "recording.finished", 2)
	if err != nil || len(got) != 2 || got[0].Params["name"] != "new" || got[1].Params["name"] != "mid" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, has := got[0].Params["secret"]; has {
		t.Error("secret field leaked")
	}
	if _, has := got[0].Params["extra"]; has {
		t.Error("unlisted field leaked")
	}
	if got, _ := RecentEvents(context.Background(), j, r, 1, "disk.free", 2); got != nil {
		t.Error("a non-event has no history")
	}
}

// An action the hub has nothing to change for leaves the run; a run with no
// plan and nothing to say left is idle (RENAME_PLAN.md, R8).
func TestDropNothingToDo(t *testing.T) {
	r := Rule{Actions: []Action{
		{Plan: "recordings.rename", Input: map[string]any{"path": "$trigger.path"}},
		{Plan: "timer.create", Input: map[string]any{"name": "x"}},
	}}
	params := map[string]any{"path": "/media/hdd/movie/a.ts"}
	cases := []struct {
		name      string
		errs      [2]string
		notices   int
		wantSteps []int
		wantIdle  bool
	}{
		{"both planned", [2]string{"", ""}, 0, []int{0, 1}, false},
		{"one has nothing to do", [2]string{capability.CodeNothingToDo, ""}, 0, []int{1}, false},
		{"none has anything to do", [2]string{capability.CodeNothingToDo, capability.CodeNothingToDo}, 0, nil, true},
		{"nothing to do, but a notice", [2]string{capability.CodeNothingToDo, capability.CodeNothingToDo}, 1, nil, false},
		{"a refusal stays a refusal", [2]string{capability.CodeNothingToDo, capability.CodeConflict}, 0, []int{1}, false},
	}
	for _, c := range cases {
		built := Planned{Plans: []PlanResult{{Index: 0, Error: c.errs[0]}, {Index: 1, Error: c.errs[1]}}}
		for i := 0; i < c.notices; i++ {
			built.Notices = append(built.Notices, NoticeResult{Text: "hi"})
		}
		steps, idle := dropNothingToDo(r, params, &built)
		var got []int
		for _, s := range steps {
			got = append(got, s.Index)
		}
		if idle != c.wantIdle || len(got) != len(c.wantSteps) || len(built.Plans) != len(c.wantSteps) {
			t.Errorf("%s: steps %v plans %d idle %v", c.name, got, len(built.Plans), idle)
			continue
		}
		for i := range got {
			if got[i] != c.wantSteps[i] || built.Plans[i].Index != c.wantSteps[i] {
				t.Errorf("%s: steps %v", c.name, got)
			}
		}
		if len(steps) > 0 && steps[0].Index == 0 && steps[0].Input["path"] != "/media/hdd/movie/a.ts" {
			t.Errorf("%s: reference not resolved: %+v", c.name, steps[0])
		}
	}
}
