package enrich

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
)

// The shared title search: one cached answer per (language, normalised title)
// for everyone who asks TMDB for a title — the web interface's lookup and the
// Library's box matching. The answer is stored in the enrichment table under a
// versioned key; an empty answer is a miss and is kept shorter than a hit; an
// error (TMDB unreachable, key rejected) is never stored, and the last good
// answer, however old, is given instead of nothing; identical requests that
// run at the same time share one call.
const (
	searchVersion = "tmdbs2" // 2: the key is the words as written (tmdbs1 folded accents)
	searchHitTTL  = 7 * 24 * time.Hour
	searchMissTTL = 3 * 24 * time.Hour
)

type searchCall struct {
	done    chan struct{}
	results []tmdb.Result
	err     error
}

// searchKey names the question TMDB is asked, not the title it is about: the words as written (case and spacing
// ignored), because TMDB answers "Fur" and "Für" differently.
func searchKey(language, title string) string {
	return searchVersion + "|" + language + "|" + strings.Join(strings.Fields(strings.ToLower(title)), " ")
}

// Search answers a TMDB title search from the shared cache, asking TMDB only
// when nothing fresh is stored. It has the signature of tmdb.Client.Search.
func (s *Service) Search(ctx context.Context, apiKey, title, language string) ([]tmdb.Result, error) {
	if s.TMDB == nil {
		return nil, nil
	}
	if s.Store == nil || titles.Normalize(title) == "" {
		return s.TMDB.Search(ctx, apiKey, title, language)
	}
	key := searchKey(language, title)
	stale, fresh, have := s.storedSearch(ctx, key)
	if fresh {
		return stale, nil
	}
	s.mu.Lock()
	if s.searching == nil {
		s.searching = map[string]*searchCall{}
	}
	if c, ok := s.searching[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			if c.err != nil && have {
				return stale, nil
			}
			return c.results, c.err
		case <-ctx.Done():
			return stale, ctx.Err()
		}
	}
	c := &searchCall{done: make(chan struct{})}
	s.searching[key] = c
	s.mu.Unlock()

	// The call is shared, so it does not die with the first caller's request. However it ends (a panic
	// included) the key is freed and the waiting callers are released.
	func() {
		defer func() {
			s.mu.Lock()
			delete(s.searching, key)
			s.mu.Unlock()
			close(c.done)
		}()
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		c.results, c.err = s.TMDB.Search(callCtx, apiKey, title, language)
		if c.err == nil {
			raw := ""
			if len(c.results) > 0 {
				b, _ := json.Marshal(c.results)
				raw = string(b)
			}
			_ = s.Store.PutEnrichment(callCtx, key, raw, s.now().Unix())
		}
	}()
	if c.err != nil && have {
		return stale, nil // the last good answer rather than nothing
	}
	return c.results, c.err
}

// storedSearch returns what is stored for key, whether it is still fresh, and
// whether there is anything at all.
func (s *Service) storedSearch(ctx context.Context, key string) (results []tmdb.Result, fresh, have bool) {
	raw, at, ok, err := s.Store.Enrichment(ctx, key)
	if err != nil || !ok {
		return nil, false, false
	}
	age := s.now().Sub(time.Unix(at, 0))
	if raw == "" {
		return nil, age < searchMissTTL, true
	}
	if json.Unmarshal([]byte(raw), &results) != nil {
		return nil, false, false
	}
	return results, age < searchHitTTL, true
}

// SearchClient is a tmdb.Client whose Search goes through the shared cache;
// everything else is the underlying client.
type SearchClient struct {
	tmdb.Client
	S *Service
}

func (c SearchClient) Search(ctx context.Context, apiKey, title, language string) ([]tmdb.Result, error) {
	return c.S.Search(ctx, apiKey, title, language)
}

// Client returns the service's TMDB client with the shared search cache in front.
func (s *Service) Client() tmdb.Client { return SearchClient{Client: s.TMDB, S: s} }
