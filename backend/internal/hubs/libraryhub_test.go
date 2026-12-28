package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	plexclient "github.com/antonbier/DreamHub/backend/internal/plex"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// cfgSource is the settings of the test: which slots are configured.
type cfgSource struct {
	mu   sync.Mutex
	cfgs []instances.Config
}

func (s *cfgSource) Configs(context.Context) ([]instances.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]instances.Config(nil), s.cfgs...), nil
}

type libEnv struct {
	src *cfgSource
	hub *LibraryHub
	srv *httptest.Server
	st  *store.Store
	// pending is the id of the last previewed plan a test applies.
	pending string
}

func plexCfg() instances.Config {
	return instances.Config{Slot: "plex", Kind: "plex", Addresses: []string{pmock.URL}, Secret: pmock.Token}
}

func jellyfinCfg() instances.Config {
	return instances.Config{Slot: "jellyfin", Kind: "jellyfin", Addresses: []string{jmock.URL}, Secret: jmock.APIKey, UserID: jmock.UserID}
}

func embyCfg() instances.Config {
	c := jellyfinCfg()
	c.Addresses, c.Secret, c.Dialect = []string{jmock.EmbyURL}, jmock.EmbyAPIKey, "emby"
	return c
}

func newLibEnv(t *testing.T, drivers []library.Driver, cfgs ...instances.Config) *libEnv {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	x := index.New(st.DB())
	x.Pause = 0
	src := &cfgSource{cfgs: cfgs}
	h := &LibraryHub{
		Index:     x,
		Instances: instances.New(st.DB(), src, drivers...),
		Images:    &enrich.ImageCache{Dir: t.TempDir(), MaxBytes: 1 << 20},
	}
	mux := http.NewServeMux()
	h.Mount(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &libEnv{src: src, hub: h, srv: srv, st: st}
}

func (e *libEnv) get(t *testing.T, path string, want int, out any) []byte {
	t.Helper()
	resp, err := http.Get(e.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b []byte
	b, _ = readAll(resp)
	if resp.StatusCode != want {
		t.Fatalf("GET %s: %d, want %d: %s", path, resp.StatusCode, want, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("GET %s: %v: %s", path, err, b)
		}
	}
	return b
}

func readAll(r *http.Response) ([]byte, error) {
	var sb strings.Builder
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			return []byte(sb.String()), nil
		}
	}
}

// Both drivers behind the same routes: every check runs for Plex and for
// Jellyfin / Emby, and none of them looks at the kind.
type libCase struct {
	name    string
	driver  library.Driver
	cfg     instances.Config
	idPart  string // what the instance id starts with
	letter  string // the source letter of the TV view
	series  string // the title of the one series in the mock
	hasFilm string // a film the mock has
}

func libCases() []libCase {
	return []libCase{
		{name: "plex", driver: plexdriver.New(pmock.New()), cfg: plexCfg(), idPart: "plex-", letter: "P", series: "Dark"},
		{name: "jellyfin", driver: jellyfindriver.New(jmock.New(), "jellyfin"), cfg: jellyfinCfg(), idPart: "jellyfin-", letter: "J", series: "Dark"},
		{name: "emby", driver: jellyfindriver.New(jmock.NewEmby(), "emby"), cfg: embyCfg(), idPart: "jellyfin-", letter: "J", series: "Dark"},
	}
}

type viewRows struct {
	Items []struct {
		Instance string `json:"instance"`
		Ref      string `json:"ref"`
		Kind     string `json:"kind"`
		Title    string `json:"title"`
		Poster   string `json:"poster"`
		Watched  bool   `json:"watched"`
	} `json:"items"`
	Next  string `json:"next"`
	Total int    `json:"total"`
	Meta  []struct {
		Instance string `json:"instance"`
		SyncedAt int64  `json:"syncedAt"`
	} `json:"meta"`
}

