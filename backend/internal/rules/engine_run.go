package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// This file is the run stage of the engine (R4): the only code in DreamHub
// that applies a plan without a person looking at it at that moment. The
// person looked earlier, at the whole envelope (envelope.go); everything
// here checks that the run is still inside it.

// runHeldKey is the notification key for a run that became a proposal.
func runHeldKey(reason string) string {
	return NoticeRunHeld + strings.ToUpper(reason[:1]) + reason[1:]
}

func (e *Engine) switches(ctx context.Context, owner store.User) Switches {
	if e.Switches == nil {
		return Switches{} // fail closed: the run stage is off
	}
	return e.Switches(ctx, owner)
}

// demote takes a rule whose confirmation no longer holds back to propose and
// says so. Nothing is deleted; the person can confirm the new envelope.
func (e *Engine) demote(ctx context.Context, st Stored) {
	r := st.Rule
	r.Stage = Propose
	if r.Conditions == nil {
		r.Conditions = []Condition{}
	}
	body, err := json.Marshal(r)
	if err == nil {
		err = e.Store.DemoteRule(ctx, st.ID, string(body), st.Envelope)
	}
	if err != nil {
		e.log().Warn("rules: demoting a rule failed", "rule", st.ID, "error", err)
	}
	e.publish(ctx, NoticeEnvelope, map[string]any{"rule": st.ID, "name": st.Rule.Name})
	detail, _ := json.Marshal(map[string]any{"source": fmt.Sprintf("rule:%d", st.ID), "rule": st.ID})
	if err := e.Store.AppendChange(ctx, store.ChangeEntry{
		UserID: st.UserID, Action: "rule.envelopeBroken", Detail: detail,
		Summary: fmt.Sprintf("Automation %q (rule #%d) went back to propose: what was confirmed no longer matches", Clean(st.Rule.Name, MaxNameRunes), st.ID),
	}); err != nil {
		e.log().Error("rules: writing the change log failed", "rule", st.ID, "error", err)
	}
}

// reserve is runGate plus a reservation: under one lock across all rules it
// checks the caps and, when the run may act, writes the plan capabilities of
// the rule into the run row as "applied", so a run starting a moment later
// (another rule, another worker) counts them. applyRun replaces the
// reservation with what was really applied; execute gives it back when the
// run does not apply anything.
func (e *Engine) reserve(ctx context.Context, st Stored, owner store.User, env Envelope, runID int64, finish func(string, string, int)) (held string, stop bool) {
	e.gate.Lock()
	defer e.gate.Unlock()
	held, stop = e.runGate(ctx, st, owner, env, finish)
	if stop || held != "" {
		return held, stop
	}
	var ids []string
	for _, a := range st.Rule.Actions {
		if a.Plan != "" {
			ids = append(ids, a.Plan)
		}
	}
	if err := e.Store.SetRuleRunApplied(ctx, runID, strings.Join(ids, ",")); err != nil {
		e.fail(ctx, st, finish, "could not reserve the run against the caps", "")
		return "", true
	}
	return "", false
}

