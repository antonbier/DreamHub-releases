package jellyfindriver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/contract"
)

func jellyfinFixture(driver library.Driver, films int) contract.Fixture {
	return contract.Fixture{
		Driver:   driver,
		Conn:     library.Conn{URL: mock.URL, Secret: mock.APIKey, UserID: mock.UserID},
		WrongKey: library.Conn{URL: mock.URL, Secret: "wrong", UserID: mock.UserID},
		Dead:     library.Conn{URL: "http://nowhere.invalid:1", Secret: mock.APIKey, UserID: mock.UserID},
		Sections: 2, FilmSection: mock.MoviesLibrary, Films: films, ShowSection: mock.SeriesLibrary, PageSize: 4,
		Film: mock.MovieID(2), Show: mock.SeriesID, Season: mock.SeasonID(1), Episode: mock.EpisodeID(1, 1),
		Continue: true, IDs: true,
	}
}

func embyFixture(driver library.Driver, films int) contract.Fixture {
	return contract.Fixture{
		Driver:   driver,
		Conn:     library.Conn{URL: mock.EmbyURL, Secret: mock.EmbyAPIKey, UserID: mock.UserID, Dialect: "emby"},
		WrongKey: library.Conn{URL: mock.EmbyURL, Secret: "wrong", UserID: mock.UserID, Dialect: "emby"},
		Dead:     library.Conn{URL: "http://nowhere.invalid:1", Secret: mock.EmbyAPIKey, UserID: mock.UserID, Dialect: "emby"},
		Sections: 2, FilmSection: mock.EmbyMoviesLibrary, Films: films, ShowSection: mock.EmbySeriesLibrary, PageSize: 4,
		Film: mock.EmbyMovieID(2), Show: mock.EmbySeriesID, Season: mock.EmbySeasonID(1), Episode: mock.EmbyEpisodeID(1, 1),
		Continue: true, IDs: true,
	}
}

// Both dialects pass the same behaviour suite on the small mocks; a web page
// and an answer over 64 MB are tried through the real client.
func TestContractOnTheMocks(t *testing.T) {
	t.Run("jellyfin", func(t *testing.T) { contract.Run(t, jellyfinFixture(New(mock.New(), "jellyfin"), 6)) })
	t.Run("emby", func(t *testing.T) { contract.Run(t, embyFixture(New(mock.NewEmby(), "emby"), 6)) })
}

func TestContractOnTheBigMocks(t *testing.T) {
	t.Run("jellyfin", func(t *testing.T) {
		contract.RunPaging(t, func(n int) contract.Fixture {
			return jellyfinFixture(New(mock.NewBig(n, 10), "jellyfin"), n)
		}, 10_000, 100_000)
	})
	t.Run("emby", func(t *testing.T) {
		contract.RunPaging(t, func(n int) contract.Fixture {
			return embyFixture(New(mock.NewBigEmby(n, 10), "emby"), n)
		}, 10_000, 100_000)
	})
}

func TestBigMocksWithFullContract(t *testing.T) {
	f := jellyfinFixture(New(mock.NewBig(25, 5), "jellyfin"), 25)
	f.PageSize = 7
	contract.Run(t, f)
	e := embyFixture(New(mock.NewBigEmby(25, 5), "emby"), 25)
	e.PageSize = 7
	contract.Run(t, e)
}