func TestLibraryRoutesOnBothDrivers(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
			ctx := context.Background()

			// Before the first answer the server has no id: it is listed as
			// pending, never as an id made up from the address.
			var list struct {
				Instances []struct {
					ID      string `json:"id"`
					Kind    string `json:"kind"`
					Name    string `json:"name"`
					Online  bool   `json:"online"`
					Pending bool   `json:"pending"`
					Items   int    `json:"items"`
				} `json:"instances"`
			}
			e.get(t, "/api/v1/library/instances", 200, &list)
			if len(list.Instances) != 1 || !strings.HasPrefix(list.Instances[0].ID, tc.idPart) || list.Instances[0].Pending {
				t.Fatalf("instances: %+v", list.Instances)
			}
			id := list.Instances[0].ID
			if strings.Contains(string(e.get(t, "/api/v1/library/instances", 200, nil)), tc.cfg.Secret) {
				t.Fatal("the key is in the instance list")
			}

			e.hub.Refresh(ctx)

			var st struct {
				ID       string `json:"id"`
				Online   bool   `json:"online"`
				Items    int    `json:"items"`
				SyncedAt int64  `json:"syncedAt"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/status", 200, &st)
			if !st.Online || st.Items == 0 || st.SyncedAt == 0 {
				t.Fatalf("status after a sweep: %+v", st)
			}
			e.get(t, "/api/v1/library/instances/nope-1/status", 404, nil)

			var libs struct {
				Libraries []struct{ ID, Title, Kind string } `json:"libraries"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/libraries", 200, &libs)
			if len(libs.Libraries) != 3 { // films and series, and music (listed to be chosen, never indexed)
				t.Fatalf("libraries: %+v", libs.Libraries)
			}

			// The list, its filters and the cursor.
			var all viewRows
			e.get(t, "/api/v1/library/items?limit=200", 200, &all)
			if len(all.Items) != st.Items || all.Total != st.Items {
				t.Fatalf("items %d, total %d, status %d", len(all.Items), all.Total, st.Items)
			}
			var films, series viewRows
			e.get(t, "/api/v1/library/items?tab=films&limit=200", 200, &films)
			e.get(t, "/api/v1/library/items?tab=series&limit=200", 200, &series)
			if len(films.Items) == 0 || len(series.Items) != 1 || series.Items[0].Title != tc.series || len(films.Items)+1 != len(all.Items) {
				t.Fatalf("films %d, series %+v", len(films.Items), series.Items)
			}
			var p1, p2 viewRows
			e.get(t, "/api/v1/library/items?limit=2", 200, &p1)
			e.get(t, "/api/v1/library/items?limit=2&after="+url.QueryEscape(p1.Next), 200, &p2)
			if len(p1.Items) != 2 || p1.Next == "" || len(p2.Items) == 0 || p2.Items[0].Ref == p1.Items[0].Ref || p2.Items[0].Ref == p1.Items[1].Ref {
				t.Fatalf("paging: %+v then %+v", p1.Items, p2.Items)
			}
			e.get(t, "/api/v1/library/items?sort=nonsense", 400, nil)
			e.get(t, "/api/v1/library/items?after=not-a-cursor", 400, nil)

			var found viewRows
			e.get(t, "/api/v1/library/search?q=dar", 200, &found)
			if len(found.Items) != 1 || found.Items[0].Title != tc.series {
				t.Fatalf("search: %+v", found.Items)
			}

			// One item and its children.
			showRef := series.Items[0].Ref
			var one struct {
				Item struct {
					Ref, Type, Title, Instance string
					Versions                   []any
				} `json:"item"`
				Meta struct {
					Online bool `json:"online"`
				} `json:"meta"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+showRef, 200, &one)
			if one.Item.Title != tc.series || one.Item.Instance != id || !one.Meta.Online {
				t.Fatalf("item: %+v", one)
			}
			var seasons struct {
				Items []struct{ Ref, Type string } `json:"items"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+showRef+"/children", 200, &seasons)
			if len(seasons.Items) < 2 || seasons.Items[0].Type != "season" {
				t.Fatalf("seasons: %+v", seasons.Items)
			}
			var eps struct {
				Items []struct{ Type string } `json:"items"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+seasons.Items[0].Ref+"/children", 200, &eps)
			if len(eps.Items) == 0 || eps.Items[0].Type != "episode" {
				t.Fatalf("episodes: %+v", eps.Items)
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/does-not-exist", 404, nil)

			// Continue watching, merged.
			var cont struct {
				Items []struct{ Instance, Ref string } `json:"items"`
			}
			e.get(t, "/api/v1/library/continue", 200, &cont)
			if len(cont.Items) == 0 || cont.Items[0].Instance != id {
				t.Fatalf("continue: %+v", cont.Items)
			}

			// Pictures: scaled by the server, then served from the one cache.
			img := "/api/v1/library/image?w=240&k=" + url.QueryEscape(id+":"+showRef)
			b1 := e.get(t, img, 200, nil)
			if len(b1) == 0 {
				t.Fatal("empty picture")
			}
			e.get(t, "/api/v1/library/image?w=999&k="+url.QueryEscape(id+":"+showRef), 404, nil)
			e.get(t, "/api/v1/library/image?w=240&instance="+id+"&kind=poster&ref=/etc/passwd", 404, nil)
			e.get(t, "/api/v1/library/image?w=240&instance=unknown&kind=poster&ref=1", 404, nil)

			// "Already in a library" comes from the index, a title at a time.
			in := e.hub.InLibrary(ctx)
			if !in(films.Items[0].Title) || !in(strings.ToUpper(films.Items[0].Title)) || in("A Film Nobody Has") || in("") {
				t.Fatalf("InLibrary of %q", films.Items[0].Title)
			}
			if in(tc.series) {
				t.Fatal("a series is not a film in the library")
			}
		})
	}
}

// With the server off, every read is answered from the index.
func TestLibraryReadsWhileTheServerIsOff(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			var down bool
			drv := &switchable{Driver: tc.driver, down: &down}
			e := newLibEnv(t, []library.Driver{drv}, tc.cfg)
			ctx := context.Background()
			e.hub.Refresh(ctx)
			var list struct {
				Instances []struct{ ID string } `json:"instances"`
			}
			e.get(t, "/api/v1/library/instances", 200, &list)
			id := list.Instances[0].ID
			var series viewRows
			e.get(t, "/api/v1/library/items?tab=series", 200, &series)
			ref := series.Items[0].Ref

			// Read once while it is on, so the page and its seasons are stored.
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+ref, 200, nil)
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+ref+"/children", 200, nil)

			down = true
			var one struct {
				Item struct{ Title string } `json:"item"`
				Meta struct {
					Online   bool  `json:"online"`
					SyncedAt int64 `json:"syncedAt"`
				} `json:"meta"`
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+ref, 200, &one)
			if one.Item.Title != tc.series || one.Meta.Online || one.Meta.SyncedAt == 0 {
				t.Fatalf("stored item while off: %+v", one)
			}
			e.get(t, "/api/v1/library/instances/"+id+"/items/"+ref+"/children", 200, nil)
			// Something never read has nothing stored: offline, not "not found".
			e.get(t, "/api/v1/library/instances/"+id+"/items/never-read", 502, nil)
			e.get(t, "/api/v1/library/items?tab=films", 200, nil)
			// Nothing is asked of the server for a list or a search.
		})
	}
}

// switchable makes a driver unreachable on demand.
type switchable struct {
	library.Driver
	down *bool
}

func (s *switchable) Item(ctx context.Context, c library.Conn, ref string) (library.Item, error) {
	if *s.down {
		return library.Item{}, library.ErrUnreachable
	}
	return s.Driver.Item(ctx, c, ref)
}

func (s *switchable) Children(ctx context.Context, c library.Conn, ref string) ([]library.Item, error) {
	if *s.down {
		return nil, library.ErrUnreachable
	}
	return s.Driver.Children(ctx, c, ref)
}

func (s *switchable) Image(ctx context.Context, c library.Conn, r library.ImageRef, w, h int) ([]byte, string, error) {
	if *s.down {
		return nil, "", library.ErrUnreachable
	}
	return s.Driver.Image(ctx, c, r, w, h)
}

// The compact view: codes, short fields, a version, 20 per page.
// A quiet library (nothing added for months) still fills the "new" row with its latest additions, up to tvNewMin
// cards, and none of them carries the *new* badge (the row used to show one card, or none).
func TestLibraryTVNewRowFillsUpInAQuietLibrary(t *testing.T) {
	tc := libCases()[0]
	e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
	ctx := context.Background()
	e.hub.Now = func() time.Time { return time.Now() }
	e.hub.Refresh(ctx)
	var fresh, quiet struct {
		Items []struct {
			T  string `json:"t"`
			Nw bool   `json:"nw"`
		} `json:"items"`
	}
	e.get(t, "/api/v1/library/tv/rows/new", 200, &fresh)
	e.hub.Now = func() time.Time { return time.Now().Add(400 * 24 * time.Hour) }
	e.get(t, "/api/v1/library/tv/rows/new", 200, &quiet)
	if len(quiet.Items) == 0 || len(quiet.Items) > tvNewMin {
		t.Fatalf("quiet library: %d cards, want 1 to %d", len(quiet.Items), tvNewMin)
	}
	if len(quiet.Items) < len(fresh.Items) {
		t.Fatalf("quiet library shows fewer cards (%d) than a busy one (%d)", len(quiet.Items), len(fresh.Items))
	}
	for _, c := range quiet.Items {
		if c.Nw {
			t.Fatalf("%q carries the new badge in a library nothing was added to for a year", c.T)
		}
	}
}

func TestLibraryTVView(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
			ctx := context.Background()
			e.hub.Now = func() time.Time { return time.Now() }
			e.hub.Refresh(ctx)

			var home struct {
				V    int `json:"v"`
				Rows []struct {
					ID    string `json:"id"`
					Items []struct {
						K string `json:"k"`
						T string `json:"t"`
						I string `json:"i"`
						W int    `json:"w"`
						P int    `json:"p"`
						S string `json:"s"`
						N string `json:"n"`
					} `json:"items"`
				} `json:"rows"`
			}
			raw := e.get(t, "/api/v1/library/tv/home", 200, &home)
			if home.V != 1 || len(home.Rows) > 6 || len(home.Rows) < 4 {
				t.Fatalf("home: %s", raw)
			}
			if len(raw) > 15<<10 {
				t.Fatalf("home is %d bytes, the budget is 15 KB", len(raw))
			}
			ids := ""
			for _, r := range home.Rows {
				ids += r.ID + " "
				if len(r.Items) > 20 {
					t.Fatalf("row %s has %d cards", r.ID, len(r.Items))
				}
				for _, c := range r.Items {
					if c.S != tc.letter || c.K == "" || c.T == "" {
						t.Fatalf("card of row %s: %+v", r.ID, c)
					}
				}
			}
			if ids != "continue new series films " {
				t.Fatalf("rows: %s", ids)
			}
			// An episode in "continue" is named by a code, never a sentence.
			for _, r := range home.Rows {
				for _, c := range r.Items {
					if c.N != "" && !(strings.HasPrefix(c.N, "S") && strings.Contains(c.N, "E")) {
						t.Fatalf("next episode %q is not a code", c.N)
					}
				}
			}
			var seriesRow struct {
				V     int `json:"v"`
				Items []struct{ K, T string }
				Next  string `json:"next"`
			}
			e.get(t, "/api/v1/library/tv/rows/series", 200, &seriesRow)
			if len(seriesRow.Items) != 1 || seriesRow.Items[0].T != tc.series || seriesRow.V != 1 {
				t.Fatalf("series row: %+v", seriesRow)
			}
			// The Mediathek's own choices: sort, state, decade, source; the watchlist tab; the sources named.
			var wl struct {
				Items []struct{ K, T string }
			}
			e.get(t, "/api/v1/library/tv/rows/watchlist", 200, &wl)
			var named struct {
				Items []struct{ K, T string }
				Names map[string]string `json:"names"`
				Off   []string          `json:"off"`
			}
			e.get(t, "/api/v1/library/tv/rows/series?sort=title&state=unwatched&decade=1990&src="+tc.letter, 200, &named)
			if named.Names[tc.letter] == "" || named.Off == nil {
				t.Fatalf("source names: %+v", named)
			}
			e.get(t, "/api/v1/library/tv/rows/series?src=Z", 200, &named) // no such source: an empty list, not an error
			if len(named.Items) != 0 {
				t.Fatalf("unknown source: %+v", named)
			}
			e.get(t, "/api/v1/library/tv/rows/series?sort=nonsense", 400, nil)
			var genres struct {
				Items []string `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/genres", 200, &genres)
			if genres.Items == nil {
				t.Fatal("genres: no list")
			}
			var years struct {
				Items []int `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/years", 200, &years)
			if years.Items == nil {
				t.Fatal("years: no list")
			}
			e.get(t, "/api/v1/library/tv/rows/series?from=2010&to=2019", 200, &named)
			e.get(t, "/api/v1/library/tv/rows/films?after=garbage", 400, nil)

			var found struct {
				Items []struct{ K, T string } `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/search?q=dar", 200, &found)
			if len(found.Items) != 1 {
				t.Fatalf("search: %+v", found.Items)
			}

			var d struct {
				K   string `json:"k"`
				T   string `json:"t"`
				V   int    `json:"v"`
				Src []struct {
					S    string `json:"s"`
					Name string `json:"name"`
					On   bool   `json:"on"`
				} `json:"src"`
				Ep []struct {
					N   string `json:"n"`
					Src string `json:"src"`
					K   string `json:"k"`
					I   string `json:"i"`
				} `json:"ep"`
				Se []struct {
					N int    `json:"n"`
					K string `json:"k"`
				} `json:"se"`
				Sn int `json:"sn"`
			}
			e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K), 200, &d)
			if d.T != tc.series || d.V != 1 || len(d.Src) != 1 || d.Src[0].S != tc.letter || !d.Src[0].On || len(d.Ep) == 0 || d.Ep[0].N == "" || d.Ep[0].Src != tc.letter {
				t.Fatalf("detail: %+v", d)
			}
			if d.Ep[0].K == "" || len(d.Se) == 0 || d.Se[0].K == "" {
				t.Fatalf("episode keys and seasons: %+v", d)
			}
			// The watchlist (the TV's Merkliste): off at first, on after the TV set it, off after it took it away.
			e.hub.Store = e.st
			tvList := func(on bool) {
				body := `{"key":"` + found.Items[0].K + `","on":` + strconv.FormatBool(on) + `}`
				resp, err := http.Post(e.srv.URL+"/api/v1/library/tv/watchlist", "application/json", strings.NewReader(body))
				if err != nil || resp.StatusCode != 200 {
					t.Fatalf("watchlist on=%v: %v %v", on, err, resp)
				}
				resp.Body.Close()
				var w struct {
					Wl bool `json:"wl"`
				}
				e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K), 200, &w)
				if w.Wl != on {
					t.Fatalf("wl after on=%v: %v", on, w.Wl)
				}
			}
			tvList(true)
			tvList(false)
			// An episode that has a still names it (`i`); the image route serves it by `e`, landscape, and refuses nonsense.
			if d.Ep[0].I != "" {
				e.get(t, "/api/v1/library/image?w=240&e="+url.QueryEscape(d.Ep[0].I), 200, nil)
			}
			e.get(t, "/api/v1/library/image?w=240&e=garbage", 404, nil)
			// A season of the list can be asked for; a bad number is a 400.
			var d2 struct {
				Sn int                  `json:"sn"`
				Ep []struct{ K string } `json:"ep"`
			}
			e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K)+"?season="+strconv.Itoa(d.Se[0].N), 200, &d2)
			if d2.Sn != d.Se[0].N || len(d2.Ep) == 0 {
				t.Fatalf("season: %+v", d2)
			}
			e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K)+"?season=x", 400, nil)
			// The *All* tile: every episode of the series, filtered by state, a page at a time.
			var all struct {
				Ep   []struct{ K, N string }
				Next string
			}
			e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K)+"?season=all", 200, &all)
			if len(all.Ep) == 0 || all.Ep[0].N == "" {
				t.Fatalf("all seasons: %+v", all)
			}
			e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(found.Items[0].K)+"?season=all&state=nonsense&after=garbage", 200, nil)
			e.get(t, "/api/v1/library/tv/title/garbage", 404, nil)
			// The picture of a card, by its key.
			e.get(t, "/api/v1/library/image?w=120&k="+url.QueryEscape(found.Items[0].K), 200, nil)
		})
	}
}

