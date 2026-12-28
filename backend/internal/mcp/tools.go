package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
)

// ToolName turns a capability id into a tool name (timers.next → timers_next).
func ToolName(id string) string { return strings.ReplaceAll(id, ".", "_") }

// reasonSchema is the extra input every plan tool takes: why the assistant
// suggests this, shown to the person who reviews the proposal.
var reasonSchema = map[string]any{
	"type":        "string",
	"maxLength":   proposal.MaxReason,
	"description": "Why you suggest this, in a sentence or two; the person sees it next to the proposal.",
}

// cursorSchema is the paging key the registry reserves for every read.
var cursorSchema = map[string]any{
	"type":        "string",
	"maxLength":   32,
	"description": "Paging: pass the `next` value of the previous answer to get the following rows.",
}

// caller is the capability.Caller for this request's token: its owner's
// permissions, its allow-list, and its key for the limits and the call log.
// The allow-list is the opt-in for sensitive capabilities.
func (c *call) caller() capability.Caller {
	return capability.Caller{
		Key: fmt.Sprintf("token:%d", c.tok.ID), TokenID: c.tok.ID, TokenName: c.tok.Name,
		User: c.user, Perms: perm.For(c.user), Allowed: c.tok.AllowedFunc(), Sensitive: true,
	}
}

// visible lists the catalog entries this token may use as tools: reads and
// plans its allow-list names and its owner's rights cover. Events are not
// tools.
func (c *call) visible() map[string]capability.Entry {
	caller := c.caller()
	out := map[string]capability.Entry{}
	for _, e := range c.s.Caps.List() {
		if e.Kind != capability.Read && e.Kind != capability.Plan {
			continue
		}
		if !caller.Perms.Has(e.Perm) || (caller.Allowed != nil && !caller.Allowed(e.ID)) {
			continue
		}
		name := ToolName(e.ID)
		if _, dup := out[name]; dup {
			c.s.Logger.Error("two capabilities map to one tool name; the later one is skipped", "tool", name, "capability", e.ID)
			continue
		}
		out[name] = e
	}
	return out
}

// Names of the two tools that are not catalog entries: they only concern the
// calling token's own proposals, so every assistant token has them.
const (
	toolProposalsList     = "proposals_list"
	toolProposalsWithdraw = "proposals_withdraw"
)

func metaTools() []Tool {
	return []Tool{{
		Name: toolProposalsList, Title: "My open proposals",
		Description: "Lists the proposals this token has made that a person has not yet confirmed, discarded or let expire (id, capability, input, reason, expiry). Use it to avoid proposing the same thing twice. Read only.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
	}, {
		Name: toolProposalsWithdraw, Title: "Withdraw a proposal",
		Description: "Takes back one of this token's own open proposals, for example because it was wrong. It cannot touch proposals of other tokens and does not change anything on the box.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"id"},
			"properties": map[string]any{"id": map[string]any{"type": "integer", "minimum": 1, "description": "the proposal id from proposals_list or from the answer that created it"}}},
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
	}}
}

func (c *call) proposalsList() ToolResult {
	var list []proposal.Proposal
	err := c.s.Caps.Metered(c.caller(), toolProposalsList, capability.Read, func() (err error) {
		list, err = c.s.Proposals.List(c.ctx, c.user, c.tok.ID)
		return err
	})
	if err != nil {
		return c.toolError(toolProposalsList, err)
	}
	return jsonResult(map[string]any{"proposals": list})
}

func (c *call) proposalsWithdraw(args json.RawMessage) ToolResult {
	var in struct {
		ID int64 `json:"id"`
	}
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.ID < 1 {
		return textResult("invalid_input: id must be a positive integer", true)
	}
	err := c.s.Caps.Metered(c.caller(), toolProposalsWithdraw, capability.Plan, func() error {
		return c.s.Proposals.Withdraw(c.ctx, c.maker(), in.ID)
	})
	if err != nil {
		if errors.Is(err, proposal.ErrNotFound) {
			return textResult("not_found: this token has no open proposal with that id", true)
		}
		return c.toolError(toolProposalsWithdraw, err)
	}
	return jsonResult(map[string]any{"withdrawn": in.ID})
}

func (c *call) tools() []Tool {
	vis := c.visible()
	names := make([]string, 0, len(vis))
	for n := range vis {
		names = append(names, n)
	}
	sort.Strings(names)
	tools := make([]Tool, 0, len(names))
	for _, n := range names {
		tools = append(tools, ToolFor(n, vis[n]))
	}
	if c.s.Proposals != nil {
		tools = append(tools, metaTools()...)
	}
	if c.ruleToolsOn() {
		tools = append(tools, c.ruleTools()...)
	}
	return tools
}

