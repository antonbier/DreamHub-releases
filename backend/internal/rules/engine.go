package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Notification keys the engine publishes (the bell translates them).
const (
	NoticeWouldRun = "rule.wouldRun" // notify stage: this would run now
	NoticeProposed = "rule.proposed" // propose stage: proposals are waiting
	// NoticePaused + reason: a rule paused itself ("rule.pausedFailures",
	// "rule.pausedLimit", "rule.pausedInvalid").
	NoticePaused = "rule.paused"
	// NoticeHeld + reason: a run was held back ("rule.heldPerDay").
	NoticeHeld = "rule.held"
	// Run stage (R4): NoticeRan says what an automatic run did; NoticeRunHeld
	// + the capitalised reason ("rule.runHeldBusy") says why a run became a
	// proposal instead; NoticeEnvelope says
	// the confirmation no longer holds and the rule went back to propose.
	NoticeRan      = "rule.ran"
	NoticeRunHeld  = "rule.runHeld"
	NoticeEnvelope = "rule.envelopeBroken"
	// NoticeSaid is a rule's own notify action at the run stage (the message
	// is the rule's, not "this would run now").
	NoticeSaid = "rule.said"
)

// Reasons in a NoticePaused / NoticeHeld notification (translated client-side).
const (
	ReasonFailures = "failures"
	ReasonLimit    = "limit"
	ReasonPerDay   = "perDay"
	ReasonInvalid  = "invalid"
	// Why a run-stage run became a proposal.
	ReasonSwitchedOff = "switchedOff" // the global kill switch is off
	ReasonBusy        = "busy"        // the box records (or cannot be asked)
	ReasonInterval    = "interval"    // too soon after the last automatic run
	ReasonOutside     = "outside"     // the plans left the confirmed envelope
)

// Results of a run, stored in rule_runs.result.
const (
	ResultPending     = "pending" // claimed, not finished (a restart makes it "interrupted")
	ResultNotified    = "notified"
	ResultProposed    = "proposed"
	ResultFailed      = "failed"
	ResultHeld        = "held"           // perDay reached
	ResultConditions  = "conditions"     // a condition did not hold
	ResultLoop        = "skipped_loop"   // the event came from this rule's own chain
	ResultNotAllowed  = "skipped_denied" // the owner may no longer do this
	ResultInterrupted = "interrupted"
	ResultRan         = "ran"           // run stage: the plans were applied
	ResultNothing     = "nothing_to_do" // every plan action had nothing to change
)

// Proposer stores what the propose stage proposes (proposal.Service).
type Proposer interface {
	FromRule(ctx context.Context, owner store.User, ruleID int64, capID string, input json.RawMessage, reason string) error
}

// Applier applies a plan for a person; the run stage is the only caller on
// behalf of a rule, with the rule as the change log's source
// (plan.Service.ApplySource).
type Applier interface {
	ApplySource(ctx context.Context, u store.User, id, source string) (plan.Result, error)
}

// Switches are the global settings that gate the engine.
type Switches struct {
	// RunEnabled is the kill switch for the run stage: off, no rule applies
	// anything on its own (its runs become proposals). Off by default.
	RunEnabled bool
	// PauseAll stops every rule of every stage.
	PauseAll bool
}

// Subscriber is the part of the capability registry the engine listens on.
type Subscriber interface {
	Catalog
	List() []capability.Entry
	Subscribe(id string, h capability.Handler) (func(), error)
}