// Both servers at once: the same routes, no branch on the kind.
func TestLibraryTwoServersTogether(t *testing.T) {
	cs := libCases()
	e := newLibEnv(t, []library.Driver{cs[0].driver, cs[1].driver}, cs[0].cfg, cs[1].cfg)
	e.hub.Refresh(context.Background())
	var list struct {
		Instances []struct{ ID, Kind string } `json:"instances"`
	}
	e.get(t, "/api/v1/library/instances", 200, &list)
	if len(list.Instances) != 2 || list.Instances[0].ID == list.Instances[1].ID {
		t.Fatalf("instances: %+v", list.Instances)
	}
	var all, one viewRows
	e.get(t, "/api/v1/library/items?limit=200", 200, &all)
	e.get(t, "/api/v1/library/items?limit=200&instance="+list.Instances[0].ID, 200, &one)
	if len(one.Items) == 0 || len(all.Items) <= len(one.Items) {
		t.Fatalf("all %d, first only %d", len(all.Items), len(one.Items))
	}
	for _, it := range one.Items {
		if it.Instance != list.Instances[0].ID {
			t.Fatalf("a row of another server: %+v", it)
		}
	}
}

// A large library is read page by page through the route: every film comes
// exactly once, in order, and the cursor never repeats or skips. 30 000 films
// are 150 pages, enough to prove the cursor; the heap and size budgets of 100 000
// are checked in internal/library/index (big_test.go).
func TestLibraryLargeLibraryPagesThroughTheRoute(t *testing.T) {
	if testing.Short() {
		t.Skip("30 000 items")
	}
	const n = 30_000
	big := pmock.NewBig(n, 0)
	e := newLibEnv(t, []library.Driver{plexdriver.New(big)}, plexCfg())
	e.hub.Refresh(context.Background())

	seen := make(map[string]bool, n)
	var last, cur string
	pages := 0
	for {
		var p viewRows
		path := "/api/v1/library/items?limit=200"
		if cur != "" {
			path += "&after=" + url.QueryEscape(cur)
		}
		e.get(t, path, 200, &p)
		pages++
		if pages == 1 && p.Total != n {
			t.Fatalf("total %d, want %d", p.Total, n)
		}
		if len(p.Items) > 200 {
			t.Fatalf("page of %d", len(p.Items))
		}
		for _, it := range p.Items {
			if seen[it.Ref] {
				t.Fatalf("%s came twice", it.Ref)
			}
			seen[it.Ref] = true
			last = it.Title
		}
		if p.Next == "" {
			break
		}
		cur = p.Next
	}
	if len(seen) != n || pages != n/200 {
		t.Fatalf("%d films in %d pages (last %q)", len(seen), pages, last)
	}
}

