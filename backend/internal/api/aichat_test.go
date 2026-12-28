package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/aichat"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The provider layer through the real app: settings choose the provider, the
// shared daily token budget stops the chat, and an existing OpenAI setup
// keeps working without any change (docs/assistant/ASSISTANT_PLAN.md, A1).

func TestAIChat_ExistingOpenAISettingsAreTheFirstProvider(t *testing.T) {
	// An installation from before U1: only an OpenAI key and the old model
	// key are stored. Nothing to do for the owner: the key stays, the model
	// is carried over once, the provider is OpenAI.
	e := newEnv(t)
	ctx := context.Background()
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.openai.apiKey":"sk-old"}}`, nil)
	if err := e.store.WriteSettings(ctx, []store.SettingWrite{{UserID: store.GlobalScope, Key: "ai.openai.model", Value: store.SettingValue(`"gpt-4o"`)}}, store.ChangeEntry{}); err != nil {
		t.Fatal(err)
	}
	if err := aichat.Migrate(ctx, e.store); err != nil {
		t.Fatal(err)
	}
	cfg, err := e.app.AIChat.Config(ctx, e.app.User)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != ai.ProviderOpenAI || cfg.APIKey != "sk-old" || cfg.Model != "gpt-4o" || cfg.BaseURL != "" {
		t.Fatalf("an installation that only set the old keys must keep working: %+v", cfg)
	}
	if _, err := e.app.AIChat.New(ctx, e.app.User); err != nil {
		t.Fatalf("and be usable without any action: %v", err)
	}
	// Running it again changes nothing, and a model the owner chose since wins.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.model":"gpt-4o-mini"}}`, nil)
	if err := aichat.Migrate(ctx, e.store); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := e.app.AIChat.Config(ctx, e.app.User); cfg.Model != "gpt-4o-mini" {
		t.Fatalf("migration must not overwrite: %+v", cfg)
	}
}

func TestAIChat_MigrationDoesNotBringBackAClearedModel(t *testing.T) {
	// The owner resets the model to the provider's default (null deletes the
	// key). The next start must not copy the long-gone old model back.
	e := newEnv(t)
	ctx := context.Background()
	_ = e.store.WriteSettings(ctx, []store.SettingWrite{{UserID: store.GlobalScope, Key: "ai.openai.model", Value: store.SettingValue(`"gpt-4o"`)}}, store.ChangeEntry{})
	if err := aichat.Migrate(ctx, e.store); err != nil {
		t.Fatal(err)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.model":null}}`, nil)
	if err := aichat.Migrate(ctx, e.store); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := e.app.AIChat.Config(ctx, e.app.User); cfg.Model != "" {
		t.Fatalf("a reset model must stay reset after a restart: %+v", cfg)
	}
}

func TestAIChat_MigrationKeepsAGPTModelAwayFromClaude(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.provider":"claude","ai.claude.apiKey":"ak"}}`, nil)
	_ = e.store.WriteSettings(ctx, []store.SettingWrite{{UserID: store.GlobalScope, Key: "ai.openai.model", Value: store.SettingValue(`"gpt-4o"`)}}, store.ChangeEntry{})
	if err := aichat.Migrate(ctx, e.store); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := e.app.AIChat.Config(ctx, e.app.User); cfg.Provider != ai.ProviderClaude || cfg.Model != "" || cfg.APIKey != "ak" {
		t.Fatalf("a GPT model name must not be sent to Claude: %+v", cfg)
	}
}

func TestAIChat_OneProviderForEveryTask(t *testing.T) {
	// Recommendations (and the other fixed tasks) run on the provider chosen
	// for the Assistant, with its key, and their tokens are counted into the
	// same daily pool.
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("x-api-key")
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"content":[{"type":"text","text":"{\"picks\":[{\"index\":0,\"reason\":\"r\"}]}"}],"stop_reason":"end_turn","usage":{"input_tokens":30,"output_tokens":12}}`)
	}))
	defer srv.Close()
	e := newEnv(t)
	ctx := context.Background()
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.provider":"claude","ai.claude.apiKey":"ak-test"}}`, nil)
	e.app.AIChat.HTTP = srv.Client()
	cfg, _ := e.app.AIChat.Config(ctx, e.app.User)
	cfg.BaseURL = srv.URL // a test hook of the Claude provider
	tc := &ai.TaskClient{Wrap: e.app.AIChat.WrapTasks}
	recs, err := tc.Recommend(ctx, cfg, []ai.EPGItem{{Title: "Show", ServiceReference: "r", ServiceName: "C", Start: 1, Duration: 60}}, ai.Taste{})
	if err != nil || len(recs) != 1 || gotAuth != "ak-test" {
		t.Fatalf("%+v %v key %q", recs, err, gotAuth)
	}
	if used, _ := e.app.AIChat.Budget(e.app.User).Used(ctx); used != 42 {
		t.Fatalf("the task's tokens belong in the shared pool, used %d", used)
	}
	// A spent pool stops the next task before it reaches the provider.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.dailyTokens":10}}`, nil)
	if _, err := tc.Recommend(ctx, cfg, []ai.EPGItem{{Title: "Show"}}, ai.Taste{}); !errors.Is(err, ai.ErrBudget) {
		t.Fatalf("got %v", err)
	}
}