// Engine is the dispatcher and the runner of the notify and propose stages:
// it listens for the events rules name, fires time triggers, and runs each
// matching rule once per event (RULES_PLAN.md, "The engine"). Nothing here
// applies a plan; the run stage is R4.
//
// The dispatcher is event-driven: the handler only queues the occurrence
// (it runs on the bus's goroutine and must not block); Workers goroutines
// take work from the queue, never more than two rules run at once, and a
// rule never runs twice at the same time. State is the database.
type Engine struct {
	Store    *store.Store
	Caps     Subscriber
	Eval     *Evaluator
	Proposer Proposer
	// Users loads a rule's owner (store.Store.User).
	Users func(ctx context.Context, id int64) (store.User, error)
	// Zone is the owner's time zone for time triggers and "today" (nil or a
	// nil result: UTC).
	Zone func(ctx context.Context, u store.User) *time.Location
	// Publish raises a bell notification (nil: none).
	Publish func(ctx context.Context, key string, params any)
	// Chain returns the run chain an occurrence was caused by ("" when it is
	// not the effect of a rule run). The chain is a comma-separated list of
	// "rule:<id>"; an event never starts a rule that is already in its chain.
	// The run stage refuses to apply anything while this is nil; the app sets
	// it to the engine's own ChainOf.
	Chain func(capability.Occurrence) string
	// Applier applies the plans of the run stage (nil: the run stage turns
	// into proposals).
	Applier Applier
	// Switches reads the global settings (nil: run stage off, nothing paused).
	Switches func(ctx context.Context, owner store.User) Switches
	// Hold says why nothing may run automatically right now ("recording",
	// "boxUnreachable"), "" when the box is free (nil: never free).
	Hold func(ctx context.Context) string
	// Sleep waits between actions (nil: time.Sleep honouring ctx).
	Sleep  func(ctx context.Context, d time.Duration)
	Logger *slog.Logger
	Now    func() time.Time

	// Workers is the number of rules that may run at once (default 2).
	Workers int
	// QueueSize bounds the queued events (default 256); one that does not
	// fit is dropped and logged — the persisted feed still has it.
	QueueSize int
	// Tick is how often time triggers are looked at (default 30 s, never
	// faster than 10 s).
	Tick time.Duration
	// RunTimeout bounds one rule run (default 2 minutes).
	RunTimeout time.Duration

	work  chan work
	locks sync.Map // rule id -> *sync.Mutex

	amu    sync.Mutex
	active map[int64]time.Time // rule id -> until when its events count as its effect

	// gate makes "check the caps, then reserve them" one step across all
	// rules, so two rules running at once cannot both pass the same cap.
	gate sync.Mutex
}

// work is one thing to do: an event for every rule that names it, or one
// time slot of one rule.
type work struct {
	occ capability.Occurrence
	// chain is the run chain the occurrence was caused by, taken when it was
	// queued, not when a worker gets to it: the rule that caused it may be
	// long done by then (review finding F-039). chained says it was taken.
	chain   string
	chained bool
	ruleID  int64     // time slot: the rule; 0 for an event
	slot    time.Time // time slot: the instant (UTC)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) log() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}

func (e *Engine) workers() int {
	if e.Workers > 0 {
		return e.Workers
	}
	return 2
}

func (e *Engine) tick() time.Duration {
	if e.Tick <= 0 {
		return 30 * time.Second
	}
	return max(e.Tick, 10*time.Second)
}

func (e *Engine) runTimeout() time.Duration {
	if e.RunTimeout > 0 {
		return e.RunTimeout
	}
	return 2 * time.Minute
}

func (e *Engine) zone(ctx context.Context, u store.User) *time.Location {
	if e.Zone != nil {
		if l := e.Zone(ctx, u); l != nil {
			return l
		}
	}
	return time.UTC
}

// Run starts the dispatcher and blocks until ctx ends. It subscribes to every
// event capability (a rule's owner and filters are checked per rule when the
// event arrives, so a rule created later needs no new subscription), starts
// the workers and watches the clock for time triggers.
func (e *Engine) Run(ctx context.Context) {
	size := e.QueueSize
	if size <= 0 {
		size = 256
	}
	e.work = make(chan work, size)
	if n, err := e.Store.InterruptRuleRuns(ctx); err != nil {
		e.log().Error("rules: cleaning up interrupted runs failed", "error", err)
	} else if n > 0 {
		e.log().Warn("rules: runs were interrupted by a restart", "count", n)
	}
	// Events registered or removed after this point (declarative extensions)
	// are followed too; watching starts before the first listing so none is
	// missed in between (review finding F-040).
	subs := map[string]func(){}
	var smu sync.Mutex
	subscribe := func(id string) {
		smu.Lock()
		defer smu.Unlock()
		if _, ok := subs[id]; ok {
			return
		}
		cancel, err := e.Caps.Subscribe(id, e.enqueue)
		if err != nil {
			e.log().Error("rules: subscribing failed", "event", id, "error", err)
			return
		}
		subs[id] = cancel
	}
	if w, ok := e.Caps.(interface {
		OnEvents(func(id string, added bool)) func()
	}); ok {
		stop := w.OnEvents(func(id string, added bool) {
			if added {
				subscribe(id)
				return
			}
			smu.Lock()
			if cancel, ok := subs[id]; ok {
				cancel()
				delete(subs, id)
			}
			smu.Unlock()
		})
		defer stop()
	}
	for _, en := range e.Caps.List() {
		if en.Kind == capability.Event {
			subscribe(en.ID)
		}
	}
	defer func() {
		smu.Lock()
		for _, cancel := range subs {
			cancel()
		}
		smu.Unlock()
	}()
	var wg sync.WaitGroup
	for i := 0; i < e.workers(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case w := <-e.work:
					e.handle(ctx, w)
				}
			}
		}()
	}
	e.clock(ctx)
	wg.Wait()
}

