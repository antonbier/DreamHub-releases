package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// X10 (security review of declarative extensions): checks that belong to the
// whole app rather than to one package.

type planShape struct {
	Plan struct {
		Action   string          `json:"action"`
		Summary  string          `json:"summary"`
		Changes  json.RawMessage `json:"changes"`
		Warnings json.RawMessage `json:"warnings"`
	} `json:"plan"`
}

// The same manifest must ask a person to confirm the same thing whether it
// arrived through the REST form or through an assistant's proposal.
func TestX10_RESTAndAssistantPlansAreIdentical(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	const base = "/api/v1/declarative-extensions"

	var viaREST planShape
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &viaREST)

	toolCall(t, e, secret, "extension_propose", withReason(plugManifest, "x"))
	var props struct {
		Proposals []struct{ ID int64 }
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &props)
	if len(props.Proposals) != 1 {
		t.Fatalf("proposals: %+v", props)
	}
	var viaProposal planShape
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", props.Proposals[0].ID), "", nil, 200, &viaProposal)

	a, b := viaREST.Plan, viaProposal.Plan
	if a.Action == "" || a.Action != b.Action || a.Summary != b.Summary ||
		string(a.Changes) != string(b.Changes) || string(a.Warnings) != string(b.Warnings) {
		t.Fatalf("plans differ:\nREST     %+v\nproposal %+v", a, b)
	}
}

// An action an assistant proposes for a person to press is a plan like any
// other; nothing an extension declares is an event that could feed itself:
// the notice an action publishes is no catalog event, so no rule can trigger
// on it and no rule loop can run through the notify step.
func TestX10_ExtensionNoticeIsNoCatalogEvent(t *testing.T) {
	e := newEnv(t)
	var caps struct {
		Capabilities []struct{ ID, Kind string } `json:"capabilities"`
	}
	e.json(t, "GET", "/api/v1/capabilities", "", nil, 200, &caps)
	events := 0
	for _, c := range caps.Capabilities {
		if c.Kind == "event" {
			events++
		}
		if c.Kind == "event" && (strings.Contains(c.ID, "notice") || strings.HasPrefix(c.ID, "extension.")) {
			t.Errorf("event %s could let a notify step trigger rules", c.ID)
		}
	}
	if events == 0 {
		t.Fatal("the catalog listed no events at all: the check saw nothing")
	}
}

// The webhook route is the only one outside the login. A token of any kind,
// or a stolen session cookie without the CSRF header, adds nothing to the
// secret, and the answer to a bad one is the same for everybody.
func TestX10_HookAnswersTheSameToEveryoneWithoutTheSecret(t *testing.T) {
	e, _ := hookEnv(t)
	var first string
	for i, cfg := range []func(*http.Request){nil, bearer("dh_not_a_token"), func(r *http.Request) { r.Header.Set("Origin", "http://"+r.Host) }} {
		var more []func(*http.Request)
		if cfg != nil {
			more = append(more, cfg)
		}
		resp, body := hook(t, e, "/api/v1/hooks/door-bell/wrong", `{"who":"x"}`, more...)
		got := fmt.Sprint(resp.StatusCode, " ", msg(body))
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("variant %d: %s", i, got)
		}
		if i == 0 {
			first = got
		} else if got != first {
			t.Errorf("variant %d answers differently: %q vs %q", i, got, first)
		}
	}
}

// The dry-run tool says what it does: GET requests that a device might act
// on. The description is what a model reads before it decides to call it.
func TestX10_DryRunToolDescriptionIsHonest(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.dry_run"]`)
	r := mcpCall(t, e, secret, "tools/list", "")
	var l struct {
		Tools []struct{ Name, Description string }
	}
	json.Unmarshal(r.Result, &l)
	for _, tl := range l.Tools {
		if tl.Name == "extension_dry_run" {
			if !strings.Contains(tl.Description, "GET") || !strings.Contains(tl.Description, "changes state") {
				t.Errorf("the tool should warn that a GET may act on a device: %q", tl.Description)
			}
			return
		}
	}
	t.Fatal("extension_dry_run not offered")
}
