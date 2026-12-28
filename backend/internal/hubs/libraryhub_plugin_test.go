package hubs

import (
	"context"
	"encoding/json"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"io/fs"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/settings"

	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"github.com/antonbier/DreamHub/backend/internal/edm"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

type fakeTitles struct {
	by    map[string][]edm.Entry
	asked int
}

func (f *fakeTitles) Find(_ context.Context, kind, title string) []edm.Entry {
	f.asked++
	return f.by[kind+"|"+title]
}
func (f *fakeTitles) Status() edm.Status { return edm.Status{State: edm.StateOK} }
func (f *fakeTitles) Forget()            {}

func TestPluginPostersNameAPictureOnlyForAnUnambiguousTitle(t *testing.T) {
	src := &fakeTitles{by: map[string][]edm.Entry{
		"movie|Sicher":     {{Kind: "movie", Year: 2011, Cover: "/sicher.jpg"}},
		"movie|Neuauflage": {{Kind: "movie", Year: 1980, Cover: "/alt.jpg"}, {Kind: "movie", Year: 2012, Cover: "/neu.jpg"}},
		"movie|Zweimal":    {{Kind: "movie", Year: 2011, Cover: "/a.jpg"}, {Kind: "movie", Year: 2011, Cover: "/b.jpg"}},
		"movie|Anderes":    {{Kind: "movie", Year: 1999, Cover: "/x.jpg"}},
		"tv|Serie":         {{Kind: "tv", Cover: "/serie.jpg"}},
		"tv|Doppelt":       {{Kind: "tv", Cover: "/1.jpg"}, {Kind: "tv", Cover: "/2.jpg"}},
	}}
	on := true
	p := &PluginPosters{Source: src, Allowed: func(context.Context, string) bool { return on }}
	row := func(kind, title string, year int) index.Row {
		return index.Row{Instance: "box-main", Kind: kind, Title: title, Year: year}
	}
	for _, c := range []struct {
		name string
		r    index.Row
		want string
	}{
		{"one film of that year", row("film", "Sicher", 2011), "plugin:/sicher.jpg"},
		{"the remake's own year picks it", row("film", "Neuauflage", 2012), "plugin:/neu.jpg"},
		{"a year apart, the only film of that name", row("film", "Anderes", 2000), "plugin:/x.jpg"},
		{"two years apart", row("film", "Anderes", 2001), ""},
		{"a year apart but two films that near", row("film", "Zweimal", 2012), ""},
		{"a year apart is not preferred over the same year", row("film", "Neuauflage", 1981), "plugin:/alt.jpg"},
		{"two titles of that year", row("film", "Zweimal", 2011), ""},
		{"a film without a year", row("film", "Sicher", 0), ""},
		{"one series", row("series", "Serie", 0), "plugin:/serie.jpg"},
		{"two series of that name", row("series", "Doppelt", 0), ""},
		{"the kind is the entry's own", row("series", "Sicher", 2011), ""},
		{"unknown", row("film", "Nichts", 2000), ""},
	} {
		if got := p.Poster(context.Background(), c.r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	on = false
	asked := src.asked
	if got := p.Poster(context.Background(), row("film", "Sicher", 2011)); got != "" || src.asked != asked {
		t.Errorf("switched off: %q, asked %d more times", got, src.asked-asked)
	}
}

func TestIndexFillsOnlyBoxEntriesWithoutAStoredPicture(t *testing.T) {
	src := &fakeTitles{by: map[string][]edm.Entry{"movie|Sicher": {{Kind: "movie", Year: 2011, Cover: "/sicher.jpg"}}}}
	p := &PluginPosters{Source: src}
	x := index.New(nil)
	x.PosterFill = p.Poster
	cases := []index.Row{
		{Instance: "box-main", Kind: "film", Title: "Sicher", Year: 2011},
		{Instance: "box-main", Kind: "film", Title: "Sicher", Year: 2011, Poster: "/stored.jpg"},
		{Instance: "plex-1", Kind: "film", Title: "Sicher", Year: 2011},
	}
	x.FillPosters(context.Background(), cases)
	got := cases
	if got[0].Poster != "plugin:/sicher.jpg" || got[1].Poster != "/stored.jpg" || got[2].Poster != "" {
		t.Errorf("%+v", got)
	}
}

func TestTVLibraryUsesAPluginsPictureWithoutStoringIt(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Fabled", "Drama, USA 2011", 5),
		rec("Ohne Treffer", "Krimi, DEU 2019", 7),
	}}}
	e := newBoxEnv(t, fb)
	src := &fakeTitles{by: map[string][]edm.Entry{"movie|Fabled": {{Kind: "movie", Year: 2011, Cover: "/fabled-from-the-plugin.jpg"}}}}
	pics := &sharedPics{stored: map[string][]byte{}}
	e.hub.Pictures = pics
	e.hub.Plugin = &PluginPosters{Source: src}
	e.hub.Index.PosterFill = e.hub.Plugin.Poster
	user, _ := e.st.EnsureDefaultUser(ctx)

	cards := map[string]tvCard{}
	r := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
	r.SetPathValue("id", "films")
	rec := httptest.NewRecorder()
	e.hub.tvRow(rec, r)
	var out struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, c := range out.Items {
		cards[c.T] = c
	}
	if c := cards["Fabled"]; c.I != c.K || c.K == "" {
		t.Fatalf("the plugin's picture is advertised: %+v", c)
	}
	if c := cards["Ohne Treffer"]; c.I != "" {
		t.Errorf("no plugin title, no picture: %+v", c)
	}
	img := httptest.NewRecorder()
	e.hub.image(img, httptest.NewRequest("GET", "/x?w=240&fit=cover&k="+cards["Fabled"].K, nil).WithContext(httpx.WithUser(ctx, user)))
	if img.Code != 200 {
		t.Errorf("the picture is served: %d", img.Code)
	}
	// Nothing of it is in the stored index: with the source gone the entry has no picture.
	e.hub.Index.PosterFill = nil
	r2 := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
	r2.SetPathValue("id", "films")
	rec2 := httptest.NewRecorder()
	e.hub.tvRow(rec2, r2)
	var out2 struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	if len(out2.Items) == 0 {
		t.Fatal("the film is still listed")
	}
	for _, c := range out2.Items {
		if c.I != "" {
			t.Errorf("a plugin's answer must not be stored: %+v", c)
		}
	}
}