// enqueue is the bus handler: it only queues.
func (e *Engine) enqueue(occ capability.Occurrence) {
	w := work{occ: occ}
	if e.Chain != nil {
		w.chain, w.chained = e.Chain(occ), true
	}
	select {
	case e.work <- w:
	default:
		e.log().Warn("rules: queue full, event dropped", "event", occ.ID)
	}
}

// clock fires time triggers: every Tick it finds the slots that fell between
// the last look and now. A slot missed while DreamHub was not running is not
// fired afterwards (a nightly job that starts at noon is worse than one that
// did not run); the dedupe key is the slot, so looking twice is harmless.
func (e *Engine) clock(ctx context.Context) {
	t := time.NewTicker(e.tick())
	defer t.Stop()
	last := e.now()
	var pruned time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := e.now()
		e.dueSlots(ctx, last, now)
		last = now
		if now.Sub(pruned) > time.Hour {
			if _, err := e.Store.PruneRuleRuns(ctx, RunsKept, RunsMaxAge); err != nil {
				e.log().Error("rules: pruning the run history failed", "error", err)
			}
			pruned = now
		}
	}
}

func (e *Engine) dueSlots(ctx context.Context, from, to time.Time) {
	all, err := e.Store.Rules(ctx, 0)
	if err != nil {
		e.log().Error("rules: reading rules failed", "error", err)
		return
	}
	for _, sr := range all {
		if !sr.Enabled {
			continue
		}
		st, err := stored(sr)
		if err != nil || st.Rule.Trigger.Time == "" {
			continue
		}
		owner, err := e.Users(ctx, st.UserID)
		if err != nil {
			continue
		}
		for _, slot := range NextTimes(st.Rule.Trigger.Time, from, e.zone(ctx, owner), 3) {
			if slot.After(to) {
				break
			}
			select {
			case e.work <- work{ruleID: st.ID, slot: slot}:
			default:
				e.log().Warn("rules: queue full, time slot dropped", "rule", st.ID)
			}
		}
	}
}

// handle runs the rules one piece of work concerns.
func (e *Engine) handle(ctx context.Context, w work) {
	defer func() {
		if r := recover(); r != nil {
			e.log().Error("rules: a run panicked", "panic", fmt.Sprint(r))
		}
	}()
	all, err := e.Store.Rules(ctx, 0)
	if err != nil {
		e.log().Error("rules: reading rules failed", "error", err)
		return
	}
	for _, sr := range all {
		if !sr.Enabled {
			continue
		}
		st, err := stored(sr)
		if err != nil {
			e.log().Warn("rules: unreadable rule skipped", "rule", sr.ID, "error", err)
			continue
		}
		switch {
		case w.ruleID != 0 && st.ID == w.ruleID && st.Rule.Trigger.Time != "":
			e.execute(ctx, st, capability.Occurrence{At: w.slot}, "time:"+w.slot.UTC().Format(time.RFC3339), "", false)
		case w.ruleID == 0 && st.Rule.Trigger.Event == w.occ.ID:
			e.execute(ctx, st, w.occ, eventKey(w.occ), w.chain, w.chained)
		}
	}
}

// eventKey is the at-most-once key of an occurrence: the bus notification
// id when it has one, else the event, its second and its parameters.
func eventKey(o capability.Occurrence) string {
	if o.Ref != "" {
		return o.Ref
	}
	b, _ := json.Marshal(o.Params)
	return fmt.Sprintf("%s@%d:%s", o.ID, o.At.Unix(), b)
}

