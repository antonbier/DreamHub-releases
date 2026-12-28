package hubs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
)

// fakeBoxes gives each box its own recordings, as two boxes would.
type fakeBoxes struct {
	mu    sync.Mutex
	recs  map[string][]boxmatch.Recording
	calls map[string]int
	off   map[string]bool
}

func (f *fakeBoxes) LibraryRecordings(ctx context.Context) ([]boxmatch.Recording, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := box.Key(ctx)
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[id]++
	if f.off[id] {
		return nil, false
	}
	return f.recs[id], true
}

func rec(title, text string, at int64) boxmatch.Recording {
	return boxmatch.Recording{Path: "/media/hdd/movie/" + title + ".ts", Folder: "/media/hdd/movie/", Title: title, Text: text, Time: at, Size: 1 << 20}
}

// withBox is what the API layer does for ?box=.
func withBox(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.URL.Query().Get("box"); id != "" {
			r = r.WithContext(box.With(r.Context(), id))
		}
		next.ServeHTTP(w, r)
	})
}

func newBoxEnv(t *testing.T, fb *fakeBoxes) *libEnv {
	e := newLibEnv(t, nil)
	e.hub.Recordings = fb
	e.setNow(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC))
	mux := http.NewServeMux()
	e.hub.Mount(mux)
	srv := httptest.NewServer(withBox(mux))
	t.Cleanup(srv.Close)
	e.srv = srv
	return e
}

// setNow moves the hub's and the index's clock together.
func (e *libEnv) setNow(at time.Time) {
	e.hub.Now = func() time.Time { return at }
	e.hub.Index.SetClock(func() time.Time { return at })
}

func titlesOf(p index.Page) []string {
	var out []string
	for _, r := range p.Items {
		out = append(out, r.Title)
	}
	return out
}

func TestLibraryBoxRecordingsArePerBox(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{
		"main": {
			rec("Fabled", "Drama, USA 2011", 30),
			rec("Hollis Creek", "Folge 3", 20),
			rec("Hollis Creek", "Folge 4", 10),
			rec("Eine Sendung", "", 5),
		},
		"second": {rec("Zorro", "Spielfilm, USA 1975", 40)},
	}}
	e := newBoxEnv(t, fb)
	var main, second, onlyBox index.Page
	e.get(t, "/api/v1/library/items?box=main", 200, &main)
	e.get(t, "/api/v1/library/items?box=second", 200, &second)
	e.get(t, "/api/v1/library/items?box=main&instance=box", 200, &onlyBox)
	if got := titlesOf(main); len(got) != 2 || got[0] != "Fabled" && got[1] != "Fabled" {
		t.Fatalf("main: %v", got)
	}
	if got := titlesOf(second); len(got) != 1 || got[0] != "Zorro" {
		t.Fatalf("the second box sees %v", got)
	}
	if len(onlyBox.Items) != 2 || onlyBox.Items[0].Box == nil || onlyBox.Items[0].Box.Certainty != "probable" {
		t.Fatalf("box chip: %+v", onlyBox.Items)
	}
	// The film and series tabs filter the box's entries like the servers'.
	var films index.Page
	e.get(t, "/api/v1/library/items?box=main&tab=films", 200, &films)
	if got := titlesOf(films); len(got) != 1 || got[0] != "Fabled" {
		t.Fatalf("films: %v", got)
	}
	// The chip and its hint.
	var info boxView
	e.get(t, "/api/v1/library/box?box=main", 200, &info)
	if !info.Available || info.Entries != 2 || info.Recordings != 4 || info.Unmatched != 1 || info.Instance != "box-main" {
		t.Fatalf("info %+v", info)
	}
	e.get(t, "/api/v1/library/box?box=second", 200, &info)
	if info.Entries != 1 || info.Unmatched != 0 {
		t.Fatalf("second info %+v", info)
	}
	// A request without a box is the first box (box.Key), never both.
	var none index.Page
	e.get(t, "/api/v1/library/items", 200, &none)
	if got := titlesOf(none); len(got) != 2 {
		t.Fatalf("no box named means the first box: %v", got)
	}
	// Search is per box.
	var found struct{ Items []index.Row }
	e.get(t, "/api/v1/library/search?box=second&q=fabled", 200, &found)
	if len(found.Items) != 0 {
		t.Fatalf("search found another box's recording: %+v", found.Items)
	}
	e.get(t, "/api/v1/library/search?box=main&q=fabled", 200, &found)
	if len(found.Items) != 1 {
		t.Fatalf("search missed: %+v", found.Items)
	}
}