func TestBoxInfoShowsThePluginSourceApartFromTheLibrary(t *testing.T) {
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {rec("Fabled", "Drama, USA 2011", 5)}}}
	e := newBoxEnv(t, fb)
	ctx := box.With(context.Background(), "main")
	user, _ := e.st.EnsureDefaultUser(ctx)
	if e.hub.pluginView(ctx) != nil {
		t.Error("no plugin source, no entry")
	}
	e.hub.Plugin = &PluginPosters{Source: &fakeTitles{}}
	reg := settings.NewRegistry()
	if err := reg.Register(LibrarySettingsSection()); err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewService(ctx, e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	e.hub.Settings, e.hub.SettingsUser = svc, user
	get := func() *pluginView {
		rec := httptest.NewRecorder()
		e.hub.boxInfo(rec, httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user)))
		var v boxView
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v.Plugin
	}
	if p := get(); p == nil || !p.Enabled || p.State != "ok" {
		t.Errorf("on: %+v", p)
	}
	if err := svc.Update(ctx, user, map[string]json.RawMessage{KeyLibraryPluginData: json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	if p := get(); p == nil || p.Enabled || p.State != "off" {
		t.Errorf("switched off: %+v", p)
	}
}

type fakeDMI map[string]dmi.Entry

func (f fakeDMI) LookupFilm(ctx context.Context, title string, year int) (dmi.Entry, bool) {
	e, ok := f["movie|"+title]
	return e, ok && e.Year == year
}

func (f fakeDMI) Lookup(_ context.Context, title, kind string) (dmi.Entry, bool) {
	e, ok := f[kind+"|"+title]
	return e, ok
}

func TestPluginDetailFollowsTheSameIdentityRule(t *testing.T) {
	p := &PluginPosters{Titles: fakeDMI{
		"movie|Sicher":  {Kind: "movie", Year: 2011, Overview: "Text", Rating: 7.1},
		"movie|Remake":  {Kind: "movie", Year: 1980, Overview: "Old", Rating: 6},
		"tv|Serie":      {Kind: "tv", Overview: "Series text", Rating: 8},
		"tv|FalscheArt": {Kind: "movie", Overview: "x", Rating: 1},
	}}
	ctx := context.Background()
	for _, c := range []struct {
		name, kind, title string
		year              int
		ov                string
	}{
		{"the film of that year", "film", "Sicher", 2011, "Text"},
		{"the remake has another year", "film", "Remake", 2012, ""},
		{"a year apart, the only film of that name", "film", "Remake", 1981, "Old"},
		{"a film without a year", "film", "Sicher", 0, ""},
		{"a series, its first year is not asked", "series", "Serie", 1999, "Series text"},
		{"the plugin's kind must be the entry's", "series", "FalscheArt", 0, ""},
		{"unknown", "film", "Nichts", 2000, ""},
	} {
		if ov, _ := p.Detail(ctx, "box-main", c.kind, c.title, c.year); ov != c.ov {
			t.Errorf("%s: %q, want %q", c.name, ov, c.ov)
		}
	}
	p.Allowed = func(context.Context, string) bool { return false }
	if ov, rt := p.Detail(ctx, "box-main", "film", "Sicher", 2011); ov != "" || rt != 0 {
		t.Errorf("switched off: %q %v", ov, rt)
	}
	var nilP *PluginPosters
	if ov, _ := nilP.Detail(ctx, "x", "film", "Sicher", 2011); ov != "" {
		t.Error("no source, no text")
	}
}

// A picture a plugin named must not leave a file behind: the real picture cache is on disk, and after the
// request nothing is in it; the second request is served from memory, not fetched again.
func TestAPluginsPictureIsNeverWrittenToTheDiskCache(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {rec("Fabled", "Drama, USA 2011", 5)}}}
	e := newBoxEnv(t, fb)
	dir := t.TempDir()
	svc := &enrich.Service{TMDB: &imgTMDB{}, Images: &enrich.ImageCache{Dir: dir, MaxBytes: 1 << 20}}
	e.hub.Pictures = svc
	e.hub.Images = &enrich.ImageCache{Dir: t.TempDir(), MaxBytes: 1 << 20}
	src := &fakeTitles{by: map[string][]edm.Entry{"movie|Fabled": {{Kind: "movie", Year: 2011, Cover: "/fabled-from-the-plugin.jpg"}}}}
	e.hub.Plugin = &PluginPosters{Source: src}
	e.hub.Index.PosterFill = e.hub.Plugin.Poster
	user, _ := e.st.EnsureDefaultUser(ctx)

	r := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
	r.SetPathValue("id", "films")
	rec0 := httptest.NewRecorder()
	e.hub.tvRow(rec0, r)
	var out struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rec0.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].I == "" {
		t.Fatalf("card: %+v", out.Items)
	}
	img := func() int {
		rec := httptest.NewRecorder()
		e.hub.image(rec, httptest.NewRequest("GET", "/x?w=240&fit=cover&k="+out.Items[0].K, nil).WithContext(httpx.WithUser(ctx, user)))
		return rec.Code
	}
	if code := img(); code != 200 {
		t.Fatalf("the picture is served: %d", code)
	}
	if code := img(); code != 200 {
		t.Fatalf("again: %d", code)
	}
	var files []string
	for _, d := range []string{dir, e.hub.Images.Dir} {
		filepath.WalkDir(d, func(p string, de fs.DirEntry, err error) error {
			if err == nil && !de.IsDir() {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(files) != 0 {
		t.Errorf("a plugin's picture left files on disk: %v", files)
	}
	if n := e.hub.Plugin.Images.count(); n != 1 {
		t.Errorf("the picture is kept in memory once: %d", n)
	}
	e.hub.Plugin.Forget()
	if n := e.hub.Plugin.Images.count(); n != 0 {
		t.Errorf("switching the source off drops it: %d", n)
	}
}

// A reference issued while the plugin data was on is refused after it was switched off, and a fetch that was
// under way at that moment does not refill the memory that was dropped.
func TestAPluginPictureReferenceIsRecheckedAtServing(t *testing.T) {
	on := true
	pics := &sharedPics{stored: map[string][]byte{}}
	h := &LibraryHub{Pictures: pics, Plugin: &PluginPosters{Allowed: func(context.Context, string) bool { return on }}}
	get := func() int {
		rec := httptest.NewRecorder()
		h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "plugin:/abc-1.jpg", 240)
		return rec.Code
	}
	if get() != 200 || h.Plugin.Images.count() != 1 {
		t.Fatal("served and kept while the plugin data is on")
	}
	on = false
	h.Plugin.Forget()
	if code := get(); code != 404 {
		t.Errorf("after switching off the old reference gives %d, want 404", code)
	}
	// A fetch under way during the switch-off: allowed is true when it starts and false when it ends.
	calls := 0
	h.Plugin.Allowed = func(context.Context, string) bool { calls++; return calls <= 1 }
	if get(); h.Plugin.Images.count() != 0 {
		t.Errorf("a late fetch refilled the memory: %d", h.Plugin.Images.count())
	}
}

// An entry that carries TMDB's id already is not given another film's picture.
func TestPluginPosterIgnoresACandidateOfAnotherKnownID(t *testing.T) {
	src := &fakeTitles{by: map[string][]edm.Entry{"movie|Sicher": {{TMDBID: 5, Kind: "movie", Year: 2011, Cover: "/five.jpg"}}}}
	p := &PluginPosters{Source: src}
	r := index.Row{Instance: "box-main", Kind: "film", Title: "Sicher", Year: 2011}
	if got := p.Poster(context.Background(), r); got != "plugin:/five.jpg" {
		t.Errorf("no id known: %q", got)
	}
	r.IDs = []string{"tmdb:5"}
	if got := p.Poster(context.Background(), r); got != "plugin:/five.jpg" {
		t.Errorf("the same id: %q", got)
	}
	r.IDs = []string{"tmdb:6"}
	if got := p.Poster(context.Background(), r); got != "" {
		t.Errorf("another id: %q", got)
	}
}

// A picture a plugin named is not kept by the browser, and the plugin switch is asked once more at the end.
func TestAPluginPictureIsNotCachedByTheBrowserAndNotSentAfterOptOut(t *testing.T) {
	on := true
	pics := &sharedPics{stored: map[string][]byte{}}
	h := &LibraryHub{Pictures: pics, Plugin: &PluginPosters{Allowed: func(context.Context, string) bool { return on }}}
	rec := httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "plugin:/abc-1.jpg", 240)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	rec = httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "plugin:/abc-1.jpg", 240)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("from memory: %q", rec.Header().Get("Cache-Control"))
	}
	// The switch goes off while the picture is being fetched: it is not sent.
	h.Plugin.Forget()
	h.Pictures = &flipPics{sharedPics: pics, flip: func() { on = false }}
	rec = httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "plugin:/abc-2.jpg", 240)
	if rec.Code != 404 || rec.Body.Len() > 200 {
		t.Errorf("late answer after opt-out: %d, %d bytes", rec.Code, rec.Body.Len())
	}
}

