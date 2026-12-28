package hubs

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// tmdbIDPoster marks a picture path that came from a TMDB record found by the id a media server gave for the
// entry (the server had no picture of its own): the path is TMDB's, not the server's.
const tmdbIDPoster = "tmdbid:"

// ServerPosters gives a media server's entry without a picture one by its TMDB id (docs/PLAN_METADATA_SOURCES.md,
// S4): the server's own artwork and text always come first, this only fills a gap. In the read path it answers from
// what is stored and asks nothing outside; a record that is not stored yet is fetched later, in the background,
// a few at a time.
type ServerPosters struct {
	// Stored is TMDB's stored record for (kind "movie"/"tv", id): its poster path, and whether it is the title
	// and year the entry carries (the server's id is a candidate until the record agrees). ok is false when the
	// record is not stored.
	Stored func(ctx context.Context, kind string, id int64, title string, year int) (path string, same, ok bool)
	// Warm fetches and stores that record; it is only called when Allowed said yes.
	Warm func(ctx context.Context, kind string, id int64) error
	// Allowed says whether TMDB may be asked for a picture now (a key, enrichment on, pictures on).
	Allowed func(ctx context.Context) bool

	mu      sync.Mutex
	pending map[string]bool
	queue   chan wantedID
	started bool
}

type wantedID struct {
	kind string
	id   int64
}

const (
	serverPosterQueue   = 200
	serverPosterWorkers = 2
	serverPosterPause   = 250 * time.Millisecond
)

// Poster is index.Index.ServerPosterFill.
func (p *ServerPosters) Poster(ctx context.Context, r index.Row) string {
	if p == nil || p.Stored == nil || p.Allowed == nil || !p.Allowed(ctx) {
		return ""
	}
	kind := "movie"
	if r.Kind == "series" || r.Kind == "show" {
		kind = "tv"
	}
	id := tmdbIDOf(r.IDs)
	if id == 0 {
		return ""
	}
	year := r.Year
	if kind == "tv" {
		year = 0 // a series' first year is not what an entry's year says
	}
	path, same, ok := p.Stored(ctx, kind, id, r.Title, year)
	if !ok {
		p.want(kind, id)
		return ""
	}
	if !same || path == "" {
		return "" // another title's record, or one without a picture: no picture is better than the wrong one
	}
	return tmdbIDPoster + path
}

// want puts a record on the list to be fetched; a title that is on it already, or a full list, changes nothing.
func (p *ServerPosters) want(kind string, id int64) {
	if p.Warm == nil {
		return
	}
	key := kind + ":" + strconv.FormatInt(id, 10)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending == nil {
		p.pending = map[string]bool{}
		p.queue = make(chan wantedID, serverPosterQueue)
	}
	if p.pending[key] {
		return
	}
	select {
	case p.queue <- wantedID{kind, id}:
		p.pending[key] = true
	default:
		return // full: asked again the next time the row is read
	}
	if !p.started {
		p.started = true
		for i := 0; i < serverPosterWorkers; i++ {
			go p.work()
		}
	}
}

func (p *ServerPosters) work() {
	for w := range p.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if p.Allowed(ctx) {
			_ = p.Warm(ctx, w.kind, w.id)
		}
		cancel()
		p.mu.Lock()
		delete(p.pending, w.kind+":"+strconv.FormatInt(w.id, 10))
		p.mu.Unlock()
		time.Sleep(serverPosterPause)
	}
}

// tmdbIDOf is the TMDB id in a list like "imdb:tt1 tmdb:603", 0 when there is none.
func tmdbIDOf(ids []string) int64 { return knownTMDB(ids) }