func TestAISettings_OldDuplicateFieldsAreGone(t *testing.T) {
	e := newEnv(t)
	_, raw := e.do(t, "GET", "/api/v1/settings", "", nil)
	for _, gone := range []string{"ai.provider", "ai.openai.model", "ai.dailyLimit"} {
		if strings.Contains(string(raw), `"`+gone+`"`) {
			t.Errorf("%s must not be a setting any more", gone)
		}
	}
	var view struct {
		Sections []struct {
			ID  string `json:"id"`
			Tab string `json:"tab"`
		} `json:"sections"`
	}
	json.Unmarshal(raw, &view)
	for _, s := range view.Sections {
		if s.ID == "ai" && s.Tab != "ai" {
			t.Errorf("the AI section belongs on the AI tab, got %q", s.Tab)
		}
	}
}

func TestAIChat_NotConfiguredByDefault(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.AIChat.New(context.Background(), e.app.User); !errors.Is(err, ai.ErrNotConfigured) {
		t.Fatalf("got %v", err)
	}
}

func TestAIChat_CompatibleServerAndSharedBudget(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":60,"completion_tokens":50}}`)
	}))
	defer srv.Close()
	e := newEnv(t)
	body := `{"values":{"ai.chat.provider":"compatible","ai.chat.baseUrl":"` + srv.URL + `","ai.chat.model":"llama3","ai.dailyTokens":100}}`
	if resp, _ := e.do(t, "PATCH", "/api/v1/settings", body, nil); resp.StatusCode >= 300 {
		t.Fatalf("settings status %d", resp.StatusCode)
	}
	ctx := context.Background()
	e.app.AIChat.HTTP = srv.Client()
	c, err := e.app.AIChat.New(ctx, e.app.User)
	if err != nil {
		t.Fatal(err)
	}
	req := ai.Request{Messages: []ai.Message{{Role: ai.RoleUser, Content: "q"}}}
	if _, err := c.Complete(ctx, req); err != nil {
		t.Fatal(err)
	}
	// 110 tokens spent against a budget of 100: the next call must not reach the server.
	if _, err := c.Complete(ctx, req); !errors.Is(err, ai.ErrBudget) || calls != 1 {
		t.Fatalf("err %v, server calls %d", err, calls)
	}
}

func TestAIChat_SettingsRefuseABadBaseURLAndKeepKeysOutOfTheView(t *testing.T) {
	e := newEnv(t)
	if resp, _ := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.baseUrl":"file:///etc/passwd"}}`, nil); resp.StatusCode < 400 {
		t.Fatalf("a non-http base URL must be refused, got %d", resp.StatusCode)
	}
	// The chat layer refuses these too; saving them would show a connected
	// provider that every question then calls "not configured".
	for _, bad := range []string{"http://user:pw@127.0.0.1:11434", "http://127.0.0.1:11434/v1?x=1", "http://127.0.0.1:11434/#f"} {
		if resp, _ := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.chat.baseUrl":"`+bad+`"}}`, nil); resp.StatusCode < 400 {
			t.Errorf("base URL %q must be refused, got %d", bad, resp.StatusCode)
		}
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.claude.apiKey":"sk-ant-very-secret"}}`, nil)
	_, raw := e.do(t, "GET", "/api/v1/settings", "", nil)
	if strings.Contains(string(raw), "sk-ant-very-secret") {
		t.Fatal("the Claude key must be masked in the settings view")
	}
}