func TestLibraryBoxReadsOnceAndKeepsWhatWasKnownWhenTheBoxCannotBeRead(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {rec("Fabled", "Drama, USA 2011", 30)}}, off: map[string]bool{}}
	e := newBoxEnv(t, fb)
	var p index.Page
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	if fb.calls["main"] != 1 {
		t.Fatalf("the recordings were read %d times for two requests within the refresh time", fb.calls["main"])
	}
	// Later, the box cannot be read: the old entries stay.
	e.setNow(time.Date(2026, 11, 17, 13, 0, 0, 0, time.UTC))
	fb.mu.Lock()
	fb.off["main"] = true
	fb.mu.Unlock()
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	time.Sleep(100 * time.Millisecond)
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	if len(p.Items) != 1 {
		t.Fatalf("an unreadable box emptied its entries: %v", titlesOf(p))
	}
	// A box never readable has no chip.
	fb.mu.Lock()
	fb.off["ghost"] = true
	fb.mu.Unlock()
	var info boxView
	e.get(t, "/api/v1/library/box?box=ghost", 200, &info)
	if info.Available || info.Entries != 0 {
		t.Fatalf("ghost %+v", info)
	}
}

func TestLibraryWithoutABoxSourceHasNoBoxEntries(t *testing.T) {
	e := newLibEnv(t, nil)
	var info boxView
	e.get(t, "/api/v1/library/box", 200, &info)
	if info.Available {
		t.Fatalf("%+v", info)
	}
	var p index.Page
	e.get(t, "/api/v1/library/items?instance=box", 200, &p)
	if len(p.Items) != 0 {
		t.Fatal("entries without a box")
	}
}

// U1/D1: a box entry has a page of its own (its recordings), and the series
// it joined shows the box's episodes beside the server's.
func TestLibraryBoxPageAndBoxEpisodes(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Eine Serie", "Staffel 2, Folge 3: Der Fall", 30),
		rec("Eine Serie", "Staffel 2, Folge 4", 20),
		rec("Eine Serie", "Folge 9", 10),
		rec("Fabled", "Drama, USA 2011", 5),
	}}}
	fb.recs["main"][0].Path, fb.recs["main"][1].Path, fb.recs["main"][2].Path = "/m/a1.ts", "/m/a2.ts", "/m/a3.ts"
	e := newBoxEnv(t, fb)
	var boxed index.Page
	e.get(t, "/api/v1/library/items?box=main&instance=box", 200, &boxed)
	var series, film index.Row
	for _, r := range boxed.Items {
		if r.Kind == "series" {
			series = r
		} else {
			film = r
		}
	}
	var page struct {
		Item       index.Row       `json:"item"`
		Recordings []index.BoxRec  `json:"recordings"`
		Also       []boxPageServer `json:"also"`
	}
	e.get(t, "/api/v1/library/box/items/"+series.Ref+"?box=main", 200, &page)
	if len(page.Recordings) != 3 || page.Recordings[0].Season != 2 || page.Recordings[0].Episode != 3 || page.Recordings[2].Episode != 9 || page.Recordings[2].Season != 0 {
		t.Fatalf("recordings: %+v", page.Recordings)
	}
	if page.Item.Box == nil || page.Item.Box.Folder == "" {
		t.Fatalf("item: %+v", page.Item)
	}
	e.get(t, "/api/v1/library/box/items/"+film.Ref+"?box=main", 200, &page)
	if len(page.Recordings) != 1 {
		t.Fatalf("film recordings: %+v", page.Recordings)
	}
	// Another box does not see it; an unknown ref is 404.
	e.get(t, "/api/v1/library/box/items/"+series.Ref+"?box=second", 404, nil)
	e.get(t, "/api/v1/library/box/items/nope?box=main", 404, nil)
}

