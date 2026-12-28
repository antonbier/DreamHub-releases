package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type madeProposal struct {
	Rule  int64
	Cap   string
	Input string
}

type fakeProposer struct {
	mu   sync.Mutex
	made []madeProposal
	err  error
}

func (p *fakeProposer) FromRule(_ context.Context, _ store.User, ruleID int64, capID string, input json.RawMessage, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.made = append(p.made, madeProposal{ruleID, capID, string(input)})
	return nil
}

type notice struct {
	Key    string
	Params map[string]any
}

type harness struct {
	t     *testing.T
	eng   *Engine
	svc   *Service
	owner store.User
	f     *fake
	prop  *fakeProposer
	reg   *capability.Registry
	mu    sync.Mutex
	notes []notice
	now   time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	svc, owner, _ := newService(t)
	h := &harness{t: t, svc: svc, owner: owner, prop: &fakeProposer{}, now: time.Now().UTC()}
	h.f = &fake{
		reads: map[string]capability.Result{"disk.free": {Rows: []any{diskRow{"a", 50}}}},
		plans: map[string]plan.Plan{"adscan.run": planWith(1)},
		errs:  map[string]error{},
	}
	h.reg = svc.Catalog.(*capability.Registry)
	h.eng = &Engine{
		Store: svc.Store, Caps: h.reg, Proposer: h.prop,
		Eval:  &Evaluator{Backend: h.f, Catalog: h.reg, Now: func() time.Time { return h.now }},
		Users: svc.Store.User,
		Publish: func(_ context.Context, key string, params any) {
			b, _ := json.Marshal(params)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			h.mu.Lock()
			h.notes = append(h.notes, notice{key, m})
			h.mu.Unlock()
		},
		Now:  func() time.Time { return h.now },
		work: make(chan work, 64),
	}
	return h
}

func (h *harness) notices(key string) []notice {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []notice
	for _, n := range h.notes {
		if n.Key == key {
			out = append(out, n)
		}
	}
	return out
}

