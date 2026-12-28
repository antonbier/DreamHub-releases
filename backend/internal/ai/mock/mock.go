// Package mock implements ai.Client without calling any real AI provider,
// so DiscoveryHub is buildable, testable and demoable without an API key or
// network access or cost — see PRINCIPLES.md, "Mock-first development".
package mock

import (
	"context"
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/ai"
)

// maxPicks mirrors the real client's cap, so the mock exercises the same
// "at most a handful of picks" shape callers must handle.
const maxPicks = 3

// Client is a deterministic ai.Client: it "recommends" the first few
// candidates it's given, with a canned reason, regardless of the provider configuration.
type Client struct {
	// LastTaste is the taste profile of the most recent Recommend call,
	// for tests to assert on.
	LastTaste ai.Taste
}

var _ ai.Client = (*Client)(nil)

// New returns a mock client.
func New() *Client { return &Client{} }

func (c *Client) Recommend(ctx context.Context, cfg ai.Config, items []ai.EPGItem, taste ai.Taste) ([]ai.Recommendation, error) {
	c.LastTaste = taste
	n := min(len(items), maxPicks)
	out := make([]ai.Recommendation, 0, n)
	reason := "Mock pick for local development (internal/ai/mock) — not a real AI recommendation."
	if !taste.Empty() {
		reason = "Mock pick with a taste profile (internal/ai/mock) — not a real AI recommendation."
	}
	for _, it := range items[:n] {
		out = append(out, ai.Recommendation{
			Title: it.Title, ServiceReference: it.ServiceReference, ServiceName: it.ServiceName,
			Start: it.Start, Duration: it.Duration, Reason: reason,
		})
	}
	return out, nil
}

// SuggestName derives the fields from the recording's own title, like the
// metadata source does — deterministic, free, no network.
func (*Client) SuggestName(ctx context.Context, cfg ai.Config, in ai.NameInput) (naming.Fields, error) {
	return naming.FromMetadata(in.Title, in.Description, nil), nil
}

// SuggestNames answers a row with the first candidate episode it was given
// ("S01E03 Title"), or else with the fields read from its title — deterministic,
// free, no network. Rows whose title yields nothing are left out.
func (*Client) SuggestNames(ctx context.Context, cfg ai.Config, in []ai.NameInput) ([]ai.NameAnswer, error) {
	var out []ai.NameAnswer
	for i, n := range in {
		f := naming.FromMetadata(n.Title, n.Description, nil)
		for _, c := range n.Candidates {
			var se, ep int
			if _, err := fmt.Sscanf(c, "S%dE%d", &se, &ep); err == nil && ep > 0 {
				f.Season, f.Episode = se, ep
				f.EpisodeTitle = strings.TrimSpace(c[strings.Index(c, " ")+1:])
				break
			}
		}
		if f.Valid() {
			out = append(out, ai.NameAnswer{Index: i, Fields: f, Reason: "Mock answer (internal/ai/mock) — not a real AI answer."})
		}
	}
	return out, nil
}

// ExplainPackage returns a canned, clearly-mock explanation — deterministic,
// free, no network.
func (*Client) ExplainPackage(ctx context.Context, cfg ai.Config, name, description string) (string, error) {
	return "Mock explanation for local development (internal/ai/mock) — not a real AI answer: " + name + ".", nil
}
