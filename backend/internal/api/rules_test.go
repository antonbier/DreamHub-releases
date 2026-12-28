package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
)

const notifyRule = `{
  "name": "Tell me",
  "trigger": {"event": "recording.finished"},
  "actions": [{"notify": "$trigger.name is done"}],
  "stage": "notify",
  "limits": {"perDay": 5, "maxChanges": 2}
}`

type ruleResp struct {
	Rule struct {
		ID           int64
		Enabled      bool
		PausedReason string
		RunsToday    int
		LastRun      *struct{ Result string }
		Rule         struct {
			Name  string
			Stage string
		}
	}
}

func TestRulesAPI_Lifecycle(t *testing.T) {
	e := newEnv(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", notifyRule, nil, 201, &c)
	id := itoa(c.Rule.ID)
	if c.Rule.Rule.Name != "Tell me" || c.Rule.Rule.Stage != "notify" || !c.Rule.Enabled {
		t.Fatalf("created: %+v", c)
	}

	var list struct{ Rules []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/rules", "", nil, 200, &list)
	if len(list.Rules) != 1 {
		t.Fatalf("list: %+v", list)
	}

	// Stage: propose is fine, run is not available.
	e.json(t, "POST", "/api/v1/rules/"+id+"/stage", `{"stage":"propose"}`, nil, 200, &c)
	if c.Rule.Rule.Stage != "propose" {
		t.Fatalf("stage: %+v", c)
	}
	resp, b := e.do(t, "POST", "/api/v1/rules/"+id+"/stage", `{"stage":"run"}`, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || errorCode(b) != "stage_run_unavailable" {
		t.Errorf("run stage: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/rules", strings.Replace(notifyRule, `"stage": "notify"`, `"stage": "run"`, 1), nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("creating at run: %d %s", resp.StatusCode, b)
	}

	// Pause and resume.
	e.json(t, "POST", "/api/v1/rules/"+id+"/enabled", `{"enabled":false}`, nil, 200, &c)
	if c.Rule.Enabled || c.Rule.PausedReason == "" {
		t.Fatalf("pause: %+v", c)
	}
	e.json(t, "POST", "/api/v1/rules/"+id+"/enabled", `{"enabled":true}`, nil, 200, &c)
	if !c.Rule.Enabled {
		t.Fatalf("resume: %+v", c)
	}

	// Update.
	e.json(t, "PUT", "/api/v1/rules/"+id, strings.Replace(notifyRule, "Tell me", "Renamed", 1), nil, 200, &c)
	if c.Rule.Rule.Name != "Renamed" {
		t.Fatalf("update: %+v", c)
	}

	// Runs and a dry run of the saved rule.
	var runs struct{ Runs []struct{ Result string } }
	e.json(t, "GET", "/api/v1/rules/"+id+"/runs", "", nil, 200, &runs)
	var dry struct {
		Matched      int
		WouldTrigger bool
	}
	e.json(t, "POST", "/api/v1/rules/"+id+"/dry-run", "", nil, 200, &dry)

	e.json(t, "DELETE", "/api/v1/rules/"+id, "", nil, 204, nil)
	e.json(t, "GET", "/api/v1/rules/"+id, "", nil, 404, nil)
}

func TestRulesAPI_InvalidRuleListsEveryIssue(t *testing.T) {
	e := newEnv(t)
	bad := `{"name":"x","trigger":{"event":"no.such.event"},"actions":[{"plan":"disk.free"}],"stage":"propose","limits":{"perDay":1,"maxChanges":1}}`
	resp, b := e.do(t, "POST", "/api/v1/rules", bad, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || errorCode(b) != "invalid_rule" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	var body struct {
		Error struct {
			Details struct {
				Issues []struct{ Path, Message string }
			}
		}
	}
	json.Unmarshal(b, &body)
	if len(body.Error.Details.Issues) < 2 {
		t.Errorf("issues: %s", b)
	}
	// The same document through the draft dry run.
	resp, _ = e.do(t, "POST", "/api/v1/rules/dry-run", bad, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("dry-run draft: %d", resp.StatusCode)
	}
	resp, _ = e.do(t, "POST", "/api/v1/rules", `{not json`, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("garbage: %d", resp.StatusCode)
	}
}

// The dry run replays events the box really had, applies nothing.
func TestRulesAPI_DryRunReplaysHistory(t *testing.T) {
	e := newEnv(t)
	if _, err := e.events.Publish(t.Context(), events.RecordingFinished, map[string]any{"name": "Film", "serviceName": "ZDF"}); err != nil {
		t.Fatal(err)
	}
	// The feed is persisted by FeedCapabilities / the bus; allow for async.
	var dry struct {
		Matched      int
		WouldTrigger bool
		Events       []struct{ Matched bool }
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.json(t, "POST", "/api/v1/rules/dry-run", notifyRule, nil, 200, &dry)
		if dry.Matched > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if dry.Matched == 0 || !dry.WouldTrigger {
		t.Fatalf("dry run: %+v", dry)
	}
}

// Rules belong to a profile; another one cannot see, change or run them, and
// a profile without automation.manage cannot touch the routes at all.
func TestRulesAPI_OnlyTheOwnerWithThePermission(t *testing.T) {
	e := newEnv(t)
	admin, viewer, _ := e.household(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", notifyRule, withProfile(admin), 201, &c)
	id := itoa(c.Rule.ID)

	for _, r := range [][3]string{
		{"GET", "/api/v1/rules", ""}, {"POST", "/api/v1/rules", notifyRule}, {"POST", "/api/v1/rules/dry-run", notifyRule},
		{"GET", "/api/v1/rules/" + id, ""}, {"PUT", "/api/v1/rules/" + id, notifyRule}, {"DELETE", "/api/v1/rules/" + id, ""},
		{"POST", "/api/v1/rules/" + id + "/stage", `{"stage":"notify"}`}, {"POST", "/api/v1/rules/" + id + "/enabled", `{"enabled":false}`},
		{"POST", "/api/v1/rules/" + id + "/dry-run", ""}, {"GET", "/api/v1/rules/" + id + "/runs", ""},
	} {
		if resp, b := e.do(t, r[0], r[1], r[2], withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
			t.Errorf("viewer %s %s: %d %s", r[0], r[1], resp.StatusCode, b)
		}
	}
	// The rule is untouched.
	var got ruleResp
	e.json(t, "GET", "/api/v1/rules/"+id, "", withProfile(admin), 200, &got)
	if !got.Rule.Enabled {
		t.Errorf("rule changed: %+v", got)
	}
}

// Assistant tokens never reach the rule routes (a rule reaches them only
// through a proposal a person confirms).
func TestRulesAPI_AssistantTokensAreRefused(t *testing.T) {
	e := newEnv(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", notifyRule, nil, 201, &c)
	id := itoa(c.Rule.ID)
	for _, kind := range []string{"mcp", "agent"} {
		secret, _ := newKindToken(t, e, kind, "")
		for _, r := range [][3]string{
			{"GET", "/api/v1/rules", ""}, {"GET", "/api/v1/rules/" + id, ""}, {"GET", "/api/v1/rules/" + id + "/runs", ""},
			{"POST", "/api/v1/rules", notifyRule}, {"POST", "/api/v1/rules/dry-run", notifyRule}, {"DELETE", "/api/v1/rules/" + id, ""},
			{"POST", "/api/v1/rules/" + id + "/enabled", `{"enabled":false}`},
		} {
			if resp, b := e.do(t, r[0], r[1], r[2], bearer(secret)); resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s token %s %s: %d %s", kind, r[0], r[1], resp.StatusCode, b)
			}
		}
	}
}

func TestRulesAPI_CatalogOffersNoSensitiveCapability(t *testing.T) {
	e := newEnv(t)
	var cat struct {
		Capabilities []struct {
			ID, Kind string
			Input    map[string]any
		}
	}
	e.json(t, "GET", "/api/v1/rules/catalog", "", nil, 200, &cat)
	have := map[string]bool{}
	for _, c := range cat.Capabilities {
		have[c.ID] = true
	}
	for _, want := range []string{"disk.free", "recording.finished", "timer.create"} {
		if !have[want] {
			t.Errorf("catalog lacks %s", want)
		}
	}
	for _, no := range []string{"recordings.continue", "settings.read"} {
		if have[no] {
			t.Errorf("catalog offers the sensitive %s", no)
		}
	}
}

// Review R7: no route reaches the run stage — editing a rule is one of them.
func TestRulesAPI_EditingCannotReachTheRunStage(t *testing.T) {
	e := newEnv(t)
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", notifyRule, nil, 201, &c)
	id := itoa(c.Rule.ID)
	run := strings.Replace(notifyRule, `"stage": "notify"`, `"stage": "run"`, 1)
	if resp, b := e.do(t, "PUT", "/api/v1/rules/"+id, run, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("PUT at run: %d %s", resp.StatusCode, b)
	}
	var got ruleResp
	e.json(t, "GET", "/api/v1/rules/"+id, "", nil, 200, &got)
	if got.Rule.Rule.Stage != "notify" {
		t.Errorf("stage changed: %q", got.Rule.Rule.Stage)
	}
}
