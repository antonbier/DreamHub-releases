package ai

import (
	"context"
	"time"
)

// Ledger is the store behind the daily token budget (one row per UTC day).
type Ledger interface {
	AITokensToday(ctx context.Context, date string) (int64, error)
	AddAITokens(ctx context.Context, date string, n int64) error
}

// Budget is the shared daily token budget: Recommendations and the Ask agent
// draw from the same pool, counted from the provider's own usage fields.
// Limit is read at every call, so a settings change applies at once; 0 means
// spent (0 turns the AI off for the day).
//
// The check happens before a call and the recording after it, so concurrent
// calls can overshoot the limit by what they were already running; with one
// question at a time per profile (A2) that is a few thousand tokens at most.
type Budget struct {
	Ledger Ledger
	Limit  func(ctx context.Context) int64
	Now    func() time.Time
}

func (b *Budget) today() string {
	now := time.Now
	if b.Now != nil {
		now = b.Now
	}
	return now().UTC().Format("2006-01-02")
}

// Used returns today's tokens so far.
func (b *Budget) Used(ctx context.Context) (int64, error) {
	return b.Ledger.AITokensToday(ctx, b.today())
}

// Check returns ErrBudget when today's pool is spent.
func (b *Budget) Check(ctx context.Context) error {
	used, err := b.Used(ctx)
	if err != nil {
		return err
	}
	if used >= b.Limit(ctx) {
		return ErrBudget
	}
	return nil
}

// Record adds a call's tokens to today.
func (b *Budget) Record(ctx context.Context, n int64) error {
	if n <= 0 {
		return nil
	}
	return b.Ledger.AddAITokens(ctx, b.today(), n)
}

// Wrap returns a Chat that checks the budget before each call and records
// the usage after it (also for failed answers that still report usage, such
// as a refusal). Tokens are never recorded for a call that did not reach the
// provider.
func (b *Budget) Wrap(c Chat) Chat { return &metered{inner: c, budget: b} }

type metered struct {
	inner  Chat
	budget *Budget
}

func (m *metered) Complete(ctx context.Context, req Request) (Response, error) {
	if err := m.budget.Check(ctx); err != nil {
		return Response{}, err
	}
	resp, err := m.inner.Complete(ctx, req)
	n := resp.Usage.Total()
	if n == 0 && err == nil {
		n = EstimateTokens(req, resp)
	}
	// Recording must survive a cancelled request context.
	if rerr := m.budget.Record(context.WithoutCancel(ctx), n); rerr != nil && err == nil {
		err = rerr
	}
	return resp, err
}

// EstimateTokens is the fallback for providers that report no usage: about
// four characters per token over everything sent and received.
func EstimateTokens(req Request, resp Response) int64 {
	chars := len(req.System)
	for _, m := range req.Messages {
		chars += len(m.Content)
		for _, tc := range m.ToolCalls {
			chars += len(tc.Name) + len(tc.Arguments)
		}
	}
	for _, t := range req.Tools {
		chars += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	chars += len(resp.Text)
	for _, tc := range resp.ToolCalls {
		chars += len(tc.Name) + len(tc.Arguments)
	}
	return int64(chars+3) / 4
}