// runGate decides whether a run-stage run may act on its own now. It returns
// a reason (the run becomes a proposal) or stop (the run is finished: a cap
// was hit and the rule is paused, or the engine is not set up for it).
func (e *Engine) runGate(ctx context.Context, st Stored, owner store.User, env Envelope, finish func(string, string, int)) (held string, stop bool) {
	if e.Chain == nil {
		// Without the loop guard nothing may be applied automatically.
		e.fail(ctx, st, finish, "the loop guard is not configured; nothing is applied automatically", "")
		return "", true
	}
	if !e.switches(ctx, owner).RunEnabled || e.Applier == nil {
		return ReasonSwitchedOff, false
	}
	if e.Hold == nil || e.Hold(ctx) != "" {
		return ReasonBusy, false
	}
	now := e.now()
	runs, err := e.Store.AppliedSince(ctx, now.Add(-24*time.Hour))
	if err != nil {
		e.fail(ctx, st, finish, "could not read the automatic runs of the last day", "")
		return "", true
	}
	hour := 0
	for _, a := range runs {
		if a.RuleID != st.ID {
			continue
		}
		if now.Sub(a.At) < RunMinInterval {
			return ReasonInterval, false
		}
		if now.Sub(a.At) < time.Hour {
			hour++
		}
	}
	if hour >= RunPerHour {
		finish(ResultFailed, fmt.Sprintf("the rule already ran %d times in the last hour", hour), 0)
		e.recordFailure(ctx, st, true, ReasonLimit)
		return "", true
	}
	// Per extension, over all rules: the actions applied for it so far plus
	// the ones this run would apply.
	need := map[string]int{}
	for _, a := range st.Rule.Actions {
		if x := ExtensionOf(a.Plan); a.Plan != "" && x != "" {
			need[x]++
		}
	}
	for x, n := range need {
		inHour, inDay := n, n
		for _, a := range runs {
			c := 0
			for _, id := range strings.Split(a.Applied, ",") {
				if ExtensionOf(id) == x {
					c++
				}
			}
			inDay += c
			if now.Sub(a.At) < time.Hour {
				inHour += c
			}
		}
		if inHour > ExtPerHour || inDay > ExtPerDay {
			finish(ResultFailed, fmt.Sprintf("the extension %s would exceed its automatic cap (%d/hour, %d/day)", x, ExtPerHour, ExtPerDay), 0)
			e.recordFailure(ctx, st, true, ReasonLimit)
			return "", true
		}
	}
	return "", false
}

// outsideEnvelope says why a built run does more than the confirmed envelope
// allows ("" when it is inside). A plan with warnings is outside too: a
// person may apply past a warning, an automatic run may not.
func outsideEnvelope(env Envelope, built Planned) string {
	total := 0
	for _, p := range built.Plans {
		if p.Plan == nil {
			return fmt.Sprintf("action %d has no plan", p.Index+1)
		}
		if len(p.Plan.Warnings) > 0 {
			return fmt.Sprintf("action %d (%s) has a warning a person should see", p.Index+1, p.Capability)
		}
		for _, c := range p.Plan.Changes {
			if !env.Allows(p.Capability, c.Type) {
				return fmt.Sprintf("action %d (%s) would make a %q change", p.Index+1, p.Capability, c.Type)
			}
		}
		if p.Changes > env.Ceilings.MaxItems {
			return fmt.Sprintf("action %d changes %d items", p.Index+1, p.Changes)
		}
		total += p.Changes
	}
	if total > env.Ceilings.MaxChanges {
		return fmt.Sprintf("the run changes %d things", total)
	}
	return ""
}

