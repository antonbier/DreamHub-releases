package plexdriver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/contract"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/plex/mock"
)

func fixture(driver library.Driver, films int) contract.Fixture {
	good := library.Conn{URL: mock.URL, Secret: mock.Token}
	return contract.Fixture{
		Driver: driver, Conn: good,
		WrongKey: library.Conn{URL: mock.URL, Secret: "wrong"}, Dead: library.Conn{URL: "http://nowhere.invalid:1", Secret: mock.Token},
		Sections: 2, FilmSection: "1", Films: films, ShowSection: "2", PageSize: 4,
		Film: "102", Show: "201", Season: "211", Episode: "2111", Continue: true, IDs: true,
	}
}

func TestContractOnTheMock(t *testing.T) {
	f := fixture(New(mock.New()), 6)
	// An HTML page and an answer over 64 MB, through the real client.
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>NAS</html>"))
	}))
	defer web.Close()
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"MediaContainer":{"Directory":[{"title":"`))
		chunk := []byte(strings.Repeat("x", 1<<20))
		for range 66 {
			w.Write(chunk)
		}
		w.Write([]byte(`"}]}}`))
	}))
	defer big.Close()
	// The mock cannot answer those; the real client in a second driver does.
	real := New(plex.NewHTTPClient("test"))
	t.Run("mock", func(t *testing.T) { contract.Run(t, f) })
	t.Run("answers that are not Plex's", func(t *testing.T) {
		for name, url := range map[string]string{"web page": web.URL, "oversize": big.URL} {
			_, err := real.Sections(context.Background(), library.Conn{URL: url, Secret: "k"})
			if !errors.Is(err, library.ErrBadAnswer) || library.Offline(err) {
				t.Fatalf("%s: %v", name, err)
			}
		}
	})
}

func TestContractOnTheBigMock(t *testing.T) {
	contract.RunPaging(t, func(films int) contract.Fixture {
		return fixture(New(mock.NewBig(films, 10)), films)
	}, 10_000, 100_000)
}

func TestBigMockWithFullContract(t *testing.T) {
	// The big mock hands the old fixtures' keys on, so the whole behaviour
	// suite runs on it too (its film section is the generated one).
	f := fixture(New(mock.NewBig(25, 5)), 25)
	f.PageSize = 7
	contract.Run(t, f)
}

func TestGuidForms(t *testing.T) {
	cases := []struct {
		typ  string
		in   []string
		want string
	}{
		{"movie", []string{"tmdb://603", "imdb://tt0133093", "tvdb://77"}, "tmdb:603 imdb:tt0133093 tvdb:77"},
		{"movie", []string{"com.plexapp.agents.themoviedb://603?lang=en", "com.plexapp.agents.imdb://tt0133093?lang=de"}, "tmdb:603 imdb:tt0133093"},
		{"show", []string{"com.plexapp.agents.thetvdb://78804?lang=en", "tvdb://78804"}, "tvdb:78804"},
		{"show", []string{"com.plexapp.agents.thetvdb://78804/1/2?lang=en"}, "tvdb:78804"},
		{"movie", []string{"plex://movie/5d776b59ad5437001f79c6f8", "local://123", "com.plexapp.agents.none://abc", "tmdb://", "garbage"}, ""},
		{"episode", []string{"tvdb://999"}, ""},
		{"movie", nil, ""},
	}
	for _, c := range cases {
		if got := strings.Join(ParseGuids(c.typ, c.in), " "); got != c.want {
			t.Errorf("%s %v: got %q, want %q", c.typ, c.in, got, c.want)
		}
	}
}

func TestInstanceID(t *testing.T) {
	if got := library.InstanceID("plex", "ABC123def"); got != "plex-abc123def" {
		t.Fatal(got)
	}
	if library.InstanceID("plex", "///") != "" {
		t.Fatal("an id without usable characters must give none")
	}
	if got := library.InstanceID("jellyfin", strings.Repeat("a", 200)); len(got) != 80 {
		t.Fatalf("len %d", len(got))
	}
}

// The real client sends includeGuids and reads both spellings of the guid key
// without one overwriting the other.
func TestRealClientReadsGuidsAndPages(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/sections/1/all" {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.RawQuery
		json.NewEncoder(w).Encode(map[string]any{"MediaContainer": map[string]any{"size": 1, "totalSize": 41, "Metadata": []map[string]any{{
			"ratingKey": "7", "type": "movie", "title": "Matrix", "year": 1999,
			"guid":  "com.plexapp.agents.themoviedb://603?lang=en",
			"Guid":  []map[string]string{{"id": "imdb://tt0133093"}, {"id": "tmdb://603"}},
			"Media": []map[string]any{{"container": "mkv", "Part": []map[string]any{{"id": 1, "key": "/library/parts/1/file.mkv"}}}},
		}}}})
	}))
	defer srv.Close()
	d := New(plex.NewHTTPClient("test"))
	items, next, total, err := d.Page(context.Background(), library.Conn{URL: srv.URL, Secret: "k"}, "1", "20", 1)
	if err != nil || total != 41 || next != "21" || len(items) != 1 {
		t.Fatalf("%v %q %d %v", items, next, total, err)
	}
	if got := strings.Join(items[0].IDs, " "); got != "imdb:tt0133093 tmdb:603" {
		t.Fatalf("ids %q", got)
	}
	for _, want := range []string{"includeGuids=1", "X-Plex-Container-Start=20", "X-Plex-Container-Size=1"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q lacks %s", gotQuery, want)
		}
	}
}

func TestOpenForwardsRange(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Range")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("x"))
	}))
	defer srv.Close()
	d := New(plex.NewHTTPClient("test"))
	resp, err := d.Open(context.Background(), library.Conn{URL: srv.URL, Secret: "k"},
		library.VersionRef{ItemRef: "1", PartRef: "/library/parts/1/file.mkv"}, "bytes=100-")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got != "bytes=100-" || resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range %q status %d", got, resp.StatusCode)
	}
}

func TestScanAllNamesFilmAndSeriesSectionsOnly(t *testing.T) {
	m := mock.New()
	if err := New(m).Scan(context.Background(), library.Conn{URL: mock.URL, Secret: mock.Token}, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.Scanned, ",") != "1,2" {
		t.Fatalf("scanned %v", m.Scanned)
	}
}

func TestReportScrobblesOnlyAStopAtTheFullLength(t *testing.T) {
	m := mock.New()
	d := New(m)
	c := library.Conn{URL: mock.URL, Secret: mock.Token}
	ctx := context.Background()
	rep := func(state string, pos int64) {
		t.Helper()
		if err := d.Report(ctx, c, library.PlayEvent{ItemRef: "102", State: state, PositionMs: pos, DurationMs: 5000}); err != nil {
			t.Fatal(err)
		}
	}
	rep("progress", 5000)
	rep("paused", 5000)
	rep("stopped", 4000) // a stop in the middle only keeps the position
	if len(m.Watched) != 0 {
		t.Fatalf("marked seen too early: %v", m.Watched)
	}
	rep("stopped", 5000)
	if len(m.Watched) != 1 || !strings.HasPrefix(m.Watched[0], "102") {
		t.Fatalf("watched = %v, want 102 once", m.Watched)
	}
	if n := len(m.TimelineSnapshot()); n != 4 {
		t.Fatalf("timeline calls = %d, want 4", n)
	}
}
