package hubs

import (
	"context"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/aichat"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// aiGate checks, before a fixed AI task, that the provider is set up and
// today's token budget is not spent (aichat.Gate). It returns the provider
// configuration to run the task with and an error code, or "" when the
// task may go ahead. The task itself counts its tokens into the budget.
func aiGate(ctx context.Context, st *store.Store, v settings.Values, now func() time.Time) (ai.Config, string) {
	return aichat.Gate(ctx, st, v, now)
}

// aiGateStatus maps aiGate's code to an HTTP status.
func aiGateStatus(code string) int {
	switch code {
	case "ai_not_configured":
		return 409
	case "ai_budget_exceeded":
		return 429
	}
	return 500
}