func TestAnswersThatAreNotJellyfins(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>NAS</html>"))
	}))
	defer web.Close()
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Items":[{"Id":"` + strings.Repeat("a", 32) + `","Name":"`))
		chunk := []byte(strings.Repeat("x", 1<<20))
		for range 66 {
			w.Write(chunk)
		}
		w.Write([]byte(`"}]}`))
	}))
	defer big.Close()
	real := New(jellyfin.NewHTTPClient("test"), "jellyfin")
	for name, url := range map[string]string{"web page": web.URL, "oversize": big.URL} {
		_, err := real.Sections(context.Background(), library.Conn{URL: url, Secret: "k", UserID: mock.UserID})
		if !errors.Is(err, library.ErrBadAnswer) || library.Offline(err) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestIdentifyNamesTheDialect(t *testing.T) {
	ctx := context.Background()
	j, err := New(mock.New(), "").Identify(ctx, library.Conn{URL: mock.URL})
	if err != nil || j.Dialect != "jellyfin" || j.ServerID == "" || j.Name == "" {
		t.Fatalf("%+v %v", j, err)
	}
	// The dialect comes from the server, not from the driver's setting or the
	// caller's guess.
	e, err := New(mock.NewEmby(), "jellyfin").Identify(ctx, library.Conn{URL: mock.EmbyURL, Secret: mock.EmbyAPIKey, Dialect: "jellyfin"})
	if err != nil || e.Dialect != "emby" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := New(mock.NewEmby(), "emby").Identify(ctx, library.Conn{URL: mock.EmbyURL, Secret: "wrong"}); !errors.Is(err, library.ErrUnauthorized) {
		t.Fatalf("a wrong key gave %v", err)
	}
	if got := New(mock.NewEmby(), "EMBY").Caps(); got.Dialect != "emby" || !got.PickAccount || !got.Guids || got.ScanPerSection {
		t.Fatalf("caps %+v", got)
	}
}

func TestMapping(t *testing.T) {
	ctx := context.Background()
	d := New(mock.New(), "jellyfin")
	c := library.Conn{URL: mock.URL, Secret: mock.APIKey, UserID: mock.UserID}

	// Played with no count still counts as watched once; a series is "show".
	f, err := d.Item(ctx, c, mock.MovieID(1))
	if err != nil || !f.Watched() || f.ViewCount != 1 || f.Type != "movie" {
		t.Fatalf("%+v %v", f, err)
	}
	if strings.Join(f.IDs, " ") != "tmdb:1001 imdb:tt0000001" {
		t.Fatalf("ids %v", f.IDs)
	}
	if v := f.Versions[0]; v.ID != "0" || v.Parts[0].Ref != mock.MovieID(1) || v.Resolution != "1080" {
		t.Fatalf("version %+v", v)
	}
	s, _ := d.Item(ctx, c, mock.SeriesID)
	if s.Type != "show" || len(s.IDs) != 1 || s.IDs[0] != "tmdb:70523" {
		t.Fatalf("%+v", s)
	}
	eps, _ := d.Children(ctx, c, mock.SeasonID(1))
	if len(eps[0].IDs) != 0 || eps[0].ShowRef != mock.SeriesID || eps[0].SeasonRef != mock.SeasonID(1) {
		t.Fatalf("episode %+v", eps[0])
	}
	// Films, series and music (listed so it can be chosen), kinds renamed.
	secs, _ := d.Sections(ctx, c)
	if len(secs) != 3 || secs[0].Kind != "movie" || secs[1].Kind != "show" || secs[2].Kind != "music" {
		t.Fatalf("%+v", secs)
	}
}

func TestProviderIDs(t *testing.T) {
	cases := []struct {
		typ  string
		in   map[string]string
		want string
	}{
		{"movie", map[string]string{"Imdb": "tt1", "Tmdb": "603", "Tvdb": "9"}, "tmdb:603 imdb:tt1 tvdb:9"},
		{"movie", map[string]string{"tmdb": "603", "IMDB": "tt1"}, "tmdb:603 imdb:tt1"},
		{"show", map[string]string{"Tvdb": " 78804 ", "Zap2It": "x"}, "tvdb:78804"},
		{"movie", map[string]string{"Tmdb": "", "Imdb": "a b", "Tvdb": "x:y"}, ""},
		{"episode", map[string]string{"Tvdb": "1"}, ""},
		{"season", map[string]string{"Tvdb": "1"}, ""},
		{"movie", nil, ""},
	}
	for _, c := range cases {
		if got := strings.Join(ids(c.typ, c.in), " "); got != c.want {
			t.Errorf("%s %v: got %q, want %q", c.typ, c.in, got, c.want)
		}
	}
}

// The real client pages with startIndex and limit, reads Emby's and
// Jellyfin's key spellings and keeps the key out of the URL.
func TestRealClientPagesAndReadsProviderIDs(t *testing.T) {
	var query, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/Items") {
			http.NotFound(w, r)
			return
		}
		query, auth = r.URL.RawQuery, r.Header.Get("Authorization")+r.Header.Get("X-Emby-Token")
		json.NewEncoder(w).Encode(map[string]any{"TotalRecordCount": 41, "Items": []map[string]any{{
			"Id": strings.Repeat("a", 32), "Name": "Matrix", "Type": "Movie", "ProductionYear": 1999,
			"ProviderIds": map[string]string{"Imdb": "tt0133093", "Tmdb": "603"},
			"UserData":    map[string]any{"Played": true},
		}}})
	}))
	defer srv.Close()
	d := New(jellyfin.NewHTTPClient("test"), "jellyfin")
	for _, dialect := range []string{"jellyfin", "emby"} {
		c := library.Conn{URL: srv.URL, Secret: "secretkey", UserID: strings.Repeat("1", 32), Dialect: dialect}
		items, next, total, err := d.Page(context.Background(), c, strings.Repeat("b", 32), "20", 1)
		if err != nil || total != 41 || next != "21" || len(items) != 1 {
			t.Fatalf("%s: %v %q %d %v", dialect, items, next, total, err)
		}
		if got := strings.Join(items[0].IDs, " "); got != "tmdb:603 imdb:tt0133093" || !items[0].Watched() {
			t.Fatalf("%s: ids %q, %+v", dialect, got, items[0])
		}
		// Emby spells its parameters with a capital letter.
		for _, want := range []string{"startindex=20", "limit=1", "includeitemtypes=movie%2cseries"} {
			if !strings.Contains(strings.ToLower(query), want) {
				t.Fatalf("%s: query %q lacks %s", dialect, query, want)
			}
		}
		if strings.Contains(query, "secretkey") || !strings.Contains(auth, "secretkey") {
			t.Fatalf("%s: the key must travel in a header only (query %q)", dialect, query)
		}
	}
}