// setConfig replaces the settings of the test.
func (e *libEnv) setConfig(cfgs ...instances.Config) {
	e.src.mu.Lock()
	e.src.cfgs = cfgs
	e.src.mu.Unlock()
}

// instanceID is the id the slot has been bound to.
func (e *libEnv) instanceID(t *testing.T, slot string) string {
	t.Helper()
	id, err := e.hub.Instances.Bound(context.Background(), slot)
	if err != nil || id == "" {
		t.Fatalf("slot %s is not bound: %q %v", slot, id, err)
	}
	return id
}

func plexCfgWith(libs map[string]bool) instances.Config {
	c := plexCfg()
	c.Libraries = libs
	return c
}

func plexOffline() error { return library.ErrUnreachable }

// The TV's "mark as seen" preview: a card key in, a plan token and lines out; nothing
// is changed before the plan is applied.
func TestLibraryTVWatchedPlan(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
			ctx := context.Background()
			e.hub.Now = func() time.Time { return time.Now() }
			e.hub.Refresh(ctx)
			e.hub.Plans = plan.NewService(e.st, time.Now)
			user, _ := e.st.EnsureDefaultUser(ctx)
			post := func(body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", "/api/v1/library/tv/watched/plan", strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
				rec := httptest.NewRecorder()
				e.hub.tvWatchedPlan(rec, r)
				return rec
			}
			if rec := post(`{`); rec.Code != 400 {
				t.Fatalf("bad body: %d", rec.Code)
			}
			if rec := post(`{"key":"garbage"}`); rec.Code != 404 {
				t.Fatalf("garbage key: %d", rec.Code)
			}
			var found struct {
				Items []struct {
					K string `json:"k"`
					W int    `json:"w"`
				} `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/rows/films", 200, &found)
			for _, it := range found.Items {
				if it.W == 2 { // "Mark as unseen" plans the way back; an unseen title has nothing to undo
					if rec := post(`{"key":` + strconv.Quote(it.K) + `,"watched":false}`); rec.Code != 200 {
						t.Fatalf("unseen plan for %s: %d %s", it.K, rec.Code, rec.Body)
					}
					continue // already seen: "nothing to change" for the plan to seen
				}
				if rec := post(`{"key":` + strconv.Quote(it.K) + `,"watched":false}`); rec.Code != 409 {
					t.Fatalf("an unseen title has nothing to mark unseen: %d %s", rec.Code, rec.Body)
				}
				rec := post(`{"key":` + strconv.Quote(it.K) + `}`)
				if rec.Code != 200 {
					t.Fatalf("plan for %s: %d %s", it.K, rec.Code, rec.Body)
				}
				var out struct {
					V      int      `json:"v"`
					Token  string   `json:"token"`
					Lines  []string `json:"lines"`
					N      int      `json:"n"`
					Server string   `json:"server"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.V != 1 || out.Token == "" || len(out.Lines) < 2 || out.N < 1 || out.Server == "" {
					t.Fatalf("answer: %v %s", err, rec.Body)
				}
				return
			}
			t.Skip("no unseen film in this driver's fixture")
		})
	}
}

