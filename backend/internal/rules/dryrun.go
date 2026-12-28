package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Backend is what the evaluator needs from the capability registry: the same
// calls any assistant makes, so a rule can do nothing a token could not.
type Backend interface {
	Call(ctx context.Context, c capability.Caller, id string, raw []byte) (capability.Result, error)
	Plan(ctx context.Context, c capability.Caller, id string, raw []byte) (plan.Plan, error)
}

// Evaluator evaluates rules for their owner.
type Evaluator struct {
	Backend Backend
	Catalog Catalog
	// Now is the clock (nil: time.Now).
	Now func() time.Time
}

func (e *Evaluator) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// CallerFor is the identity of a rule's calls: the owner's permissions, the
// rate-limit key "rule:<id>" (id 0: a rule not stored yet), never the
// sensitive capabilities, no token allow-list.
func CallerFor(owner store.User, perms perm.Set, ruleID int64) capability.Caller {
	key := "rule:dry-run"
	if ruleID > 0 {
		key = fmt.Sprintf("rule:%d", ruleID)
	}
	return capability.Caller{Key: key, User: owner, Perms: perms}
}

// CondResult is how one condition came out.
type CondResult struct {
	Index int    `json:"index"`
	Read  string `json:"read"`
	Field string `json:"field"`
	Op    Op     `json:"op"`
	Holds bool   `json:"holds"`
	// Seen is the value that decided: the matching row's, or the first
	// row's / the data object's when none matched. Untrusted text.
	Seen any `json:"seen,omitempty"`
	// Note explains a condition that could not be evaluated or looked at
	// part of the data only. Always DreamHub's own words.
	Note string `json:"note,omitempty"`
}

// Conditions evaluates every condition against the box's current state, as
// the owner. All must hold (the result's second value); evaluation stops at
// the first that does not, as a run would, and the rest are not listed.
//
// Row semantics (the open point of R1): a read that returns rows holds when
// ANY row satisfies the comparison ("some disk is above 90 %"); a read that
// returns one object compares its field. A missing field, no rows, a failed
// read or a value that cannot be compared is "does not hold" with a note —
// the rule fails closed.
func (e *Evaluator) Conditions(ctx context.Context, caller capability.Caller, r Rule) ([]CondResult, bool) {
	out := make([]CondResult, 0, len(r.Conditions))
	for i, c := range r.Conditions {
		res := e.condition(ctx, caller, i, c)
		out = append(out, res)
		if !res.Holds {
			return out, false
		}
	}
	return out, true
}

func (e *Evaluator) condition(ctx context.Context, caller capability.Caller, i int, c Condition) CondResult {
	res := CondResult{Index: i, Read: c.Read, Field: c.Field, Op: c.Op}
	raw := []byte("{}")
	if len(c.Input) > 0 {
		raw, _ = json.Marshal(c.Input)
	}
	got, err := e.Backend.Call(ctx, caller, c.Read, raw)
	if err != nil {
		res.Note = "could not read " + c.Read + ": " + errText(err)
		return res
	}
	var cands []any
	if obj := toMap(got.Data); obj != nil {
		if v, ok := obj[c.Field]; ok {
			cands = append(cands, v)
		}
	}
	for _, row := range got.Rows {
		if m := toMap(row); m != nil {
			if v, ok := m[c.Field]; ok {
				cands = append(cands, v)
			}
		}
	}
	if len(cands) == 0 {
		res.Note = fmt.Sprintf("%s returned no value for %q", c.Read, c.Field)
		return res
	}
	res.Seen = cands[0]
	var lastErr error
	for _, v := range cands {
		ok, err := Compare(c.Op, v, c.Value)
		if err != nil {
			lastErr = err
			continue
		}
		if ok {
			res.Holds, res.Seen = true, v
			break
		}
	}
	if !res.Holds && lastErr != nil {
		res.Note = lastErr.Error()
	}
	if got.Truncated {
		res.Note = strings.TrimSpace(res.Note + " only the first rows were checked")
	}
	return res
}