type flipPics struct {
	*sharedPics
	flip func()
}

func (f *flipPics) FetchImage(ctx context.Context, size, path string) ([]byte, string, error) {
	f.flip()
	return f.sharedPics.FetchImage(ctx, size, path)
}

// Two series of one name: the entry's own TMDB id picks its series; with no id two namesakes give nothing.
func TestPluginPosterSeriesPickedByTheKnownID(t *testing.T) {
	src := &fakeTitles{by: map[string][]edm.Entry{"tv|Serie": {{TMDBID: 1, Kind: "tv", Cover: "/a.jpg"}, {TMDBID: 2, Kind: "tv", Cover: "/b.jpg"}}}}
	p := &PluginPosters{Source: src}
	r := index.Row{Instance: "box-main", Kind: "series", Title: "Serie"}
	if got := p.Poster(context.Background(), r); got != "" {
		t.Errorf("two namesakes, no id: %q", got)
	}
	r.IDs = []string{"tmdb:2"}
	if got := p.Poster(context.Background(), r); got != "plugin:/b.jpg" {
		t.Errorf("its own id: %q", got)
	}
	r.IDs = []string{"tmdb:9"}
	if got := p.Poster(context.Background(), r); got != "" {
		t.Errorf("an id the plugin does not list: %q", got)
	}
}

// Warm in the shared disk cache: the answer for a plugin reference is still "no-store".
func TestAPluginPictureFromTheDiskCacheIsNoStoreToo(t *testing.T) {
	pics := &sharedPics{stored: map[string][]byte{"w185/abc-1.jpg": []byte("\x89PNG\r\n\x1a\nxx")}}
	h := &LibraryHub{Pictures: pics, Plugin: &PluginPosters{Allowed: func(context.Context, string) bool { return true }}}
	rec := httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "plugin:/abc-1.jpg", 240)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || pics.fetch != 0 {
		t.Errorf("%d %q fetched %d", rec.Code, rec.Header().Get("Cache-Control"), pics.fetch)
	}
	// An ordinary TMDB picture of the same file is cached as before.
	rec = httptest.NewRecorder()
	h.serveBoxImage(rec, httptest.NewRequest("GET", "/x", nil), "box-main", "/abc-1.jpg", 240)
	if rec.Header().Get("Cache-Control") == "no-store" {
		t.Error("an ordinary picture must stay cacheable")
	}
}