// reportingDriver records what the hub tells the server about playback.
type reportingDriver struct {
	library.Driver
	mu     sync.Mutex
	events []library.PlayEvent
}

func (d *reportingDriver) Report(_ context.Context, _ library.Conn, ev library.PlayEvent) error {
	d.mu.Lock()
	d.events = append(d.events, ev)
	d.mu.Unlock()
	return nil
}

func (d *reportingDriver) got() []library.PlayEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]library.PlayEvent(nil), d.events...)
}

type playBox struct {
	webcontrol.Client
	played []string
	starts []int64
	audio  []bool
}

func (b *playBox) PlayMovie(ctx context.Context, sref, _ string, startMs int64) error {
	b.played = append(b.played, sref)
	b.starts = append(b.starts, startMs)
	b.audio = append(b.audio, webcontrol.AudioOnly(ctx))
	return nil
}

// The TV's play: a card key in, the box's player started through a ticket, the
// ticket back; the observer's reports reach the server; "end" answers the next
// episode (or none at the last one, or none when the setting is off).
func TestLibraryTVPlayAndProgress(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			rd := &reportingDriver{Driver: tc.driver}
			cfg := tc.cfg
			cfg.PlayOnBox = true
			e := newLibEnv(t, []library.Driver{rd}, cfg)
			ctx := context.Background()
			box := &playBox{}
			e.hub.WC = box
			e.hub.StreamBase = "http://127.0.0.1:8765"
			e.hub.Refresh(ctx)
			user, _ := e.st.EnsureDefaultUser(ctx)
			post := func(h http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
				rec := httptest.NewRecorder()
				h(rec, r)
				return rec
			}
			if rec := post(e.hub.tvPlay, "/x", `{`); rec.Code != 400 {
				t.Fatalf("bad body: %d", rec.Code)
			}
			if rec := post(e.hub.tvPlay, "/x", `{"key":"garbage"}`); rec.Code != 404 {
				t.Fatalf("garbage key: %d", rec.Code)
			}

			// The first episode of the series in the fixture.
			var found struct {
				Items []struct {
					K string `json:"k"`
				} `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/rows/series", 200, &found)
			var show struct {
				Ep []struct {
					K string `json:"k"`
				} `json:"ep"`
			}
			var first string
			for _, c := range found.Items {
				e.get(t, "/api/v1/library/tv/title/"+url.PathEscape(c.K), 200, &show)
				if len(show.Ep) >= 2 {
					first = show.Ep[0].K
					break
				}
			}
			if first == "" {
				t.Skip("no series with two episodes in this fixture")
			}
			rec := post(e.hub.tvPlay, "/x", `{"key":`+strconv.Quote(first)+`,"start":0}`)
			if rec.Code != 200 {
				t.Fatalf("play: %d %s", rec.Code, rec.Body)
			}
			var pl struct {
				V    int    `json:"v"`
				T    string `json:"t"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &pl); err != nil || pl.V != 1 || pl.T == "" || pl.Name == "" {
				t.Fatalf("answer: %v %s", err, rec.Body)
			}
			if len(box.played) != 1 || !strings.Contains(box.played[0], "/api/v1/library/stream/"+pl.T) || box.starts[0] != 0 {
				t.Fatalf("the box was told: %v %v", box.played, box.starts)
			}

			// Continue: a started title (the continue row) resumes where the server left
			// off, with no "start" in the request; from the start with "start": 0.
			var cont struct {
				Items []struct {
					K string `json:"k"`
					P int    `json:"p"`
				} `json:"items"`
			}
			e.get(t, "/api/v1/library/tv/rows/continue", 200, &cont)
			resumed := false
			for _, c := range cont.Items {
				if c.P == 0 {
					continue
				}
				resumed = true
				box.played, box.starts = nil, nil
				if rec := post(e.hub.tvPlay, "/x", `{"key":`+strconv.Quote(c.K)+`}`); rec.Code != 200 || len(box.starts) != 1 || box.starts[0] <= 0 {
					t.Errorf("continue %s: %d %s, box started at %v", c.K, rec.Code, rec.Body, box.starts)
				}
				break
			}
			if !resumed {
				t.Error("the fixture has no started title to continue")
			}

			// F-059: the music page asks for the audio-only path; a film never does.
			box.played, box.starts, box.audio = nil, nil, nil
			post(e.hub.tvPlay, "/x", `{"key":`+strconv.Quote(first)+`,"start":0,"audio":true}`)
			post(e.hub.tvPlay, "/x", `{"key":`+strconv.Quote(first)+`,"start":0}`)
			if len(box.audio) != 2 || !box.audio[0] || box.audio[1] {
				t.Errorf("audio flags %v, want [true false]", box.audio)
			}

			// Reports: a bad state, an unknown ticket, then the real ones.
			if rec := post(e.hub.tvProgress, "/x", `{"t":`+strconv.Quote(pl.T)+`,"ms":1,"state":"dancing"}`); rec.Code != 400 {
				t.Fatalf("bad state: %d", rec.Code)
			}
			if rec := post(e.hub.tvProgress, "/x", `{"t":"nope","ms":1,"state":"progress"}`); rec.Code != 404 {
				t.Fatalf("unknown ticket: %d", rec.Code)
			}
			if rec := post(e.hub.tvProgress, "/x", `{"t":`+strconv.Quote(pl.T)+`,"ms":65000,"state":"progress"}`); rec.Code != 200 {
				t.Fatalf("progress: %d %s", rec.Code, rec.Body)
			}
			// The stream route's byte-offset guess stays quiet from now on.
			e.hub.tickets.mu.Lock()
			if !e.hub.tickets.m[pl.T].tvReported {
				t.Error("the ticket should know the TV reports")
			}
			e.hub.tickets.mu.Unlock()
			waitFor(t, func() bool { return len(rd.got()) == 1 })
			if ev := rd.got()[0]; ev.State != "progress" || ev.PositionMs != 65000 {
				t.Errorf("reported %+v", ev)
			}

			// The end: the server hears "stopped" at the full length, the answer names
			// the next episode and the wait.
			rec = post(e.hub.tvProgress, "/x", `{"t":`+strconv.Quote(pl.T)+`,"ms":1,"state":"end"}`)
			var end struct {
				Next *struct {
					K string `json:"k"`
					N string `json:"n"`
				} `json:"next"`
				Wait int `json:"wait"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &end); err != nil || rec.Code != 200 {
				t.Fatalf("end: %d %v %s", rec.Code, err, rec.Body)
			}
			evs := rd.got()
			if last := evs[len(evs)-1]; last.State != "stopped" || last.PositionMs != last.DurationMs {
				t.Errorf("the end was reported as %+v", last)
			}
			if end.Next == nil || end.Next.K != show.Ep[1].K || end.Wait != 10 {
				t.Errorf("next episode: %+v wait %d, want %s", end.Next, end.Wait, show.Ep[1].K)
			}

			// Switched off: nothing is offered.
			e.hub.Settings, e.hub.SettingsUser = tvSettings(t, e.st, false)
			rec = post(e.hub.tvProgress, "/x", `{"t":`+strconv.Quote(pl.T)+`,"ms":1,"state":"end"}`)
			if strings.Contains(rec.Body.String(), `"next"`) {
				t.Errorf("tv.nextEpisode is off, but %s", rec.Body)
			}
		})
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// tvSettings is a settings service with the tv.* section and tv.nextEpisode set.
func tvSettings(t *testing.T, st *store.Store, nextEpisode bool) (*settings.Service, store.User) {
	t.Helper()
	ctx := context.Background()
	user, _ := st.EnsureDefaultUser(ctx)
	reg := settings.NewRegistry()
	if err := reg.Register(tv.SettingsSection()); err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(nextEpisode)
	if err := svc.Update(ctx, user, map[string]json.RawMessage{tv.KeyNextEpisode: b}); err != nil {
		t.Fatal(err)
	}
	return svc, user
}

// Plex answers a timeline without a client identifier with 400: the shared client gets
// its saved identifier at start-up (EnsureClientID), and keeps it after a restart.
func TestPlexEnsureClientIDGivesTheSharedClientItsIdentifier(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, _ := st.EnsureDefaultUser(ctx)
	reg := settings.NewRegistry()
	for _, s := range (connector.Plex{}).Settings() {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	client := &plexclient.HTTPClient{}
	h := &Plex{Client: client, Settings: svc, User: user}
	if err := h.EnsureClientID(ctx); err != nil || !strings.HasPrefix(client.ClientID, "dreamhub-") {
		t.Fatalf("client id %q: %v", client.ClientID, err)
	}
	first := client.ClientID
	// A restart: a new client, the same saved identifier.
	again := &plexclient.HTTPClient{}
	if err := (&Plex{Client: again, Settings: svc, User: user}).EnsureClientID(ctx); err != nil || again.ClientID != first {
		t.Errorf("after a restart %q, want %q (%v)", again.ClientID, first, err)
	}
}
