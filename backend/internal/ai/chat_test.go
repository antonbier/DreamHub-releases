package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake serves one canned body and keeps the last request.
type fake struct {
	srv    *httptest.Server
	status int
	body   string
	gotReq map[string]any
	header http.Header
	path   string
}

func newFake(t *testing.T, status int, body string) *fake {
	t.Helper()
	f := &fake{status: status, body: body}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.gotReq = nil
		_ = json.Unmarshal(raw, &f.gotReq)
		f.header, f.path = r.Header.Clone(), r.URL.Path
		w.WriteHeader(f.status)
		io.WriteString(w, f.body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

var weather = ToolDef{Name: "timers_list", Description: "List timers", Schema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}}}`)}

func TestOpenAIChat_TextAndUsage(t *testing.T) {
	f := newFake(t, 200, `{"choices":[{"message":{"content":"Hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":3}}`)
	c, err := NewChat(Config{Provider: ProviderOpenAI, APIKey: "sk-x", BaseURL: f.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Complete(context.Background(), Request{System: "be brief", Messages: []Message{{Role: RoleUser, Content: "hi"}}, Tools: []ToolDef{weather}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "Hello" || r.Usage.Total() != 15 {
		t.Fatalf("got %+v", r)
	}
	if f.path != "/v1/chat/completions" || f.header.Get("Authorization") != "Bearer sk-x" {
		t.Fatalf("path %q auth %q", f.path, f.header.Get("Authorization"))
	}
	if f.gotReq["model"] != DefaultOpenAIModel {
		t.Fatalf("model %v", f.gotReq["model"])
	}
	msgs := f.gotReq["messages"].([]any)
	if msgs[0].(map[string]any)["role"] != "system" || len(f.gotReq["tools"].([]any)) != 1 {
		t.Fatalf("request shape: %v", f.gotReq)
	}
}

func TestOpenAIChat_ToolCallsAndToolResultRoundTrip(t *testing.T) {
	f := newFake(t, 200, `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"timers_list","arguments":"{\"limit\":3}"}},{"id":"c2","type":"function","function":{"name":"disk_free","arguments":""}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":9}}`)
	c, _ := NewChat(Config{Provider: ProviderOpenAI, APIKey: "k", BaseURL: f.srv.URL})
	r, err := c.Complete(context.Background(), Request{Messages: []Message{
		{Role: RoleUser, Content: "q"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "p1", Name: "x", Arguments: json.RawMessage(`{}`)}}},
		{Role: RoleTool, ToolCallID: "p1", Content: "result"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ToolCalls) != 2 || r.ToolCalls[0].Name != "timers_list" || string(r.ToolCalls[0].Arguments) != `{"limit":3}` || string(r.ToolCalls[1].Arguments) != `{}` {
		t.Fatalf("tool calls %+v", r.ToolCalls)
	}
	msgs := f.gotReq["messages"].([]any)
	if msgs[1].(map[string]any)["content"] != nil || msgs[2].(map[string]any)["tool_call_id"] != "p1" {
		t.Fatalf("history shape: %v", msgs)
	}
}

func TestOpenAIChat_Failures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"empty", 200, `{"choices":[{"message":{"content":""},"finish_reason":"stop"}]}`, ErrEmptyAnswer},
		{"no choices", 200, `{"choices":[]}`, ErrEmptyAnswer},
		{"refusal", 200, `{"choices":[{"message":{"content":null,"refusal":"no"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":1}}`, ErrRefused},
		{"content filter", 200, `{"choices":[{"message":{"content":"x"},"finish_reason":"content_filter"}]}`, ErrRefused},
		{"bad arguments", 200, `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"a","arguments":"[1,2"}}]}}]}`, ErrBadToolCall},
		{"arguments not an object", 200, `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"a","arguments":"[1]"}}]}}]}`, ErrBadToolCall},
		{"no tool name", 200, `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"","arguments":"{}"}}]}}]}`, ErrBadToolCall},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, tc.status, tc.body)
			c, _ := NewChat(Config{Provider: ProviderOpenAI, APIKey: "k", BaseURL: f.srv.URL})
			_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "q"}}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestOpenAIChat_TooManyToolCallsAndTruncation(t *testing.T) {
	var calls []string
	for i := 0; i <= MaxToolCalls; i++ {
		calls = append(calls, `{"id":"c","type":"function","function":{"name":"a","arguments":"{}"}}`)
	}
	f := newFake(t, 200, `{"choices":[{"message":{"tool_calls":[`+strings.Join(calls, ",")+`]}}]}`)
	c, _ := NewChat(Config{Provider: ProviderOpenAI, APIKey: "k", BaseURL: f.srv.URL})
	if _, err := c.Complete(context.Background(), Request{}); !errors.Is(err, ErrBadToolCall) {
		t.Fatalf("got %v", err)
	}
	f2 := newFake(t, 200, `{"choices":[{"message":{"content":"cut o"},"finish_reason":"length"}]}`)
	c2, _ := NewChat(Config{Provider: ProviderOpenAI, APIKey: "k", BaseURL: f2.srv.URL})
	r, err := c2.Complete(context.Background(), Request{MaxTokens: 100000})
	if err != nil || !r.Truncated {
		t.Fatalf("%+v %v", r, err)
	}
	if got := f2.gotReq["max_tokens"].(float64); got != MaxTokensCeiling {
		t.Fatalf("max_tokens %v is not capped", got)
	}
}

