package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// F2 (R3-A6): the details of the exact recording, two episodes of one series with two answers.
func TestLibraryTVRecInfoIsPerRecording(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	r1, r2 := rec("Eine Serie", "Staffel 2, Folge 3: Der Fall ein", 30), rec("Eine Serie", "Staffel 2, Folge 4: Der Fall zwei", 20)
	r1.Path, r2.Path = "/m/a1.ts", "/m/a2.ts"
	r1.Length, r2.Length = 50*60*1e9, 45*60*1e9
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {r1, r2, rec("Fabled", "Drama, USA 2011", 5)}}}
	e := newBoxEnv(t, fb)
	e.hub.Store = e.st
	user, _ := e.st.EnsureDefaultUser(ctx)
	call := func(k string) (int, tvRecInfoAnswer) {
		req := httptest.NewRequest("GET", "/x?k="+url.QueryEscape(k), strings.NewReader("")).WithContext(httpx.WithUser(ctx, user))
		w := httptest.NewRecorder()
		e.hub.tvRecInfo(w, req)
		var a tvRecInfoAnswer
		_ = json.Unmarshal(w.Body.Bytes(), &a)
		return w.Code, a
	}
	rows := httptest.NewRecorder()
	e.hub.tvRow(rows, func() *http.Request {
		q := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
		q.SetPathValue("id", "series")
		return q
	}())
	var s struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rows.Body.Bytes(), &s)
	if len(s.Items) != 1 {
		t.Fatalf("series rows: %s", rows.Body)
	}
	c1, a1 := call(s.Items[0].K + "#/m/a1.ts")
	c2, a2 := call(s.Items[0].K + "#/m/a2.ts")
	if c1 != 200 || c2 != 200 || a1.D != "Staffel 2, Folge 3: Der Fall ein" || a2.D != "Staffel 2, Folge 4: Der Fall zwei" || a1.M != 50 || a2.M != 45 {
		t.Fatalf("two episodes, two answers: %d %+v / %d %+v", c1, a1, c2, a2)
	}
	if c, _ := call(s.Items[0].K + "#/m/none.ts"); c != 404 {
		t.Fatalf("an unknown file: %d", c)
	}
	if c, _ := call(s.Items[0].K); c != 404 {
		t.Fatalf("the entry without a file: %d", c)
	}
	if c, _ := call("box-other:" + s.Items[0].K[len("box-main:"):] + "#/m/a1.ts"); c != 404 {
		t.Fatalf("another box: %d", c)
	}
}

// fakeDetails is DreamMediaInfo's saved data for the recinfo tests.
type fakeDetails struct{ by map[string]dmi.Entry }

func (f fakeDetails) Lookup(_ context.Context, title, kind string) (dmi.Entry, bool) {
	e, ok := f.by[kind+"|"+title]
	return e, ok
}
func (f fakeDetails) LookupFilm(_ context.Context, title string, year int) (dmi.Entry, bool) {
	e, ok := f.by["movie|"+title]
	return e, ok && e.Year == year
}

// recInfoEnv serves recinfo for recordings of a fake box; keys come from the box's own rows.
type recInfoEnv struct {
	t    *testing.T
	e    *libEnv
	ctx  context.Context
	user store.User
}

func newRecInfoEnv(t *testing.T, recs []boxmatch.Recording, titles TitleDetails) *recInfoEnv {
	ctx := box.With(context.Background(), "main")
	e := newBoxEnv(t, &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": recs}})
	e.hub.Store = e.st
	e.hub.Plugin = &PluginPosters{Titles: titles}
	user, _ := e.st.EnsureDefaultUser(ctx)
	return &recInfoEnv{t: t, e: e, ctx: ctx, user: user}
}

// entryKey is the key of the entry (film or series) the recording of the given kind and title is in.
func (r *recInfoEnv) entryKey(row, title string) string {
	req := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(r.ctx, r.user))
	req.SetPathValue("id", row)
	w := httptest.NewRecorder()
	r.e.hub.tvRow(w, req)
	var s struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &s)
	for _, c := range s.Items {
		if c.T == title {
			return c.K
		}
	}
	r.t.Fatalf("no %s %q in %s", row, title, w.Body)
	return ""
}

