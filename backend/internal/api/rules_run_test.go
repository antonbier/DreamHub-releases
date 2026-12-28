package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// R4: the run stage can only be raised by a person, with the envelope hash
// they were shown, and the profile's PIN when it has one.

const runTimerRule = `{
  "name": "Weekly film",
  "trigger": {"event": "recording.finished"},
  "actions": [{"plan": "timer.create", "input": {"serviceReference": "1:0:19:283D:3FB:1:C00000:0:0:0:", "name": "Film", "begin": 1900000000, "end": 1900003600}}],
  "stage": "propose",
  "limits": {"perDay": 5, "maxChanges": 2}
}`

type envelopeView struct {
	Hash       string
	Confirmed  bool
	RunEnabled bool
	Issues     []struct{ Path, Message string }
	Envelope   struct {
		Capabilities []struct {
			ID    string
			Types []string
		}
	}
}

func TestRules_R4_ConfirmingTheRunStage(t *testing.T) {
	e := newEnv(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", runTimerRule, nil, 201, &c)
	id := itoa(c.Rule.ID)

	var v envelopeView
	e.json(t, "GET", "/api/v1/rules/"+id+"/envelope", "", nil, 200, &v)
	if len(v.Issues) != 0 || v.Hash == "" || v.Confirmed || v.RunEnabled {
		t.Fatalf("envelope: %+v", v)
	}
	if len(v.Envelope.Capabilities) != 1 || v.Envelope.Capabilities[0].ID != "timer.create" {
		t.Fatalf("capabilities: %+v", v.Envelope)
	}

	// Not by the plain stage route, not by editing the document.
	if resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/stage", `{"stage":"run"}`, nil); resp.StatusCode != 422 || errorCode(b) != "stage_run_unavailable" {
		t.Fatalf("stage run: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "PUT", "/api/v1/rules/"+id, strings.Replace(runTimerRule, `"propose"`, `"run"`, 1), nil); resp.StatusCode != 422 {
		t.Fatalf("PUT run: %d", resp.StatusCode)
	}
	// A body without the hash, or with a hash that is not the one shown.
	if resp, _ := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{}`, nil); resp.StatusCode != 400 {
		t.Fatalf("no hash: %d", resp.StatusCode)
	}
	if resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{"hash":"0000"}`, nil); resp.StatusCode != 409 || errorCode(b) != "envelope_changed" {
		t.Fatalf("wrong hash: %d %s", resp.StatusCode, b)
	}

	// No token of any kind confirms: an assistant is refused at the door, an
	// app's api token at the handler.
	for _, kind := range []string{"mcp", "agent", "api"} {
		secret, _ := newKindToken(t, e, kind, "")
		resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{"hash":"`+v.Hash+`"}`, bearer(secret))
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s token confirmed: %d %s", kind, resp.StatusCode, b)
		}
		if resp, _ := e.do(t, "GET", "/api/v1/rules/"+id+"/envelope", "", bearer(secret)); kind != "api" && resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s token read the envelope: %d", kind, resp.StatusCode)
		}
	}
	var got ruleResp
	e.json(t, "GET", "/api/v1/rules/"+id, "", nil, 200, &got)
	if got.Rule.Rule.Stage != "propose" {
		t.Fatalf("stage after refusals: %s", got.Rule.Rule.Stage)
	}

	e.json(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{"hash":"`+v.Hash+`"}`, nil, 200, &got)
	if got.Rule.Rule.Stage != "run" {
		t.Fatalf("confirm: %+v", got)
	}
	e.json(t, "GET", "/api/v1/rules/"+id+"/envelope", "", nil, 200, &v)
	if !v.Confirmed {
		t.Error("the view does not show the confirmation")
	}
	log, err := e.store.Changes(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, en := range log {
		found = found || en.Action == "rule.confirmRun" && strings.Contains(en.Summary, "Weekly film")
	}
	if !found {
		t.Errorf("the confirmation is not in the change log: %+v", log)
	}

	// Editing drops the stage again: the person confirms the new envelope.
	e.json(t, "PUT", "/api/v1/rules/"+id, strings.Replace(runTimerRule, `"perDay": 5`, `"perDay": 6`, 1), nil, 200, &got)
	if got.Rule.Rule.Stage == "run" {
		t.Fatal("an edited rule kept the run stage")
	}
	var after envelopeView
	e.json(t, "GET", "/api/v1/rules/"+id+"/envelope", "", nil, 200, &after)
	if after.Confirmed || after.Hash == v.Hash {
		t.Errorf("the old confirmation still counts: %+v", after)
	}
	// The old hash does not confirm the edited rule.
	if resp, _ := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{"hash":"`+v.Hash+`"}`, nil); resp.StatusCode != 409 {
		t.Errorf("stale hash: %d", resp.StatusCode)
	}
}

func TestRules_R4_NotEverythingCanRunOnItsOwn(t *testing.T) {
	e := newEnv(t)
	for name, action := range map[string]string{
		"a notification only": `{"notify":"hello"}`,
		"deleting recordings": `{"plan":"recordings.trash","input":{"paths":["/media/hdd/movie/a.ts"]}}`,
		"timer delete":        `{"plan":"timer.delete","input":{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","begin":1900000000,"end":1900003600}}`,
	} {
		body := `{"name":"x","trigger":{"event":"recording.finished"},"actions":[` + action + `],"stage":"propose","limits":{"perDay":5,"maxChanges":2}}`
		var c ruleResp
		if resp, b := e.do(t, "POST", "/api/v1/rules", body, nil); resp.StatusCode != 201 {
			t.Fatalf("%s: setup %d %s", name, resp.StatusCode, b)
		} else {
			_ = b
		}
		e.json(t, "GET", "/api/v1/rules", "", nil, 200, nil)
		var list struct{ Rules []struct{ ID int64 } }
		e.json(t, "GET", "/api/v1/rules", "", nil, 200, &list)
		c.Rule.ID = list.Rules[len(list.Rules)-1].ID
		var v envelopeView
		e.json(t, "GET", "/api/v1/rules/"+itoa(c.Rule.ID)+"/envelope", "", nil, 200, &v)
		if len(v.Issues) == 0 {
			t.Errorf("%s: confirmable", name)
		}
		if resp, _ := e.do(t, "POST", "/api/v1/rules/"+itoa(c.Rule.ID)+"/confirm-run", `{"hash":"`+v.Hash+`"}`, nil); resp.StatusCode != 422 {
			t.Errorf("%s: confirm answered %d", name, resp.StatusCode)
		}
	}
}

func TestRules_R4_ConfirmingAsksForThePin(t *testing.T) {
	e := newEnv(t)
	admin, _, _ := e.household(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", runTimerRule, withProfile(admin), 201, &c)
	id := itoa(c.Rule.ID)
	var v envelopeView
	e.json(t, "GET", "/api/v1/rules/"+id+"/envelope", "", withProfile(admin), 200, &v)

	body := func(pin string) string { return `{"hash":"` + v.Hash + `","pin":"` + pin + `"}` }
	if resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", body(""), withProfile(admin)); resp.StatusCode != 403 || errorCode(b) != "pin_required" {
		t.Fatalf("no PIN: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/confirm-run", body("0000"), withProfile(admin)); resp.StatusCode != 403 || errorCode(b) != "pin_wrong" {
		t.Fatalf("wrong PIN: %d %s", resp.StatusCode, b)
	}
	var got ruleResp
	e.json(t, "GET", "/api/v1/rules/"+id, "", withProfile(admin), 200, &got)
	if got.Rule.Rule.Stage == "run" {
		t.Fatal("confirmed without the PIN")
	}
	e.json(t, "POST", "/api/v1/rules/"+id+"/confirm-run", body("1234"), withProfile(admin), 200, &got)
	if got.Rule.Rule.Stage != "run" {
		t.Fatalf("confirm: %+v", got)
	}
}

func TestRules_R4_RunStageIsOffUntilTheHouseholdSwitchesItOn(t *testing.T) {
	e := newEnv(t)
	var v envelopeView
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", runTimerRule, nil, 201, &c)
	e.json(t, "GET", "/api/v1/rules/"+itoa(c.Rule.ID)+"/envelope", "", nil, 200, &v)
	if v.RunEnabled {
		t.Fatal("the kill switch must default to off")
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"automation.runEnabled":true}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/rules/"+itoa(c.Rule.ID)+"/envelope", "", nil, 200, &v)
	if !v.RunEnabled {
		t.Error("the switch is not read")
	}
}

// The confirmation view reads issues.length, so a rule with no issues must
// send an empty list, not null (a null made the whole view fail to render).
func TestRules_R4_EnvelopeIssuesIsAlwaysAList(t *testing.T) {
	e := newEnv(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", runTimerRule, nil, 201, &c)
	var raw map[string]json.RawMessage
	e.json(t, "GET", "/api/v1/rules/"+itoa(c.Rule.ID)+"/envelope", "", nil, 200, &raw)
	if got := string(raw["issues"]); got != "[]" {
		t.Errorf("issues = %s, want []", got)
	}
}