// applyRun applies the plans of a run in the rule's order, honouring its
// waits, as the owner and with "rule:<id>" as the change log's source. The
// first failure stops the run, pauses the rule and says so.
func (e *Engine) applyRun(ctx context.Context, st Stored, owner store.User, runID int64, steps []Step, built Planned, changes int, finish func(string, string, int)) {
	source := fmt.Sprintf("rule:%d", st.ID)
	r := st.Rule
	byIndex := map[int]PlanResult{}
	for _, p := range built.Plans {
		byIndex[p.Index] = p
	}
	// Events this run causes carry its chain: from now until a short while
	// after it ends.
	e.setActive(st.ID, e.now().Add(e.runTimeout()+MaxWaitTotal*time.Second))
	defer func() { e.setActive(st.ID, e.now().Add(RunSettle)) }()

	var applied, planIDs []string
	// What the caps count is what was really applied; the reservation made
	// before the run is replaced by it on every way out.
	defer func() {
		if err := e.Store.SetRuleRunApplied(context.WithoutCancel(ctx), runID, strings.Join(applied, ",")); err != nil {
			e.log().Error("rules: recording what a run applied failed", "rule", st.ID, "error", err)
		}
	}()
	stop := func(detail string) {
		finish(ResultFailed, fmt.Sprintf("%s (applied before: %d)", detail, len(applied)), changes)
		e.recordFailure(ctx, st, true, ReasonFailures)
	}
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			stop("the run took too long")
			return
		}
		switch s.Kind {
		case "wait":
			e.sleep(ctx, s.Wait)
		case "notify":
			if why := e.householdStop(ctx, owner); why != "" {
				finish(ResultInterrupted, fmt.Sprintf("%s; stopped before the message (applied before: %d)", why, len(applied)), changes)
				return
			}
			e.publish(ctx, NoticeSaid, map[string]any{"rule": st.ID, "name": r.Name, "text": s.Text})
		case "plan":
			// Pausing the rule (or editing it) is how a person stops it, and
			// that has to work in the middle of a run too, not only before
			// the next one.
			if !e.stillConfirmed(ctx, st) {
				finish(ResultInterrupted, fmt.Sprintf("the rule was paused or changed during the run; stopped before action %d (applied before: %d)", s.Index+1, len(applied)), changes)
				return
			}
			if why := e.householdStop(ctx, owner); why != "" {
				finish(ResultInterrupted, fmt.Sprintf("%s; stopped before action %d (applied before: %d)", why, s.Index+1, len(applied)), changes)
				return
			}
			pr := byIndex[s.Index]
			if _, err := e.Applier.ApplySource(ctx, owner, pr.Plan.ID, source); err != nil {
				stop(fmt.Sprintf("action %d (%s) was not applied: %v", s.Index+1, s.Plan, err))
				return
			}
			applied = append(applied, s.Plan)
			planIDs = append(planIDs, pr.Plan.ID)
		}
	}
	finish(ResultRan, strings.Join(applied, ", "), changes)
	detail, _ := json.Marshal(map[string]any{
		"source": source, "rule": st.ID, "run": runID, "capabilities": applied, "plans": planIDs, "changes": changes,
	})
	if err := e.Store.AppendChange(ctx, store.ChangeEntry{
		UserID: owner.ID, Action: "rule.run", Detail: detail,
		Summary: fmt.Sprintf("Automation %q (rule #%d) ran on its own: %s", Clean(r.Name, MaxNameRunes), st.ID, strings.Join(applied, ", ")),
	}); err != nil {
		e.log().Error("rules: writing the change log failed", "rule", st.ID, "error", err)
	}
	e.publish(ctx, NoticeRan, map[string]any{"rule": st.ID, "name": r.Name, "count": len(applied)})
	e.succeed(ctx, st)
}

// stillConfirmed reads the rule again: it must still be switched on and carry
// the envelope this run was verified against.
func (e *Engine) stillConfirmed(ctx context.Context, st Stored) bool {
	row, err := e.Store.Rule(ctx, st.ID)
	return err == nil && row.Enabled && row.Envelope != "" && row.Envelope == st.Envelope
}

// householdStop says why the household's switches no longer allow an
// automatic run to go on ("" when it may): Pause all automations, or automatic
// runs switched off. They are read again after every wait and right before each
// action, not only when the run starts (review finding F-038).
func (e *Engine) householdStop(ctx context.Context, owner store.User) string {
	sw := e.switches(ctx, owner)
	switch {
	case sw.PauseAll:
		return "all automations were paused during the run"
	case !sw.RunEnabled:
		return "automatic runs were switched off during the run"
	}
	return ""
}

func (e *Engine) sleep(ctx context.Context, d time.Duration) {
	if e.Sleep != nil {
		e.Sleep(ctx, d)
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (e *Engine) setActive(id int64, until time.Time) {
	e.amu.Lock()
	defer e.amu.Unlock()
	if e.active == nil {
		e.active = map[int64]time.Time{}
	}
	e.active[id] = until
}

// ChainOf is the loop guard of the run stage: the rules whose automatic run
// is going on, or ended a moment ago, are taken to have caused whatever event
// arrives now, so the chain is their ids and none of them starts again from
// it (rule -> event -> rule, and an extension action -> the extension's
// event -> rule). It errs on the side of blocking: an unrelated event in the
// window is blocked for those rules too, and the occurrence is then
// recorded as skipped. The app sets Engine.Chain to this.
func (e *Engine) ChainOf(capability.Occurrence) string {
	now := e.now()
	e.amu.Lock()
	defer e.amu.Unlock()
	var ids []int64
	for id, until := range e.active {
		if until.After(now) {
			ids = append(ids, id)
		} else {
			delete(e.active, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("rule:%d", id)
	}
	return strings.Join(parts, ",")
}
