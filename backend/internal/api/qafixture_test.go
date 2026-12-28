package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// A reusable fixture for the AI Center's Inbox and the rule run history
// (docs/archive/assistant/QA_PASS.md, round 3). seedInbox puts one open proposal of
// every capability into the Inbox; seedRuleRuns puts a run-stage rule with
// real run rows (ran, failed, held) into Automations.
//
// Besides its tests, the fixture can serve a seeded in-memory mock box for a
// browser to drive:
//
//	DREAMHUB_QA_SERVE=1 go test ./internal/api -run TestQAFixtureServe -timeout 0 -v
//
// prints the address on a line starting "QA_FIXTURE_URL "; point the dev
// server at it (DREAMHUB_API=<url> npx vite). It runs until interrupted.

const inboxRuleJSON = `{"name":"Tell me about new recordings","trigger":{"event":"recording.finished"},"actions":[{"notify":"A recording finished"}],"stage":"notify","limits":{"perDay":3,"maxChanges":1}}`

// inboxCapabilities is every kind of proposal the Inbox can show: the five
// plan capabilities and a rule.
var inboxCapabilities = []string{"timer.create", "timer.delete", "timer.set_enabled", "recordings.trash", "recordings.mark_ads", "rule"}

// seedInbox stores one open proposal of each capability, made by an mcp
// token, and returns their ids by capability. The plan capabilities are
// created through the API (so they are checked as a real assistant's would
// be); mark_ads is stored directly because it needs a recording that was
// analysed in the app, and its Review then shows a problem, which is a state
// worth seeing too.
func seedInbox(t *testing.T, e *env) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	secret, tokenID := newKindToken(t, e, "mcp", "")
	ids := map[string]int64{}

	begin := time.Now().Add(5 * time.Hour).Truncate(time.Minute)
	timer := fmt.Sprintf(`{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","serviceName":"Das Erste HD","name":"Tatort","begin":%d,"end":%d}`, begin.Unix(), begin.Add(90*time.Minute).Unix())
	post := func(capID, input, reason string) {
		body := fmt.Sprintf(`{"capability":%q,"input":%s,"reason":%q}`, capID, input, reason)
		var made proposalBody
		e.json(t, "POST", "/api/v1/proposals", body, bearer(secret), 201, &made)
		ids[capID] = made.Proposal.ID
	}
	post("timer.create", timer, "You liked the last episode")

	// A timer that is not recording right now, so it can be switched.
	var first map[string]any
	for _, row := range e.call(t, e.caller(e.app.User, true), "timers.list", "").Rows {
		if m := row.(map[string]any); m["state"] != "running" && m["disabled"] != true {
			first = m
			break
		}
	}
	if first == nil {
		t.Fatal("the mock box has no timer to switch")
	}
	ref := fmt.Sprintf(`"serviceReference":%q,"begin":%d,"end":%d`, first["serviceReference"], int64(first["begin"].(float64)), int64(first["end"].(float64)))
	post("timer.delete", "{"+ref+"}", "This timer clashes with another one")
	post("timer.set_enabled", "{"+ref+`,"enabled":false}`, "Not needed this week")

	rec := e.call(t, e.caller(e.app.User, true), "recordings.search", "").Rows[0].(map[string]any)["path"].(string)
	post("recordings.trash", fmt.Sprintf(`{"paths":[%q]}`, rec), "Watched twice, not needed any more")

	owner, err := e.store.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []store.Proposal{
		{Capability: "recordings.mark_ads", Input: fmt.Sprintf(`{"path":%q,"blocks":[{"start":600,"end":780}]}`, rec), Reason: "Ad breaks after 10 minutes"},
		{Capability: "rule", Input: inboxRuleJSON, Reason: "So you do not have to look"},
	} {
		p.TokenID, p.UserID, p.Origin = tokenID, owner.ID, "t-mcp"
		made, err := e.store.CreateProposal(ctx, p, 7*24*time.Hour, 20)
		if err != nil {
			t.Fatal(err)
		}
		ids[p.Capability] = made.ID
	}
	ids["rule-origin"] = seedRuleProposal(t, e)
	return ids
}

// seedRuleProposal leaves one proposal made by a rule at the propose stage,
// from a real event, so the Inbox shows "from <rule name>" and its filter.
func seedRuleProposal(t *testing.T, e *env) int64 {
	t.Helper()
	ctx := context.Background()
	begin := time.Now().Add(52 * time.Hour).Truncate(time.Minute)
	body := fmt.Sprintf(`{"name":"Never miss the news","trigger":{"event":"recording.finished"},
	  "actions":[{"plan":"timer.create","input":{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","serviceName":"Das Erste HD","name":"Tagesschau","begin":%d,"end":%d}}],
	  "stage":"propose","limits":{"perDay":3,"maxChanges":1}}`, begin.Unix(), begin.Add(15*time.Minute).Unix())
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", body, nil, 201, &c)
	origin := fmt.Sprintf("rule:%d", c.Rule.ID)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Film", "serviceName": "ZDF"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		list, err := e.store.Proposals(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			if p.Origin == origin {
				return p.ID
			}
		}
	}
	t.Fatal("the rule left no proposal")
	return 0
}

