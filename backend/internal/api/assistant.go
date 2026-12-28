package api

import (
	"errors"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/agent"
	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// registerAssistantRoutes mounts the Ask tab's two routes
// (docs/assistant/ASSISTANT_PLAN.md). Both need assistant.use (corePerms).
// Assistant tokens (mcp, agent) stay out of them like out of everything not
// listed in identity.go: only a person asks the built-in assistant.
func registerAssistantRoutes(mux httpx.Mux, d Deps) {
	mux.HandleFunc("GET /api/v1/assistant/status", handleAssistantStatus(d))
	mux.HandleFunc("POST /api/v1/assistant/ask", handleAssistantAsk(d))
}

func handleAssistantStatus(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, err := d.Agent.Status(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("assistant status failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the assistant's state")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, st)
	}
}

// handleAssistantAsk runs one question and returns the whole answer: the
// text, the tool steps taken, the sources looked at and the proposals made.
// It holds the request for up to the agent's time limit (60 s). A question
// that started always ends in a 200 with a state (agent.State); only what
// stops it from starting is an error status.
func handleAssistantAsk(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Question string       `json:"question"`
			History  []agent.Turn `json:"history"`
			Language string       `json:"language"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"question": "...", "history": [{"role": "user"|"assistant", "text": "..."}], "language": "en"|"de"|"it"}`)
			return
		}
		ans, err := d.Agent.Ask(r.Context(), current(r), agent.Question{Text: body.Question, History: body.History, Language: body.Language})
		switch {
		case err == nil:
			httpx.WriteJSON(w, http.StatusOK, ans)
		case errors.Is(err, agent.ErrForbidden):
			httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "this profile may not use the assistant")
		case errors.Is(err, agent.ErrBusy):
			httpx.WriteError(w, r, http.StatusConflict, "assistant_busy", "a question is already being answered for this profile")
		case errors.Is(err, agent.ErrBadQuestion):
			httpx.WriteError(w, r, http.StatusBadRequest, "validation_failed", "the question is empty or too long, or the conversation is not valid")
		case errors.Is(err, ai.ErrNotConfigured), errors.Is(err, ai.ErrInvalidBaseURL):
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "assistant_not_configured", "no AI provider is set up")
		default:
			d.Logger.Error("assistant failed to start", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "the assistant could not start")
		}
	}
}
