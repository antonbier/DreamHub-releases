package hubs

import (
	"context"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Guide enrichment (docs/archive/PLAN_FEEDS.md, F5): a poster as <icon>, genres as
// <category>, S01E02 as <episode-num>, for feeds that switched it on.
//
// A request never looks anything up. The background refresh asks the
// enrichment service (TMDB, DreamMediaInfo) for the titles of the next day or
// so, within a daily budget, and keeps what it found in memory; the files are
// built from that, and a poster is served from the image cache only. Without
// a TMDB key (or with enrichment off) only answers that are cached already
// are used and nothing is fetched.

const (
	// feedEnrichTitlesPerDay is how many titles a day may be sent to TMDB
	// (one search each); feedEnrichImagesPerDay how many posters may be
	// fetched. TMDB allows far more; this keeps a big channel list from
	// spending it on one day. Both count from UTC midnight and restart
	// with the process.
	feedEnrichTitlesPerDay = 300
	feedEnrichImagesPerDay = 300
	// feedEnrichAhead is how far ahead titles are looked up.
	feedEnrichAhead = 36 * time.Hour
	// feedEnrichMinLength: shorter programmes (news, magazines) get nothing.
	feedEnrichMinLength = 40 * time.Minute
	// feedPosterSize is the TMDB size a player is given.
	feedPosterSize = "w185"
)

// feedExtra is what is known about one title.
type feedExtra struct {
	Poster   string // image file name in the image cache ("abc.jpg"), "" for none
	Genres   []string
	Overview string // for the recordings in the Xtream account (X3)
}

// enrichBudget counts one UTC day's lookups.
type enrichBudget struct {
	day    string
	asked  map[string]bool // normalised titles sent to TMDB today
	images int
}

func (b *enrichBudget) roll(now time.Time) {
	if d := now.UTC().Format("2006-01-02"); d != b.day {
		b.day, b.asked, b.images = d, map[string]bool{}, 0
	}
}

type enrichCand struct {
	q     enrich.Query
	key   string
	start int64
}

// enrichCandidates are the distinct titles of the feeds that want
// enrichment, soonest first.
func (c *FeedCache) enrichCandidates(list []store.Feed) []enrichCand {
	now := c.now()
	from, to := now.Unix(), now.Add(feedEnrichAhead).Unix()
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	var out []enrichCand
	for _, f := range list {
		if !f.Enrich {
			continue
		}
		for _, fb := range f.Boxes {
			s := c.snaps[fb.Box]
			if s == nil {
				continue
			}
			for _, sb := range s.bouquets {
				if len(fb.Bouquets) > 0 && !inRefs(fb.Bouquets, sb.Ref) {
					continue
				}
				for _, ev := range sb.Events {
					if ev.Start >= to || ev.Start+ev.Duration <= from || time.Duration(ev.Duration)*time.Second < feedEnrichMinLength {
						continue
					}
					k := titles.Normalize(ev.Title)
					if k == "" {
						continue
					}
					kind := ""
					if _, _, ok := feeds.ParseEpisode(ev.Title, ev.Description); ok {
						kind = "tv"
					}
					if seen[k+"|"+kind] {
						continue
					}
					seen[k+"|"+kind] = true
					out = append(out, enrichCand{q: enrich.Query{Title: ev.Title, Kind: kind}, key: k, start: ev.Start})
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].start < out[j].start })
	// The recordings' titles come after the guide's (X3).
	return append(out, c.recCandidates(list, seen)...)
}

// enrichStep refreshes the titles' extras; called at the end of Refresh.
func (c *FeedCache) enrichStep(ctx context.Context, list []store.Feed) {
	if c.Enrich == nil || c.EnrichConfig == nil {
		return
	}
	cands := c.enrichCandidates(list)
	if len(cands) == 0 {
		c.setExtras(map[string]feedExtra{})
		return
	}
	apiKey, lang, on := c.EnrichConfig(ctx)
	if !on {
		apiKey = "" // only what is cached
	}
	c.budget.roll(c.now())
	extras := map[string]feedExtra{}
	for start := 0; start < len(cands) && ctx.Err() == nil; start += enrich.MaxBatch {
		batch := cands[start:min(start+enrich.MaxBatch, len(cands))]
		qs := make([]enrich.Query, len(batch))
		for i, cd := range batch {
			qs[i] = cd.q
		}
		res := c.Enrich.Lookup(ctx, "", lang, append([]enrich.Query(nil), qs...)) // cache only
		if apiKey != "" {
			var again []int
			for i, info := range res {
				k := batch[i].key + "|" + batch[i].q.Kind
				if info == nil && !c.budget.asked[k] && len(c.budget.asked) < feedEnrichTitlesPerDay {
					c.budget.asked[k] = true
					again = append(again, i)
				}
			}
			if len(again) > 0 {
				ask := make([]enrich.Query, len(again))
				for j, i := range again {
					ask[j] = qs[i]
				}
				for j, info := range c.Enrich.Lookup(ctx, apiKey, lang, ask) {
					res[again[j]] = info
				}
				c.pause(ctx)
			}
		}
		for i, info := range res {
			if info == nil {
				continue
			}
			x := feedExtra{Genres: info.Genres, Overview: info.Overview}
			if file := strings.TrimPrefix(info.Poster, "/"); file != "" && !strings.Contains(file, "/") && tmdb.ValidImage(feedPosterSize, "/"+file) {
				if c.havePoster(ctx, apiKey, file) {
					x.Poster = file
				}
			}
			if x.Poster != "" || len(x.Genres) > 0 || x.Overview != "" {
				extras[batch[i].key] = x
			}
		}
	}
	if ctx.Err() != nil {
		return // keep the earlier answers
	}
	c.setExtras(extras)
}

// havePoster reports whether the poster is in the image cache, fetching it
// once when a key is given and today's budget allows.
func (c *FeedCache) havePoster(ctx context.Context, apiKey, file string) bool {
	if c.Enrich.Images == nil {
		return false
	}
	if _, _, ok := c.Enrich.Images.Get(feedPosterSize, "/"+file); ok {
		return true
	}
	if apiKey == "" || c.budget.images >= feedEnrichImagesPerDay || (c.PicturesOn != nil && !c.PicturesOn(ctx)) {
		return false
	}
	c.budget.images++
	_, _, err := c.Enrich.Image(ctx, feedPosterSize, "/"+file)
	c.pause(ctx)
	return err == nil
}

func (c *FeedCache) setExtras(x map[string]feedExtra) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if reflect.DeepEqual(c.extras, x) || (len(c.extras) == 0 && len(x) == 0) {
		return
	}
	c.extras = x
	c.extraGen++
}

// serveFeedArt is /feeds/<key>/art/<file>: a poster of a programme in the
// feed's guide. It comes from the image cache only; nothing is fetched on a
// request.
func (h *Stream) serveFeedArt(w http.ResponseWriter, r *http.Request, built *builtFeed, ready bool, file string) {
	c := h.FeedCache
	if !ready || !built.art[file] || c.Enrich == nil || c.Enrich.Images == nil || !tmdb.ValidImage(feedPosterSize, "/"+file) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	b, ct, ok := c.Enrich.Images.Get(feedPosterSize, "/"+file)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// extraGenFor is the generation of the extras a feed's files depend on (0
// for a feed without enrichment, so its ETags do not move). Called with c.mu held.
func (c *FeedCache) extraGenFor(f store.Feed) int64 {
	if !f.Enrich {
		return 0
	}
	return c.extraGen
}

// enrichProgramme adds what is known to one programme. Called from build
// with c.mu held.
func (c *FeedCache) enrichProgramme(p *feeds.Programme, ev webcontrol.EPGEvent, f store.Feed, base string, b *builtFeed) {
	if s, e, ok := feeds.ParseEpisode(ev.Title, ev.Description); ok {
		p.Season, p.Episode = s, e
	}
	x, ok := c.extras[titles.Normalize(ev.Title)]
	if !ok {
		return
	}
	if len(x.Genres) > 0 {
		p.Category, p.MoreCategories = x.Genres[0], x.Genres[1:]
	}
	if x.Poster != "" {
		p.Icon = base + FeedsPrefix + f.Key + "/art/" + x.Poster
		b.art[x.Poster] = true
	}
}
