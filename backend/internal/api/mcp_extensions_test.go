package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// X8: the extension tools of an assistant token. They validate, probe and
// propose; a person confirms. Manifest text is untrusted, a probe never sends
// a stored secret, and no tool changes the box.

func toolNames(t *testing.T, e *env, secret string) map[string]bool {
	t.Helper()
	r := mcpCall(t, e, secret, "tools/list", "")
	var l struct{ Tools []struct{ Name string } }
	json.Unmarshal(r.Result, &l)
	out := map[string]bool{}
	for _, x := range l.Tools {
		out[x.Name] = true
	}
	return out
}

func manifestArg(m string) string {
	b, _ := json.Marshal(map[string]string{"manifest": m})
	return string(b)
}

func withReason(m, reason string) string {
	b, _ := json.Marshal(map[string]string{"manifest": m, "reason": reason})
	return string(b)
}

func TestMCP_ExtensionToolsAndAllowList(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	def, _ := newKindToken(t, e, "mcp", "")
	names := toolNames(t, e, def)
	for _, n := range []string{"extension_list", "extension_describe", "extension_validate", "extension_propose"} {
		if !names[n] {
			t.Errorf("default token lacks %s", n)
		}
	}
	// A probe contacts devices: it is opt-in, never in the default list.
	if names["extension_dry_run"] {
		t.Error("extension_dry_run is in the default allow-list")
	}
	probe, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.dry_run"]`)
	if n := toolNames(t, e, probe); !n["extension_dry_run"] || n["extension_propose"] {
		t.Errorf("explicit allow-list: %v", n)
	}
	// The spec is a resource.
	r := mcpCall(t, e, def, "resources/read", `{"uri":"dreamhub://docs/extension-spec"}`)
	if r.Error != nil || !strings.Contains(string(r.Result), "sources") {
		t.Fatalf("extension-spec resource: %+v %s", r.Error, r.Result)
	}
}

func TestMCP_ExtensionValidateMarksManifestTextAndTouchesNothing(t *testing.T) {
	lan := &fakeLAN{}
	lan.install(t)
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")

	out := toolCall(t, e, secret, "extension_validate", manifestArg(plugManifest))
	if out.IsError {
		t.Fatalf("validate: %+v", out)
	}
	txt := out.Content[0].Text
	for _, want := range []string{`"valid":true`, `"untrusted":"Soundbar plug"`, `"untrusted":"plug.lan"`} {
		if !strings.Contains(txt, want) {
			t.Errorf("validate output lacks %s: %s", want, txt)
		}
	}
	if strings.Contains(txt, "X-Token") || strings.Contains(txt, "{secret:") {
		t.Errorf("header or secret reference in the summary: %s", txt)
	}
	bad := toolCall(t, e, secret, "extension_validate", manifestArg(`{"manifest":1,"id":"X"}`))
	if bad.IsError || !strings.Contains(bad.Content[0].Text, `"valid":false`) || !strings.Contains(bad.Content[0].Text, "issues") {
		t.Errorf("an invalid manifest should be listed, not fail: %+v", bad)
	}
	if got := lan.seen(); len(got) != 0 {
		t.Errorf("validate contacted a device: %v", got)
	}
}

func TestMCP_ExtensionProposeThenPersonConfirms(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	const base = "/api/v1/declarative-extensions"

	out := toolCall(t, e, secret, "extension_propose", withReason(plugManifest, "You asked for the plug"))
	if out.IsError {
		t.Fatalf("extension_propose: %+v", out)
	}
	if !strings.Contains(out.Content[0].Text, `"untrusted"`) || strings.Contains(out.Content[0].Text, "hunter2") {
		t.Errorf("preview should be wrapped as untrusted: %s", out.Content[0].Text)
	}
	var list struct{ Extensions []map[string]any }
	e.json(t, "GET", base, "", nil, 200, &list)
	if len(list.Extensions) != 0 {
		t.Fatalf("a proposal stored an extension: %+v", list)
	}
	var props struct {
		Proposals []struct {
			ID         int64
			Capability string
			Reason     string
		}
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &props)
	if len(props.Proposals) != 1 || props.Proposals[0].Capability != "extension.propose" {
		t.Fatalf("proposals: %+v", props)
	}
	var rev proposalBody
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", props.Proposals[0].ID), "", nil, 200, &rev)
	if rev.Plan == nil || rev.Problem != nil {
		t.Fatalf("open: %+v", rev)
	}
	e.json(t, "GET", base, "", nil, 200, &list)
	if len(list.Extensions) != 0 {
		t.Fatal("opening the proposal stored the extension")
	}
	e.json(t, "POST", "/api/v1/plans/"+rev.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "GET", base, "", nil, 200, &list)
	if len(list.Extensions) != 1 || list.Extensions[0]["id"] != "soundbar-plug" {
		t.Fatalf("after the person applied: %+v", list)
	}
	// The assistant sees it, without header values or secrets.
	l := toolCall(t, e, secret, "extension_list", `{}`)
	if !strings.Contains(l.Content[0].Text, `"untrusted":"soundbar-plug"`) {
		t.Errorf("extension_list: %s", l.Content[0].Text)
	}
	d := toolCall(t, e, secret, "extension_describe", `{"id":"soundbar-plug"}`)
	if d.IsError || strings.Contains(d.Content[0].Text, "X-Token") {
		t.Errorf("extension_describe: %+v", d)
	}
	if u := toolCall(t, e, secret, "extension_describe", `{"id":"nope"}`); !u.IsError {
		t.Errorf("unknown id: %+v", u)
	}
	// Proposing a change to the installed one shows what it widens.
	wider := strings.Replace(plugManifest, `"hosts":["plug.lan"]`, `"hosts":["plug.lan","other.lan"]`, 1)
	v := toolCall(t, e, secret, "extension_validate", manifestArg(wider))
	if !strings.Contains(v.Content[0].Text, `"installed":true`) || !strings.Contains(v.Content[0].Text, "other.lan") {
		t.Errorf("diff against the installed one: %s", v.Content[0].Text)
	}
}

