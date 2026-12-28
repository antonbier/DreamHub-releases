package hubs

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/tmdb"
)

type fakeTMDB struct {
	tmdb.Client
	results  []tmdb.Result
	searches int
	runtime  int
}

func (f *fakeTMDB) Search(context.Context, string, string, string) ([]tmdb.Result, error) {
	f.searches++
	return f.results, nil
}
func (f *fakeTMDB) Details(_ context.Context, _, _ string, id int64, _ string) (tmdb.Result, error) {
	return tmdb.Result{ID: id, Runtime: f.runtime}, nil
}

func lookupOver(f *fakeTMDB, on bool) *TMDBBoxLookup {
	return &TMDBBoxLookup{Client: f, Now: func() time.Time { return time.Unix(1000, 0) },
		Config: func(context.Context) (string, string, bool) { return "key", "de", on }}
}

func TestBoxLookupKeepsOnlyTheNamedFilm(t *testing.T) {
	f := &fakeTMDB{runtime: 86, results: []tmdb.Result{
		{Kind: "movie", ID: 1, Title: "Fabled", Year: 2011, PosterPath: "/b.jpg"},
		{Kind: "movie", ID: 2, Title: "Fabled 2", Year: 2014},
		{Kind: "tv", ID: 3, Title: "Fabled", Year: 2011},
	}}
	l := lookupOver(f, true)
	cs, _ := l.Find(context.Background(), "film", "fabled", 2011)
	if len(cs) != 1 || cs[0].IDs[0] != "tmdb:1" || cs[0].Poster != "/b.jpg" {
		t.Fatalf("with a year: %+v", cs)
	}
	cs, _ = l.Find(context.Background(), "film", "Fabled", 0)
	if len(cs) != 1 || cs[0].Runtime != 86*time.Minute {
		t.Fatalf("without a year the runtime comes from the details: %+v", cs)
	}
	if f.searches != 1 {
		t.Errorf("searches = %d, want 1 (the answer is remembered)", f.searches)
	}
}

func TestBoxLookupAsksNothingWhileSwitchedOffAndNamesSeriesPosters(t *testing.T) {
	f := &fakeTMDB{results: []tmdb.Result{{Kind: "tv", ID: 9, Title: "Tatort", Year: 1970, PosterPath: "/t.jpg"}}}
	if cs, _ := lookupOver(f, false).Find(context.Background(), "film", "Tatort", 0); len(cs) != 0 || f.searches != 0 {
		t.Fatalf("switched off: %v, %d searches", cs, f.searches)
	}
	l := lookupOver(f, true)
	if p := l.Poster(context.Background(), "series", "Tatort", 0); p != "/t.jpg" {
		t.Errorf("series poster %q", p)
	}
	if p := l.Poster(context.Background(), "film", "Tatort", 0); p != "" {
		t.Errorf("a series is not a film: %q", p)
	}
}

type imgTMDB struct {
	tmdb.Client
	size, path string
}

func (i *imgTMDB) Image(_ context.Context, size, path string) ([]byte, string, error) {
	i.size, i.path = size, path
	return []byte("\x89PNG\r\n\x1a\nxx"), "image/png", nil
}

func TestBoxPictureIsServedFromTMDBOnlyForAStoredPath(t *testing.T) {
	c := &imgTMDB{}
	h := &LibraryHub{BoxImages: c}
	for path, want := range map[string]int{"/abc-1.jpg": 200, "/../x": 404, "http://evil/x.jpg": 404, "": 404} {
		rec := httptest.NewRecorder()
		h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", path, 240)
		if rec.Code != want {
			t.Errorf("%q: %d, want %d", path, rec.Code, want)
		}
	}
	if c.size != "w185" || c.path != "/abc-1.jpg" {
		t.Errorf("asked %s %s", c.size, c.path)
	}
}

type sharedPics struct {
	stored map[string][]byte
	fetch  int
}

func (s *sharedPics) CachedImage(size, path string) ([]byte, string, bool) {
	b, ok := s.stored[size+path]
	return b, "image/png", ok
}

func (s *sharedPics) Image(_ context.Context, size, path string) ([]byte, string, error) {
	s.fetch++
	b := []byte("\x89PNG\r\n\x1a\nxx")
	s.stored[size+path] = b
	return b, "image/png", nil
}

