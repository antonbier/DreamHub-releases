package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
)

type proposalBody struct {
	Proposal struct {
		ID         int64  `json:"id"`
		Origin     string `json:"origin"`
		Capability string `json:"capability"`
	} `json:"proposal"`
	Preview *struct {
		ID string `json:"id"`
	} `json:"preview"`
	Plan *struct {
		ID string `json:"id"`
	} `json:"plan"`
	Problem *struct {
		Code string `json:"code"`
	} `json:"problem"`
}

func timerProposal(name string, hours int) string {
	begin := time.Now().Add(time.Duration(hours) * time.Hour).Unix()
	return fmt.Sprintf(`{"capability":"timer.create","reason":"You liked the series","input":{"serviceReference":"1:0:19:283D:3FB:1:C00000:0:0:0:","serviceName":"Das Erste HD","name":%q,"begin":%d,"end":%d}}`, name, begin, begin+1800)
}

func timerNames(t *testing.T, e *env) string {
	t.Helper()
	_, b := e.do(t, "GET", "/api/v1/timers", "", nil)
	return string(b)
}

// An mcp token proposes a timer; the proposal is listed, opens as a fresh
// plan for a person, applies only through the person's apply, and the change
// log carries where it came from. The token itself can do none of that.
func TestProposals_FromTokenToAppliedPlan(t *testing.T) {
	e := newEnv(t)
	secret, _ := newKindToken(t, e, "mcp", "")

	var made proposalBody
	e.json(t, "POST", "/api/v1/proposals", timerProposal("Proposed film", 4), bearer(secret), 201, &made)
	if made.Proposal.ID == 0 || made.Proposal.Origin != "t-mcp" || made.Preview == nil || made.Preview.ID == "" {
		t.Fatalf("created: %+v", made)
	}

	// The assistant sees its own proposal and can withdraw but not open.
	var mine struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", bearer(secret), 200, &mine)
	if len(mine.Proposals) != 1 {
		t.Fatalf("token list: %+v", mine)
	}
	id := fmt.Sprint(made.Proposal.ID)
	for _, call := range []struct{ method, path string }{
		{"POST", "/api/v1/proposals/" + id + "/open"}, {"DELETE", "/api/v1/proposals/" + id},
		{"POST", "/api/v1/plans/" + made.Preview.ID + "/apply"},
	} {
		resp, b := e.do(t, call.method, call.path, "", bearer(secret))
		if resp.StatusCode != http.StatusForbidden || !strings.HasPrefix(errorCode(b), "token_") {
			t.Errorf("%s %s with the token: %d %s", call.method, call.path, resp.StatusCode, b)
		}
	}

	// A person sees it, opens it (fresh plan) and applies that plan.
	var list struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 1 {
		t.Fatalf("person list: %+v", list)
	}
	var rev proposalBody
	e.json(t, "POST", "/api/v1/proposals/"+id+"/open", "", nil, 200, &rev)
	if rev.Plan == nil || rev.Plan.ID == "" || rev.Plan.ID == made.Preview.ID || rev.Problem != nil {
		t.Fatalf("open: %+v", rev)
	}
	if strings.Contains(timerNames(t, e), "Proposed film") {
		t.Fatal("opening applied something")
	}
	e.json(t, "POST", "/api/v1/plans/"+rev.Plan.ID+"/apply", "", nil, 200, nil)
	if !strings.Contains(timerNames(t, e), "Proposed film") {
		t.Fatal("the applied proposal made no timer")
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 0 {
		t.Errorf("an applied proposal stays: %+v", list)
	}
	_, log := e.do(t, "GET", "/api/v1/changes", "", nil)
	for _, want := range []string{"proposal.create", "proposal.apply", "proposal:" + id, "t-mcp"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("change log lacks %q: %s", want, log)
		}
	}
}

