package hubs

import (
	"context"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

type storedSet struct {
	mu    sync.Mutex
	paths map[string]string
	// agree says whether the stored record is the title asked about (default: it is)
	disagree map[string]bool
}

func (s *storedSet) get(_ context.Context, kind string, id int64, _ string, _ int) (string, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.paths[kind+itoa64(id)]
	return p, !s.disagree[kind+itoa64(id)], ok
}
func (s *storedSet) put(kind string, id int64, p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paths == nil {
		s.paths = map[string]string{}
	}
	s.paths[kind+itoa64(id)] = p
}

func TestServerPosterFillsOnlyAGapAndAsksNothingOutsideInTheReadPath(t *testing.T) {
	var warmed atomic.Int64
	st := &storedSet{}
	st.put("movie", 603, "/matrix.jpg")
	p := &ServerPosters{
		Allowed: func(context.Context) bool { return true },
		Stored:  st.get,
		Warm: func(_ context.Context, kind string, id int64) error {
			warmed.Add(1)
			st.put(kind, id, "/fetched.jpg")
			return nil
		},
	}
	row := func(kind string, ids ...string) index.Row {
		return index.Row{Instance: "plex-1", Kind: kind, Title: "x", IDs: ids}
	}
	if got := p.Poster(context.Background(), row("film", "imdb:tt1", "tmdb:603")); got != "tmdbid:/matrix.jpg" {
		t.Errorf("a stored record: %q", got)
	}
	if got := p.Poster(context.Background(), row("film", "imdb:tt1")); got != "" {
		t.Errorf("no TMDB id: %q", got)
	}
	// Not stored: the read path answers nothing and does not wait; the record is fetched in the background.
	if got := p.Poster(context.Background(), row("series", "tmdb:1399")); got != "" {
		t.Errorf("a record not stored yet: %q", got)
	}
	for i := 0; i < 50 && warmed.Load() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if warmed.Load() != 1 {
		t.Fatalf("fetched %d times in the background", warmed.Load())
	}
	// Asked again many times at once: still one fetch for the same record, and the next read finds it.
	for i := 0; i < 20; i++ {
		p.Poster(context.Background(), row("series", "tmdb:1399"))
	}
	time.Sleep(100 * time.Millisecond)
	if warmed.Load() != 1 {
		t.Errorf("the same record was asked for again: %d fetches", warmed.Load())
	}
	if got := p.Poster(context.Background(), row("series", "tmdb:1399")); got != "tmdbid:/fetched.jpg" {
		t.Errorf("after the fetch: %q", got)
	}
}

func TestServerPosterIsOffWhenNotAllowedAndTheWaitingListIsBounded(t *testing.T) {
	var warmed atomic.Int64
	block := make(chan struct{})
	on := false
	p := &ServerPosters{
		Allowed: func(context.Context) bool { return on },
		Stored:  func(context.Context, string, int64, string, int) (string, bool, bool) { return "", false, false },
		Warm: func(context.Context, string, int64) error {
			warmed.Add(1)
			<-block
			return nil
		},
	}
	r := index.Row{Instance: "plex-1", Kind: "film", IDs: []string{"tmdb:5"}}
	if p.Poster(context.Background(), r) != "" || warmed.Load() != 0 {
		t.Error("switched off: nothing is asked")
	}
	on = true
	for i := 1; i <= 3*serverPosterQueue; i++ {
		r.IDs = []string{"tmdb:" + itoa64(int64(i))}
		p.Poster(context.Background(), r)
	}
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	n := len(p.pending)
	p.mu.Unlock()
	close(block)
	if n > serverPosterQueue+serverPosterWorkers {
		t.Errorf("%d records waiting, the list is bounded to %d", n, serverPosterQueue)
	}
}

func TestIndexFillsAServerRowThroughItsOwnHook(t *testing.T) {
	x := index.New(nil)
	x.ServerPosterFill = func(context.Context, index.Row) string { return "tmdbid:/s.jpg" }
	box := 0
	x.PosterFill = func(context.Context, index.Row) string { box++; return "plugin:/b.jpg" }
	rows := []index.Row{
		{Instance: "plex-1", Kind: "film", Title: "a"},
		{Instance: "plex-1", Kind: "film", Title: "b", Poster: "own"},
		{Instance: "box-main", Kind: "film", Title: "c"},
	}
	x.FillPosters(context.Background(), rows)
	if rows[0].Poster != "tmdbid:/s.jpg" || rows[1].Poster != "own" || rows[2].Poster != "plugin:/b.jpg" || box != 1 {
		t.Errorf("%+v", rows)
	}
}

// A server's entry whose picture is TMDB's by id is served through the shared TMDB picture route.
func TestAServerEntrysTMDBPictureByIDIsServed(t *testing.T) {
	pics := &sharedPics{stored: map[string][]byte{}}
	h := &LibraryHub{Pictures: pics}
	rec := httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "plex-1", "/abc-1.jpg", 240)
	if rec.Code != 200 {
		t.Errorf("%d", rec.Code)
	}
}

// The image route hands a server entry's "tmdbid:" reference to TMDB's picture route, not to the server.
func TestTheImageRouteSendsATMDBIDReferenceToTMDBNotTheServer(t *testing.T) {
	pics := &sharedPics{stored: map[string][]byte{}}
	h := &LibraryHub{Pictures: pics}
	rec := httptest.NewRecorder()
	h.image(rec, httptest.NewRequest("GET", "/x?instance=plex-1&kind=poster&w=240&ref="+tmdbIDPoster+"%2Fabc-1.jpg", nil))
	if rec.Code != 200 || pics.fetch != 1 {
		t.Errorf("served %d, fetched %d", rec.Code, pics.fetch)
	}
}

// A server's id is a candidate until TMDB's record agrees on the title: a wrong id attaches no other title's poster.
func TestServerPosterIgnoresARecordOfAnotherTitle(t *testing.T) {
	st := &storedSet{disagree: map[string]bool{"movie603": true}}
	st.put("movie", 603, "/matrix.jpg")
	st.put("movie", 604, "/reloaded.jpg")
	p := &ServerPosters{Allowed: func(context.Context) bool { return true }, Stored: st.get}
	r := index.Row{Instance: "plex-1", Kind: "film", Title: "Some Other Film", Year: 2001, IDs: []string{"tmdb:603"}}
	if got := p.Poster(context.Background(), r); got != "" {
		t.Errorf("a record of another title gave a picture: %q", got)
	}
	r.IDs = []string{"tmdb:604"}
	if got := p.Poster(context.Background(), r); got != "tmdbid:/reloaded.jpg" {
		t.Errorf("the agreeing record: %q", got)
	}
}
