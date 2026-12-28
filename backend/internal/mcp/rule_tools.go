package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// RuleTools is what rule_propose and rule_dry_run need. Both run as the
// token's owner under the token's allow-list; neither creates a rule (that is
// the confirmation of a person, in the AI Center Inbox) and neither is offered
// to a profile that may not manage automations.
type RuleTools struct {
	Catalog rules.Catalog
	Eval    *rules.Evaluator
	Journal rules.Journal
	Zone    func(ctx context.Context, u store.User) *time.Location
}

const (
	toolRulePropose = "rule_propose"
	toolRuleDryRun  = "rule_dry_run"
)

const ruleFormat = `A rule is data, never code: {"name": text, "trigger": {"event": "<event id>", "where": {param: value | {"in": [..]} | {"contains": text}}} or {"time": "HH:MM"}, "conditions": [{"read": "<read capability id>", "input": {..}, "field": name, "op": "eq|ne|gt|lt|ge|le|in", "value": constant}], "actions": [{"plan": "<plan capability id>", "input": {..}} | {"notify": text} | {"wait": seconds}], "stage": "notify" | "propose", "limits": {"perDay": n, "maxChanges": n}}. A string "$trigger.x" in an action takes the event's parameter x. Use only capabilities from the catalog resource that this token may use; events are listed there too. Stage "run" does not exist for proposals.`

func ruleSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"rule"}, "properties": map[string]any{
		"rule": map[string]any{"type": "object", "description": ruleFormat},
	}}
}

func (c *call) ruleToolsOn() bool {
	return c.s.Rules != nil && c.s.Proposals != nil && perm.For(c.user).Has(perm.AutomationManage)
}

func (c *call) ruleTools() []Tool {
	propose := ruleSchema()
	propose["properties"].(map[string]any)["reason"] = reasonSchema
	return []Tool{{
		Name: toolRuleDryRun, Title: "Try a rule without saving it",
		Description: "Checks an automation rule and replays it against recent events and the box's current state, without saving or running anything, and summarises what it would do (whether the conditions hold, how many changes it would plan, limits it would hit). Recent events are not replayed and plan details are not returned. Read only. " + ruleFormat,
		InputSchema: ruleSchema(),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
	}, {
		Name: toolRulePropose, Title: "Propose an automation rule",
		Description: "Saves a rule as a proposal. It does not create or run anything: a person must open the proposal in DreamHub (AI Center → Inbox), read the rule and its dry run, and confirm it before the rule exists. The rule starts at stage notify or propose, never run. " + ruleFormat,
		InputSchema: propose,
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
	}}
}

// ruleArgs reads {"rule": {...}, "reason": "..."} strictly.
func ruleArgs(args json.RawMessage, withReason bool) (rule json.RawMessage, reason string, msg string) {
	var in struct {
		Rule   json.RawMessage `json:"rule"`
		Reason string          `json:"reason"`
	}
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || len(in.Rule) == 0 || in.Rule[0] != '{' {
		return nil, "", "invalid_input: expected {\"rule\": {...}}"
	}
	if in.Reason != "" && !withReason {
		return nil, "", "invalid_input: rule_dry_run takes no reason"
	}
	if utf8.RuneCountInString(in.Reason) > 500 {
		return nil, "", "invalid_input: the reason is too long"
	}
	return in.Rule, in.Reason, ""
}

// ruleProblem turns a validation error into text the assistant can fix.
func ruleProblem(err error) (string, bool) {
	var ve *rules.ValidationError
	if errors.As(err, &ve) {
		var b strings.Builder
		b.WriteString("invalid_rule: ")
		for i, is := range ve.Issues {
			if i > 0 {
				b.WriteString("; ")
			}
			b.WriteString(is.Path + ": " + is.Message)
		}
		return b.String(), true
	}
	if errors.Is(err, rules.ErrForbidden) {
		return "forbidden: the token's profile may not manage automations", true
	}
	return "", false
}

// RuleToolDefs lists rule_dry_run and rule_propose for the built-in agent,
// which runs them in process under its own token (decision 5 of the AI Center
// rework): none when the server has no rules or the user may not manage
// automations. s is any Server with Caps, Proposals and Rules set.
func RuleToolDefs(s *Server, user store.User) []Tool {
	c := &call{s: s, user: user}
	if !c.ruleToolsOn() {
		return nil
	}
	return c.ruleTools()
}

// RunRuleTool runs one of the two tools for tok's owner. handled is false when
// name is not a rule tool or they are not on for this user. proposalID is the
// proposal rule_propose saved (0 otherwise); the rule itself exists only once
// a person confirms it.
func RunRuleTool(ctx context.Context, s *Server, tok apitoken.Token, user store.User, name string, args json.RawMessage) (res ToolResult, proposalID int64, handled bool) {
	c := &call{s: s, ctx: ctx, tok: tok, user: user}
	if !c.ruleToolsOn() {
		return ToolResult{}, 0, false
	}
	switch name {
	case toolRulePropose:
		res, proposalID = c.rulePropose(args)
		return res, proposalID, true
	case toolRuleDryRun:
		return c.ruleDryRun(args), 0, true
	}
	return ToolResult{}, 0, false
}