func TestProposals_Rules(t *testing.T) {
	e := newEnv(t)
	e.app.Capabilities.Guard.Limits = capability.TokenLimits{Burst: 100, PerMinute: 1000} // the rate limit is not under test here
	secret, tokenID := newKindToken(t, e, "mcp", "")
	other, _ := newKindToken(t, e, "agent", "")

	// Input is checked when proposing; read capabilities cannot be proposed.
	for name, body := range map[string]string{
		"bad input":  `{"capability":"timer.create","input":{"name":"x"}}`,
		"read cap":   `{"capability":"timers.list","input":{}}`,
		"unknown":    `{"capability":"no.such","input":{}}`,
		"long why":   strings.Replace(timerProposal("x", 5), "You liked the series", strings.Repeat("a", 501), 1),
		"no capable": `{}`,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/proposals", body, bearer(secret)); resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
	// A person's session is not a token.
	if resp, b := e.do(t, "POST", "/api/v1/proposals", timerProposal("x", 5), nil); resp.StatusCode != 403 || errorCode(b) != "proposal_needs_token" {
		t.Errorf("person proposing: %d %s", resp.StatusCode, b)
	}
	// A token whose list lacks the capability cannot propose it.
	narrow, _ := newKindToken(t, e, "mcp", `,"allowed":["timers.list"]`)
	if resp, b := e.do(t, "POST", "/api/v1/proposals", timerProposal("x", 5), bearer(narrow)); resp.StatusCode != 403 || errorCode(b) != "forbidden" {
		t.Errorf("not allowed: %d %s", resp.StatusCode, b)
	}

	// Cap per token.
	var first proposalBody
	for i := 0; i < 20; i++ {
		var p proposalBody
		e.json(t, "POST", "/api/v1/proposals", timerProposal(fmt.Sprintf("Film %d", i), 5+i), bearer(secret), 201, &p)
		if i == 0 {
			first = p
		}
	}
	if resp, b := e.do(t, "POST", "/api/v1/proposals", timerProposal("one too many", 40), bearer(secret)); resp.StatusCode != 429 || errorCode(b) != "too_many_proposals" {
		t.Errorf("21st proposal: %d %s", resp.StatusCode, b)
	}

	// Another token cannot withdraw it (404); its own token can.
	id := fmt.Sprint(first.Proposal.ID)
	if resp, _ := e.do(t, "POST", "/api/v1/proposals/"+id+"/withdraw", "", bearer(other)); resp.StatusCode != 404 {
		t.Errorf("other token withdraw: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/proposals/"+id+"/withdraw", "", bearer(secret)); resp.StatusCode != 204 {
		t.Errorf("own withdraw: %d", resp.StatusCode)
	}

	// Revoking the token takes its proposals with it.
	e.json(t, "DELETE", fmt.Sprintf("/api/v1/tokens/%d", tokenID), "", nil, 204, nil)
	var list struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if len(list.Proposals) != 0 {
		t.Errorf("proposals of a revoked token remain: %d", len(list.Proposals))
	}
}

// A proposal whose saved call no longer fits says so when opened, instead of
// failing or applying something stale.
func TestProposals_OpenReportsAStaleCall(t *testing.T) {
	e := newEnv(t)
	secret, _ := newKindToken(t, e, "mcp", "")
	admin := e.caller(e.app.User, true)
	first := e.call(t, admin, "timers.list", "").Rows[0].(map[string]any)
	ref := fmt.Sprintf(`{"serviceReference":%q,"begin":%d,"end":%d}`, first["serviceReference"], int64(first["begin"].(float64)), int64(first["end"].(float64)))
	var made proposalBody
	e.json(t, "POST", "/api/v1/proposals", `{"capability":"timer.delete","reason":"seen it","input":`+ref+`}`, bearer(secret), 201, &made)

	// The timer goes by other means in the meantime.
	del, err := e.app.Capabilities.Plan(context.Background(), admin, "timer.delete", []byte(ref))
	if err != nil {
		t.Fatal(err)
	}
	e.json(t, "POST", "/api/v1/plans/"+del.ID+"/apply", "", nil, 200, nil)

	var rev proposalBody
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", made.Proposal.ID), "", nil, 200, &rev)
	if rev.Plan != nil || rev.Problem == nil {
		t.Fatalf("open: %+v", rev)
	}
	e.json(t, "DELETE", fmt.Sprintf("/api/v1/proposals/%d", made.Proposal.ID), "", nil, 204, nil)
}

func tokenFrom(t *testing.T, body []byte) string {
	t.Helper()
	var c struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &c); err != nil || c.Token == "" {
		t.Fatalf("no token in %s", body)
	}
	return c.Token
}

// Only a profile with the capability's permission can open or discard, and a
// proposal touching recordings asks for the PIN.
func TestProposals_PermissionAndPin(t *testing.T) {
	e := newEnv(t)
	admin, viewer, _ := e.household(t)
	_, b := e.do(t, "POST", "/api/v1/tokens", `{"name":"helper","kind":"mcp"}`, withProfile(admin))
	secret := tokenFrom(t, b)

	path := e.call(t, e.caller(e.app.User, true), "recordings.search", "").Rows[0].(map[string]any)["path"].(string)
	var made proposalBody
	e.json(t, "POST", "/api/v1/proposals", fmt.Sprintf(`{"capability":"recordings.trash","reason":"duplicates","input":{"paths":[%q]}}`, path), bearer(secret), 201, &made)
	id := fmt.Sprint(made.Proposal.ID)

	// The viewer cannot see or settle it.
	var list struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", withProfile(viewer), 200, &list)
	if len(list.Proposals) != 0 {
		t.Errorf("the viewer sees %d proposals", len(list.Proposals))
	}
	for _, call := range []struct{ method, path string }{{"POST", "/api/v1/proposals/" + id + "/open"}, {"DELETE", "/api/v1/proposals/" + id}} {
		if resp, b := e.do(t, call.method, call.path, "", withProfile(viewer)); resp.StatusCode != 403 || errorCode(b) != "proposal_forbidden" {
			t.Errorf("viewer %s: %d %s", call.method, resp.StatusCode, b)
		}
	}

	// The admin needs the PIN for recordings.
	for body, want := range map[string]int{``: 403, `{"pin":"0000"}`: 403, `{"pin":"1234"}`: 200} {
		if resp, b := e.do(t, "POST", "/api/v1/proposals/"+id+"/open", body, withProfile(admin)); resp.StatusCode != want {
			t.Errorf("open with %q: %d %s", body, resp.StatusCode, b)
		}
	}
	e.json(t, "DELETE", "/api/v1/proposals/"+id, "", withProfile(admin), 204, nil)
}

func TestProposals_NotificationIsOptIn(t *testing.T) {
	e := newEnv(t)
	secret, tokenID := newKindToken(t, e, "mcp", "")
	count := func() int {
		_, b := e.do(t, "GET", "/api/v1/notifications", "", nil)
		return strings.Count(string(b), "proposal.new")
	}
	e.json(t, "POST", "/api/v1/proposals", timerProposal("Quiet", 4), bearer(secret), 201, nil)
	if count() != 0 {
		t.Fatal("a notification without the switch")
	}
	e.json(t, "PATCH", fmt.Sprintf("/api/v1/tokens/%d", tokenID), `{"notifyProposals":true}`, nil, 200, nil)
	e.json(t, "POST", "/api/v1/proposals", timerProposal("Loud", 5), bearer(secret), 201, nil)
	if count() != 1 {
		t.Fatalf("notifications = %d, want 1", count())
	}
}

// A token that calls too fast is answered 429 with Retry-After, and the call
// log lists every call by the token — without what was asked or answered.
func TestTokenCalls_LimitedAndLoggedWithoutContent(t *testing.T) {
	e := newEnv(t)
	secret, id := newKindToken(t, e, "mcp", "")
	other, _ := newKindToken(t, e, "agent", "")
	_ = other

	limited := 0
	for i := 0; i < 14; i++ {
		resp, b := e.do(t, "POST", "/api/v1/proposals", timerProposal(fmt.Sprintf("Secret title %d", i), 4+i), bearer(secret))
		if resp.StatusCode == http.StatusTooManyRequests {
			if resp.Header.Get("Retry-After") == "" {
				t.Fatalf("429 without Retry-After: %s", b)
			}
			if errorCode(b) != "rate_limited" && errorCode(b) != "too_many_proposals" {
				t.Fatalf("429 code: %s", b)
			}
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("the burst limit never answered 429")
	}

	var log struct {
		Calls []struct {
			TokenID    int64  `json:"tokenId"`
			TokenName  string `json:"tokenName"`
			Capability string `json:"capability"`
			Kind       string `json:"kind"`
			Result     string `json:"result"`
		} `json:"calls"`
	}
	e.json(t, "GET", fmt.Sprintf("/api/v1/changes/calls?token=%d", id), "", nil, 200, &log)
	if len(log.Calls) == 0 {
		t.Fatal("no calls logged")
	}
	sawLimited := false
	for _, c := range log.Calls {
		if c.TokenID != id || c.Capability != "timer.create" || c.Kind != "plan" {
			t.Errorf("entry: %+v", c)
		}
		sawLimited = sawLimited || c.Result == "limited"
	}
	if !sawLimited {
		t.Errorf("no limited call in the log: %+v", log.Calls)
	}
	_, raw := e.do(t, "GET", "/api/v1/changes/calls", "", nil)
	if strings.Contains(string(raw), "Secret title") || strings.Contains(string(raw), "serviceReference") {
		t.Errorf("the call log holds content: %s", raw)
	}
	if resp, _ := e.do(t, "GET", "/api/v1/changes/calls?token=x", "", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad token filter: %d", resp.StatusCode)
	}
}
