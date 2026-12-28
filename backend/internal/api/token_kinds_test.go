package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// newKindToken creates a token of the given kind and returns its secret.
// kindTokenSeq makes every test token's name its own (names are unique per profile).
var kindTokenSeq atomic.Int64

func newKindToken(t *testing.T, e *env, kind string, extra string) (secret string, id int64) {
	t.Helper()
	create := func(name string) (*http.Response, []byte) {
		return e.do(t, "POST", "/api/v1/tokens", fmt.Sprintf(`{"name":%q,"kind":%q%s}`, name, kind, extra), nil)
	}
	// The plain name first (tests look for it); a second token of the kind gets a number.
	resp, b := create("t-" + kind)
	if resp.StatusCode == http.StatusConflict {
		resp, b = create(fmt.Sprintf("t-%s-%d", kind, kindTokenSeq.Add(1)))
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("creating a %s token: %d %s", kind, resp.StatusCode, b)
	}
	var c struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
		Kind  string `json:"kind"`
	}
	json.Unmarshal(b, &c)
	if c.Kind != kind {
		t.Fatalf("kind = %q, want %q", c.Kind, kind)
	}
	return c.Token, c.ID
}

func bearer(secret string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
}

func errorCode(b []byte) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	json.Unmarshal(b, &body)
	return body.Error.Code
}

// Every mutating route — plan apply first among them — refuses tokens of
// kind mcp and agent; the api kind gets through to the handler.
func TestTokenKinds_AssistantTokensCannotChangeAnything(t *testing.T) {
	e := newEnv(t)
	for _, kind := range []string{"mcp", "agent"} {
		secret, _ := newKindToken(t, e, kind, "")
		checked := 0
		for _, r := range e.routes {
			method, path, ok := strings.Cut(r.Pattern, " ")
			if !ok || method == "GET" || method == "HEAD" {
				continue
			}
			path = strings.NewReplacer("{id}", "1", "{name}", "x", "{key}", "x").Replace(path)
			if i := strings.Index(path, "{"); i >= 0 {
				path = path[:i] + "x" + path[strings.Index(path, "}")+1:]
			}
			if r.Pattern == "POST /api/v1/proposals" || strings.HasSuffix(r.Pattern, "/withdraw") {
				continue // the one thing assistants may write (proposals_test.go)
			}
			resp, b := e.do(t, method, path, `{}`, bearer(secret))
			want := "token_read_only"
			if strings.HasSuffix(path, "/apply") {
				want = "token_cannot_apply"
			}
			if resp.StatusCode != http.StatusForbidden || errorCode(b) != want {
				t.Errorf("%s token, %s: got %d %q, want 403 %q", kind, r.Pattern, resp.StatusCode, errorCode(b), want)
			}
			checked++
		}
		if checked < 20 {
			t.Fatalf("only %d mutating routes walked; the route list looks wrong", checked)
		}
		sawApply := false
		for _, r := range e.routes {
			if r.Pattern == "POST /api/v1/plans/{id}/apply" {
				sawApply = true
			}
		}
		if !sawApply {
			t.Fatal("the apply route is missing from the route list")
		}
	}
}

func TestTokenKinds_APITokenStillApplies(t *testing.T) {
	e := newEnv(t)
	secret, _ := newKindToken(t, e, "api", "")
	resp, b := e.do(t, "POST", "/api/v1/plans/nope/apply", "", bearer(secret))
	if resp.StatusCode != http.StatusNotFound || errorCode(b) != "plan_not_found" {
		t.Errorf("api token apply: got %d %s, want the handler's 404 plan_not_found", resp.StatusCode, b)
	}
}

func TestTokenKinds_AssistantTokensCanRead(t *testing.T) {
	e := newEnv(t)
	secret, _ := newKindToken(t, e, "mcp", "")
	resp, _ := e.do(t, "GET", "/api/v1/whoami", "", bearer(secret))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("an mcp token must be able to read, got %d", resp.StatusCode)
	}
}

func TestTokenKinds_CreateValidates(t *testing.T) {
	e := newEnv(t)
	for name, body := range map[string]string{
		"unknown kind":       `{"name":"x","kind":"root"}`,
		"unknown capability": `{"name":"x","kind":"mcp","allowed":["no.such.thing"]}`,
		"api with a list":    `{"name":"x","kind":"api","allowed":["disk.free"]}`,
	} {
		resp, b := e.do(t, "POST", "/api/v1/tokens", body, nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: got %d %s, want 400", name, resp.StatusCode, b)
		}
	}
}

