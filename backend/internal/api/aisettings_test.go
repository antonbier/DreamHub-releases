package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The AI settings tab's two routes (docs/archive/assistant/UX_PLAN.md, U1): the state
// of the provider setup with today's token use, and "Test connection".

type aiStatusBody struct {
	Provider    string `json:"provider"`
	Configured  bool   `json:"configured"`
	UsedToday   int64  `json:"usedToday"`
	DailyTokens int64  `json:"dailyTokens"`
}

type aiTestBody struct {
	OK   bool   `json:"ok"`
	Code string `json:"code"`
}

func TestAISettings_StatusFollowsTheChosenProvider(t *testing.T) {
	e := newEnv(t)
	var st aiStatusBody
	e.json(t, "GET", "/api/v1/ai/status", "", nil, 200, &st)
	if st.Provider != "openai" || st.Configured || st.UsedToday != 0 || st.DailyTokens != 200000 {
		t.Fatalf("fresh install: %+v", st)
	}
	// Only an OpenAI key, as an install from before U1: configured, no action.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.openai.apiKey":"sk-old"}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/ai/status", "", nil, 200, &st)
	if st.Provider != "openai" || !st.Configured {
		t.Fatalf("an OpenAI key alone is a working setup: %+v", st)
	}
	// Choosing Claude: the OpenAI key does not count for it.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.provider":"claude"}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/ai/status", "", nil, 200, &st)
	if st.Provider != "claude" || st.Configured {
		t.Fatalf("claude without its key: %+v", st)
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.claude.apiKey":"ak"}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/ai/status", "", nil, 200, &st)
	if !st.Configured {
		t.Fatalf("claude with its key: %+v", st)
	}
}

func TestAISettings_TestConnection(t *testing.T) {
	status, body := http.StatusOK, `{"choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":8,"completion_tokens":2}}`
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	e := newEnv(t)
	e.app.AIChat.HTTP = srv.Client()

	var res aiTestBody
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "not_configured" {
		t.Fatalf("nothing set up: %+v", res)
	}

	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.provider":"compatible","ai.chat.baseUrl":"`+srv.URL+`","ai.chat.model":"llama3","ai.openai.apiKey":"sk-secret-1"}}`, nil, 200, nil)
	resp, raw := e.do(t, "POST", "/api/v1/ai/test", `{}`, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"ok":true`) || gotAuth != "Bearer sk-secret-1" {
		t.Fatalf("working server: %d %s auth %q", resp.StatusCode, raw, gotAuth)
	}
	if strings.Contains(string(raw), "sk-secret-1") {
		t.Fatal("the answer must never carry the key")
	}
	// The few tokens of the test count into today's pool.
	var st aiStatusBody
	e.json(t, "GET", "/api/v1/ai/status", "", nil, 200, &st)
	if st.UsedToday != 10 {
		t.Fatalf("used %d", st.UsedToday)
	}

	status, body = http.StatusUnauthorized, `{"error":{"message":"Incorrect API key provided: sk-secret-1"}}`
	resp, raw = e.do(t, "POST", "/api/v1/ai/test", `{}`, nil)
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "auth" || strings.Contains(string(raw), "sk-secret-1") {
		t.Fatalf("rejected key: %+v %s", res, raw)
	}
	// No credit left or too many requests is its own answer: "check the model
	// name" would send a person looking in the wrong place.
	status, body = http.StatusTooManyRequests, `{"error":{"message":"You exceeded your current quota"}}`
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "rate_limited" {
		t.Fatalf("quota: %+v", res)
	}
	status, body = http.StatusServiceUnavailable, `{}`
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "provider_down" {
		t.Fatalf("provider down: %+v", res)
	}
	// A wrong model is a 4xx: that one does point at the model field.
	status, body = http.StatusNotFound, `{"error":{"message":"no such model"}}`
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "provider_error" {
		t.Fatalf("wrong model: %+v", res)
	}
	// A server that answers 200 with something that is no API answer (a web
	// page behind a wrong base URL) was reached: it is the address or the
	// model, not the network.
	status, body = http.StatusOK, `<!DOCTYPE html><html><body>Router login</body></html>`
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "provider_error" {
		t.Fatalf("garbage answer: %+v", res)
	}
	// A server that is not there at all.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.baseUrl":"http://127.0.0.1:1"}}`, nil, 200, nil)
	e.app.AIChat.HTTP = nil
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "unreachable" {
		t.Fatalf("unreachable: %+v", res)
	}
	// A spent budget is its own answer, not a provider failure.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.dailyTokens":0}}`, nil, 200, nil)
	e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
	if res.OK || res.Code != "budget" {
		t.Fatalf("budget: %+v", res)
	}
}

func TestAISettings_OnlyThoseWhoMaySetThemUp(t *testing.T) {
	e := newEnv(t)
	secrets := map[string]string{}
	for _, kind := range []string{"mcp", "agent"} {
		secrets[kind], _ = newKindToken(t, e, kind, "")
	}
	_, viewer, _ := e.household(t)
	e.json(t, "GET", "/api/v1/ai/status", "", withProfile(viewer), 403, nil)
	e.json(t, "POST", "/api/v1/ai/test", `{}`, withProfile(viewer), 403, nil)
	// Assistant tokens stay out: the test spends the owner's budget.
	for kind, secret := range secrets {
		if resp, _ := e.do(t, "GET", "/api/v1/ai/status", "", bearer(secret)); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s token status: %d", kind, resp.StatusCode)
		}
		if resp, _ := e.do(t, "POST", "/api/v1/ai/test", `{}`, bearer(secret)); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s token test: %d", kind, resp.StatusCode)
		}
	}
}