// seedRuleRuns creates a rule at the run stage (through the real envelope
// confirmation) and gives it three runs: one the engine really ran, one that
// failed and one that was held at the daily limit. It returns the rule's id.
func seedRuleRuns(t *testing.T, e *env) int64 {
	t.Helper()
	ctx := context.Background()
	begin := time.Now().Add(30 * time.Hour).Truncate(time.Minute)
	body := fmt.Sprintf(`{"name":"Record the evening film","trigger":{"event":"recording.finished"},
	  "actions":[{"plan":"timer.create","input":{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","serviceName":"Das Erste HD","name":"Evening film","begin":%d,"end":%d}}],
	  "stage":"propose","limits":{"perDay":2,"maxChanges":1}}`, begin.Unix(), begin.Add(time.Hour).Unix())
	var c ruleResp
	e.json(t, "POST", "/api/v1/rules", body, nil, 201, &c)
	id := itoa(c.Rule.ID)
	var v envelopeView
	e.json(t, "GET", "/api/v1/rules/"+id+"/envelope", "", nil, 200, &v)
	if len(v.Issues) != 0 || v.Hash == "" {
		t.Fatalf("envelope: %+v", v)
	}
	e.json(t, "POST", "/api/v1/rules/"+id+"/confirm-run", `{"hash":"`+v.Hash+`"}`, nil, 200, nil)
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"automation.runEnabled":true}}`, nil, 200, nil)

	// An event the engine really handles: the timer is made on its own.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Film", "serviceName": "ZDF"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if runs, _ := e.store.RuleRuns(ctx, c.Rule.ID, 5); len(runs) > 0 && runs[0].Result != rules.ResultPending {
			break
		}
	}
	// The other two results, as the engine writes them.
	for _, r := range []store.RuleRun{
		{RuleID: c.Rule.ID, EventKey: "n9001", Result: rules.ResultFailed, Detail: "action 1 (timer.create) was not applied: the timer overlaps another one"},
		{RuleID: c.Rule.ID, EventKey: "n9002", Result: rules.ResultHeld, Detail: "held: at most 2 runs a day"},
	} {
		if _, err := e.store.AddRuleRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	return c.Rule.ID
}

// Every proposal of the fixture lists and opens: the plan capabilities give
// a plan with rows, the rule gives a review with its dry run, and the one
// that cannot be planned says so as a problem instead of failing.
func TestQAFixture_InboxHasEveryCapability(t *testing.T) {
	e := newEnv(t)
	ids := seedInbox(t, e)

	var list struct {
		Proposals []struct {
			ID         int64
			Capability string
			Origin     string
			Reason     string
			CreatedAt  string
			ExpiresAt  string
		}
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	got := map[string]bool{}
	for _, p := range list.Proposals {
		got[p.Capability] = true
		if p.Origin == "" || p.Reason == "" || p.CreatedAt == "" || p.ExpiresAt == "" {
			t.Errorf("proposal %+v", p)
		}
	}
	for _, c := range inboxCapabilities {
		if !got[c] {
			t.Errorf("no %s proposal in the Inbox", c)
		}
	}

	var fromRule bool
	for _, p := range list.Proposals {
		fromRule = fromRule || strings.HasPrefix(p.Origin, "rule:")
	}
	if !fromRule {
		t.Error("no proposal made by a rule")
	}

	for _, c := range inboxCapabilities {
		var rev struct {
			Plan *struct {
				Changes []struct {
					Type   string
					Before any
					After  any
				}
			}
			Rule    json.RawMessage
			DryRun  json.RawMessage
			Problem *struct{ Code string }
		}
		e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", ids[c]), "", nil, 200, &rev)
		switch c {
		case "recordings.mark_ads":
			if rev.Problem == nil || rev.Plan != nil {
				t.Errorf("%s: want a problem, got %+v", c, rev)
			}
		case "rule":
			if len(rev.Rule) == 0 || len(rev.DryRun) == 0 || rev.Problem != nil {
				t.Errorf("rule review: %+v", rev)
			}
		default:
			if rev.Plan == nil || len(rev.Plan.Changes) == 0 || rev.Problem != nil {
				t.Errorf("%s: %+v", c, rev)
			}
		}
	}
}

// The rule's three runs read back with their results, newest first.
func TestQAFixture_RuleRunHistory(t *testing.T) {
	e := newEnv(t)
	id := seedRuleRuns(t, e)

	var got struct {
		Runs []struct {
			Result string
			Detail string
		}
	}
	e.json(t, "GET", fmt.Sprintf("/api/v1/rules/%d/runs", id), "", nil, 200, &got)
	var results []string
	for _, r := range got.Runs {
		results = append(results, r.Result)
	}
	want := []string{rules.ResultHeld, rules.ResultFailed, rules.ResultRan}
	if strings.Join(results, ",") != strings.Join(want, ",") {
		t.Fatalf("results = %v, want %v", results, want)
	}
}

// TestQAFixtureServe serves the seeded fixture until interrupted. Skipped
// unless DREAMHUB_QA_SERVE is set.
func TestQAFixtureServe(t *testing.T) {
	if os.Getenv("DREAMHUB_QA_SERVE") == "" {
		t.Skip("set DREAMHUB_QA_SERVE=1 to serve the seeded fixture")
	}
	e := newEnv(t)
	seedInbox(t, e)
	seedRuleRuns(t, e)
	fmt.Println("QA_FIXTURE_URL " + e.srv.URL)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