func TestTokenKinds_AllowListDefaultsAndEdit(t *testing.T) {
	e := newEnv(t)
	_, id := newKindToken(t, e, "mcp", "")
	list := func() (allowed []string) {
		_, b := e.do(t, "GET", "/api/v1/tokens", "", nil)
		var l struct {
			Tokens []struct {
				ID      int64    `json:"id"`
				Kind    string   `json:"kind"`
				Allowed []string `json:"allowed"`
			} `json:"tokens"`
		}
		json.Unmarshal(b, &l)
		for _, tk := range l.Tokens {
			if tk.ID == id {
				return tk.Allowed
			}
		}
		t.Fatal("token not listed")
		return nil
	}
	def := list()
	has := func(l []string, id string) bool {
		for _, x := range l {
			if x == id {
				return true
			}
		}
		return false
	}
	if !has(def, "disk.free") || !has(def, "timer.create") {
		t.Errorf("default allow-list lacks plain capabilities: %v", def)
	}
	if has(def, "recordings.continue") || has(def, "settings.read") {
		t.Errorf("default allow-list must leave out sensitive capabilities: %v", def)
	}

	path := "/api/v1/tokens/" + strconv.FormatInt(id, 10)
	resp, b := e.do(t, "PATCH", path, `{"allowed":["disk.free","recordings.continue"]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d %s", resp.StatusCode, b)
	}
	if got := list(); len(got) != 2 || !has(got, "recordings.continue") {
		t.Errorf("allow-list after edit: %v", got)
	}
	resp, _ = e.do(t, "PATCH", path, `{"allowed":["nope"]}`, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown id in patch: %d", resp.StatusCode)
	}

	apiSecret, apiID := newKindToken(t, e, "api", "")
	_ = apiSecret
	resp, _ = e.do(t, "PATCH", "/api/v1/tokens/"+strconv.FormatInt(apiID, 10), `{"allowed":["disk.free"]}`, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an api token has no allow-list: %d", resp.StatusCode)
	}
	resp, _ = e.do(t, "PATCH", "/api/v1/tokens/9999", `{"allowed":[]}`, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown token: %d", resp.StatusCode)
	}
}

func TestTokenKinds_LastUsedIsRecorded(t *testing.T) {
	e := newEnv(t)
	secret, id := newKindToken(t, e, "mcp", "")
	e.do(t, "GET", "/api/v1/whoami", "", bearer(secret))
	_, b := e.do(t, "GET", "/api/v1/tokens", "", nil)
	var l struct {
		Tokens []struct {
			ID         int64   `json:"id"`
			LastUsedAt *string `json:"lastUsedAt"`
		} `json:"tokens"`
	}
	json.Unmarshal(b, &l)
	for _, tk := range l.Tokens {
		if tk.ID == id && tk.LastUsedAt == nil {
			t.Error("lastUsedAt must be set after a use")
		}
	}
}

func TestCapabilityCatalog_Listed(t *testing.T) {
	e := newEnv(t)
	var out struct {
		Capabilities []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Sensitive bool   `json:"sensitive"`
		} `json:"capabilities"`
	}
	e.json(t, "GET", "/api/v1/capabilities", "", nil, 200, &out)
	seen := map[string]bool{}
	for _, c := range out.Capabilities {
		seen[c.ID] = true
		if c.Kind == "" {
			t.Errorf("%s has no kind", c.ID)
		}
	}
	for _, id := range []string{"timers.next", "timer.create", "recording.finished"} {
		if !seen[id] {
			t.Errorf("catalog lacks %s", id)
		}
	}
}

// The allow-list is the boundary of what a leaked assistant token can read:
// besides /mcp it may use only the few REST routes below. Every other GET
// route — settings, recordings, tokens, logs, the terminal — refuses it.
func TestTokenKinds_AssistantTokensStayOutOfTheRestAPI(t *testing.T) {
	e := newEnv(t)
	allowed := map[string]bool{"GET /api/v1/whoami": true, "GET /api/v1/capabilities": true, "GET /api/v1/proposals": true}
	for _, kind := range []string{"mcp", "agent"} {
		secret, _ := newKindToken(t, e, kind, `,"allowed":["disk.free"]`)
		checked := 0
		for _, r := range e.routes {
			method, path, ok := strings.Cut(r.Pattern, " ")
			if !ok || method != "GET" {
				continue
			}
			path = strings.NewReplacer("{id}", "1", "{name}", "x", "{key}", "x").Replace(path)
			if i := strings.Index(path, "{"); i >= 0 {
				path = path[:i] + "x" + path[strings.Index(path, "}")+1:]
			}
			resp, b := e.do(t, method, path, "", bearer(secret))
			if allowed[r.Pattern] {
				if resp.StatusCode == http.StatusForbidden {
					t.Errorf("%s token, %s must stay open: %d %s", kind, r.Pattern, resp.StatusCode, b)
				}
				continue
			}
			if resp.StatusCode != http.StatusForbidden || errorCode(b) != "token_not_for_rest" {
				t.Errorf("%s token, %s: got %d %q, want 403 token_not_for_rest", kind, r.Pattern, resp.StatusCode, errorCode(b))
			}
			checked++
		}
		if checked < 30 {
			t.Fatalf("only %d GET routes walked", checked)
		}
	}
	// The api kind is unchanged.
	secret, _ := newKindToken(t, e, "api", "")
	if resp, _ := e.do(t, "GET", "/api/v1/timers", "", bearer(secret)); resp.StatusCode == http.StatusForbidden {
		t.Error("an api token must keep REST access")
	}
}

// Routes behind the door but before the profile check must not hand an
// assistant token a profile session.
func TestTokenKinds_AssistantTokensCannotStartAProfileSession(t *testing.T) {
	e := newEnv(t)
	for _, kind := range []string{"mcp", "agent"} {
		secret, _ := newKindToken(t, e, kind, "")
		for _, rt := range []struct{ method, path string }{
			{"GET", "/api/v1/profiles"}, {"POST", "/api/v1/profiles/1/session"}, {"DELETE", "/api/v1/profiles/session"},
		} {
			resp, b := e.do(t, rt.method, rt.path, `{}`, bearer(secret))
			if resp.StatusCode != http.StatusForbidden || errorCode(b) != "token_not_for_rest" {
				t.Errorf("%s token, %s %s: %d %s", kind, rt.method, rt.path, resp.StatusCode, b)
			}
		}
	}
	secret, _ := newKindToken(t, e, "api", "")
	if resp, _ := e.do(t, "GET", "/api/v1/profiles", "", bearer(secret)); resp.StatusCode != http.StatusOK {
		t.Errorf("an api token keeps the picker: %d", resp.StatusCode)
	}
}

// A toggled allow-list must survive a reload and a use of the token (which
// refreshes "last used"), for both assistant token kinds.
func TestTokenKinds_EditedAllowListPersists(t *testing.T) {
	for _, kind := range []string{"mcp", "agent"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			secret, id := newKindToken(t, e, kind, "")
			want := []string{"disk.free", "recordings.continue"}
			path := "/api/v1/tokens/" + strconv.FormatInt(id, 10)
			if resp, b := e.do(t, "PATCH", path, `{"allowed":["disk.free","recordings.continue"]}`, nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("patch: %d %s", resp.StatusCode, b)
			}
			check := func(when string) {
				t.Helper()
				_, b := e.do(t, "GET", "/api/v1/tokens", "", nil)
				var l struct {
					Tokens []struct {
						ID      int64    `json:"id"`
						Allowed []string `json:"allowed"`
					} `json:"tokens"`
				}
				json.Unmarshal(b, &l)
				for _, tk := range l.Tokens {
					if tk.ID == id {
						if strings.Join(tk.Allowed, ",") != strings.Join(want, ",") {
							t.Errorf("%s: allowed = %v, want %v", when, tk.Allowed, want)
						}
						return
					}
				}
				t.Fatalf("%s: token not listed", when)
			}
			check("after patch")
			e.do(t, "GET", "/api/v1/whoami", "", bearer(secret))
			check("after the token was used")
			// A notify-only patch must not touch the allow-list.
			e.do(t, "PATCH", path, `{"notifyProposals":true}`, nil)
			check("after a notify patch")
			// An empty list is a valid choice and must stay empty, not become the default.
			want = []string{}
			e.do(t, "PATCH", path, `{"allowed":[]}`, nil)
			check("after clearing")
		})
	}
}

// An api token has no inbox notification; the refusal names the field the
// caller sent, not the allow-list it never mentioned.
func TestTokens_NotifyOnAnAPITokenNamesItsOwnField(t *testing.T) {
	e := newEnv(t)
	_, id := newKindToken(t, e, "api", "")
	resp, b := e.do(t, "PATCH", "/api/v1/tokens/"+strconv.FormatInt(id, 10), `{"notifyProposals":true}`, nil)
	if resp.StatusCode != http.StatusBadRequest || errorCode(b) != "validation_failed" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if !strings.Contains(string(b), `"notifyProposals"`) || strings.Contains(string(b), `"allowed"`) {
		t.Fatalf("wrong field named: %s", b)
	}
}

func TestTokens_SameNameIsRefused(t *testing.T) {
	e := newEnv(t)
	newKindToken(t, e, "mcp", "")
	resp, b := e.do(t, "POST", "/api/v1/tokens", `{"name":"T-MCP","kind":"mcp"}`, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "token_name_taken") {
		t.Fatalf("a second connection of the same name: %d %s", resp.StatusCode, b)
	}
}
