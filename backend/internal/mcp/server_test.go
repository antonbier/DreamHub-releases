package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.EnsureDefaultUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tokens := apitoken.NewService(st, nil)
	created, err := tokens.CreateKind(context.Background(), u, "client", apitoken.KindMCP, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Server{
		Enabled: func(context.Context) bool { return true },
		Tokens:  tokens, Users: st.User, Caps: capability.NewRegistry(),
		Resources: []Resource{{URI: "dreamhub://guide", Name: "guide", MimeType: "text/markdown", Text: "# Guide"}},
		Prompts: []Prompt{{
			Name: "week", Description: "Week ahead", Arguments: []PromptArgument{{Name: "who", Required: true}},
			Render: func(a map[string]string) ([]PromptMessage, error) {
				if a["who"] == "boom" {
					return nil, errors.New("bad who")
				}
				return []PromptMessage{{Role: "user", Content: Content{Type: "text", Text: "Plan for " + a["who"]}}}, nil
			},
		}},
	})
	return s, created.Secret
}

func post(t *testing.T, s *Server, secret, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var out map[string]json.RawMessage
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestResourcesAndPrompts(t *testing.T) {
	s, secret := testServer(t)

	_, out := post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`)
	if !strings.Contains(string(out["result"]), "dreamhub://guide") || strings.Contains(string(out["result"]), "# Guide") {
		t.Errorf("list must name the resource but not carry its text: %s", out["result"])
	}
	_, out = post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"dreamhub://guide"}}`)
	if !strings.Contains(string(out["result"]), "# Guide") {
		t.Errorf("read: %s", out)
	}
	_, out = post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"file:///etc/passwd"}}`)
	if out["error"] == nil {
		t.Errorf("an unknown uri must be an error: %s", out)
	}

	_, out = post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`)
	if !strings.Contains(string(out["result"]), `"week"`) {
		t.Errorf("prompts/list: %s", out)
	}
	_, out = post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"week","arguments":{"who":"me"}}}`)
	if !strings.Contains(string(out["result"]), "Plan for me") {
		t.Errorf("prompts/get: %s", out)
	}
	for _, params := range []string{`{"name":"week"}`, `{"name":"week","arguments":{"who":"boom"}}`, `{"name":"nope"}`, `{"name":"week","arguments":{"who":5}}`} {
		_, out = post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":`+params+`}`)
		if out["error"] == nil {
			t.Errorf("prompts/get %s should fail: %s", params, out)
		}
	}
}

// The cap on concurrent requests protects the small box.
func TestConcurrencyCap(t *testing.T) {
	s, secret := testServer(t)
	for i := 0; i < MaxConcurrent; i++ {
		s.sem <- struct{}{}
	}
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("over the cap: %d", w.Code)
	}
	<-s.sem
	if code, _ := post(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != 200 {
		t.Errorf("after a slot frees: %d", code)
	}
}
