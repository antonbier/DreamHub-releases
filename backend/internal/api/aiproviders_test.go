package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/agent"
)

// The three provider variants through the whole path a person walks in the
// app: Settings → AI, "Test connection", a question in the Assistant with a
// tool call, and the error and budget states. The providers are fake servers
// in the test: OpenAI and Claude have fixed addresses, so the HTTP client
// sends api.openai.com and api.anthropic.com to the fake instead; the own
// server is reached at the fake's address. No real provider is contacted.

type fakeProvider struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	status int    // 0: ok
	body   string // override for the next answers when status != 0
	calls  int
	seen   []seenRequest
	round  int // 0: ask for a tool, then answer
}

type seenRequest struct {
	Path   string
	Header http.Header
	Body   string
}

// reply is what each protocol answers: first round a call of timers_list,
// then the text. Usage is the same for all three so the budget is comparable.
func (f *fakeProvider) reply(kind string, body string) string {
	toolRound := !strings.Contains(body, "tool_call_id") && !strings.Contains(body, "tool_result") && strings.Contains(body, "timers_list")
	switch kind {
	case "claude":
		if toolRound {
			return `{"content":[{"type":"tool_use","id":"tu1","name":"timers_list","input":{}}],"stop_reason":"tool_use","usage":{"input_tokens":60,"output_tokens":20}}`
		}
		return `{"content":[{"type":"text","text":"You have timers."}],"stop_reason":"end_turn","usage":{"input_tokens":70,"output_tokens":10}}`
	default:
		if toolRound {
			return `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"timers_list","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":60,"completion_tokens":20}}`
		}
		return `{"choices":[{"message":{"content":"You have timers."},"finish_reason":"stop"}],"usage":{"prompt_tokens":70,"completion_tokens":10}}`
	}
}

func newFakeProvider(t *testing.T, kind string) *fakeProvider {
	f := &fakeProvider{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.seen = append(f.seen, seenRequest{Path: r.URL.Path, Header: r.Header.Clone(), Body: string(b)})
		w.Header().Set("Content-Type", "application/json")
		if f.status != 0 {
			w.WriteHeader(f.status)
			io.WriteString(w, f.body)
			return
		}
		io.WriteString(w, f.reply(kind, string(b)))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) set(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

func (f *fakeProvider) last() seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[len(f.seen)-1]
}

// toFake answers any address (api.openai.com, api.anthropic.com) with the fake.
type toFake struct{ host string }

func (r toFake) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.URL.Scheme, c.URL.Host = "http", r.host
	return http.DefaultTransport.RoundTrip(c)
}

func fakeClient(f *fakeProvider) *http.Client {
	return &http.Client{Transport: toFake{host: strings.TrimPrefix(f.srv.URL, "http://")}}
}

type providerCase struct {
	name     string
	kind     string // protocol of the fake
	settings func(f *fakeProvider) string
	path     string
	keyHdr   string // header the key travels in
	keyWant  string
	secret   string
}

var providerCases = []providerCase{
	{name: "openai", kind: "openai", path: "/v1/chat/completions", keyHdr: "Authorization", keyWant: "Bearer sk-fake-openai", secret: "sk-fake-openai",
		settings: func(*fakeProvider) string {
			return `{"values":{"ai.chat.provider":"openai","ai.openai.apiKey":"sk-fake-openai"}}`
		}},
	{name: "claude", kind: "claude", path: "/v1/messages", keyHdr: "X-Api-Key", keyWant: "sk-ant-fake", secret: "sk-ant-fake",
		settings: func(*fakeProvider) string {
			return `{"values":{"ai.chat.provider":"claude","ai.claude.apiKey":"sk-ant-fake"}}`
		}},
	{name: "own server", kind: "openai", path: "/v1/chat/completions", keyHdr: "Authorization", keyWant: "Bearer local-key", secret: "local-key",
		settings: func(f *fakeProvider) string {
			return `{"values":{"ai.chat.provider":"compatible","ai.chat.baseUrl":"` + f.srv.URL + `","ai.chat.model":"llama3","ai.openai.apiKey":"local-key"}}`
		}},
}

func TestAIProviders_SettingsTestQuestionAnswer(t *testing.T) {
	for _, pc := range providerCases {
		t.Run(pc.name, func(t *testing.T) {
			f := newFakeProvider(t, pc.kind)
			e := newEnv(t)
			e.app.AIChat.HTTP = fakeClient(f)

			// Nothing set up: the plain states, no server touched.
			var res aiTestBody
			e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
			if res.OK || res.Code != "not_configured" || f.calls != 0 {
				t.Fatalf("unset: %+v, %d calls", res, f.calls)
			}
			var st agent.Status
			e.json(t, "GET", "/api/v1/assistant/status", "", nil, 200, &st)
			if st.Configured {
				t.Fatalf("configured before setup: %+v", st)
			}

			e.json(t, "PATCH", "/api/v1/settings", pc.settings(f), nil, 200, nil)
			e.json(t, "GET", "/api/v1/assistant/status", "", nil, 200, &st)
			if !st.Configured {
				t.Fatalf("not configured after setup: %+v", st)
			}

			// Test connection: the key goes where the protocol wants it, and
			// never comes back.
			resp, raw := e.do(t, "POST", "/api/v1/ai/test", `{}`, nil)
			if resp.StatusCode != 200 || !strings.Contains(string(raw), `"ok":true`) {
				t.Fatalf("test connection: %d %s", resp.StatusCode, raw)
			}
			if got := f.last(); got.Path != pc.path || got.Header.Get(pc.keyHdr) != pc.keyWant {
				t.Fatalf("test request: path %q, %s %q", got.Path, pc.keyHdr, got.Header.Get(pc.keyHdr))
			}
			if strings.Contains(string(raw), pc.secret) {
				t.Fatal("the test answer carries the key")
			}

			// A question that needs the box: a tool call, then the answer.
			var a agent.Answer
			ask(t, e, `{"question":"What is scheduled?","language":"en"}`, 200, &a)
			if a.State != agent.StateAnswered || a.Text != "You have timers." || len(a.Steps) != 1 || !a.Steps[0].OK {
				t.Fatalf("answer: %+v", a)
			}
			if !strings.Contains(f.last().Body, "timers_list") {
				t.Errorf("the tool was not offered to the model")
			}
			e.json(t, "GET", "/api/v1/assistant/status", "", nil, 200, &st)
			if st.BudgetUsed < 160 { // the test (about 30) plus 80 + 80 for the two rounds
				t.Errorf("budget used %d", st.BudgetUsed)
			}
		})
	}
}