func errText(err error) string {
	if ce, ok := err.(*capability.Error); ok {
		return ce.Code
	}
	return "failed"
}

// toMap decodes any value (a struct, a map) into a JSON object, numbers kept
// exact; nil if it is not an object.
func toMap(x any) map[string]any {
	if x == nil {
		return nil
	}
	if m, ok := x.(map[string]any); ok {
		return m
	}
	b, err := json.Marshal(x)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// PlanResult is the preview one plan action would create.
type PlanResult struct {
	Index      int    `json:"index"`
	Capability string `json:"capability"`
	// Plan is the pending preview the hub built (it is never applied here;
	// it expires on its own). Untrusted text inside.
	Plan *plan.Plan `json:"plan,omitempty"`
	// Changes is len(Plan.Changes).
	Changes int `json:"changes"`
	// Error is a stable code when the hub refused the plan.
	Error string `json:"error,omitempty"`
}

// NoticeResult is a message the rule would send.
type NoticeResult struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
}

// Planned is the outcome of one evaluated occurrence.
type Planned struct {
	// Steps are all actions in order, references resolved.
	Plans   []PlanResult   `json:"plans,omitempty"`
	Notices []NoticeResult `json:"notices,omitempty"`
	Waits   []int          `json:"waits,omitempty"` // seconds
	// Problem is set when the actions could not be prepared (a parameter
	// the event lacked).
	Problem string `json:"problem,omitempty"`
	// Limits lists the limits this run would hit, in words.
	Limits []string `json:"limits,omitempty"`
}

// Build prepares the actions for one occurrence and asks the hubs for the
// plans (never applying them). A plan the hub refuses is recorded with its
// code. The limits are checked against the plans: total changes against
// maxChanges, one action's changes against maxItems.
func (e *Evaluator) Build(ctx context.Context, caller capability.Caller, r Rule, params map[string]any) Planned {
	var out Planned
	steps, err := Prepare(r, params)
	if err != nil {
		out.Problem = err.Error()
		return out
	}
	total := 0
	for _, s := range steps {
		switch s.Kind {
		case "notify":
			out.Notices = append(out.Notices, NoticeResult{s.Index, s.Text})
		case "wait":
			out.Waits = append(out.Waits, int(s.Wait/time.Second))
		case "plan":
			pr := PlanResult{Index: s.Index, Capability: s.Plan}
			raw, _ := json.Marshal(s.Input)
			p, err := e.Backend.Plan(ctx, caller, s.Plan, raw)
			if err != nil {
				pr.Error = errCode(err)
			} else {
				pr.Plan, pr.Changes = &p, len(p.Changes)
				total += pr.Changes
				if pr.Changes > r.Limits.MaxItems {
					out.Limits = append(out.Limits, fmt.Sprintf("action %d would touch %d items; the limit is maxItems %d", s.Index+1, pr.Changes, r.Limits.MaxItems))
				}
			}
			out.Plans = append(out.Plans, pr)
		}
	}
	if total > r.Limits.MaxChanges {
		out.Limits = append(out.Limits, fmt.Sprintf("the run would plan %d changes; the limit is maxChanges %d", total, r.Limits.MaxChanges))
	}
	return out
}

func errCode(err error) string {
	if ce, ok := err.(*capability.Error); ok {
		return ce.Code
	}
	return capability.CodeFailed
}