func ToolFor(name string, e capability.Entry) Tool {
	schema := map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
	if e.Input != nil {
		schema = e.Input.JSON()
	}
	props := schema["properties"].(map[string]any)
	desc := e.Description
	t := Tool{Name: name, Title: e.Title}
	if e.Kind == capability.Read {
		props["cursor"] = cursorSchema
		rows := e.Limits.MaxRows
		if rows <= 0 {
			rows = capability.DefaultMaxRows
		}
		desc += fmt.Sprintf(" Returns at most %d rows per call; a `next` value in the answer means there are more (pass it as `cursor`).", rows)
		t.Annotations = map[string]any{"readOnlyHint": true, "openWorldHint": false}
	} else {
		props["reason"] = reasonSchema
		desc += " This does not change anything: it saves a proposal that a person must open and confirm in DreamHub (AI Center → Inbox)."
		t.Annotations = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	}
	t.Description = desc
	t.InputSchema = schema
	return t
}

func (c *call) callTool(raw json.RawMessage) (any, *rpcError) {
	var p callParams
	if json.Unmarshal(raw, &p) != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "name is required"}
	}
	args := p.Arguments
	if len(bytesTrim(args)) == 0 || string(bytesTrim(args)) == "null" {
		args = json.RawMessage(`{}`)
	}
	switch {
	case c.s.Proposals == nil:
	case p.Name == toolRulePropose && c.ruleToolsOn():
		res, _ := c.rulePropose(args)
		return res, nil
	case p.Name == toolRuleDryRun && c.ruleToolsOn():
		return c.ruleDryRun(args), nil
	case p.Name == toolProposalsList:
		return c.proposalsList(), nil
	case p.Name == toolProposalsWithdraw:
		return c.proposalsWithdraw(args), nil
	}
	// An unknown tool, and one the token may not use, look the same: the
	// allow-list is not a way to probe what exists.
	e, ok := c.visible()[p.Name]
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool " + shorten(p.Name, 64)}
	}
	if e.Kind == capability.Plan {
		return c.propose(e, args), nil
	}
	res, err := c.s.Caps.Call(c.ctx, c.caller(), e.ID, args)
	if err != nil {
		return c.toolError(e.ID, err), nil
	}
	// Text that came from outside DreamHub's code is marked so the model
	// reads it as data (Server.Instructions says so once).
	return jsonResult(capability.MarkUntrusted(e.Output, res)), nil
}

// propose runs a plan tool: it saves a proposal. The plan builder is run by
// proposal.Create only to check the input and show a preview; nothing is
// applied and nothing is left that a token could apply.
func (c *call) propose(e capability.Entry, args json.RawMessage) ToolResult {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(args, &in); err != nil || in == nil {
		return textResult("invalid_input: the arguments must be an object", true)
	}
	var reason string
	if r, ok := in["reason"]; ok {
		if json.Unmarshal(r, &reason) != nil {
			return textResult("invalid_input: reason must be a string", true)
		}
		delete(in, "reason")
	}
	input, _ := json.Marshal(in)
	p, preview, err := c.s.Proposals.Create(c.ctx, c.maker(), e.ID, input, reason)
	if err != nil {
		return c.toolError(e.ID, err)
	}
	return jsonResult(map[string]any{
		"proposal": p,
		// A preview names timers, recordings and programmes: box text.
		"preview": map[string]any{"untrusted": preview},
		"note":    "Nothing has been changed. The proposal waits for a person to open and confirm it in DreamHub (AI Center → Inbox); tell them it is there.",
	})
}

func (c *call) maker() proposal.Maker {
	return proposal.Maker{TokenID: c.tok.ID, Name: c.tok.Name, Owner: c.user, Allowed: c.tok.AllowedFunc(), Notify: c.tok.NotifyProposals}
}

func jsonResult(v any) ToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return textResult("failed: the answer could not be encoded", true)
	}
	return textResult(string(b), false)
}

// toolError turns a failed call into text the model can act on: a stable
// code and a plain reason, never internals.
func (c *call) toolError(id string, err error) ToolResult {
	var ce *capability.Error
	switch {
	case errors.As(err, &ce):
		msg := ce.Code + ": " + ce.Message
		if ce.RetryAfter > 0 {
			msg += fmt.Sprintf(" (retry after %d s)", int(ce.RetryAfter.Seconds())+1)
		}
		return textResult(msg, true)
	case errors.Is(err, proposal.ErrTooMany):
		return textResult("too_many_proposals: this token already has the maximum of open proposals; a person has to settle some first", true)
	case errors.Is(err, proposal.ErrBadReason):
		return textResult("invalid_input: the reason is too long", true)
	case errors.Is(err, proposal.ErrForbidden), errors.Is(err, proposal.ErrBoxDenied):
		return textResult("forbidden: the token's profile may not do this", true)
	}
	c.s.Logger.Error("assistant tool failed", "capability", id, "token", c.tok.ID, "error", err)
	return textResult("failed: "+id+" could not be completed", true)
}

func bytesTrim(b []byte) []byte { return []byte(strings.TrimSpace(string(b))) }

// shorten cuts s to n runes for echoing client input in an error.
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
