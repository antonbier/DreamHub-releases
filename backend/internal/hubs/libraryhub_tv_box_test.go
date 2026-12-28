package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// N2: a box recording is a TV card (source B), its page lists the recordings,
// PLAY starts the file in the box's player, the end marks it seen and offers
// the next episode.
func TestLibraryTVBoxRecordings(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Eine Serie", "Staffel 2, Folge 3: Der Fall", 30),
		rec("Eine Serie", "Staffel 2, Folge 4", 20),
		rec("Fabled", "Drama, USA 2011", 5),
	}}}
	fb.recs["main"][0].Path, fb.recs["main"][1].Path = "/m/a1.ts", "/m/a2.ts"
	fb.recs["main"][0].Resume, fb.recs["main"][0].Length = 20*60*1e9, 50*60*1e9
	e := newBoxEnv(t, fb)
	e.hub.Store = e.st
	pb := &playBox{}
	e.hub.WC = pb
	user, _ := e.st.EnsureDefaultUser(ctx)
	call := func(h http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	rows := func() (cards []tvCard) {
		rec := call(func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("id", "films")
			e.hub.tvRow(w, r)
		}, "GET", "/x", "")
		var f, s struct {
			Items []tvCard `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &f)
		rec = call(func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("id", "series")
			e.hub.tvRow(w, r)
		}, "GET", "/x", "")
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		return append(f.Items, s.Items...)
	}
	var film, series tvCard
	for _, c := range rows() {
		if c.S != "B" || !strings.HasPrefix(c.K, "box-main:") {
			t.Fatalf("a card of a box has the source B and a box key: %+v", c)
		}
		if c.T == "Fabled" {
			film = c
		} else {
			series = c
		}
	}
	if film.K == "" || series.K == "" {
		t.Fatalf("film %+v series %+v", film, series)
	}

	// The series' page: its recordings as episodes of season 2, the first one started.
	title := func(key, q string) tvDetail {
		rec := call(func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("key", key)
			e.hub.tvTitle(w, r)
		}, "GET", "/x"+q, "")
		if rec.Code != 200 {
			t.Fatalf("title %s: %d %s", key, rec.Code, rec.Body)
		}
		var d tvDetail
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := title(series.K, "")
	if len(d.Se) != 1 || d.Se[0].N != 2 || d.Sn != 2 || len(d.Ep) != 2 || d.Ep[0].N != "S2E3" || d.Ep[0].W != 1 || d.Ep[0].P != 40 || d.Ep[1].W != 0 || d.Ep[0].Src != "B" {
		t.Fatalf("series page: %+v", d)
	}
	if len(d.Src) != 1 || d.Src[0].S != "B" {
		t.Fatalf("sources: %+v", d.Src)
	}
	if fd := title(film.K, ""); len(fd.Ep) != 0 || len(fd.Src) != 1 {
		t.Fatalf("film page: %+v", fd)
	}
	// What DreamMediaInfo saved for the film (same name and year) is its page's text, with no key.
	e.hub.Plugin = &PluginPosters{Titles: fakeDMI{"movie|Fabled": {Kind: "movie", Year: 2011, Overview: "Aus DreamMediaInfo", Rating: 6.4}}}
	if fd := title(film.K, ""); fd.D != "Aus DreamMediaInfo" || fd.R != 6.4 {
		t.Errorf("the plugin's text on the film page: %q %v", fd.D, fd.R)
	}
	e.hub.Plugin = nil
	if rec := call(func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("key", "box-other:"+film.K[len("box-main:"):])
		e.hub.tvTitle(w, r)
	}, "GET", "/x", ""); rec.Code != 404 {
		t.Fatalf("another box's key: %d", rec.Code)
	}

	// Play: the first episode resumes at its 20 minutes through the box's player.
	play := func(key, body string) (int, struct {
		T        string `json:"t"`
		Duration int64  `json:"duration"`
		Start    int64  `json:"start"`
	}) {
		rec := call(e.hub.tvPlay, "POST", "/x", `{"key":`+strconv.Quote(key)+body+`}`)
		var out struct {
			T        string `json:"t"`
			Duration int64  `json:"duration"`
			Start    int64  `json:"start"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := play(d.Ep[0].K+"x", ""); code != 404 {
		t.Fatalf("a path the index does not know: %d", code)
	}
	code, pl := play(d.Ep[0].K, "")
	if code != 200 || pl.T == "" || pl.Start != 20*60*1000 || pl.Duration != 50*60*1000 {
		t.Fatalf("play: %d %+v", code, pl)
	}
	if len(pb.played) != 1 || pb.played[0] != "1:0:0:0:0:0:0:0:0:0:/m/a1.ts" || pb.starts[0] != 20*60*1000 {
		t.Fatalf("the box's player got %v %v", pb.played, pb.starts)
	}
	if _, pl0 := play(d.Ep[0].K, `,"start":0`); pl0.Start != 0 || pb.starts[1] != 0 {
		t.Fatalf("start 0: %+v %v", pl0, pb.starts)
	}
	if code, _ := play(film.K, ""); code != 200 || !strings.HasSuffix(pb.played[2], ".ts") {
		t.Fatalf("the film plays through its entry's key: %v", pb.played)
	}

	// Reports: no server to tell, still 200; the end marks the recording seen and
	// offers the next episode; the last one offers none.
	progress := func(tk, state string) map[string]any {
		rec := call(e.hub.tvProgress, "POST", "/x", `{"t":`+strconv.Quote(tk)+`,"ms":1000,"state":`+strconv.Quote(state)+`}`)
		if rec.Code != 200 {
			t.Fatalf("progress %s: %d %s", state, rec.Code, rec.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	progress(pl.T, "start")
	progress(pl.T, "progress")
	out := progress(pl.T, "end")
	next, _ := out["next"].(map[string]any)
	if next == nil || next["n"] != "S2E4" || !strings.HasSuffix(next["k"].(string), "#/m/a2.ts") || out["wait"] == nil {
		t.Fatalf("end: %+v", out)
	}
	if seen, _ := e.st.BoxSeen(ctx, "box-main"); !seen["/m/a1.ts"] {
		t.Fatalf("the end marks the recording as seen: %v", seen)
	}
	if d2 := title(series.K, ""); d2.Ep[0].W != 2 {
		t.Fatalf("seen on the page: %+v", d2.Ep[0])
	}
	_, last := play(next["k"].(string), "")
	if out := progress(last.T, "end"); out["next"] != nil {
		t.Fatalf("the last episode offers none: %+v", out)
	}

	// Without DreamHub on the box (no player) a recording cannot be played here.
	e.hub.WC = nil
	if code, _ := play(film.K, ""); code != 409 {
		t.Fatalf("no player: %d", code)
	}
}

func TestTVBoxGuideTextTakesTheNewestRecordingThatHasOne(t *testing.T) {
	recs := []index.BoxRec{{Text: "  "}, {Text: " A film about hunters. "}, {Text: "older"}}
	if got := tvBoxGuideText(recs); got != "A film about hunters." {
		t.Fatalf("got %q", got)
	}
	if got := tvBoxGuideText(nil); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestTVSeasonStateFromTheShownList(t *testing.T) {
	ts := tvSeason{N: 5, W: 2, C: 22, V: 22}
	list := make([]tvEpisode, 22)
	for i := range list {
		list[i].W = 2
	}
	list[3].W, list[4].W, list[5].W, list[6].W = 0, 1, 1, 1
	tvSeasonStateFrom(&ts, list)
	if ts.W != 1 || ts.V != 18 {
		t.Fatalf("got W=%d V=%d", ts.W, ts.V)
	}
	for i := range list {
		list[i].W = 2
	}
	tvSeasonStateFrom(&ts, list)
	if ts.W != 2 || ts.V != 22 {
		t.Fatalf("got W=%d V=%d", ts.W, ts.V)
	}
}
