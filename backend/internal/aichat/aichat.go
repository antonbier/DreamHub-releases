// Package aichat builds the tool-using ai.Chat from the current settings and
// puts the shared daily token budget around it. The agent loop (A2) asks
// the Factory for a Chat per question; Recommendations feed the same pool
// through Factory.Budget (see Factory.NoteUsage).
package aichat

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Factory builds a budgeted Chat from settings at call time.
type Factory struct {
	Settings *settings.Service
	Store    *store.Store
	Now      func() time.Time
	// HTTP overrides the provider HTTP client (tests with a fake server).
	HTTP *http.Client
}

// Budget is the shared daily token budget, limit read live from settings.
func (f *Factory) Budget(u store.User) *ai.Budget {
	return &ai.Budget{
		Ledger: f.Store,
		Now:    f.Now,
		Limit: func(ctx context.Context) int64 {
			v, err := f.Settings.Values(ctx, u)
			if err != nil {
				return 0 // cannot read the limit: fail closed
			}
			return v.Int(connector.KeyAIDailyTokens)
		},
	}
}

// Config reads the provider configuration from the settings.
func (f *Factory) Config(ctx context.Context, u store.User) (ai.Config, error) {
	v, err := f.Settings.Values(ctx, u)
	if err != nil {
		return ai.Config{}, err
	}
	cfg := ConfigFrom(v)
	cfg.HTTP = f.HTTP
	return cfg, nil
}

// ConfigFrom is the one provider configuration of the AI settings, used by
// the Assistant and by every fixed task (Recommendations, name suggestions,
// package explanations). Per provider: OpenAI uses the OpenAI key; an own
// server (compatible) uses its base URL and an optional key (the same field);
// Claude uses its own key and a fixed address. The model is shared; empty
// means the provider's default.
func ConfigFrom(v settings.Values) ai.Config {
	cfg := ai.Config{
		Provider: v.String(connector.KeyChatProvider),
		APIKey:   v.String(connector.KeyOpenAIAPIKey),
		Model:    v.String(connector.KeyChatModel),
		BaseURL:  v.String(connector.KeyChatBaseURL),
	}
	switch cfg.Provider {
	case ai.ProviderClaude:
		cfg.APIKey = v.String(connector.KeyClaudeAPIKey)
		cfg.BaseURL = "" // fixed address; the base URL is for own servers
	case ai.ProviderOpenAI, "":
		cfg.Provider = ai.ProviderOpenAI
		cfg.BaseURL = ""
	}
	return cfg
}

// Gate says whether an AI task may start now: "" yes, "ai_not_configured"
// (no key or address for the chosen provider), "ai_budget_exceeded" (today's
// token budget is spent) or "internal". The task itself then draws from the
// budget through TaskClient.Wrap.
func Gate(ctx context.Context, st *store.Store, v settings.Values, now func() time.Time) (ai.Config, string) {
	cfg := ConfigFrom(v)
	if _, err := ai.NewChat(cfg); err != nil {
		return cfg, "ai_not_configured"
	}
	if now == nil {
		now = time.Now
	}
	used, err := st.AITokensToday(ctx, now().UTC().Format("2006-01-02"))
	switch {
	case err != nil:
		return cfg, "internal"
	case used >= v.Int(connector.KeyAIDailyTokens):
		return cfg, "ai_budget_exceeded"
	}
	return cfg, ""
}

// Migrate carries an existing installation's AI settings over to the unified
// ones (docs/archive/assistant/UX_PLAN.md, U1). Keys and secrets stay where they are
// (OpenAI key, Claude key, base URL, token budget). The one thing that moved
// is the model: it used to be ai.openai.model for Recommendations and
// ai.chat.model for the Assistant; there is now only ai.chat.model. The old
// OpenAI model is copied over when no model is set and the provider is not
// Claude (a GPT model name would be wrong there). The old key is removed
// once it has been looked at. Safe to run on every start.
func Migrate(ctx context.Context, st *store.Store) error {
	all, err := st.Settings(ctx, store.GlobalScope)
	if err != nil {
		return err
	}
	old, hasOld := all["ai.openai.model"]
	if !hasOld {
		return nil
	}
	// The old key is consumed either way: left in place, a model the owner
	// later resets (which deletes ai.chat.model) would be copied back at the
	// next start.
	writes := []store.SettingWrite{{UserID: store.GlobalScope, Key: "ai.openai.model"}}
	if _, hasNew := all[connector.KeyChatModel]; !hasNew {
		var provider, model string
		_ = json.Unmarshal(all[connector.KeyChatProvider], &provider)
		_ = json.Unmarshal(old, &model)
		if model != "" && provider != ai.ProviderClaude {
			writes = append(writes, store.SettingWrite{UserID: store.GlobalScope, Key: connector.KeyChatModel, Value: old})
		}
	}
	return st.WriteSettings(ctx, writes, store.ChangeEntry{})
}

// New returns the budgeted Chat, ai.ErrNotConfigured when the chosen
// provider lacks its key or address.
func (f *Factory) New(ctx context.Context, u store.User) (ai.Chat, error) {
	cfg, err := f.Config(ctx, u)
	if err != nil {
		return nil, err
	}
	c, err := ai.NewChat(cfg)
	if err != nil {
		return nil, err
	}
	return f.Budget(u).Wrap(c), nil
}

// WrapTasks puts the shared daily token budget around the chat of a fixed
// task (TaskClient.Wrap). The limit is a global setting, so no user is needed.
func (f *Factory) WrapTasks(c ai.Chat) ai.Chat { return f.Budget(store.User{}).Wrap(c) }
