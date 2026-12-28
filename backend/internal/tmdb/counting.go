package tmdb

import (
	"context"
	"sync/atomic"
)

// Counting wraps a Client and counts the calls that go out to TMDB: what is asked of TMDB, as opposed to what
// is answered from DreamHub's own caches (those sit above this wrapper and never reach it). The numbers are
// since the program started; they hold no title.
type Counting struct {
	Client
	search, details, episodes, other, images, errors atomic.Int64
}

// Counts is a reading of the counters.
type Counts struct {
	Search   int64 `json:"search"`
	Details  int64 `json:"details"`
	Episodes int64 `json:"episodes"`
	Images   int64 `json:"images"`
	Other    int64 `json:"other"`
	Errors   int64 `json:"errors"`
}

// NewCounting wraps c.
func NewCounting(c Client) *Counting { return &Counting{Client: c} }

// Counts reads the counters.
func (c *Counting) Counts() Counts {
	return Counts{c.search.Load(), c.details.Load(), c.episodes.Load(), c.images.Load(), c.other.Load(), c.errors.Load()}
}

func (c *Counting) note(err error) error {
	if err != nil {
		c.errors.Add(1)
	}
	return err
}

func (c *Counting) Search(ctx context.Context, apiKey, query, language string) ([]Result, error) {
	c.search.Add(1)
	r, err := c.Client.Search(ctx, apiKey, query, language)
	return r, c.note(err)
}

func (c *Counting) EpisodeTitle(ctx context.Context, apiKey string, tvID int64, season, episode int, language string) (string, error) {
	c.episodes.Add(1)
	r, err := c.Client.EpisodeTitle(ctx, apiKey, tvID, season, episode, language)
	return r, c.note(err)
}

func (c *Counting) Episodes(ctx context.Context, apiKey string, tvID int64, language string) ([]Episode, error) {
	c.episodes.Add(1)
	r, err := c.Client.Episodes(ctx, apiKey, tvID, language)
	return r, c.note(err)
}

func (c *Counting) Details(ctx context.Context, apiKey, kind string, id int64, language string) (Result, error) {
	c.details.Add(1)
	r, err := c.Client.Details(ctx, apiKey, kind, id, language)
	return r, c.note(err)
}

func (c *Counting) ExternalIDs(ctx context.Context, apiKey, kind string, id int64) (string, int64, error) {
	c.other.Add(1)
	a, b, err := c.Client.ExternalIDs(ctx, apiKey, kind, id)
	return a, b, c.note(err)
}

func (c *Counting) Genres(ctx context.Context, apiKey, language string) (map[int]string, error) {
	c.other.Add(1)
	r, err := c.Client.Genres(ctx, apiKey, language)
	return r, c.note(err)
}

func (c *Counting) Image(ctx context.Context, size, path string) ([]byte, string, error) {
	c.images.Add(1)
	b, ct, err := c.Client.Image(ctx, size, path)
	return b, ct, c.note(err)
}