func TestLibraryJoinedSeriesShowsTheBoxEpisodes(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New())}, plexCfg())
	e.hub.Store = e.st
	e.hub.Recordings = &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		{Path: "/m/dark1.ts", Folder: "/m/", Title: "Dark", Text: "Staffel 1, Folge 2", Time: 20, Size: 5},
		{Path: "/m/dark2.ts", Folder: "/m/", Title: "Dark", Text: "Folge 8", Time: 10, Size: 5},
	}}}
	e.hub.Refresh(ctx)
	mux := http.NewServeMux()
	e.hub.Mount(mux)
	srv := httptest.NewServer(withBox(mux))
	t.Cleanup(srv.Close)
	e.srv = srv
	var list index.Page
	e.get(t, "/api/v1/library/items?box=main&tab=series", 200, &list)
	var dark index.Row
	for _, r := range list.Items {
		if r.Title == "Dark" {
			dark = r
		}
	}
	if len(dark.Sources) < 2 {
		t.Fatalf("the box series did not join the server's: %+v", list.Items)
	}
	var server index.Source
	for _, s := range dark.Sources {
		if !index.IsBox(s.Instance) {
			server = s
		}
	}
	var eps struct {
		Box      bool          `json:"box"`
		BoxLoose int           `json:"boxLoose"`
		Episodes []*episodeRow `json:"episodes"`
	}
	e.get(t, "/api/v1/library/instances/"+server.Instance+"/items/"+server.Ref+"/episodes?box=main", 200, &eps)
	if !eps.Box || eps.BoxLoose != 1 {
		t.Fatalf("box %v loose %d", eps.Box, eps.BoxLoose)
	}
	found := false
	for _, ep := range eps.Episodes {
		if ep.Season == 1 && ep.Index == 2 {
			for _, c := range ep.On {
				found = found || (index.IsBox(c.Instance) && c.Ref == "/m/dark1.ts")
			}
		}
	}
	if !found {
		t.Fatalf("S01E02 has no box copy: %+v", eps.Episodes)
	}
	// Marked as seen (the household's own note): the copy says so, and a
	// recording the library does not know is refused.
	e.hub.Store = e.st
	e.send(t, "POST", "/api/v1/library/box/seen?box=main", `{"path":"/m/dark1.ts","seen":true}`, 200, nil)
	e.send(t, "POST", "/api/v1/library/box/seen?box=main", `{"path":"/m/nope.ts","seen":true}`, 404, nil)
	e.send(t, "POST", "/api/v1/library/box/seen?box=main", `{"path":"/m/dark1.ts"}`, 400, nil)
	var again struct {
		Episodes []*episodeRow `json:"episodes"`
	}
	e.get(t, "/api/v1/library/instances/"+server.Instance+"/items/"+server.Ref+"/episodes?box=main", 200, &again)
	seen := false
	for _, ep := range again.Episodes {
		for _, c := range ep.On {
			if c.Ref == "/m/dark1.ts" {
				seen = c.Watched
			}
		}
	}
	if !seen {
		t.Fatalf("the copy is not marked as seen: %+v", again.Episodes)
	}
	e.send(t, "POST", "/api/v1/library/box/seen?box=main", `{"path":"/m/dark1.ts","seen":false}`, 200, nil)
}

// U2: the recordings in no entry are listed with the reason.
func TestLibraryBoxLeftoversAreListedWithTheReason(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Fabled", "Drama, USA 2011", 30),
		rec("Eine Sendung", "", 5),
		rec("=", "Spielfilm", 4),
	}}}
	e := newBoxEnv(t, fb)
	var out struct {
		Items []index.BoxLeft `json:"items"`
		Total int             `json:"total"`
	}
	e.get(t, "/api/v1/library/box/unmatched?box=main", 200, &out)
	if out.Total != 2 || len(out.Items) != 2 || out.Items[0].Title != "Eine Sendung" || out.Items[0].Reason != "unknown" || out.Items[1].Reason != "no_title" {
		t.Fatalf("%+v", out)
	}
	e.get(t, "/api/v1/library/box/unmatched?box=main&reason=no_title", 200, &out)
	if len(out.Items) != 1 || out.Items[0].Title != "=" {
		t.Fatalf("filtered: %+v", out)
	}
	e.get(t, "/api/v1/library/box/unmatched?box=second", 200, &out)
	if len(out.Items) != 0 {
		t.Fatalf("another box: %+v", out)
	}
}