func (c *call) rulePropose(args json.RawMessage) (ToolResult, int64) {
	raw, reason, msg := ruleArgs(args, true)
	if msg != "" {
		return textResult(msg, true), 0
	}
	var p any
	var canon json.RawMessage
	err := c.s.Caps.Metered(c.caller(), toolRulePropose, capability.Plan, func() error {
		prop, rule, err := c.s.Proposals.CreateRule(c.ctx, c.maker(), raw, reason)
		p, canon = prop, rule
		return err
	})
	if err != nil {
		if m, ok := ruleProblem(err); ok {
			return textResult(m, true), 0
		}
		return c.toolError(toolRulePropose, err), 0
	}
	var id int64
	if prop, ok := p.(proposal.Proposal); ok {
		id = prop.ID
	}
	return jsonResult(map[string]any{
		"proposal": p,
		"rule":     canon,
		"note":     "Nothing has been created or run. The rule is only a proposal: a person must open it in DreamHub (AI Center → Inbox), review the dry run and confirm it. Tell them it is there.",
	}), id
}

// dryRunSummary is what the assistant learns of a dry run. It leaves out the
// events' parameters, the resolved notice texts and the plan previews: those
// are box data of capabilities the token may not hold. The person sees the
// full dry run when they open the proposal.
type dryRunSummary struct {
	Valid          bool            `json:"valid"`
	Next           []time.Time     `json:"next,omitempty"`
	ConditionsHold bool            `json:"conditionsHold"`
	Conditions     []conditionLine `json:"conditions,omitempty"`
	WouldTrigger   bool            `json:"wouldTrigger,omitempty"`
	Plans          []planLine      `json:"plans,omitempty"`
	Notices        int             `json:"notices"`
	Problem        string          `json:"problem,omitempty"`
	Limits         []string        `json:"limits,omitempty"`
}

type conditionLine struct {
	Read  string `json:"read"`
	Field string `json:"field"`
	Holds bool   `json:"holds"`
	// Seen is a value read from the box: untrusted text.
	Seen any    `json:"seen,omitempty"`
	Note string `json:"note,omitempty"`
}

type planLine struct {
	Capability string `json:"capability"`
	Changes    int    `json:"changes"`
	Error      string `json:"error,omitempty"`
}

func summarise(d rules.DryRun) dryRunSummary {
	s := dryRunSummary{Valid: len(d.Invalid) == 0, Next: d.Next,
		ConditionsHold: d.ConditionsHold, WouldTrigger: d.WouldTrigger, Limits: d.Limits}
	for _, c := range d.Conditions {
		s.Conditions = append(s.Conditions, conditionLine{Read: c.Read, Field: c.Field, Holds: c.Holds, Seen: c.Seen, Note: c.Note})
	}
	add := func(pl *rules.Planned) {
		if pl == nil {
			return
		}
		s.Notices += len(pl.Notices)
		if pl.Problem != "" && s.Problem == "" {
			s.Problem = pl.Problem
		}
		s.Limits = append(s.Limits, pl.Limits...)
		for _, p := range pl.Plans {
			s.Plans = append(s.Plans, planLine{Capability: p.Capability, Changes: p.Changes, Error: p.Error})
		}
	}
	add(d.Planned)
	for _, e := range d.Events {
		add(e.Planned)
	}
	return s
}

func (c *call) ruleDryRun(args json.RawMessage) ToolResult {
	raw, _, msg := ruleArgs(args, false)
	if msg != "" {
		return textResult(msg, true)
	}
	rt := c.s.Rules
	perms := perm.For(c.user)
	var out dryRunSummary
	err := c.s.Caps.Metered(c.caller(), toolRuleDryRun, capability.Read, func() error {
		// The same checks as a proposal, including the token's allow-list.
		r, _, err := rules.PrepareProposal(rt.Catalog, raw, perms, c.tok.AllowedFunc())
		if err != nil {
			return err
		}
		in := rules.DryRunInput{Rule: r, Owner: c.user, Perms: perms}
		if rt.Zone != nil {
			in.Zone = rt.Zone(c.ctx, c.user)
		}
		// Recent events are not replayed: no allow-list grants event
		// contents, and "how many events match this filter" would read them
		// one guess at a time. The person's dry run (Inbox) replays.
		out = summarise(rt.Eval.Run(c.ctx, in))
		return nil
	})
	if err != nil {
		if m, ok := ruleProblem(err); ok {
			return textResult(m, true)
		}
		return c.toolError(toolRuleDryRun, err)
	}
	seen := out.Conditions
	out.Conditions = nil
	res := map[string]any{"dryRun": out, "note": "Nothing was saved or run. Recent events are not replayed for assistants; the person sees that part when they open the proposal."}
	if len(seen) > 0 {
		res["conditions"] = map[string]any{"untrusted": seen}
	}
	return jsonResult(res)
}