// create stores the good rule with changes applied.
func (h *harness) create(mut func(string) string) Stored {
	h.t.Helper()
	raw := good
	if mut != nil {
		raw = mut(raw)
	}
	st, err := h.svc.Create(context.Background(), h.owner, admin(), []byte(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func (h *harness) fire(ref, service, name string) {
	h.eng.handle(context.Background(), work{occ: capability.Occurrence{
		ID: "recording.finished", At: h.now, Ref: ref,
		Params: map[string]any{"service": service, "name": name}}})
}

func (h *harness) runs(id int64) []store.RuleRun {
	h.t.Helper()
	r, err := h.svc.Store.RuleRuns(context.Background(), id, 50)
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

func stage(s string) func(string) string {
	return func(raw string) string { return strings.Replace(raw, `"stage": "propose"`, `"stage": "`+s+`"`, 1) }
}

func TestEngine_NotifyStageOnlyTells(t *testing.T) {
	h := newHarness(t)
	r := h.create(stage("notify"))
	h.fire("n1", "RTL", "Film")

	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultNotified || runs[0].EventKey != "n1" {
		t.Fatalf("runs: %+v", runs)
	}
	if len(h.prop.made) != 0 {
		t.Errorf("proposals: %+v", h.prop.made)
	}
	for _, c := range h.f.called {
		if strings.HasPrefix(c, "plan:") {
			t.Errorf("the notify stage built a plan: %s", c)
		}
	}
	n := h.notices(NoticeWouldRun)
	if len(n) != 1 || n[0].Params["rule"] != float64(r.ID) || !strings.Contains(n[0].Params["text"].(string), "adscan.run") ||
		!strings.Contains(n[0].Params["text"].(string), "Scanned Film") {
		t.Errorf("notice: %+v", n)
	}
}

func TestEngine_NonMatchingEventLeavesNoTrace(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	h.fire("n1", "Arte", "x") // where: service in [ZDF HD, RTL]
	if len(h.runs(r.ID)) != 0 || len(h.prop.made) != 0 {
		t.Errorf("a non-matching event left a trace")
	}
}

func TestEngine_ProposeStageMakesOneProposalPerPlanAction(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	h.fire("n1", "RTL", "Film")

	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultProposed || runs[0].Changes != 1 {
		t.Fatalf("runs: %+v", runs)
	}
	if len(h.prop.made) != 1 || h.prop.made[0].Cap != "adscan.run" || h.prop.made[0].Rule != r.ID ||
		h.prop.made[0].Input != `{"recording":"Film"}` {
		t.Errorf("proposals: %+v", h.prop.made)
	}
	if n := h.notices(NoticeProposed); len(n) != 1 || n[0].Params["count"] != float64(1) {
		t.Errorf("notice: %+v", n)
	}
	// The rule's own notify action is sent too.
	if n := h.notices(NoticeWouldRun); len(n) != 1 || n[0].Params["text"] != "Scanned Film" {
		t.Errorf("notify action: %+v", n)
	}
	// Planned as the owner, with the rule key.
	for _, k := range h.f.keys {
		if k != fmt.Sprintf("rule:%d", r.ID) {
			t.Errorf("caller key %q", k)
		}
	}
}

func TestEngine_AtMostOncePerRulePerEvent(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	other := h.create(func(s string) string { // not a twin: another limit
		return strings.Replace(strings.Replace(s, "Ads after a recording", "Second", 1), `"perDay": 20`, `"perDay": 21`, 1)
	})
	h.fire("n7", "RTL", "Film")
	h.fire("n7", "RTL", "Film") // delivered twice
	h.fire("n8", "RTL", "Film") // a different event

	if got := len(h.runs(r.ID)); got != 2 {
		t.Errorf("rule 1 ran %d times, want 2 (n7 once, n8)", got)
	}
	if got := len(h.runs(other.ID)); got != 2 {
		t.Errorf("rule 2 ran %d times", got)
	}
	if len(h.prop.made) != 4 {
		t.Errorf("proposals: %d", len(h.prop.made))
	}
	// Without a Ref the key is event + second + parameters.
	h.eng.handle(context.Background(), work{occ: occ("RTL", "Z")})
	h.eng.handle(context.Background(), work{occ: occ("RTL", "Z")})
	if got := len(h.runs(r.ID)); got != 3 {
		t.Errorf("ref-less duplicate ran again: %d", got)
	}
}

func TestEngine_ConditionsFalseIsNotAFailure(t *testing.T) {
	h := newHarness(t)
	h.f.reads["disk.free"] = capability.Result{Rows: []any{diskRow{"a", 95}}}
	r := h.create(nil)
	for i := 0; i < 5; i++ {
		h.fire(fmt.Sprintf("n%d", i), "RTL", "Film")
	}
	runs := h.runs(r.ID)
	if len(runs) != 5 || runs[0].Result != ResultConditions || !strings.Contains(runs[0].Detail, "disk.free") {
		t.Fatalf("runs: %+v", runs)
	}
	got, _ := h.svc.Get(context.Background(), h.owner, admin(), r.ID)
	if !got.Enabled || got.Failures != 0 || len(h.prop.made) != 0 {
		t.Errorf("rule: %+v proposals %d", got, len(h.prop.made))
	}
	// And these runs do not use up the day.
	if n, _ := h.svc.Store.CountRuleRunsSince(context.Background(), r.ID, h.now.Add(-24*time.Hour)); n != 0 {
		t.Errorf("counted %d", n)
	}
}

func TestEngine_PausesItselfAfterThreeFailuresInARow(t *testing.T) {
	h := newHarness(t)
	h.f.errs["adscan.run"] = &capability.Error{Code: capability.CodeConflict}
	r := h.create(nil)
	h.fire("n1", "RTL", "A")
	h.fire("n2", "RTL", "B")
	got, _ := h.svc.Get(context.Background(), h.owner, admin(), r.ID)
	if !got.Enabled || got.Failures != 2 {
		t.Fatalf("after two: %+v", got)
	}
	// A success in between resets the count.
	delete(h.f.errs, "adscan.run")
	h.fire("n3", "RTL", "C")
	if got, _ = h.svc.Get(context.Background(), h.owner, admin(), r.ID); got.Failures != 0 {
		t.Fatalf("reset: %+v", got)
	}
	h.f.errs["adscan.run"] = &capability.Error{Code: capability.CodeConflict}
	h.fire("n4", "RTL", "D")
	h.fire("n5", "RTL", "E")
	if got, _ = h.svc.Get(context.Background(), h.owner, admin(), r.ID); !got.Enabled {
		t.Fatalf("paused early: %+v", got)
	}
	h.fire("n6", "RTL", "F")
	got, _ = h.svc.Get(context.Background(), h.owner, admin(), r.ID)
	if got.Enabled || got.PausedReason != ReasonFailures {
		t.Fatalf("not paused: %+v", got)
	}
	if n := h.notices(NoticePaused + "Failures"); len(n) != 1 {
		t.Errorf("notice: %+v", n)
	}
	// A paused rule does not run.
	before := len(h.runs(r.ID))
	delete(h.f.errs, "adscan.run")
	h.fire("n7", "RTL", "G")
	if len(h.runs(r.ID)) != before {
		t.Error("a paused rule ran")
	}
	if len(h.prop.made) != 1 { // only n3 succeeded
		t.Errorf("proposals: %d", len(h.prop.made))
	}
}

func TestEngine_PlanningMoreThanTheLimitPausesAtOnce(t *testing.T) {
	h := newHarness(t)
	h.f.plans["adscan.run"] = planWith(9) // maxChanges 5
	r := h.create(nil)
	h.fire("n1", "RTL", "A")

	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultFailed || !strings.Contains(runs[0].Detail, "maxChanges") {
		t.Fatalf("runs: %+v", runs)
	}
	got, _ := h.svc.Get(context.Background(), h.owner, admin(), r.ID)
	if got.Enabled || got.PausedReason != ReasonLimit {
		t.Errorf("rule: %+v", got)
	}
	if len(h.prop.made) != 0 {
		t.Error("a proposal was made past the limit")
	}
	if n := h.notices(NoticePaused + "Limit"); len(n) != 1 {
		t.Errorf("notice: %+v", n)
	}
}

func TestEngine_PerDayHoldsAndTellsOnce(t *testing.T) {
	h := newHarness(t)
	r := h.create(func(s string) string { return strings.Replace(s, `"perDay": 20`, `"perDay": 2`, 1) })
	for i := 0; i < 5; i++ {
		h.fire(fmt.Sprintf("n%d", i), "RTL", "Film")
	}
	if len(h.prop.made) != 2 {
		t.Errorf("proposals: %d", len(h.prop.made))
	}
	held := 0
	for _, run := range h.runs(r.ID) {
		if run.Result == ResultHeld {
			held++
		}
	}
	if held != 3 {
		t.Errorf("held: %d", held)
	}
	if n := h.notices(NoticeHeld + "PerDay"); len(n) != 1 {
		t.Errorf("notices: %+v", n)
	}
	// The rule stays on; tomorrow it runs again.
	got, _ := h.svc.Get(context.Background(), h.owner, admin(), r.ID)
	if !got.Enabled {
		t.Error("perDay paused the rule")
	}
	h.now = h.now.Add(25 * time.Hour) // the next local day, whatever the zone
	h.fire("n9", "RTL", "Film")
	if len(h.prop.made) != 3 {
		t.Errorf("proposals the next day: %d", len(h.prop.made))
	}
}

func TestEngine_LoopGuard(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	h.eng.Chain = func(capability.Occurrence) string { return fmt.Sprintf("rule:99,rule:%d", r.ID) }
	h.fire("n1", "RTL", "A")
	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultLoop || len(h.prop.made) != 0 {
		t.Fatalf("runs %+v proposals %d", runs, len(h.prop.made))
	}
	// Another rule's chain is no obstacle, and is carried on.
	h.eng.Chain = func(capability.Occurrence) string { return "rule:99" }
	h.fire("n2", "RTL", "A")
	runs = h.runs(r.ID)
	if runs[0].Result != ResultProposed || runs[0].Chain != fmt.Sprintf("rule:99,rule:%d", r.ID) {
		t.Errorf("run: %+v", runs[0])
	}
}

func TestEngine_InvalidAgainstTheCatalogFailsAndCounts(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	// The catalog lost the capability since the rule was saved.
	h.eng.Eval.Catalog = &onlyEvents{h.reg}
	h.fire("n1", "RTL", "A")
	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultFailed || !strings.Contains(runs[0].Detail, "catalog") {
		t.Fatalf("runs: %+v", runs)
	}
	if len(h.f.called) != 0 {
		t.Errorf("an invalid rule called the backend: %v", h.f.called)
	}
}

// onlyEvents is a catalog without reads and plans.
type onlyEvents struct{ r *capability.Registry }

func (o *onlyEvents) Get(id string) (capability.Entry, bool) {
	e, ok := o.r.Get(id)
	if !ok || e.Kind != capability.Event {
		return capability.Entry{}, false
	}
	return e, true
}

func TestEngine_OwnerWhoLostThePermissionDoesNotRun(t *testing.T) {
	h := newHarness(t)
	r := h.create(nil)
	// Demote the owner to a viewer: no automation.manage.
	u := h.owner
	u.Role = store.RoleUser
	h.eng.Users = func(context.Context, int64) (store.User, error) { return u, nil }
	h.fire("n1", "RTL", "A")
	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultNotAllowed || len(h.prop.made) != 0 || len(h.f.called) != 0 {
		t.Fatalf("runs %+v proposals %d calls %v", runs, len(h.prop.made), h.f.called)
	}
}

const nightly = `{
  "name": "Nightly",
  "trigger": {"time": "02:30"},
  "actions": [{"plan": "adscan.run", "input": {"recording": "all"}}],
  "stage": "propose",
  "limits": {"perDay": 5, "maxChanges": 5}
}`

func TestEngine_TimeTriggerAcrossTheAutumnChange(t *testing.T) {
	ber, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata")
	}
	h := newHarness(t)
	h.eng.Zone = func(context.Context, store.User) *time.Location { return ber }
	st, err := h.svc.Create(context.Background(), h.owner, admin(), []byte(nightly))
	if err != nil {
		t.Fatal(err)
	}
	drain := func() {
		for {
			select {
			case w := <-h.eng.work:
				h.eng.handle(context.Background(), w)
			default:
				return
			}
		}
	}
	at := func(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, time.UTC) }

	// 25 Oct 2026: 02:30 happens twice (00:30 UTC and 01:30 UTC); it fires once.
	h.now = at(2026, 10, 25, 0, 31)
	h.eng.dueSlots(context.Background(), at(2026, 10, 24, 12, 0), at(2026, 10, 25, 3, 0))
	drain()
	// Looking again over the same stretch fires nothing new.
	h.eng.dueSlots(context.Background(), at(2026, 10, 24, 12, 0), at(2026, 10, 25, 3, 0))
	drain()
	runs := h.runs(st.ID)
	if len(runs) != 1 || runs[0].EventKey != "time:2026-10-25T00:30:00Z" || runs[0].Result != ResultProposed {
		t.Fatalf("autumn: %+v", runs)
	}
	// The next evening it is 01:30 UTC again (CET).
	h.eng.dueSlots(context.Background(), at(2026, 10, 25, 3, 0), at(2026, 10, 26, 2, 0))
	drain()
	runs = h.runs(st.ID)
	if len(runs) != 2 || runs[0].EventKey != "time:2026-10-26T01:30:00Z" {
		t.Fatalf("next day: %+v", runs)
	}
	// Nothing is due between two slots.
	h.eng.dueSlots(context.Background(), at(2026, 10, 26, 2, 0), at(2026, 10, 26, 20, 0))
	drain()
	if len(h.runs(st.ID)) != 2 {
		t.Error("fired between slots")
	}
	// A paused time rule is not scheduled.
	if err := h.svc.Store.SetRuleEnabled(context.Background(), st.ID, false, "paused by test"); err != nil {
		t.Fatal(err)
	}
	h.eng.dueSlots(context.Background(), at(2026, 10, 26, 20, 0), at(2026, 10, 27, 12, 0))
	drain()
	if len(h.runs(st.ID)) != 2 {
		t.Error("a paused rule was scheduled")
	}
}

func TestEngine_RunEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.eng.work = nil
	h.eng.Tick = time.Hour
	r := h.create(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.eng.Run(ctx); close(done) }()

	// Wait until the engine has subscribed.
	deadline := time.Now().Add(5 * time.Second)
	body := json.RawMessage(`{"service":"RTL","name":"Film","secret":"x"}`)
	at := time.Now()
	for len(h.runs(r.ID)) == 0 && time.Now().Before(deadline) {
		h.reg.FeedID("recording.finished", body, at)
		time.Sleep(20 * time.Millisecond)
	}
	// The same occurrence fed again and again is one run (same key).
	for i := 0; i < 5; i++ {
		h.reg.FeedID("recording.finished", body, at)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done
	runs := h.runs(r.ID)
	if len(runs) != 1 || runs[0].Result != ResultProposed {
		t.Fatalf("runs: %+v", runs)
	}
	// Secret fields never reach a rule.
	if len(h.prop.made) != 1 || strings.Contains(h.prop.made[0].Input, "secret") {
		t.Errorf("proposals: %+v", h.prop.made)
	}
}

func TestEngine_RunnerIsBoundedAndIsolated(t *testing.T) {
	h := newHarness(t)
	// A panicking proposer must not take the engine down.
	h.eng.Proposer = panicProposer{}
	r := h.create(nil)
	h.eng.work = make(chan work, 2)
	for i := 0; i < 5; i++ {
		h.eng.enqueue(capability.Occurrence{ID: "recording.finished", Ref: fmt.Sprintf("n%d", i), Params: map[string]any{"service": "RTL", "name": "x"}})
	}
	if got := len(h.eng.work); got != 2 {
		t.Errorf("queue holds %d, want 2 (rest dropped)", got)
	}
	w := <-h.eng.work
	h.eng.handle(context.Background(), w) // recovers
	if runs := h.runs(r.ID); len(runs) != 1 || runs[0].Result != ResultPending {
		// The panic cut the run short; a restart marks it interrupted.
		t.Fatalf("runs: %+v", runs)
	}
	if n, err := h.svc.Store.InterruptRuleRuns(context.Background()); err != nil || n != 1 {
		t.Errorf("interrupt: %d %v", n, err)
	}
	if runs := h.runs(r.ID); runs[0].Result != ResultInterrupted {
		t.Errorf("runs: %+v", runs)
	}
}

type panicProposer struct{}

func (panicProposer) FromRule(context.Context, store.User, int64, string, json.RawMessage, string) error {
	panic("boom")
}

// F-040: an event registered after the engine started (a declarative
// extension) reaches the rules; one removed is no longer subscribed.
func TestEngine_FollowsEventsRegisteredAfterItStarted(t *testing.T) {
	h := newHarness(t)
	h.eng.work = nil
	h.eng.Tick = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.eng.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	// wait until the engine has subscribed to the built-in events
	deadline := time.Now().Add(5 * time.Second)
	for h.reg.Subscribers("recording.finished") == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := h.reg.Register(capability.Entry{ID: "extension.demo.hot", Kind: capability.Event, Hub: "extensions", Perm: perm.Watch,
		Title: "Hot", Description: "d", Output: &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{"value": {Type: capability.Number}}}}); err != nil {
		t.Fatal(err)
	}
	r := h.create(func(string) string {
		return `{"name":"Hot","trigger":{"event":"extension.demo.hot"},"actions":[{"notify":"hot"}],"stage":"propose","limits":{"perDay":20,"maxChanges":5}}`
	})
	if h.reg.Subscribers("extension.demo.hot") == 0 {
		t.Fatal("the engine did not subscribe to the event registered after it started")
	}
	for len(h.runs(r.ID)) == 0 && time.Now().Before(deadline) {
		h.reg.FeedID("extension.demo.hot", json.RawMessage(`{"value":60}`), time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	if len(h.runs(r.ID)) == 0 {
		t.Fatal("the rule never ran")
	}
	h.reg.Unregister("extension.demo.hot")
	if h.reg.Subscribers("extension.demo.hot") != 0 {
		t.Error("the subscription of a removed event stays")
	}
}
