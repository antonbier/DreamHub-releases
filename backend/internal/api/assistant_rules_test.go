package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/agent"
	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/ai/mock"
)

// U3: the built-in agent may propose automation rules (never extensions). A
// rule is only a proposal; a person confirms it in the Inbox.

func requestTools(r ai.Request) []string {
	var n []string
	for _, t := range r.Tools {
		n = append(n, t.Name)
	}
	return n
}

func TestAssistant_U3_RuleToolsAreOfferedAndProposeARuleForAPerson(t *testing.T) {
	e := newEnv(t)
	call, _ := json.Marshal(map[string]any{"rule": json.RawMessage(notifyRule), "reason": "You asked for a message"})
	dry, _ := json.Marshal(map[string]any{"rule": json.RawMessage(notifyRule)})
	m := scripted(e,
		mock.Call("c1", "rule_dry_run", string(dry)),
		mock.Call("c2", "rule_propose", string(call)),
		mock.Say("I proposed a rule."))
	var a agent.Answer
	ask(t, e, `{"question":"Tell me when a recording finishes","language":"en"}`, 200, &a)
	if a.State != agent.StateAnswered {
		t.Fatalf("%+v", a)
	}
	names := strings.Join(requestTools(m.Requests[0]), ",")
	if !strings.Contains(names, "rule_propose") || !strings.Contains(names, "rule_dry_run") {
		t.Fatalf("rule tools not offered: %s", names)
	}
	for _, n := range requestTools(m.Requests[0]) {
		if strings.HasPrefix(n, "extension_") {
			t.Errorf("extension tool offered: %s", n)
		}
	}
	if len(a.Steps) != 2 || !a.Steps[0].OK || !a.Steps[1].OK {
		t.Fatalf("steps: %+v", a.Steps)
	}
	if len(a.Proposals) != 1 || a.Proposals[0].Capability != "rule" || a.Proposals[0].ID == 0 {
		t.Fatalf("proposals: %+v", a.Proposals)
	}
	// Nothing exists yet; the proposal waits in the Inbox with the agent as origin.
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
	if len(list.Proposals) != 1 || list.Proposals[0].Capability != "rule" || list.Proposals[0].Origin != agent.TokenName {
		t.Fatalf("list: %+v", list)
	}
}

func TestAssistant_U3_RuleToolsFollowTheRulesOfTheAllowListAndTheStage(t *testing.T) {
	e := newEnv(t)
	bad := strings.Replace(notifyRule, `"stage": "notify"`, `"stage": "run"`, 1)
	unknown := strings.Replace(notifyRule, `recording.finished`, `nothing.here`, 1)
	var steps []mock.Step
	for i, r := range []string{bad, unknown} {
		args, _ := json.Marshal(map[string]any{"rule": json.RawMessage(r)})
		steps = append(steps, mock.Call("p"+string(rune('a'+i)), "rule_propose", string(args)))
	}
	scripted(e, append(steps, mock.Say("sorry"))...)
	var a agent.Answer
	ask(t, e, `{"question":"automate","language":"en"}`, 200, &a)
	if len(a.Proposals) != 0 {
		t.Fatalf("a refused rule left a proposal: %+v", a.Proposals)
	}
	for _, s := range a.Steps {
		if s.OK {
			t.Errorf("step succeeded: %+v", s)
		}
	}
}

func TestAssistant_U3_ExtensionToolsAreStillNeverOffered(t *testing.T) {
	e := newEnv(t)
	m := scripted(e, mock.Call("c1", "extension_propose", `{}`), mock.Say("I cannot."))
	var a agent.Answer
	ask(t, e, `{"question":"build me a widget extension","language":"en"}`, 200, &a)
	for _, n := range requestTools(m.Requests[0]) {
		if strings.HasPrefix(n, "extension") {
			t.Errorf("tool %s offered", n)
		}
	}
	if len(a.Steps) != 1 || a.Steps[0].OK || a.Steps[0].Code != "unknown_tool" || len(a.Proposals) != 0 {
		t.Errorf("%+v", a)
	}
}

// A rule may not read what the agent token may not: the sensitive reads stay
// opt-in, so rule_dry_run / rule_propose are no way around the allow-list.
func TestAssistant_U3_RuleCannotReadWhatTheAgentMayNot(t *testing.T) {
	e := newEnv(t)
	rule := `{"name":"Peek","trigger":{"time":"08:00"},"conditions":[{"read":"settings.read","field":"x","op":"eq","value":"y"}],"actions":[{"notify":"hi"}],"stage":"notify","limits":{"perDay":1,"maxChanges":1}}`
	args, _ := json.Marshal(map[string]any{"rule": json.RawMessage(rule)})
	scripted(e, mock.Call("a", "rule_dry_run", string(args)), mock.Call("b", "rule_propose", string(args)), mock.Say("no"))
	var a agent.Answer
	ask(t, e, `{"question":"peek","language":"en"}`, 200, &a)
	if len(a.Proposals) != 0 || len(a.Steps) != 2 || a.Steps[0].OK || a.Steps[1].OK {
		t.Fatalf("%+v", a)
	}
}

func TestAssistant_U3_APinnedAllowListOffersTheRuleToolsOnlyWhenItNamesThem(t *testing.T) {
	e := newEnv(t)
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.agent.allowed":"timers.list, rule_dry_run"}}`, nil, 200, nil)
	m := scripted(e, mock.Say("ok"))
	ask(t, e, `{"question":"q"}`, 200, nil)
	got := strings.Join(requestTools(m.Requests[0]), ",")
	if got != "rule_dry_run,timers_list" && got != "timers_list,rule_dry_run" || strings.Contains(got, "rule_propose") {
		t.Errorf("tools: %s", got)
	}
}