// A box read before the list of leftovers was kept (an update) is read again
// when the list is asked for, not answered empty.
func TestLibraryBoxLeftoversAreFilledAfterAnUpdate(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {rec("Eine Sendung", "", 5)}}}
	e := newBoxEnv(t, fb)
	var info boxView
	e.get(t, "/api/v1/library/box?box=main", 200, &info) // the first read
	// What an old version stored: the count, no list.
	if err := e.hub.Index.SyncBox(context.Background(), "main", boxmatch.Result{Recordings: 1, Unmatched: 1, Reasons: map[string]int{"unknown": 1}}); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Items []index.BoxLeft `json:"items"`
	}
	e.get(t, "/api/v1/library/box/unmatched?box=main", 200, &out)
	if len(out.Items) != 1 {
		t.Fatalf("%+v", out)
	}
}

// What the box's own player kept counts: stopped near the end = seen, stopped
// earlier = started; the person's mark beats it either way.
func TestBoxStateFollowsTheBoxPlayerAndThePersonsMarkWins(t *testing.T) {
	min := func(m int64) int64 { return m * 60 }
	cases := []struct {
		name    string
		rec     index.BoxRec
		marks   map[string]bool
		seen    bool
		started int64
	}{
		{"never played", index.BoxRec{Path: "a", Length: min(50)}, nil, false, 0},
		{"stopped in the credits", index.BoxRec{Path: "a", Resume: min(47), Length: min(50)}, nil, true, 0},
		{"less than two minutes left", index.BoxRec{Path: "a", Resume: min(49), Length: min(50)}, nil, true, 0},
		{"stopped halfway", index.BoxRec{Path: "a", Resume: min(20), Length: min(50)}, nil, false, min(20)},
		{"length unknown", index.BoxRec{Path: "a", Resume: min(20)}, nil, false, min(20)},
		{"marked as not seen beats the box", index.BoxRec{Path: "a", Resume: min(48), Length: min(50)}, map[string]bool{"a": false}, false, 0},
		{"marked as seen beats the box", index.BoxRec{Path: "a", Length: min(50)}, map[string]bool{"a": true}, true, 0},
	}
	for _, c := range cases {
		if seen, started := boxState(c.rec, c.marks); seen != c.seen || started != c.started {
			t.Errorf("%s: seen %v started %d, want %v %d", c.name, seen, started, c.seen, c.started)
		}
	}
}

func TestBoxPageShowsWhatTheBoxPlayerKept(t *testing.T) {
	r1 := rec("Eine Serie", "Staffel 1, Folge 1", 30)
	r1.Resume, r1.Length = 48*time.Minute, 50*time.Minute
	r2 := rec("Eine Serie", "Staffel 1, Folge 2", 20)
	r2.Path = "/media/hdd/movie/b.ts"
	r2.Resume, r2.Length = 10*time.Minute, 50*time.Minute
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {r1, r2}}}
	e := newBoxEnv(t, fb)
	e.hub.Store = e.st
	var boxed index.Page
	e.get(t, "/api/v1/library/items?box=main&instance=box", 200, &boxed)
	var page struct {
		Recordings []index.BoxRec `json:"recordings"`
	}
	e.get(t, "/api/v1/library/box/items/"+boxed.Items[0].Ref+"?box=main", 200, &page)
	byEp := map[int]index.BoxRec{}
	for _, r := range page.Recordings {
		byEp[r.Episode] = r
	}
	if !byEp[1].Seen || byEp[2].Seen || byEp[2].Started != 600 {
		t.Fatalf("%+v", page.Recordings)
	}
	// The person says it was not seen: that wins.
	e.send(t, "POST", "/api/v1/library/box/seen?box=main", `{"path":"`+byEp[1].Path+`","seen":false}`, 200, nil)
	page.Recordings = nil // omitted fields must not keep the old values
	e.get(t, "/api/v1/library/box/items/"+boxed.Items[0].Ref+"?box=main", 200, &page)
	for _, r := range page.Recordings {
		if r.Episode == 1 && r.Seen {
			t.Fatalf("the person's mark did not win: %+v", r)
		}
	}
}