func TestMCP_ExtensionDryRunUsesNoStoredSecretAndIsLimited(t *testing.T) {
	lan := &fakeLAN{}
	lan.install(t)
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.dry_run"]`)
	const base = "/api/v1/declarative-extensions"

	// A person installs the extension and enters the secret.
	var create planOut
	e.json(t, "POST", base+"/plan", manifestBody(plugManifest), nil, 200, &create)
	e.json(t, "POST", "/api/v1/plans/"+create.Plan.ID+"/apply", "", nil, 200, nil)
	var sec planOut
	e.json(t, "POST", base+"/soundbar-plug/secrets/token/plan", `{"value":"hunter2-secret"}`, nil, 200, &sec)
	e.json(t, "POST", "/api/v1/plans/"+sec.Plan.ID+"/apply", "", nil, 200, nil)
	before := len(lan.seen())

	// The assistant's probe of the same manifest must not use the stored one:
	// the source that needs it fails before any request is sent.
	out := toolCall(t, e, secret, "extension_dry_run", manifestArg(plugManifest))
	if out.IsError {
		t.Fatalf("dry_run: %+v", out)
	}
	if strings.Contains(out.Content[0].Text, `"reachable":true`) || len(lan.seen()) != before {
		t.Errorf("a stored secret was used by an assistant probe: %s (requests %v)", out.Content[0].Text, lan.seen())
	}
	// A manifest without a secret is read, and its values come back marked.
	const open = `{"manifest":1,"id":"open-plug","name":"Open plug","hosts":["plug.lan"],"sources":[{"id":"power","http":{"url":"http://plug.lan/status"},"every":30,"pick":{"watts":"$.apower"}}],"widgets":[{"type":"value","label":"Power","source":"power.watts"}]}`
	second := toolCall(t, e, secret, "extension_dry_run", manifestArg(open))
	// 15 s between probes per token.
	if !second.IsError || !strings.Contains(second.Content[0].Text, "rate_limited") {
		t.Fatalf("second probe straight away: %+v", second)
	}
}

func TestMCP_ExtensionDryRunReadsAndMarksValues(t *testing.T) {
	lan := &fakeLAN{}
	lan.install(t)
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.dry_run"]`)
	const open = `{"manifest":1,"id":"open-plug","name":"Open plug","hosts":["plug.lan"],"sources":[{"id":"power","http":{"url":"http://plug.lan/status"},"every":30,"pick":{"watts":"$.apower"}}],"widgets":[{"type":"value","label":"Power","source":"power.watts"}]}`
	out := toolCall(t, e, secret, "extension_dry_run", manifestArg(open))
	if out.IsError {
		t.Fatalf("dry_run: %+v", out)
	}
	txt := out.Content[0].Text
	if !strings.Contains(txt, `"reachable":true`) || !strings.Contains(txt, `"untrusted":"12.5"`) {
		t.Errorf("probe result: %s", txt)
	}
	if got := lan.seen(); len(got) != 1 || got[0] != "GET /status" {
		t.Errorf("requests: %v", got)
	}
}

// A capability source reads as the token's owner; a probe or proposal must
// not be a way around the token's allow-list.
func TestMCP_ExtensionCapabilitySourceNeedsTheAllowList(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	const reader = `{"manifest":1,"id":"disk-card","name":"Disk","hosts":[],"sources":[{"id":"d","capability":{"id":"disk.free"},"every":60,"pick":{"x":"$.rows[0].path"}}],"widgets":[{"type":"status","label":"Disk","source":"d.x"}]}`
	narrow, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.dry_run","extension.propose","extension.validate"]`)
	for _, tool := range []string{"extension_dry_run", "extension_propose"} {
		out := toolCall(t, e, narrow, tool, manifestArg(reader))
		if !out.IsError || !strings.Contains(out.Content[0].Text, "disk.free") {
			t.Errorf("%s with a source outside the allow-list: %+v", tool, out)
		}
	}
	v := toolCall(t, e, narrow, "extension_validate", manifestArg(reader))
	if v.IsError || !strings.Contains(v.Content[0].Text, "unallowed") {
		t.Errorf("validate should say what the token may not read: %+v", v)
	}
	var props struct{ Proposals []struct{ ID int64 } }
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &props)
	if len(props.Proposals) != 0 {
		t.Errorf("a refused proposal was saved: %+v", props)
	}
	wide, _ := newKindToken(t, e, "mcp", `,"allowed":["extension.propose","disk.free"]`)
	if out := toolCall(t, e, wide, "extension_propose", manifestArg(reader)); out.IsError {
		t.Errorf("allowed capability source: %+v", out)
	}
}

// A secret value in a manifest is refused, and an assistant cannot enter one:
// the only tools are the five above.
func TestMCP_ExtensionHasNoSecretOrApplyTool(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	for n := range toolNames(t, e, secret) {
		if strings.HasPrefix(n, "extension_") {
			switch n {
			case "extension_list", "extension_describe", "extension_validate", "extension_dry_run", "extension_propose":
			default:
				t.Errorf("unexpected extension tool %s", n)
			}
		}
	}
	lit := strings.Replace(plugManifest, `{secret:token}`, `hunter2-literal`, 1)
	out := toolCall(t, e, secret, "extension_propose", manifestArg(lit))
	if !out.IsError {
		t.Errorf("a literal credential in a header was accepted: %+v", out)
	}
}
