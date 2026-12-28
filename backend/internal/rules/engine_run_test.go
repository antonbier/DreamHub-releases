package rules

import (
	"context"
	"errors"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// R4 tests: the run stage, its envelope and every way it must refuse to act.

type applyCall struct {
	User   int64
	Plan   string
	Source string
}

type fakeApplier struct {
	mu    sync.Mutex
	calls []applyCall
	err   error
	order *[]string
}

func (a *fakeApplier) ApplySource(_ context.Context, u store.User, id, source string) (plan.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.order != nil {
		*a.order = append(*a.order, "apply:"+id)
	}
	if a.err != nil {
		return plan.Result{}, a.err
	}
	a.calls = append(a.calls, applyCall{u.ID, id, source})
	return plan.Result{PlanID: id}, nil
}

func (a *fakeApplier) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

type runH struct {
	*harness
	app    *fakeApplier
	sw     Switches
	hold   string
	order  []string
	sleeps []time.Duration
	plans  map[string]plan.Plan // by id, for the property test
}

func timerPlan() plan.Plan {
	return plan.Plan{ID: "plan-timer", Changes: []plan.Change{{Type: "timer.create"}}}
}

func newRunHarness(t *testing.T) *runH {
	t.Helper()
	h := &runH{harness: newHarness(t), sw: Switches{RunEnabled: true}, plans: map[string]plan.Plan{}}
	h.svc.Store.SetClock(func() time.Time { return h.now })
	obj := func(p map[string]*capability.Schema) *capability.Schema {
		return &capability.Schema{Type: capability.Object, Properties: p, Required: []string{"name"}}
	}
	nop := func(context.Context, capability.Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil }
	h.reg.MustRegister(capability.Entry{ID: "timer.create", Kind: capability.Plan, Hub: "timer", Perm: perm.TimersPlan,
		Title: "Timer", Description: "d", Plan: nop, SafeToAutomate: true, Input: obj(map[string]*capability.Schema{"name": str(200)})})
	h.reg.MustRegister(capability.Entry{ID: "ext.plug.on", Kind: capability.Plan, Hub: "extensions", Perm: perm.Control,
		Title: "Plug on", Description: "d", Plan: nop, SafeToAutomate: true, Fingerprint: "fp1"})
	h.reg.MustRegister(capability.Entry{ID: "ext.plug.off", Kind: capability.Plan, Hub: "extensions", Perm: perm.Control,
		Title: "Plug off", Description: "d", Plan: nop, SafeToAutomate: false, Fingerprint: "fp2"})
	h.reg.MustRegister(capability.Entry{ID: "ext.nas.sleep", Kind: capability.Plan, Hub: "extensions", Perm: perm.System,
		Title: "Sleep", Description: "d", Plan: nop, SafeToAutomate: true, Fingerprint: "fp3"})
	// A core plan an author flagged safe is still not runnable: the list is DreamHub's.
	h.reg.MustRegister(capability.Entry{ID: "timer.delete", Kind: capability.Plan, Hub: "timer", Perm: perm.TimersPlan,
		Title: "Delete", Description: "d", Plan: nop, SafeToAutomate: true, Input: obj(map[string]*capability.Schema{"name": str(200)})})
	h.f.plans["timer.create"] = timerPlan()
	h.f.plans["ext.plug.on"] = plan.Plan{ID: "plan-plug", Changes: []plan.Change{{Type: "extension.http"}}}
	h.app = &fakeApplier{order: &h.order}
	h.eng.Applier = h.app
	h.eng.Chain = h.eng.ChainOf
	h.eng.Switches = func(context.Context, store.User) Switches { return h.sw }
	h.eng.Hold = func(context.Context) string { return h.hold }
	h.eng.Sleep = func(_ context.Context, d time.Duration) {
		h.sleeps = append(h.sleeps, d)
		h.order = append(h.order, "sleep")
	}
	return h
}

const runRule = `{
  "name": "Record it",
  "trigger": {"event": "recording.finished"},
  "conditions": [],
  "actions": [{"plan": "timer.create", "input": {"name": "$trigger.name"}}],
  "stage": "propose",
  "limits": {"perDay": 10, "maxChanges": 2}
}`

func (h *runH) createRun(raw string) Stored {
	h.t.Helper()
	st, err := h.svc.Create(context.Background(), h.owner, admin(), []byte(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	return h.confirm(st)
}

func (h *runH) confirm(st Stored) Stored {
	h.t.Helper()
	v, err := h.svc.Envelope(context.Background(), h.owner, admin(), st.ID)
	if err != nil || len(v.Issues) > 0 {
		h.t.Fatalf("envelope: %v %+v", err, v.Issues)
	}
	out, err := h.svc.ConfirmRun(context.Background(), h.owner, admin(), st.ID, v.Hash)
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *runH) stored(id int64) Stored {
	h.t.Helper()
	st, err := h.svc.Get(context.Background(), h.owner, admin(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func (h *runH) advance(d time.Duration) { h.now = h.now.Add(d) }

func lastResult(t *testing.T, h *runH, id int64) store.RuleRun {
	t.Helper()
	runs := h.runs(id)
	if len(runs) == 0 {
		t.Fatal("no run recorded")
	}
	return runs[0]
}

// --- confirmation -----------------------------------------------------------

func TestR4_RunStageOnlyThroughConfirmation(t *testing.T) {
	h := newRunHarness(t)
	ctx := context.Background()
	st, err := h.svc.Create(ctx, h.owner, admin(), []byte(runRule))
	if err != nil {
		t.Fatal(err)
	}
	// None of the ordinary paths can reach the run stage.
	if _, err := h.svc.Create(ctx, h.owner, admin(), []byte(strings.Replace(runRule, `"propose"`, `"run"`, 1))); !errors.Is(err, ErrStageRun) {
		t.Errorf("create at run: %v", err)
	}
	if _, err := h.svc.SetStage(ctx, h.owner, admin(), st.ID, Run); !errors.Is(err, ErrStageRun) {
		t.Errorf("set stage run: %v", err)
	}
	if _, err := h.svc.Update(ctx, h.owner, admin(), st.ID, []byte(strings.Replace(runRule, `"propose"`, `"run"`, 1))); !errors.Is(err, ErrStageRun) {
		t.Errorf("update to run: %v", err)
	}
	// A wrong or empty hash confirms nothing.
	for _, hash := range []string{"", "deadbeef"} {
		if _, err := h.svc.ConfirmRun(ctx, h.owner, admin(), st.ID, hash); !errors.Is(err, ErrEnvelopeChanged) {
			t.Errorf("hash %q: %v", hash, err)
		}
	}
	if got := h.stored(st.ID); got.Rule.Stage != Propose || got.Envelope != "" {
		t.Fatalf("a refused confirmation changed the rule: %+v", got)
	}
	got := h.confirm(st)
	if got.Rule.Stage != Run || got.Envelope == "" {
		t.Fatalf("confirmed: %+v", got)
	}
	// Another profile cannot confirm it; a profile without the permission neither.
	other := store.User{ID: h.owner.ID + 1000, Role: store.RoleAdmin}
	if _, err := h.svc.ConfirmRun(ctx, other, admin(), st.ID, got.Envelope); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other profile: %v", err)
	}
	if _, err := h.svc.ConfirmRun(ctx, h.owner, perm.Set{}, st.ID, got.Envelope); !errors.Is(err, ErrForbidden) {
		t.Errorf("no permission: %v", err)
	}
	// Any edit drops the confirmation and the stage.
	edited, err := h.svc.Update(ctx, h.owner, admin(), st.ID, []byte(strings.Replace(runRule, `"perDay": 10`, `"perDay": 11`, 1)))
	if err != nil || edited.Envelope != "" || edited.Rule.Stage == Run {
		t.Fatalf("edit: %v %+v", err, edited)
	}
}

func TestR4_WhatMayEverRunOnItsOwn(t *testing.T) {
	h := newRunHarness(t)
	ctx := context.Background()
	mk := func(action, limits string) Stored {
		raw := `{"name":"x","trigger":{"event":"recording.finished"},"conditions":[],"actions":[` + action + `],"stage":"propose","limits":` + limits + `}`
		st, err := h.svc.Create(ctx, h.owner, admin(), []byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return st
	}
	issues := func(st Stored) []Issue {
		v, err := h.svc.Envelope(ctx, h.owner, admin(), st.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.Issues
	}
	lim := `{"perDay":5,"maxChanges":2}`
	cases := map[string]string{
		"adscan.run not SafeToAutomate":         `{"plan":"adscan.run","input":{"recording":"a"}}`,
		"core plan flagged safe but not listed": `{"plan":"timer.delete","input":{"name":"a"}}`,
		"extension action not flagged":          `{"plan":"ext.plug.off"}`,
		"extension action needing system":       `{"plan":"ext.nas.sleep"}`,
		"no plan action at all":                 `{"notify":"hello"}`,
	}
	for name, action := range cases {
		st := mk(action, lim)
		if len(issues(st)) == 0 {
			t.Errorf("%s: confirmable", name)
		}
		if _, err := h.svc.ConfirmRun(ctx, h.owner, admin(), st.ID, "whatever"); err == nil {
			t.Errorf("%s: confirmed", name)
		}
		if got := h.stored(st.ID); got.Rule.Stage == Run {
			t.Errorf("%s: stage run", name)
		}
	}
	// Limits above the run stage's ceilings.
	if len(issues(mk(`{"plan":"timer.create","input":{"name":"a"}}`, `{"perDay":25,"maxChanges":2}`))) == 0 {
		t.Error("perDay above the run ceiling accepted")
	}
	if len(issues(mk(`{"plan":"timer.create","input":{"name":"a"}}`, `{"perDay":5,"maxChanges":11}`))) == 0 {
		t.Error("maxChanges above the run ceiling accepted")
	}
	// The allowed ones.
	for _, a := range []string{`{"plan":"timer.create","input":{"name":"a"}}`, `{"plan":"ext.plug.on"}`} {
		if is := issues(mk(a, lim)); len(is) != 0 {
			t.Errorf("%s: %+v", a, is)
		}
	}
}

func TestR4_EnvelopeHashCoversEverythingTheRunDependsOn(t *testing.T) {
	h := newRunHarness(t)
	ctx := context.Background()
	st := h.createRun(`{"name":"x","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"ext.plug.on"}],"stage":"propose","limits":{"perDay":5,"maxChanges":2}}`)
	if !EnvelopeOK(st, h.reg) {
		t.Fatal("a fresh confirmation does not hold")
	}
	replace := func(mod func(e capability.Entry) capability.Entry) {
		e, _ := h.reg.Get("ext.plug.on")
		h.reg.Unregister("ext.plug.on")
		h.reg.MustRegister(mod(e))
	}
	orig, _ := h.reg.Get("ext.plug.on")
	restore := func() { replace(func(capability.Entry) capability.Entry { return orig }) }

	replace(func(e capability.Entry) capability.Entry { e.Fingerprint = "changed"; return e }) // the manifest's action changed
	if EnvelopeOK(h.stored(st.ID), h.reg) {
		t.Error("a changed extension action kept the confirmation")
	}
	restore()
	replace(func(e capability.Entry) capability.Entry { e.SafeToAutomate = false; return e })
	if EnvelopeOK(h.stored(st.ID), h.reg) {
		t.Error("SafeToAutomate switched off kept the confirmation")
	}
	restore()
	replace(func(e capability.Entry) capability.Entry {
		e.Input = &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{"x": str(5)}}
		return e
	})
	if EnvelopeOK(h.stored(st.ID), h.reg) {
		t.Error("a changed input schema kept the confirmation")
	}
	restore()
	if !EnvelopeOK(h.stored(st.ID), h.reg) {
		t.Error("restoring the capability should restore the confirmation")
	}
	_ = ctx
}

func TestR4_EnvelopeDoesNotTrustSafeToAutomateAlone(t *testing.T) {
	// SafeToAutomate is the author's word. Confirmed by the person it counts;
	// unconfirmed (different hash), or on a capability DreamHub does not list,
	// it does nothing.
	h := newRunHarness(t)
	st := h.createRun(runRule)
	if st.Rule.Stage != Run {
		t.Fatal("setup")
	}
	h.eng.Chain = h.eng.ChainOf
	// Take away the person's confirmation behind the engine's back.
	if err := h.svc.Store.SetRuleEnvelope(context.Background(), st.ID, ""); err != nil {
		t.Fatal(err)
	}
	h.fire("n1", "RTL", "Film")
	if h.app.count() != 0 {
		t.Fatal("applied without a confirmed envelope")
	}
	if got := h.stored(st.ID); got.Rule.Stage != Propose || got.Envelope != "" {
		t.Errorf("not demoted: %+v", got)
	}
	if len(h.notices(NoticeEnvelope)) != 1 || len(h.prop.made) != 1 {
		t.Errorf("notices %v proposals %v", h.notices(NoticeEnvelope), h.prop.made)
	}
}

// --- the run ------------------------------------------------------------------

func TestR4_AutomaticRunAppliesAndIsLogged(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.fire("n1", "RTL", "Film")

	if h.app.count() != 1 || h.app.calls[0].Source != "rule:"+itoa(st.ID) || h.app.calls[0].User != h.owner.ID || h.app.calls[0].Plan != "plan-timer" {
		t.Fatalf("applied: %+v", h.app.calls)
	}
	run := lastResult(t, h, st.ID)
	if run.Result != ResultRan || run.Changes != 1 || run.Detail != "timer.create" {
		t.Fatalf("run: %+v", run)
	}
	if len(h.prop.made) != 0 {
		t.Errorf("a proposal was made for a run that applied: %+v", h.prop.made)
	}
	if n := h.notices(NoticeRan); len(n) != 1 || n[0].Params["count"] != float64(1) {
		t.Errorf("notices: %+v", h.notes)
	}
	log, _ := h.svc.Store.Changes(context.Background(), 10)
	found := false
	for _, c := range log {
		if c.Action == "rule.run" && strings.Contains(string(c.Detail), `"source":"rule:`+itoa(st.ID)+`"`) && strings.Contains(c.Summary, "Record it") {
			found = true
		}
	}
	if !found {
		t.Errorf("change log: %+v", log)
	}
	if h.stored(st.ID).Rule.Stage != Run {
		t.Error("a good run changed the stage")
	}
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func TestR4_NothingRunsWhenSwitchedOffOrBusy(t *testing.T) {
	want := map[string]string{"kill switch off": ReasonSwitchedOff, "recording": ReasonBusy, "box unreachable": ReasonBusy, "no applier": ReasonSwitchedOff, "no hold probe": ReasonBusy}
	for name, set := range map[string]func(*runH){
		"kill switch off": func(h *runH) { h.sw.RunEnabled = false },
		"recording":       func(h *runH) { h.hold = "recording" },
		"box unreachable": func(h *runH) { h.hold = "boxUnreachable" },
		"no applier":      func(h *runH) { h.eng.Applier = nil },
		"no hold probe":   func(h *runH) { h.eng.Hold = nil },
	} {
		h := newRunHarness(t)
		st := h.createRun(runRule)
		set(h)
		h.fire("n1", "RTL", "Film")
		if h.app.count() != 0 {
			t.Errorf("%s: applied", name)
		}
		run := lastResult(t, h, st.ID)
		if run.Result != ResultProposed || !strings.Contains(run.Detail, "held") || len(h.prop.made) != 1 {
			t.Errorf("%s: run %+v proposals %v", name, run, h.prop.made)
		}
		if len(h.notices(runHeldKey(want[name]))) != 1 {
			t.Errorf("%s: no notice", name)
		}
		if got := h.stored(st.ID); got.Rule.Stage != Run || got.Envelope == "" || !got.Enabled {
			t.Errorf("%s: the confirmation or the rule was lost: %+v", name, got)
		}
	}
}

func TestR4_PauseAllStopsEverything(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.sw.PauseAll = true
	h.fire("n1", "RTL", "Film")
	if h.app.count() != 0 || len(h.runs(st.ID)) != 0 || len(h.prop.made) != 0 {
		t.Fatal("something ran while everything is paused")
	}
}

func TestR4_LoopGuardMustBeConfiguredAndBlocksChains(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.eng.Chain = nil
	h.fire("n1", "RTL", "Film")
	if h.app.count() != 0 {
		t.Fatal("applied without a loop guard")
	}
	if got := h.stored(st.ID); got.Enabled || got.PausedReason != ReasonFailures {
		t.Errorf("a missing loop guard should pause the rule loudly: %+v", got)
	}

	// With the guard: the event a run causes (within the settle window) does
	// not start the same rule again; later it may.
	h2 := newRunHarness(t)
	st2 := h2.createRun(runRule)
	h2.fire("a", "RTL", "Film")
	if h2.app.count() != 1 {
		t.Fatal("setup")
	}
	h2.advance(10 * time.Second)
	h2.fire("b", "RTL", "Film") // "caused" by the run
	if r := lastResult(t, h2, st2.ID); r.Result != ResultLoop || h2.app.count() != 1 {
		t.Fatalf("loop: %+v", r)
	}
	if !strings.Contains(lastResult(t, h2, st2.ID).Chain, "rule:"+itoa(st2.ID)) {
		t.Error("the chain is not recorded")
	}
	if got := h2.eng.ChainOf(capability.Occurrence{}); got != "rule:"+itoa(st2.ID) {
		t.Errorf("chain %q", got)
	}
	h2.advance(RunSettle + time.Second)
	if got := h2.eng.ChainOf(capability.Occurrence{}); got != "" {
		t.Errorf("chain after the settle time: %q", got)
	}
}

func TestR4_AChainOfTwoRulesStopsAtTheFirstRepeat(t *testing.T) {
	// A's action -> event -> B; B's action -> event -> A must not start A.
	h := newRunHarness(t)
	a := h.createRun(runRule)
	b := h.createRun(strings.Replace(runRule, "Record it", "Second", 1))
	h.fire("1", "RTL", "x") // both rules start; each is "active" afterwards
	h.advance(time.Second)
	h.fire("2", "RTL", "x")
	for _, id := range []int64{a.ID, b.ID} {
		if r := lastResult(t, h, id); r.Result != ResultLoop {
			t.Errorf("rule %d: %+v", id, r)
		}
	}
	if h.app.count() != 2 {
		t.Errorf("applied %d", h.app.count())
	}
}

func TestR4_PlanOutsideTheEnvelopeBecomesAProposal(t *testing.T) {
	cases := map[string]plan.Plan{
		"a change type the capability never makes": {ID: "p", Changes: []plan.Change{{Type: "timer.delete"}}},
		"a warning a person should read":           {ID: "p", Changes: []plan.Change{{Type: "timer.create"}}, Warnings: []status.Problem{{}}},
	}
	for name, p := range cases {
		h := newRunHarness(t)
		st := h.createRun(runRule)
		h.f.plans["timer.create"] = p
		h.fire("n1", "RTL", "Film")
		if h.app.count() != 0 {
			t.Errorf("%s: applied", name)
		}
		if r := lastResult(t, h, st.ID); r.Result != ResultProposed || len(h.prop.made) != 1 {
			t.Errorf("%s: %+v / %v", name, r, h.prop.made)
		}
		if n := h.notices(runHeldKey(ReasonOutside)); len(n) != 1 {
			t.Errorf("%s: notice %+v", name, h.notes)
		}
	}
}

func TestR4_FirstFailureAndLimitBreachPause(t *testing.T) {
	// The apply fails: stop, pause at once.
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.app.err = plan.ErrStale
	h.fire("n1", "RTL", "Film")
	got := h.stored(st.ID)
	if got.Enabled || got.PausedReason != ReasonFailures {
		t.Fatalf("not paused on the first failure: %+v", got)
	}
	if r := lastResult(t, h, st.ID); r.Result != ResultFailed || !strings.Contains(r.Detail, "action 1") {
		t.Errorf("run: %+v", r)
	}
	if len(h.notices(NoticePaused+"Failures")) != 1 {
		t.Errorf("notices: %+v", h.notes)
	}

	// The plan changes more than the rule declared: paused with reason limit.
	h = newRunHarness(t)
	st = h.createRun(runRule)
	h.f.plans["timer.create"] = plan.Plan{ID: "p", Changes: []plan.Change{{Type: "timer.create"}, {Type: "timer.create"}, {Type: "timer.create"}}}
	h.fire("n1", "RTL", "Film")
	if got := h.stored(st.ID); got.Enabled || got.PausedReason != ReasonLimit || h.app.count() != 0 {
		t.Fatalf("limit: %+v applied %d", got, h.app.count())
	}

	// perDay reached at the run stage pauses too.
	h = newRunHarness(t)
	st = h.createRun(strings.Replace(runRule, `"perDay": 10`, `"perDay": 1`, 1))
	h.fire("n1", "RTL", "Film")
	h.advance(RunSettle + time.Minute)
	h.fire("n2", "RTL", "Film")
	if got := h.stored(st.ID); got.Enabled || got.PausedReason != ReasonLimit || h.app.count() != 1 {
		t.Fatalf("perDay: %+v applied %d", got, h.app.count())
	}
}

func TestR4_PartialRunStopsAtTheFailureAndCountsWhatWasApplied(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(`{"name":"two","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"timer.create","input":{"name":"a"}},{"wait":3},{"plan":"ext.plug.on"}],"stage":"propose","limits":{"perDay":5,"maxChanges":4}}`)
	n := 0
	h.eng.Applier = applierFunc(func(id string) error {
		n++
		if n == 2 {
			return errors.New("the plug did not answer")
		}
		return nil
	})
	h.fire("n1", "RTL", "Film")
	if want := []time.Duration{3 * time.Second}; len(h.sleeps) != 1 || h.sleeps[0] != want[0] {
		t.Errorf("waits: %v", h.sleeps)
	}
	r := lastResult(t, h, st.ID)
	if r.Result != ResultFailed || !strings.Contains(r.Detail, "applied before: 1") {
		t.Errorf("run: %+v", r)
	}
	applied, _ := h.svc.Store.AppliedSince(context.Background(), h.now.Add(-time.Hour))
	if len(applied) != 1 || applied[0].Applied != "timer.create" {
		t.Errorf("applied record: %+v", applied)
	}
	if h.stored(st.ID).Enabled {
		t.Error("not paused")
	}
}

type applierFunc func(id string) error

func (f applierFunc) ApplySource(_ context.Context, _ store.User, id, _ string) (plan.Result, error) {
	return plan.Result{PlanID: id}, f(id)
}

func TestR4_WaitsAreHonouredInOrder(t *testing.T) {
	h := newRunHarness(t)
	h.createRun(`{"name":"two","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"timer.create","input":{"name":"a"}},{"wait":7},{"plan":"ext.plug.on"}],"stage":"propose","limits":{"perDay":5,"maxChanges":4}}`)
	h.fire("n1", "RTL", "Film")
	want := []string{"apply:plan-timer", "sleep", "apply:plan-plug"}
	if strings.Join(h.order, ",") != strings.Join(want, ",") || h.sleeps[0] != 7*time.Second {
		t.Fatalf("order %v sleeps %v", h.order, h.sleeps)
	}
}

func TestR4_CapsPerRulePerHourAndMinimumInterval(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.fire("e0", "RTL", "x")
	// Too soon: a proposal, not a run, and the rule keeps running afterwards.
	h.advance(time.Minute)
	h.fire("e1", "RTL", "x")
	if r := lastResult(t, h, st.ID); r.Result != ResultProposed || h.app.count() != 1 {
		t.Fatalf("interval: %+v", r)
	}
	if n := h.notices(runHeldKey(ReasonInterval)); len(n) != 1 {
		t.Errorf("notice: %+v", h.notes)
	}
	// Spaced out, the per-hour cap (4) stops the fifth within the hour and pauses.
	for i := 2; i <= 4; i++ {
		h.advance(RunMinInterval + time.Second)
		h.fire("e"+itoa(int64(i)), "RTL", "x")
	}
	if h.app.count() != 4 {
		t.Fatalf("applied %d", h.app.count())
	}
	h.advance(RunMinInterval + time.Second)
	h.fire("e5", "RTL", "x")
	if got := h.stored(st.ID); got.Enabled || got.PausedReason != ReasonLimit || h.app.count() != 4 {
		t.Fatalf("hour cap: %+v applied %d", got, h.app.count())
	}
}

func TestR4_CapsPerExtensionOverAllRules(t *testing.T) {
	h := newRunHarness(t)
	plug := `{"name":"plug N","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"ext.plug.on"}],"stage":"propose","limits":{"perDay":10,"maxChanges":2}}`
	var ids []int64
	for _, n := range []string{"1", "2", "3", "4"} {
		ids = append(ids, h.createRun(strings.Replace(plug, "N", n, 1)).ID)
	}
	h.fire("a", "RTL", "x") // four rules apply at once: 4 for the extension
	h.advance(RunMinInterval + time.Second)
	h.eng.active = nil
	h.fire("b", "RTL", "x") // two of them... all four are due again: 4 more would make 8
	// The cap is 6 an hour for the extension, over all rules: the 7th and 8th are stopped.
	if h.app.count() != 6 {
		t.Fatalf("applied %d, want 6", h.app.count())
	}
	paused := 0
	for _, id := range ids {
		if !h.stored(id).Enabled {
			paused++
			if h.stored(id).PausedReason != ReasonLimit {
				t.Errorf("rule %d: %q", id, h.stored(id).PausedReason)
			}
		}
	}
	if paused != 2 {
		t.Errorf("%d rules paused, want 2", paused)
	}
}

func TestR4_ExtensionActionsTakeNoTriggerInput(t *testing.T) {
	h := newRunHarness(t)
	h.reg.Unregister("ext.plug.on")
	h.reg.MustRegister(capability.Entry{ID: "ext.plug.on", Kind: capability.Plan, Hub: "extensions", Perm: perm.Control,
		Title: "Plug", Description: "d", SafeToAutomate: true, Fingerprint: "x",
		Plan:  func(context.Context, capability.Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil },
		Input: &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{"who": str(200)}}})
	st, err := h.svc.Create(context.Background(), h.owner, admin(), []byte(`{"name":"x","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"ext.plug.on","input":{"who":"$trigger.name"}}],"stage":"propose","limits":{"perDay":5,"maxChanges":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := h.svc.Envelope(context.Background(), h.owner, admin(), st.ID)
	if len(v.Issues) == 0 {
		t.Fatal("an extension action fed from the trigger was confirmable")
	}
}

func TestR4_EnvelopeHashIsStable(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	a, _ := BuildEnvelope(h.stored(st.ID).Rule, st.UserID, h.reg)
	b, _ := BuildEnvelope(h.stored(st.ID).Rule, st.UserID, h.reg)
	if a.Hash() != b.Hash() || a.Hash() != st.Envelope {
		t.Fatal("the hash is not deterministic")
	}
	r := h.stored(st.ID).Rule
	r.Limits.PerDay++
	if c, _ := BuildEnvelope(r, st.UserID, h.reg); c.Hash() == a.Hash() {
		t.Error("the limits are not in the hash")
	}
	if c, _ := BuildEnvelope(h.stored(st.ID).Rule, st.UserID+1, h.reg); c.Hash() == a.Hash() {
		t.Error("the owner is not in the hash")
	}
}

func TestR4_ExtensionOf(t *testing.T) {
	for in, want := range map[string]string{"ext.plug.on": "ext.plug", "ext.a_b.c": "ext.a_b", "timer.create": "", "ext.x": "", "ext.": ""} {
		if got := ExtensionOf(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// --- found in the R4 review -----------------------------------------------

const twoStepRule = `{"name":"two","trigger":{"event":"recording.finished"},"conditions":[],"actions":[{"plan":"timer.create","input":{"name":"a"}},{"wait":3},{"notify":"done $trigger.name"},{"plan":"ext.plug.on"}],"stage":"propose","limits":{"perDay":5,"maxChanges":4}}`

func TestR4_PausingOrEditingStopsARunInTheMiddle(t *testing.T) {
	for name, act := range map[string]func(h *runH, id int64){
		"paused": func(h *runH, id int64) {
			if err := h.svc.SetEnabled(context.Background(), h.owner, admin(), id, false); err != nil {
				t.Fatal(err)
			}
		},
		"edited": func(h *runH, id int64) {
			if _, err := h.svc.Update(context.Background(), h.owner, admin(), id, []byte(strings.Replace(twoStepRule, `"perDay":5`, `"perDay":4`, 1))); err != nil {
				t.Fatal(err)
			}
		},
	} {
		h := newRunHarness(t)
		st := h.createRun(twoStepRule)
		h.eng.Sleep = func(context.Context, time.Duration) { act(h, st.ID) } // the person acts during the wait
		h.fire("n1", "RTL", "Film")
		if h.app.count() != 1 || h.app.calls[0].Plan != "plan-timer" {
			t.Errorf("%s: applied %+v", name, h.app.calls)
		}
		if r := lastResult(t, h, st.ID); r.Result != ResultInterrupted || !strings.Contains(r.Detail, "stopped before action 4") {
			t.Errorf("%s: run %+v", name, r)
		}
		applied, _ := h.svc.Store.AppliedSince(context.Background(), h.now.Add(-time.Hour))
		if len(applied) != 1 || applied[0].Applied != "timer.create" {
			t.Errorf("%s: the caps must count only what was applied: %+v", name, applied)
		}
		if len(h.notices(NoticeSaid)) != 1 {
			t.Errorf("%s: the rule's own message was not sent: %+v", name, h.notes)
		}
	}
}

func TestR4_CapsAreReservedBeforeTheFirstActionRuns(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(twoStepRule)
	var seen []store.AppliedRun
	h.eng.Applier = applierFunc(func(id string) error {
		if id == "plan-timer" { // the first of two actions is being applied
			seen, _ = h.svc.Store.AppliedSince(context.Background(), h.now.Add(-time.Hour))
		}
		return nil
	})
	h.fire("n1", "RTL", "Film")
	if len(seen) != 1 || seen[0].RuleID != st.ID || seen[0].Applied != "timer.create,ext.plug.on" {
		t.Fatalf("a run starting now would not see this one: %+v", seen)
	}
	// A run that ends without applying gives the reservation back.
	h2 := newRunHarness(t)
	st2 := h2.createRun(runRule)
	h2.f.plans["timer.create"] = plan.Plan{ID: "p", Changes: []plan.Change{{Type: "timer.delete"}}}
	h2.fire("n1", "RTL", "Film")
	if applied, _ := h2.svc.Store.AppliedSince(context.Background(), h2.now.Add(-time.Hour)); len(applied) != 0 {
		t.Errorf("reservation kept after the plan left the envelope: %+v", applied)
	}
	_ = st2
}

func TestR4_DemotionIsInTheChangeLog(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.reg.Unregister("timer.create")
	h.reg.MustRegister(capability.Entry{ID: "timer.create", Kind: capability.Plan, Hub: "timer", Perm: perm.TimersPlan,
		Title: "Timer", Description: "d", SafeToAutomate: true,
		Plan:  func(context.Context, capability.Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil },
		Input: &capability.Schema{Type: capability.Object, Required: []string{"name"}, Properties: map[string]*capability.Schema{"name": str(200), "extra": str(5)}}})
	h.fire("n1", "RTL", "Film")
	if h.app.count() != 0 || h.stored(st.ID).Rule.Stage != Propose {
		t.Fatalf("a changed capability kept the rule at run: %+v", h.stored(st.ID))
	}
	log, _ := h.svc.Store.Changes(context.Background(), 10)
	ok := false
	for _, c := range log {
		ok = ok || c.Action == "rule.envelopeBroken" && strings.Contains(string(c.Detail), `"source":"rule:`+itoa(st.ID)+`"`)
	}
	if !ok {
		t.Errorf("change log: %+v", log)
	}
}

// Property-style: whatever plan the hub hands back, an automatic run only
// applies one that is inside the confirmed envelope.
func TestR4_RandomPlansNeverLeaveTheEnvelope(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	env, _ := BuildEnvelope(h.stored(st.ID).Rule, st.UserID, h.reg)
	types := []string{"timer.create", "timer.delete", "extension.http", "recording.trash", ""}
	rnd := rand.New(rand.NewSource(7))
	var applied []plan.Plan
	h.eng.Applier = applierPlans{h, &applied}
	for i := 0; i < 300; i++ {
		p := plan.Plan{ID: "p" + strconv.Itoa(i)}
		for n := rnd.Intn(5); n > 0; n-- {
			p.Changes = append(p.Changes, plan.Change{Type: types[rnd.Intn(len(types))]})
		}
		if rnd.Intn(4) == 0 {
			p.Warnings = []status.Problem{{}}
		}
		h.f.plans["timer.create"] = p
		h.plans[p.ID] = p
		if err := h.svc.SetEnabled(context.Background(), h.owner, admin(), st.ID, true); err != nil {
			t.Fatal(err)
		}
		h.advance(26 * time.Hour) // a new day, a new hour
		h.fire("e"+strconv.Itoa(i), "RTL", "x")
	}
	if len(applied) == 0 {
		t.Fatal("the property test never applied anything; it proves nothing")
	}
	for _, p := range applied {
		if len(p.Warnings) > 0 || len(p.Changes) > env.Ceilings.MaxItems {
			t.Fatalf("applied a plan outside the envelope: %+v", p)
		}
		for _, c := range p.Changes {
			if !env.Allows("timer.create", c.Type) {
				t.Fatalf("applied a %q change: %+v", c.Type, p)
			}
		}
	}
}

type applierPlans struct {
	h       *runH
	applied *[]plan.Plan
}

func (a applierPlans) ApplySource(_ context.Context, _ store.User, id, _ string) (plan.Result, error) {
	*a.applied = append(*a.applied, a.h.plans[id])
	return plan.Result{PlanID: id}, nil
}

// F-038: the household switches are looked at again in the middle of a run:
// "pause all" or "automatic runs off" during a wait stops the next action and
// the next message.
func TestR4_HouseholdSwitchesStopARunDuringAWait(t *testing.T) {
	for name, flip := range map[string]func(h *runH){
		"pause all":          func(h *runH) { h.sw.PauseAll = true },
		"automatic runs off": func(h *runH) { h.sw.RunEnabled = false },
	} {
		h := newRunHarness(t)
		st := h.createRun(twoStepRule)
		h.eng.Sleep = func(context.Context, time.Duration) { flip(h) }
		h.fire("n1", "RTL", "Film")
		if h.app.count() != 1 {
			t.Errorf("%s: applied %+v, want only the first action", name, h.app.calls)
		}
		if r := lastResult(t, h, st.ID); r.Result != ResultInterrupted {
			t.Errorf("%s: run %+v", name, r)
		}
		if len(h.notices(NoticeSaid)) != 0 {
			t.Errorf("%s: a message went out after the switch: %+v", name, h.notes)
		}
	}
}

// F-039: the chain of an event is taken when it is queued. One that arrives
// while a rule's run is settling still carries that rule when a worker takes it
// much later, so it does not start the same rule again.
func TestR4_AQueuedEventKeepsTheLoopMarkerItArrivedWith(t *testing.T) {
	h := newRunHarness(t)
	st := h.createRun(runRule)
	h.fire("n1", "RTL", "Film")
	if h.app.count() != 1 {
		t.Fatalf("the first run should apply: %+v", h.app.calls)
	}
	h.eng.enqueue(capability.Occurrence{ID: "recording.finished", At: h.now, Ref: "n2", Params: map[string]any{"service": "RTL", "name": "Echo"}})
	h.advance(time.Hour) // the worker only gets to it long after the settle window and the minimum interval
	h.eng.handle(context.Background(), <-h.eng.work)
	if h.app.count() != 1 {
		t.Fatalf("the queued event started the rule again: %+v", h.app.calls)
	}
	var loop bool
	for _, r := range h.runs(st.ID) {
		loop = loop || r.Result == ResultLoop
	}
	if !loop {
		t.Fatalf("expected a %s run: %+v", ResultLoop, h.runs(st.ID))
	}
}