// Check re-validates a stored rule against the catalog as it is now (the
// catalog may have changed since the rule was saved).
func (e *Evaluator) Check(r Rule, perms perm.Set) error {
	if r.Conditions == nil {
		r.Conditions = []Condition{} // marshals as [], not null
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = Parse(b, e.Catalog, perms)
	return err
}

// MaxPlanned bounds how many matching events a dry run builds plan previews
// for; the rest are reported as matching only.
const MaxPlanned = 3

// DryRunInput is what a dry run needs.
type DryRunInput struct {
	Rule   Rule
	RuleID int64 // 0 for a rule not stored yet
	Owner  store.User
	Perms  perm.Set
	// Events are recent occurrences of the trigger's event, newest first
	// (see RecentEvents); ignored for a time trigger.
	Events []capability.Occurrence
	// RunsToday is how many runs the rule had since local midnight, for the
	// perDay limit.
	RunsToday int
	// Zone is the owner's time zone for a time trigger (nil: UTC).
	Zone *time.Location
}

// EventResult is one replayed occurrence.
type EventResult struct {
	At      time.Time `json:"at"`
	Matched bool      `json:"matched"`
	// Params are the occurrence's parameters (untrusted text).
	Params map[string]any `json:"params"`
	// Planned is set for matched occurrences that were previewed.
	Planned *Planned `json:"planned,omitempty"`
}

// DryRun is the answer: nothing was applied and nothing was stored (plan
// previews the hubs built stay pending until they expire and are never
// offered to anyone).
type DryRun struct {
	// Invalid lists why the rule no longer validates; nothing else is set.
	Invalid []Issue `json:"invalid,omitempty"`
	// Next are the next firing times of a time trigger, UTC.
	Next []time.Time `json:"next,omitempty"`
	// Events are the replayed occurrences of an event trigger.
	Events []EventResult `json:"events,omitempty"`
	// Matched counts occurrences that passed the where filter.
	Matched int `json:"matched"`
	// Conditions are the conditions against the current state; ConditionsHold
	// is their conjunction (true when there are none).
	Conditions     []CondResult `json:"conditions,omitempty"`
	ConditionsHold bool         `json:"conditionsHold"`
	// WouldTrigger: at least one occurrence (or a time trigger's next time)
	// matches AND the conditions hold now.
	WouldTrigger bool `json:"wouldTrigger"`
	// Planned is the single evaluation of a time trigger.
	Planned *Planned `json:"planned,omitempty"`
	// Limits are the limits hit by the rule as a whole (perDay) or listed per
	// occurrence in Planned.
	Limits []string `json:"limits,omitempty"`
}

// Run replays the trigger against the given history and the current state.
// Conditions are read once (they describe the state now, not then); plans are
// built for the first MaxPlanned matching occurrences when the conditions
// hold.
func (e *Evaluator) Run(ctx context.Context, in DryRunInput) DryRun {
	var out DryRun
	if err := e.Check(in.Rule, in.Perms); err != nil {
		if ve, ok := err.(*ValidationError); ok {
			out.Invalid = ve.Issues
		} else {
			out.Invalid = []Issue{{"$", err.Error()}}
		}
		return out
	}
	r := in.Rule
	caller := CallerFor(in.Owner, in.Perms, in.RuleID)

	var matches []int // indexes into out.Events
	if r.Trigger.Time != "" {
		out.Next = NextTimes(r.Trigger.Time, e.now(), in.Zone, 3)
	} else {
		for _, ev := range in.Events {
			m := MatchTrigger(r.Trigger, ev.Params)
			out.Events = append(out.Events, EventResult{At: ev.At, Matched: m, Params: ev.Params})
			if m {
				out.Matched++
				matches = append(matches, len(out.Events)-1)
			}
		}
	}

	if r.Trigger.Time == "" && len(matches) == 0 {
		return out // nothing to evaluate conditions for
	}
	out.Conditions, out.ConditionsHold = e.Conditions(ctx, caller, r)
	if out.ConditionsHold {
		out.WouldTrigger = true
		if r.Trigger.Time != "" {
			p := e.Build(ctx, caller, r, nil)
			out.Planned = &p
		} else {
			for n, idx := range matches {
				if n >= MaxPlanned {
					break
				}
				p := e.Build(ctx, caller, r, out.Events[idx].Params)
				out.Events[idx].Planned = &p
			}
		}
	}
	if in.RunsToday >= r.Limits.PerDay {
		out.Limits = append(out.Limits, fmt.Sprintf("the rule already ran %d times today; the limit is perDay %d, so it would be held back", in.RunsToday, r.Limits.PerDay))
	}
	return out
}