func (s *sharedPics) FetchImage(_ context.Context, size, path string) ([]byte, string, error) {
	s.fetch++
	return []byte("\x89PNG\r\n\x1a\nxx"), "image/png", nil
}

func TestBoxPictureUsesTheSharedCacheOnce(t *testing.T) {
	p := &sharedPics{stored: map[string][]byte{}}
	h := &LibraryHub{Pictures: p}
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "/abc-1.jpg", 240)
		if rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	if p.fetch != 1 || len(p.stored) != 1 {
		t.Errorf("fetches %d, stored %d: the shared cache should be filled once", p.fetch, len(p.stored))
	}
}

// One title, one answer: the picture and the text come from the same result, and a film's year picks the film
// of that year, not the first or the best-known of all of that name.
func TestBoxLookupPosterAndDetailAreOneTitle(t *testing.T) {
	f := &fakeTMDB{results: []tmdb.Result{
		{Kind: "movie", ID: 1, Title: "Dracula", Year: 1992, Votes: 5000, PosterPath: "/old.jpg", Overview: "the 1992 film", Rating: 7.4},
		{Kind: "movie", ID: 2, Title: "Dracula", Year: 2020, Votes: 40, PosterPath: "", Overview: "the remake", Rating: 5.1},
		{Kind: "movie", ID: 3, Title: "Dracula", Year: 2020, Votes: 3, PosterPath: "/other.jpg", Overview: "a namesake", Rating: 3},
	}}
	l := lookupOver(f, true)
	ctx := context.Background()
	if p := l.Poster(ctx, "film", "Dracula", 1992); p != "/old.jpg" {
		t.Errorf("1992 poster %q", p)
	}
	if ov, rt := l.Detail(ctx, "film", "Dracula", 1992); ov != "the 1992 film" || rt != 7.4 {
		t.Errorf("1992 text %q %v", ov, rt)
	}
	// Of the two 2020 films the better-known one is the title; it has no picture, and no other one's is borrowed.
	if p := l.Poster(ctx, "film", "Dracula", 2020); p != "" {
		t.Errorf("a wrong picture is worse than none: %q", p)
	}
	if ov, _ := l.Detail(ctx, "film", "Dracula", 2020); ov != "the remake" {
		t.Errorf("2020 text %q", ov)
	}
	// Without a year a film is not told from its namesakes by the name: nothing, for the picture and the text.
	if p := l.Poster(ctx, "film", "Dracula", 0); p != "" {
		t.Errorf("no year, three films of the name: poster %q", p)
	}
	if ov, rt := l.Detail(ctx, "film", "Dracula", 0); ov != "" || rt != 0 {
		t.Errorf("no year, text %q", ov)
	}
	// One film of the name needs no year.
	one := lookupOver(&fakeTMDB{results: []tmdb.Result{{Kind: "movie", ID: 9, Title: "Fabled", Year: 2011, PosterPath: "/b.jpg", Overview: "x", Rating: 6}}}, true)
	if p := one.Poster(ctx, "film", "Fabled", 0); p != "/b.jpg" {
		t.Errorf("the only film of its name: %q", p)
	}
}

// The short memory of the box lookup is keyed by the question, not by the normalised name: another language is
// another answer, and "Fur" is not "Für".
func TestBoxLookupMemoryIsKeyedByTheQuestion(t *testing.T) {
	f := &fakeTMDB{results: []tmdb.Result{{Kind: "movie", ID: 1, Title: "Für Elise", Year: 2000}}}
	lang := "de"
	l := &TMDBBoxLookup{Client: f, Now: func() time.Time { return time.Unix(1000, 0) },
		Config: func(context.Context) (string, string, bool) { return "key", lang, true }}
	ctx := context.Background()
	l.Find(ctx, "film", "Für Elise", 2000)
	l.Find(ctx, "film", "Für Elise", 2000)
	if f.searches != 1 {
		t.Errorf("the same question twice: %d searches", f.searches)
	}
	l.Find(ctx, "film", "Fur Elise", 2000)
	if f.searches != 2 {
		t.Errorf("another spelling is another question: %d searches", f.searches)
	}
	lang = "en"
	l.Find(ctx, "film", "Für Elise", 2000)
	if f.searches != 3 {
		t.Errorf("another language is another question: %d searches", f.searches)
	}
}