// ask calls recinfo and returns the status and the raw object (so absent keys can be told from zero values).
func (r *recInfoEnv) ask(k string) (int, map[string]any) {
	req := httptest.NewRequest("GET", "/x?k="+url.QueryEscape(k), nil).WithContext(httpx.WithUser(r.ctx, r.user))
	w := httptest.NewRecorder()
	r.e.hub.tvRecInfo(w, req)
	m := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

// G2c (R3-A6): a matched film gives its year, the genres and the saved rating of exactly that film; a series
// episode never gets the series' year, genres or rating.
func TestLibraryTVRecInfoFactsPerKeyKind(t *testing.T) {
	titles := fakeDetails{by: map[string]dmi.Entry{
		"movie|Fabled":     {Kind: "movie", Year: 2011, Rating: 6.1, Genres: []string{"Drama", "Fantasy"}, Overview: "Ein Fluch."},
		"tv|Eine Serie":     {Kind: "tv", Year: 2005, Rating: 8.7, Genres: []string{"Krimi"}, Overview: "Die ganze Serie."},
		"movie|Ohne Text":   {Kind: "movie", Year: 2012, Rating: 7.2, Overview: "Der Film ohne Sendetext."},
		"movie|Noch ein Fi": {Kind: "movie", Year: 1999, Rating: 9},
	}}
	ep := rec("Eine Serie", "Staffel 2, Folge 3: Der Fall ein", 30)
	ep.Path = "/m/a1.ts"
	ep.Length = 50 * 60 * 1e9
	film := rec("Fabled", "Drama, USA 2011", 20)
	film.Path = "/m/b.ts"
	plain := rec("Ohne Text", "Komödie, DEU 2012", 10)
	plain.Path = "/m/c.ts"
	env := newRecInfoEnv(t, []boxmatch.Recording{ep, film, plain}, titles)

	_, f := env.ask(env.entryKey("films", "Fabled") + "#/m/b.ts")
	if f["y"] != float64(2011) || f["r"] != 6.1 || f["d"] != "Drama, USA 2011" || fmt.Sprint(f["g"]) != "[Drama Fantasy]" {
		t.Fatalf("film facts: %v", f)
	}
	if _, ok := f["ch"]; ok {
		t.Fatalf("the index holds no channel, so none is sent: %v", f)
	}
	_, g := env.ask(env.entryKey("films", "Ohne Text") + "#/m/c.ts")
	if g["y"] != float64(2012) || g["r"] != 7.2 {
		t.Fatalf("second film: %v", g)
	}
	_, s := env.ask(env.entryKey("series", "Eine Serie") + "#/m/a1.ts")
	if s["d"] != "Staffel 2, Folge 3: Der Fall ein" || s["e"] != "S2E3" || s["m"] != float64(50) {
		t.Fatalf("episode own facts: %v", s)
	}
	for _, k := range []string{"y", "r", "g", "ch"} {
		if v, ok := s[k]; ok {
			t.Fatalf("an episode answer must not carry %q (the series' value %v is not the episode's): %v", k, v, s)
		}
	}
}

// Without DreamMediaInfo (or with the plugin data off) the film still gives what the index knows: the matched year and the
// genre of its guide line; no rating is made up and nothing is asked online.
func TestLibraryTVRecInfoFactsWithoutPluginData(t *testing.T) {
	film := rec("Fabled", "Drama, USA 2011", 20)
	film.Path = "/m/b.ts"
	env := newRecInfoEnv(t, []boxmatch.Recording{film}, nil)
	_, f := env.ask(env.entryKey("films", "Fabled") + "#/m/b.ts")
	if f["y"] != float64(2011) || fmt.Sprint(f["g"]) != "[Drama]" {
		t.Fatalf("index facts: %v", f)
	}
	if _, ok := f["r"]; ok {
		t.Fatalf("no rating is known: %v", f)
	}
}

// A recording the index put in no entry and a file it does not know give only what they really have.
func TestLibraryTVRecInfoUnmatchedHasOnlyTitleAndStart(t *testing.T) {
	u := rec("Unklares Ding", "", 40)
	u.Path = "/m/u.ts"
	env := newRecInfoEnv(t, []boxmatch.Recording{u}, fakeDetails{by: map[string]dmi.Entry{"movie|Unklares Ding": {Kind: "movie", Year: 2001, Rating: 5}}})
	req := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(env.ctx, env.user))
	req.SetPathValue("id", "films")
	env.e.hub.tvRow(httptest.NewRecorder(), req) // reads the box: the recordings are sorted into entries and leftovers
	lefts, _ := env.e.hub.Index.BoxLefts(env.ctx, env.e.hub.boxScope(env.ctx), "")
	if len(lefts) != 1 {
		t.Fatalf("the recording should be a leftover: %v", lefts)
	}
	c, a := env.ask(env.e.hub.boxScope(env.ctx) + ":" + tvUnmatchedEntry + "#/m/u.ts")
	if c != 200 || a["t"] != "Unklares Ding" || a["ts"] != float64(40) {
		t.Fatalf("unmatched: %d %v", c, a)
	}
	for _, k := range []string{"y", "r", "g", "ch", "d", "m", "e"} {
		if _, ok := a[k]; ok {
			t.Fatalf("an unmatched recording must not carry %q: %v", k, a)
		}
	}
}