func TestProviderError_CarriesStatusAndMessageNotTheKey(t *testing.T) {
	f := newFake(t, 401, `{"error":{"message":"Incorrect API key provided"}}`)
	c, _ := NewChat(Config{Provider: ProviderOpenAI, APIKey: "sk-secret-123", BaseURL: f.srv.URL})
	_, err := c.Complete(context.Background(), Request{})
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Status != 401 || strings.Contains(err.Error(), "sk-secret-123") {
		t.Fatalf("got %v", err)
	}
}

func TestCompatible_NeedsAddressAndModel_KeyOptional(t *testing.T) {
	if _, err := NewChat(Config{Provider: ProviderCompatible}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("no address: %v", err)
	}
	if _, err := NewChat(Config{Provider: ProviderCompatible, BaseURL: "http://localhost:11434"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("no model: %v", err)
	}
	f := newFake(t, 200, `{"choices":[{"message":{"content":"ok"}}]}`)
	c, err := NewChat(Config{Provider: ProviderCompatible, BaseURL: f.srv.URL + "/", Model: "llama3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "q"}}}); err != nil {
		t.Fatal(err)
	}
	if _, has := f.header["Authorization"]; has || f.gotReq["model"] != "llama3" {
		t.Fatalf("an empty key must send no Authorization header; model %v", f.gotReq["model"])
	}
}

func TestValidateBaseURL(t *testing.T) {
	for _, ok := range []string{"http://localhost:11434", "http://192.168.1.5:1234/v1x", "https://openrouter.ai/api"} {
		if err := ValidateBaseURL(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "file:///etc/passwd", "http://", "http://user:pw@host", "http://h?x=1", "http://h#f", "javascript:alert(1)"} {
		if err := ValidateBaseURL(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if _, err := NewChat(Config{Provider: ProviderCompatible, BaseURL: "file:///x", Model: "m"}); !errors.Is(err, ErrInvalidBaseURL) {
		t.Fatalf("got %v", err)
	}
}

func TestNewChat_NotConfiguredAndUnknown(t *testing.T) {
	for _, p := range []string{ProviderOpenAI, ProviderClaude, ""} {
		if _, err := NewChat(Config{Provider: p}); !errors.Is(err, ErrNotConfigured) {
			t.Errorf("%q: %v", p, err)
		}
	}
	if _, err := NewChat(Config{Provider: "nope", APIKey: "k"}); err == nil || errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestChat_DoesNotFollowRedirects(t *testing.T) {
	var leaked bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()
	for _, p := range []string{ProviderOpenAI, ProviderClaude} {
		c, _ := NewChat(Config{Provider: p, APIKey: "k", BaseURL: redirector.URL})
		_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "q"}}})
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Status != 307 || leaked {
			t.Fatalf("%s: err %v leaked %v", p, err, leaked)
		}
	}
}

func TestClaudeChat_ToolUseRoundTrip(t *testing.T) {
	f := newFake(t, 200, `{"content":[{"type":"text","text":"Let me look. "},{"type":"tool_use","id":"tu1","name":"timers_list","input":{"limit":2}},{"type":"tool_use","id":"tu2","name":"disk_free","input":{}}],"stop_reason":"tool_use","usage":{"input_tokens":30,"output_tokens":11}}`)
	c, err := NewChat(Config{Provider: ProviderClaude, APIKey: "ak", BaseURL: f.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Complete(context.Background(), Request{System: "sys", Tools: []ToolDef{weather}, Messages: []Message{
		{Role: RoleUser, Content: "what is planned"},
		{Role: RoleAssistant, Content: "ok", ToolCalls: []ToolCall{{ID: "a", Name: "x", Arguments: json.RawMessage(`{}`)}, {ID: "b", Name: "y"}}},
		{Role: RoleTool, ToolCallID: "a", Content: "r1"},
		{Role: RoleTool, ToolCallID: "b", Content: "boom", IsError: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "Let me look. " || len(r.ToolCalls) != 2 || r.ToolCalls[0].ID != "tu1" || string(r.ToolCalls[0].Arguments) != `{"limit":2}` || r.Usage.Total() != 41 {
		t.Fatalf("got %+v", r)
	}
	if f.path != "/v1/messages" || f.header.Get("X-Api-Key") != "ak" || f.header.Get("Anthropic-Version") == "" || f.header.Get("Authorization") != "" {
		t.Fatalf("headers: %v path %s", f.header, f.path)
	}
	if f.gotReq["system"] != "sys" || f.gotReq["model"] != DefaultClaudeModel {
		t.Fatalf("request: %v", f.gotReq)
	}
	msgs := f.gotReq["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("both tool results must share one user message, got %d messages: %v", len(msgs), msgs)
	}
	results := msgs[2].(map[string]any)["content"].([]any)
	if len(results) != 2 || results[1].(map[string]any)["is_error"] != true || results[0].(map[string]any)["type"] != "tool_result" {
		t.Fatalf("results: %v", results)
	}
	if tools := f.gotReq["tools"].([]any); tools[0].(map[string]any)["input_schema"] == nil {
		t.Fatalf("tool must carry input_schema: %v", tools)
	}
}

func TestClaudeChat_Failures(t *testing.T) {
	cases := []struct {
		name, body string
		want       error
	}{
		{"empty", `{"content":[],"stop_reason":"end_turn"}`, ErrEmptyAnswer},
		{"refusal", `{"content":[{"type":"text","text":"no"}],"stop_reason":"refusal","usage":{"input_tokens":3,"output_tokens":1}}`, ErrRefused},
		{"unnamed tool", `{"content":[{"type":"tool_use","id":"1","name":"","input":{}}]}`, ErrBadToolCall},
		{"input not object", `{"content":[{"type":"tool_use","id":"1","name":"a","input":"str"}]}`, ErrBadToolCall},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, 200, tc.body)
			c, _ := NewChat(Config{Provider: ProviderClaude, APIKey: "k", BaseURL: f.srv.URL})
			if _, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "q"}}}); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
	f := newFake(t, 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	c, _ := NewChat(Config{Provider: ProviderClaude, APIKey: "ak-secret", BaseURL: f.srv.URL})
	_, err := c.Complete(context.Background(), Request{})
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Status != 529 || pe.Message != "Overloaded" || strings.Contains(err.Error(), "ak-secret") {
		t.Fatalf("got %v", err)
	}
	f2 := newFake(t, 200, `{"content":[{"type":"text","text":"cut"}],"stop_reason":"max_tokens"}`)
	c2, _ := NewChat(Config{Provider: ProviderClaude, APIKey: "k", BaseURL: f2.srv.URL})
	if r, err := c2.Complete(context.Background(), Request{}); err != nil || !r.Truncated {
		t.Fatalf("%+v %v", r, err)
	}
}

// ledger is an in-memory Ledger.
type ledger struct{ n map[string]int64 }

func (l *ledger) AITokensToday(_ context.Context, d string) (int64, error) { return l.n[d], nil }
func (l *ledger) AddAITokens(_ context.Context, d string, n int64) error   { l.n[d] += n; return nil }

type stubChat struct {
	resp  Response
	err   error
	calls int
}

func (s *stubChat) Complete(context.Context, Request) (Response, error) {
	s.calls++
	return s.resp, s.err
}

func TestBudget_StopsWhenSpentAndCountsUsage(t *testing.T) {
	l := &ledger{n: map[string]int64{}}
	limit := int64(100)
	b := &Budget{Ledger: l, Limit: func(context.Context) int64 { return limit }}
	inner := &stubChat{resp: Response{Text: "a", Usage: Usage{InputTokens: 60, OutputTokens: 30}}}
	c := b.Wrap(inner)
	ctx := context.Background()
	if _, err := c.Complete(ctx, Request{}); err != nil {
		t.Fatal(err)
	}
	if used, _ := b.Used(ctx); used != 90 {
		t.Fatalf("used %d", used)
	}
	if _, err := c.Complete(ctx, Request{}); err != nil { // 90 < 100: still allowed, goes over
		t.Fatal(err)
	}
	if _, err := c.Complete(ctx, Request{}); !errors.Is(err, ErrBudget) || inner.calls != 2 {
		t.Fatalf("a spent budget must stop before calling the provider: %v calls %d", err, inner.calls)
	}
	limit = 0
	b2 := &Budget{Ledger: &ledger{n: map[string]int64{}}, Limit: func(context.Context) int64 { return 0 }}
	if _, err := b2.Wrap(inner).Complete(ctx, Request{}); !errors.Is(err, ErrBudget) {
		t.Fatalf("limit 0 means off: %v", err)
	}
}

func TestBudget_EstimatesWhenNoUsageAndCountsRefusals(t *testing.T) {
	l := &ledger{n: map[string]int64{}}
	b := &Budget{Ledger: l, Limit: func(context.Context) int64 { return 1000 }}
	inner := &stubChat{resp: Response{Text: strings.Repeat("a", 400)}}
	if _, err := b.Wrap(inner).Complete(context.Background(), Request{System: strings.Repeat("s", 400)}); err != nil {
		t.Fatal(err)
	}
	if used, _ := b.Used(context.Background()); used != 200 {
		t.Fatalf("estimate: %d", used)
	}
	refuse := &stubChat{resp: Response{Usage: Usage{InputTokens: 7, OutputTokens: 1}}, err: ErrRefused}
	if _, err := b.Wrap(refuse).Complete(context.Background(), Request{}); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	if used, _ := b.Used(context.Background()); used != 208 {
		t.Fatalf("a refusal still cost tokens: %d", used)
	}
	failed := &stubChat{err: errors.New("network")}
	b.Wrap(failed).Complete(context.Background(), Request{})
	if used, _ := b.Used(context.Background()); used != 208 {
		t.Fatalf("a call that never answered costs nothing: %d", used)
	}
}

// Anthropic refuses tool_use / tool_result blocks in a request that defines
// no tools (the agent's last round offers none), so they go as plain text.
func TestClaudeChat_NoToolsMeansNoToolBlocks(t *testing.T) {
	f := newFake(t, 200, `{"content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	c, _ := NewChat(Config{Provider: ProviderClaude, APIKey: "ak", BaseURL: f.srv.URL})
	_, err := c.Complete(context.Background(), Request{Messages: []Message{
		{Role: RoleUser, Content: "q"},
		{Role: RoleAssistant, Content: "ok", ToolCalls: []ToolCall{{ID: "a", Name: "timers_list", Arguments: json.RawMessage(`{"limit":2}`)}}},
		{Role: RoleTool, ToolCallID: "a", Content: "r1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(f.gotReq)
	if strings.Contains(string(raw), "tool_use") || strings.Contains(string(raw), "tool_result") {
		t.Fatalf("no tools defined, so no tool blocks: %s", raw)
	}
	if !strings.Contains(string(raw), "timers_list") || !strings.Contains(string(raw), "r1") {
		t.Fatalf("what the tool returned must still reach the model: %s", raw)
	}
}