func (e *Engine) lock(id int64) *sync.Mutex {
	m, _ := e.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// execute runs one rule for one occurrence: claim the event (at most once per
// rule), check the owner and the rule, the loop guard, the per-day limit and
// the conditions, then act according to the stage.
func (e *Engine) execute(ctx context.Context, st Stored, occ capability.Occurrence, key, queuedChain string, chained bool) {
	mu := e.lock(st.ID)
	mu.Lock() // one run at a time per rule
	defer mu.Unlock()
	timeout := e.runTimeout()
	if st.Rule.Stage == Run {
		timeout += MaxWaitTotal * time.Second // the waits are part of the run
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	r := st.Rule
	owner, err := e.Users(ctx, st.UserID)
	if err != nil {
		e.log().Warn("rules: owner not found", "rule", st.ID, "error", err)
		return
	}
	perms := perm.For(owner)
	sw := e.switches(ctx, owner)
	if sw.PauseAll {
		return // "pause all rules": nothing runs, nothing is recorded
	}

	// Only rules whose trigger really matches take part; the filter is
	// cheap and a non-match leaves no trace.
	if r.Trigger.Event != "" && !MatchTrigger(r.Trigger, occ.Params) {
		return
	}

	chain := queuedChain
	if !chained && e.Chain != nil {
		chain = e.Chain(occ)
	}
	self := fmt.Sprintf("rule:%d", st.ID)
	run, err := e.Store.AddRuleRun(ctx, store.RuleRun{RuleID: st.ID, EventKey: key, Chain: addToChain(chain, self), Result: ResultPending})
	if err == store.ErrRuleRunDuplicate {
		return // already handled
	}
	if err != nil {
		e.log().Error("rules: recording a run failed", "rule", st.ID, "error", err)
		return
	}
	finish := func(result, detail string, changes int) {
		if err := e.Store.FinishRuleRun(ctx, run.ID, result, Clean(detail, 300), changes); err != nil {
			e.log().Error("rules: finishing a run failed", "rule", st.ID, "error", err)
		}
	}

	if inChain(chain, self) {
		finish(ResultLoop, "the event was caused by this rule's own chain", 0)
		return
	}
	if !perms.Has(perm.AutomationManage) {
		finish(ResultNotAllowed, "the owner may no longer manage automations", 0)
		return
	}
	if en, ok := e.Caps.Get(r.Trigger.Event); ok && r.Trigger.Event != "" && !perms.Has(en.Perm) {
		finish(ResultNotAllowed, "the owner may no longer see this event", 0)
		return
	}
	if err := e.Eval.Check(r, perms); err != nil {
		e.fail(ctx, st, finish, "the rule no longer matches the catalog: "+err.Error(), ReasonInvalid)
		return
	}

	// The run stage only acts under the envelope a person confirmed. Any
	// difference — the rule, a capability, an extension's action, the
	// engine's own caps — takes the rule back to propose, and this very
	// occurrence is handled as a proposal.
	var env Envelope
	if r.Stage == Run {
		var issues []Issue
		env, issues = BuildEnvelope(r, st.UserID, e.Eval.Catalog)
		if st.Envelope == "" || len(issues) > 0 || env.Hash() != st.Envelope {
			e.demote(ctx, st)
			r.Stage, st.Rule.Stage = Propose, Propose
		}
	}

	zone := e.zone(ctx, owner)
	today := e.now().In(zone)
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, zone)
	n, err := e.Store.CountRuleRunsSince(ctx, st.ID, midnight)
	if err != nil {
		e.fail(ctx, st, finish, "could not count today's runs", "")
		return
	}
	if n >= r.Limits.PerDay {
		if r.Stage == Run {
			// A rule on its own that reaches its daily cap is a limit
			// breach: pause it and say so.
			finish(ResultFailed, fmt.Sprintf("perDay %d reached", r.Limits.PerDay), 0)
			e.recordFailure(ctx, st, true, ReasonLimit)
			return
		}
		first := !e.heldSince(ctx, st.ID, midnight)
		finish(ResultHeld, fmt.Sprintf("perDay %d reached", r.Limits.PerDay), 0)
		if first { // tell once per day
			e.publish(ctx, NoticeHeld+"PerDay", map[string]any{"rule": st.ID, "name": r.Name, "reason": ReasonPerDay})
		}
		return
	}

	caller := CallerFor(owner, perms, st.ID)
	if conds, ok := e.Eval.Conditions(ctx, caller, r); !ok {
		finish(ResultConditions, condDetail(conds), 0)
		return
	}

	if r.Stage == Notify {
		// Only tell: no plan is built (nothing would use it).
		steps, err := Prepare(r, occ.Params)
		if err != nil {
			e.fail(ctx, st, finish, err.Error(), "")
			return
		}
		e.publish(ctx, NoticeWouldRun, map[string]any{"rule": st.ID, "name": r.Name, "text": stepsText(steps)})
		finish(ResultNotified, "", 0)
		e.succeed(ctx, st)
		return
	}

	// Run stage: decide whether this run may act on its own at all. If not
	// right now (switched off, the box is busy, too soon after the last run)
	// it becomes a proposal and says why; if a cap is hit the rule pauses.
	held := ""
	reserved := false // the run row holds a reservation of the caps (see reserve)
	if r.Stage == Run {
		var stop bool
		if held, stop = e.reserve(ctx, st, owner, env, run.ID, finish); stop {
			return
		}
		reserved = held == ""
		if held != "" {
			r.Stage, st.Rule.Stage = Propose, Propose
			e.publish(ctx, runHeldKey(held), map[string]any{"rule": st.ID, "name": r.Name})
		}
	}
	defer func() {
		// A reservation that was not turned into a real run (the plans left
		// the envelope, a build failed) is given back.
		if reserved {
			_ = e.Store.SetRuleRunApplied(context.WithoutCancel(ctx), run.ID, "")
		}
	}()

	built := e.Eval.Build(ctx, caller, r, occ.Params)
	switch {
	case built.Problem != "":
		e.fail(ctx, st, finish, built.Problem, "")
		return
	case len(built.Limits) > 0:
		// A rule that plans more than it declared pauses itself.
		finish(ResultFailed, strings.Join(built.Limits, "; "), 0)
		e.recordFailure(ctx, st, true, ReasonLimit)
		return
	}
	// An action the hub says has nothing to change (a recording already
	// named by the scheme) is left out of this run: no proposal, no
	// failure. A run left with no plan at all ends here, unless it has
	// something to say.
	steps, idle := dropNothingToDo(r, occ.Params, &built)
	if idle {
		finish(ResultNothing, "", 0)
		e.succeed(ctx, st)
		return
	}
	for _, p := range built.Plans {
		if p.Error != "" {
			e.fail(ctx, st, finish, fmt.Sprintf("action %d: %s", p.Index+1, p.Error), "")
			return
		}
	}
	changes := 0
	for _, p := range built.Plans {
		changes += p.Changes
	}
	if r.Stage == Run {
		// Fail closed: a plan that does more than the confirmed envelope
		// allows is not applied; the person gets it as a proposal.
		if why := outsideEnvelope(env, built); why != "" {
			held = ReasonOutside
			r.Stage, st.Rule.Stage = Propose, Propose
			e.publish(ctx, runHeldKey(ReasonOutside), map[string]any{"rule": st.ID, "name": r.Name})
			e.log().Warn("rules: a run left its envelope", "rule", st.ID, "why", why)
		}
	}

	switch r.Stage {
	case Run:
		reserved = false // applyRun writes what was really applied
		e.applyRun(ctx, st, owner, run.ID, steps, built, changes, finish)
		return
	case Propose:
		made := 0
		for _, s := range steps {
			if s.Kind != "plan" {
				continue
			}
			raw, _ := json.Marshal(s.Input)
			if err := e.Proposer.FromRule(ctx, owner, st.ID, s.Plan, raw, "Rule: "+r.Name); err != nil {
				e.fail(ctx, st, finish, fmt.Sprintf("action %d: could not store the proposal: %v", s.Index+1, err), "")
				return
			}
			made++
		}
		for _, nt := range built.Notices {
			e.publish(ctx, NoticeWouldRun, map[string]any{"rule": st.ID, "name": r.Name, "text": nt.Text})
		}
		if made > 0 {
			e.publish(ctx, NoticeProposed, map[string]any{"rule": st.ID, "name": r.Name, "count": made})
		}
		detail := fmt.Sprintf("%d proposal(s)", made)
		if held != "" {
			detail = "held (" + held + "): " + detail
		}
		finish(ResultProposed, detail, changes)
	default:
		e.fail(ctx, st, finish, "unknown stage", "")
		return
	}
	e.succeed(ctx, st)
}

// dropNothingToDo takes the plan actions the hub answered nothing_to_do for
// out of built and of the steps the run goes on with. idle is true when the
// rule had plan actions and none is left, and no notice to send either —
// the run has nothing to do at all.
func dropNothingToDo(r Rule, params map[string]any, built *Planned) (steps []Step, idle bool) {
	all, _ := Prepare(r, params) // built.Problem is empty, so Prepare succeeds
	skip := map[int]bool{}
	kept := built.Plans[:0]
	for _, p := range built.Plans {
		if p.Error == capability.CodeNothingToDo {
			skip[p.Index] = true
			continue
		}
		kept = append(kept, p)
	}
	built.Plans = kept
	for _, s := range all {
		if s.Kind == "plan" && skip[s.Index] {
			continue
		}
		steps = append(steps, s)
	}
	return steps, len(skip) > 0 && len(kept) == 0 && len(built.Notices) == 0
}

func (e *Engine) succeed(ctx context.Context, st Stored) {
	if _, err := e.Store.RecordRuleOutcome(ctx, st.ID, true); err != nil {
		e.log().Error("rules: recording the outcome failed", "rule", st.ID, "error", err)
	}
}

// heldSince reports whether a run of the rule was already held back since t.
func (e *Engine) heldSince(ctx context.Context, id int64, t time.Time) bool {
	runs, err := e.Store.RuleRuns(ctx, id, RunsKept)
	if err != nil {
		return true // fail quiet
	}
	for _, r := range runs {
		if r.Result == ResultHeld && !r.At.Before(t) {
			return true
		}
	}
	return false
}

// fail ends a run as failed and counts it towards the self-pause.
func (e *Engine) fail(ctx context.Context, st Stored, finish func(string, string, int), detail, reason string) {
	finish(ResultFailed, detail, 0)
	// A rule on its own pauses at its first failure; the others at the third.
	e.recordFailure(ctx, st, st.Rule.Stage == Run, reason)
}

// recordFailure counts a failed run; the third in a row (or force: a limit)
// pauses the rule and says so.
func (e *Engine) recordFailure(ctx context.Context, st Stored, force bool, reason string) {
	n, err := e.Store.RecordRuleOutcome(ctx, st.ID, false)
	if err != nil {
		e.log().Error("rules: recording the outcome failed", "rule", st.ID, "error", err)
		return
	}
	if !force && n < PauseAfterFailures {
		return
	}
	if reason == "" || (!force && reason != ReasonInvalid) {
		reason = ReasonFailures
	}
	if err := e.Store.SetRuleEnabled(ctx, st.ID, false, reason); err != nil {
		e.log().Error("rules: pausing a rule failed", "rule", st.ID, "error", err)
		return
	}
	e.publish(ctx, NoticePaused+strings.ToUpper(reason[:1])+reason[1:], map[string]any{"rule": st.ID, "name": st.Rule.Name})
}

func (e *Engine) publish(ctx context.Context, key string, params any) {
	if e.Publish != nil {
		e.Publish(ctx, key, params)
	}
}

func addToChain(chain, self string) string {
	if chain == "" {
		return self
	}
	return chain + "," + self
}

func inChain(chain, self string) bool {
	for _, c := range strings.Split(chain, ",") {
		if c == self {
			return true
		}
	}
	return false
}

// condDetail's and finish's fixed sentences are translated for the person in
// frontend/src/lib/ruleRunDetail.ts: change one here, change its pattern there.
func condDetail(cs []CondResult) string {
	for _, c := range cs {
		if !c.Holds {
			if c.Note != "" {
				return fmt.Sprintf("condition %d (%s.%s): %s", c.Index+1, c.Read, c.Field, c.Note)
			}
			return fmt.Sprintf("condition %d (%s.%s %s) did not hold", c.Index+1, c.Read, c.Field, c.Op)
		}
	}
	return ""
}

// stepsText is the notify stage's message: what the rule would do, in the
// engine's own words plus the rule's own notify texts (already cleaned).
func stepsText(steps []Step) string {
	var parts []string
	for _, s := range steps {
		switch s.Kind {
		case "plan":
			parts = append(parts, s.Plan)
		case "notify":
			parts = append(parts, s.Text)
		}
	}
	return Clean(strings.Join(parts, "; "), MaxNotifyBuilt)
}