func TestAIProviders_ErrorStatesNameTheProblemWithoutTheKey(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		code   string      // from "Test connection"
		state  agent.State // from the Assistant
	}{
		{"wrong key", 401, `{"error":{"message":"invalid key %s"}}`, "auth", agent.StateProviderAuth},
		{"rate limited", 429, `{"error":{"message":"slow down"}}`, "rate_limited", agent.StateProviderLimit},
		{"server error", 500, `{"error":{"message":"boom"}}`, "provider_down", agent.StateProviderError},
		{"html from a proxy", 502, `<html>bad gateway</html>`, "provider_down", agent.StateProviderError},
	}
	for _, pc := range providerCases {
		for _, c := range cases {
			t.Run(pc.name+"/"+c.name, func(t *testing.T) {
				f := newFakeProvider(t, pc.kind)
				e := newEnv(t)
				e.app.AIChat.HTTP = fakeClient(f)
				e.json(t, "PATCH", "/api/v1/settings", pc.settings(f), nil, 200, nil)
				body := c.body
				if strings.Contains(body, "%s") {
					body = fmt.Sprintf(body, pc.secret) // a provider that echoes the key
				}
				f.set(c.status, body)

				resp, raw := e.do(t, "POST", "/api/v1/ai/test", `{}`, nil)
				var res aiTestBody
				json.Unmarshal(raw, &res)
				if resp.StatusCode != 200 || res.OK || res.Code != c.code {
					t.Fatalf("test connection: %d %s", resp.StatusCode, raw)
				}
				if strings.Contains(string(raw), pc.secret) {
					t.Fatalf("the test answer carries the key: %s", raw)
				}

				// The Assistant says so as a state, not as a server error.
				resp, raw = e.do(t, "POST", "/api/v1/assistant/ask", `{"question":"hi","language":"en"}`, nil)
				var a agent.Answer
				json.Unmarshal(raw, &a)
				if resp.StatusCode != 200 || a.State != c.state {
					t.Fatalf("ask: %d %s", resp.StatusCode, raw)
				}
				if strings.Contains(string(raw), pc.secret) {
					t.Fatalf("the answer carries the key: %s", raw)
				}
			})
		}
	}
}

func TestAIProviders_BudgetRunsOutMidConversation(t *testing.T) {
	for _, pc := range providerCases {
		t.Run(pc.name, func(t *testing.T) {
			f := newFakeProvider(t, pc.kind)
			e := newEnv(t)
			e.app.AIChat.HTTP = fakeClient(f)
			e.json(t, "PATCH", "/api/v1/settings", pc.settings(f), nil, 200, nil)
			e.json(t, "PATCH", "/api/v1/settings", `{"values":{"ai.dailyTokens":100}}`, nil, 200, nil)

			// The first round costs 80 and the second would start at 80 of 100:
			// the budget is checked before a call, so one more round runs and
			// the next question is refused.
			var a agent.Answer
			ask(t, e, `{"question":"What is scheduled?","language":"en"}`, 200, &a)
			if a.State != agent.StateAnswered && a.State != agent.StateDailyBudget {
				t.Fatalf("first question: %+v", a)
			}
			calls := f.calls
			ask(t, e, `{"question":"And tomorrow?","language":"en"}`, 200, &a)
			if a.State != agent.StateDailyBudget || f.calls != calls {
				t.Fatalf("second question: state %s, %d new server calls", a.State, f.calls-calls)
			}
			var res aiTestBody
			e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
			if res.OK || res.Code != "budget" {
				t.Fatalf("test connection with a spent budget: %+v", res)
			}
		})
	}
}

// A server that answers 200 with something that is no chat answer (a login
// page, an empty object, text) is an unavailable provider in both places,
// never a crash and never an empty "answer".
func TestAIProviders_AnswersThatAreNoAnswer(t *testing.T) {
	for _, pc := range providerCases {
		for _, body := range []string{`<html>log in</html>`, `{}`, `{"choices":[],"content":[]}`, ``} {
			t.Run(pc.name+"/"+body, func(t *testing.T) {
				f := newFakeProvider(t, pc.kind)
				e := newEnv(t)
				e.app.AIChat.HTTP = fakeClient(f)
				e.json(t, "PATCH", "/api/v1/settings", pc.settings(f), nil, 200, nil)
				f.set(200, body)

				var res aiTestBody
				e.json(t, "POST", "/api/v1/ai/test", `{}`, nil, 200, &res)
				if res.OK {
					t.Errorf("test connection says ok for %q", body)
				}
				var a agent.Answer
				ask(t, e, `{"question":"hi","language":"en"}`, 200, &a)
				if a.State == agent.StateAnswered && strings.TrimSpace(a.Text) == "" {
					t.Errorf("an empty answer counts as answered for %q: %+v", body, a)
				}
				if a.State == agent.StateAnswered {
					t.Errorf("answered from %q: %+v", body, a)
				}
			})
		}
	}
}
