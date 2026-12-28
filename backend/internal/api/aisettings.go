package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/aichat"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// registerAISettingsRoutes mounts the two routes behind the AI settings tab
// (docs/archive/assistant/UX_PLAN.md, U1). Both need settings.global (corePerms); like
// everything not listed in identity.go they stay closed to assistant tokens —
// the test call spends the owner's token budget.
func registerAISettingsRoutes(mux httpx.Mux, d Deps) {
	mux.HandleFunc("GET /api/v1/ai/status", handleAIStatus(d))
	mux.HandleFunc("POST /api/v1/ai/test", handleAITest(d))
}

// handleAIStatus reports which provider is chosen, whether it has what it
// needs, and today's token use against the daily limit.
func handleAIStatus(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u := current(r)
		v, err := d.Settings.Values(ctx, u)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
			return
		}
		cfg := aichat.ConfigFrom(v)
		_, nerr := ai.NewChat(cfg)
		used, err := d.AIChat.Budget(u).Used(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read AI usage")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"provider":    cfg.Provider,
			"configured":  nerr == nil,
			"usedToday":   used,
			"dailyTokens": v.Int(connector.KeyAIDailyTokens),
		})
	}
}

// handleAITest sends one tiny request to the saved provider and reports how
// it went as a code the UI translates: ok, not_configured, budget, auth,
// rate_limited, provider_down (HTTP 5xx), provider_error (another refusal or an answer that is no API answer: model or address) or unreachable. The answer is always a 200 with that code
// (the call worked, the provider may not) and never carries the key, the
// provider's text or anything from the settings.
func handleAITest(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		chat, err := d.AIChat.New(ctx, current(r))
		if err == nil {
			_, err = chat.Complete(ctx, ai.Request{
				System:    "Answer with the single word OK.",
				Messages:  []ai.Message{{Role: ai.RoleUser, Content: "Connection test."}},
				MaxTokens: 16,
			})
		}
		code := "ok"
		var pe *ai.ProviderError
		switch {
		case err == nil:
		case errors.Is(err, ai.ErrNotConfigured), errors.Is(err, ai.ErrInvalidBaseURL):
			code = "not_configured"
		case errors.Is(err, ai.ErrBudget):
			code = "budget"
		case errors.As(err, &pe) && (pe.Status == http.StatusUnauthorized || pe.Status == http.StatusForbidden):
			code = "auth"
		case errors.As(err, &pe) && pe.Status == http.StatusTooManyRequests:
			code = "rate_limited"
		case errors.As(err, &pe) && pe.Status >= 500:
			code = "provider_down" // its side, not the model field
		case errors.As(err, &pe), errors.Is(err, ai.ErrEmptyAnswer), errors.Is(err, ai.ErrRefused), errors.Is(err, ai.ErrBadAnswer):
			code = "provider_error"
		default:
			code = "unreachable"
		}
		if code != "ok" && code != "not_configured" && code != "budget" && code != "auth" {
			d.Logger.Warn("AI connection test failed", "requestId", httpx.RequestID(r.Context()), "code", code)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": code == "ok", "code": code})
	}
}