func TestOpenSendsTheSourceAndRefusesOtherPaths(t *testing.T) {
	m := mock.New()
	d := New(m, "jellyfin")
	c := library.Conn{URL: mock.URL, Secret: mock.APIKey, UserID: mock.UserID}
	resp, err := d.Open(context.Background(), c, library.VersionRef{ItemRef: mock.MovieID(1), PartRef: mock.MovieID(1)}, "bytes=5-")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(m.Opens) != 1 || m.Opens[0].Range != "bytes=5-" || m.Opens[0].MediaSourceID != mock.MovieID(1) {
		t.Fatalf("%+v", m.Opens)
	}
	for _, bad := range []string{"/etc/passwd", "../x", "a b", strings.Repeat("a", 65)} {
		if _, err := d.Open(context.Background(), c, library.VersionRef{ItemRef: mock.MovieID(1), PartRef: bad}, ""); !errors.Is(err, library.ErrNotFound) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if len(m.Opens) != 1 {
		t.Fatal("a refused ref reached the server")
	}
}

func TestReportStates(t *testing.T) {
	m := mock.New()
	d := New(m, "jellyfin")
	c := library.Conn{URL: mock.URL, Secret: mock.APIKey, UserID: mock.UserID}
	for _, st := range []string{"start", "progress", "paused", "stopped"} {
		ev := library.PlayEvent{ItemRef: mock.MovieID(2), State: st, SessionID: "s", PositionMs: 5000,
			Version: library.VersionRef{PartRef: mock.MovieID(2)}}
		if err := d.Report(context.Background(), c, ev); err != nil {
			t.Fatal(err)
		}
	}
	got := m.ReportSnapshot()
	want := []struct {
		state  string
		paused bool
	}{{"start", false}, {"progress", false}, {"progress", true}, {"stopped", false}}
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].State != w.state || got[i].Event.Paused != w.paused || got[i].Event.MediaSourceID != mock.MovieID(2) || got[i].Event.PositionMs != 5000 {
			t.Fatalf("report %d: %+v", i, got[i])
		}
	}
	// A bad source id is dropped, the report still goes out.
	d.Report(context.Background(), c, library.PlayEvent{ItemRef: mock.MovieID(2), State: "progress", Version: library.VersionRef{PartRef: "/x"}})
	if g := m.ReportSnapshot(); g[len(g)-1].Event.MediaSourceID != "" {
		t.Fatalf("%+v", g[len(g)-1])
	}
}
