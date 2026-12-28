package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func ruleArg(rule, extra string) string {
	return `{"rule":` + rule + extra + `}`
}

type ruleOpen struct {
	Proposal struct {
		ID         int64
		Capability string
		Origin     string
		Reason     string
	}
	Rule    *struct{ Name, Stage string }
	DryRun  *struct{ Matched int }
	Plan    json.RawMessage
	Problem *struct{ Code, Message string }
}

func TestMCP_RuleProposalIsConfirmedByAPerson(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")

	// The tools are offered.
	r := mcpCall(t, e, secret, "tools/list", "")
	if !strings.Contains(string(r.Result), `"rule_propose"`) || !strings.Contains(string(r.Result), `"rule_dry_run"`) {
		t.Fatalf("rule tools missing from tools/list: %s", r.Result)
	}

	dry := toolCall(t, e, secret, "rule_dry_run", ruleArg(notifyRule, ""))
	if dry.IsError || !strings.Contains(dry.Content[0].Text, `"valid":true`) {
		t.Fatalf("rule_dry_run: %+v", dry)
	}

	out := toolCall(t, e, secret, "rule_propose", ruleArg(notifyRule, `,"reason":"You asked for a message"`))
	if out.IsError {
		t.Fatalf("rule_propose: %+v", out)
	}
	// Nothing exists yet: not a rule, not a plan.
	var rl struct{ Rules []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/rules", "", nil, 200, &rl)
	if len(rl.Rules) != 0 {
		t.Fatalf("a proposal created a rule: %+v", rl)
	}

	var list struct {
		Proposals []struct {
			ID         int64
			Capability string
			Origin     string
		}
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 1 || list.Proposals[0].Capability != "rule" || list.Proposals[0].Origin != "t-mcp" {
		t.Fatalf("list: %+v", list)
	}
	id := fmt.Sprint(list.Proposals[0].ID)

	var rev ruleOpen
	e.json(t, "POST", "/api/v1/proposals/"+id+"/open", "", nil, 200, &rev)
	if rev.Rule == nil || rev.Rule.Name != "Tell me" || rev.DryRun == nil || rev.Problem != nil || rev.Plan != nil && string(rev.Plan) != "null" {
		t.Fatalf("open: %+v", rev)
	}
	e.json(t, "GET", "/api/v1/rules", "", nil, 200, &rl)
	if len(rl.Rules) != 0 {
		t.Fatal("opening a rule proposal created a rule")
	}

	// An assistant token cannot confirm.
	if resp, b := e.do(t, "POST", "/api/v1/proposals/"+id+"/confirm-rule", "", bearer(secret)); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("assistant confirm: %d %s", resp.StatusCode, b)
	}

	var made ruleResp
	e.json(t, "POST", "/api/v1/proposals/"+id+"/confirm-rule", "", nil, 201, &made)
	if made.Rule.ID == 0 || made.Rule.Rule.Name != "Tell me" || made.Rule.Rule.Stage != "notify" || !made.Rule.Enabled {
		t.Fatalf("confirm: %+v", made)
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 0 {
		t.Errorf("the proposal stayed after the confirmation: %+v", list)
	}
	e.json(t, "POST", "/api/v1/proposals/"+id+"/confirm-rule", "", nil, 404, nil)
	_, log := e.do(t, "GET", "/api/v1/changes", "", nil)
	if !strings.Contains(string(log), "proposal.apply") || !strings.Contains(string(log), "proposal:"+id) {
		t.Errorf("change log lacks the confirmation: %s", log)
	}
}

func TestMCP_RuleProposalRefusals(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")

	bad := map[string]string{
		"run stage":          strings.Replace(notifyRule, `"stage": "notify"`, `"stage": "run"`, 1),
		"unknown capability": strings.Replace(notifyRule, `recording.finished`, `nothing.here`, 1),
		"no limits":          `{"name":"x","trigger":{"event":"recording.finished"},"actions":[{"notify":"hi"}]}`,
	}
	for name, rule := range bad {
		for _, tool := range []string{"rule_propose", "rule_dry_run"} {
			if out := toolCall(t, e, secret, tool, ruleArg(rule, "")); !out.IsError || !strings.Contains(out.Content[0].Text, "invalid_rule") {
				t.Errorf("%s via %s: %+v", name, tool, out)
			}
		}
	}
	// Arguments other than rule/reason, and a non-object rule.
	for _, args := range []string{`{"rule":"x"}`, `{"rule":{},"stage":"run"}`, `{}`} {
		if out := toolCall(t, e, secret, "rule_propose", args); !out.IsError {
			t.Errorf("args %s accepted", args)
		}
	}
	// Plain proposal route cannot smuggle a rule in as a "capability".
	if resp, _ := e.do(t, "POST", "/api/v1/proposals", `{"capability":"rule","input":`+notifyRule+`}`, bearer(secret)); resp.StatusCode < 400 {
		t.Errorf("POST /proposals accepted a rule: %d", resp.StatusCode)
	}
	var list struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 0 {
		t.Errorf("refused calls left proposals: %+v", list)
	}
}

// A rule may not use what the token may not: otherwise the dry run or the
// proposal would be a way around the allow-list.
func TestMCP_RuleCannotUseWhatTheTokenMayNot(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["timers.next"]`)
	rule := `{"name":"Disk","trigger":{"time":"08:00"},"conditions":[{"read":"disk.free","field":"usedPercent","op":"gt","value":90}],"actions":[{"notify":"full"}],"stage":"notify","limits":{"perDay":1,"maxChanges":1}}`
	for _, tool := range []string{"rule_propose", "rule_dry_run"} {
		out := toolCall(t, e, secret, tool, ruleArg(rule, ""))
		if !out.IsError || !strings.Contains(out.Content[0].Text, "disk.free") {
			t.Errorf("%s: %+v", tool, out)
		}
	}
}

func TestMCP_RuleDryRunLeaksNoEventData(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	out := toolCall(t, e, secret, "rule_dry_run", ruleArg(notifyRule, ""))
	if out.IsError {
		t.Fatalf("%+v", out)
	}
	for _, key := range []string{`"params"`, `"text"`, `"plan":`} {
		if strings.Contains(out.Content[0].Text, key) {
			t.Errorf("dry-run answer contains %s: %s", key, out.Content[0].Text)
		}
	}
}

// Event contents are not in any assistant's allow-list. A dry run that told
// how many recent events a `where` filter matches would be a way to read
// them (guess a channel name, watch the count). Review R7, finding 2.
func TestMCP_RuleDryRunIsNoOracleForEventData(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	if _, err := e.events.Publish(t.Context(), events.RecordingFinished, map[string]any{"name": "Secret Film", "service": "ZDF"}); err != nil {
		t.Fatal(err)
	}
	// Wait until a person's dry run sees the event, so the feed has it.
	deadline := time.Now().Add(3 * time.Second)
	for {
		var dry struct{ Matched int }
		e.json(t, "POST", "/api/v1/rules/dry-run", notifyRule, nil, 200, &dry)
		if dry.Matched > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("event never reached the feed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	probe := strings.Replace(notifyRule, `"trigger": {"event": "recording.finished"}`,
		`"trigger": {"event": "recording.finished", "where": {"service": "ZDF"}}`, 1)
	out := toolCall(t, e, secret, "rule_dry_run", ruleArg(probe, ""))
	if out.IsError {
		t.Fatalf("%+v", out)
	}
	for _, key := range []string{"matchedEvents", "replayedEvents", `"wouldTrigger":true`} {
		if strings.Contains(out.Content[0].Text, key) {
			t.Errorf("dry-run answer reveals event history (%s): %s", key, out.Content[0].Text)
		}
	}
}

// Review R7: the confirmation does not trust what is stored. A row that says
// stage run (tampered with, or from a future format) never becomes a rule,
// and a rule proposal made for another profile cannot be confirmed by this one.
func TestRuleProposal_ConfirmDoesNotTrustTheRow(t *testing.T) {
	e := newEnv(t)
	admin, _, viewerID := e.household(t)
	var me whoami
	e.json(t, "GET", "/api/v1/whoami", "", withProfile(admin), 200, &me)
	ctx := t.Context()
	put := func(user int64, rule string) string {
		p, err := e.store.CreateProposal(ctx, store.Proposal{UserID: user, Origin: "t", Capability: "rule", Input: rule}, time.Hour, 5)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(p.ID)
	}
	runRule := strings.Replace(notifyRule, `"stage": "notify"`, `"stage": "run"`, 1)
	id := put(me.ID, runRule)
	if resp, b := e.do(t, "POST", "/api/v1/proposals/"+id+"/confirm-rule", "", withProfile(admin)); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("stored run stage: %d %s", resp.StatusCode, b)
	}
	other := put(viewerID, notifyRule)
	for _, r := range [][2]string{{"POST", "/confirm-rule"}, {"POST", "/open"}, {"DELETE", ""}} {
		if resp, b := e.do(t, r[0], "/api/v1/proposals/"+other+r[1], "", withProfile(admin)); resp.StatusCode != http.StatusForbidden {
			t.Errorf("another profile's rule proposal %s %s: %d %s", r[0], r[1], resp.StatusCode, b)
		}
	}
	var rl struct{ Rules []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/rules", "", withProfile(admin), 200, &rl)
	if len(rl.Rules) != 0 {
		t.Errorf("rules were created: %+v", rl)
	}
}
