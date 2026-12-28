package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// trashPlanner stands in for the media hub: it records what it was asked to move.
type trashPlanner struct {
	fakeBoxes
	asked []string
}

func (p *trashPlanner) PlanTrashPaths(_ context.Context, _ store.User, paths []string) (plan.Plan, error) {
	p.asked = append(p.asked, paths...)
	return plan.Plan{ID: "tok1"}, nil
}

// RC100 step 5: the TV's own menu on box recordings.
func TestLibraryTVMenuOnBoxRecordings(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &trashPlanner{fakeBoxes: fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Eine Serie", "Staffel 2, Folge 3: Der Fall", 30),
		rec("Eine Serie", "Staffel 2, Folge 4", 20),
		rec("Fabled", "Drama, USA 2011", 5),
		rec("Eine Sendung", "", 4),
	}}}}
	fb.recs["main"][0].Path, fb.recs["main"][1].Path = "/m/a1.ts", "/m/a2.ts"
	e := newBoxEnv(t, &fb.fakeBoxes)
	e.hub.Recordings = fb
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
	var films, series struct {
		Items []tvCard `json:"items"`
	}
	for id, into := range map[string]*struct {
		Items []tvCard `json:"items"`
	}{"films": &films, "series": &series} {
		rec := call(func(w http.ResponseWriter, r *http.Request) { r.SetPathValue("id", id); e.hub.tvRow(w, r) }, "GET", "/x", "")
		_ = json.Unmarshal(rec.Body.Bytes(), into)
	}
	if len(films.Items) != 1 || len(series.Items) != 1 {
		t.Fatalf("rows: %+v %+v", films, series)
	}

	// Not seen: a recording seen before is not seen after; one note per path.
	_ = e.st.SetBoxSeen(ctx, "box-main", "/m/a1.ts", true, 1)
	if rec := call(e.hub.tvSeen, "POST", "/x", `{"key":"`+series.Items[0].K+`#/m/a1.ts","seen":false}`); rec.Code != 200 {
		t.Fatalf("unseen: %d %s", rec.Code, rec.Body)
	}
	if m, _ := e.st.BoxSeen(ctx, "box-main"); m["/m/a1.ts"] {
		t.Fatalf("still seen: %v", m)
	}
	if rec := call(e.hub.tvSeen, "POST", "/x", `{"key":"`+films.Items[0].K+`"}`); rec.Code != 400 {
		t.Fatalf("seen needs a value: %d", rec.Code)
	}

	// Trash: a recording or a film is planned, a whole series never.
	if rec := call(e.hub.tvTrashPlan, "POST", "/x", `{"keys":["`+series.Items[0].K+`"]}`); rec.Code != 409 || len(fb.asked) != 0 {
		t.Fatalf("a whole series is refused: %d %v", rec.Code, fb.asked)
	}
	rec := call(e.hub.tvTrashPlan, "POST", "/x", `{"keys":["`+series.Items[0].K+`#/m/a2.ts","`+films.Items[0].K+`"]}`)
	var tp struct {
		Token string   `json:"token"`
		Lines []string `json:"lines"`
		N     int      `json:"n"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tp)
	if rec.Code != 200 || tp.Token != "tok1" || tp.N != 2 || len(fb.asked) != 2 || fb.asked[0] != "/m/a2.ts" {
		t.Fatalf("trash plan: %d %s asked %v", rec.Code, rec.Body, fb.asked)
	}
	if rec := call(e.hub.tvTrashPlan, "POST", "/x", `{"keys":["plex1:abc"]}`); rec.Code != 404 {
		t.Fatalf("a server title is never touched: %d", rec.Code)
	}

	// Recordings in no entry: listed as cards, playable, markable, trashable.
	rec = call(e.hub.tvUnmatched, "GET", "/x", "")
	var um struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &um)
	if len(um.Items) != 1 || um.Items[0].T != "Eine Sendung" || !strings.Contains(um.Items[0].K, ":~#") {
		t.Fatalf("unmatched: %s", rec.Body)
	}
	if rec := call(e.hub.tvPlay, "POST", "/x", `{"key":"`+um.Items[0].K+`"}`); rec.Code != 200 || len(pb.played) != 1 || !strings.HasSuffix(pb.played[0], "Eine Sendung.ts") {
		t.Fatalf("play: %d %s %v", rec.Code, rec.Body, pb.played)
	}
	if rec := call(e.hub.tvSeen, "POST", "/x", `{"keys":["`+um.Items[0].K+`"],"seen":true}`); rec.Code != 200 {
		t.Fatalf("seen: %d %s", rec.Code, rec.Body)
	}
	fb.asked = nil
	if rec := call(e.hub.tvTrashPlan, "POST", "/x", `{"keys":["`+um.Items[0].K+`"]}`); rec.Code != 200 || len(fb.asked) != 1 {
		t.Fatalf("trash: %d %s", rec.Code, rec.Body)
	}

	// The recordings list: matched and unmatched together, each with a key the play and trash calls take.
	rec = call(e.hub.tvRecordings, "GET", "/x", "")
	var rl struct {
		Box   string        `json:"box"`
		Items []tvRecording `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rl)
	if rec.Code != 200 || len(rl.Items) != 4 {
		t.Fatalf("recordings list: %d %s", rec.Code, rec.Body)
	}
	unmatched := 0
	for _, it := range rl.Items {
		if it.U {
			unmatched++
		}
		if it.K == "" || it.T == "" {
			t.Fatalf("incomplete line: %+v", it)
		}
	}
	if unmatched != 1 {
		t.Fatalf("one recording is in no entry: %+v", rl.Items)
	}
}

// A title taken out of Continue watching stays out until it is watched again.
func TestLibraryTVContinueHide(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Store = e.st
	at := time.Unix(1000, 0)
	e.hub.Now = func() time.Time { return at }
	items := []libItemView{{Instance: "p", Ref: "1", LastViewedAt: 900}, {Instance: "p", Ref: "2", LastViewedAt: 950}}
	if got := e.hub.withoutHidden(ctx, items); len(got) != 2 {
		t.Fatalf("nothing hidden: %d", len(got))
	}
	user, _ := e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("POST", "/x", strings.NewReader(`{"key":"p:1"}`)).WithContext(httpx.WithUser(ctx, user))
	w := httptest.NewRecorder()
	e.hub.tvHideContinue(w, r)
	if w.Code != 200 {
		t.Fatalf("hide: %d %s", w.Code, w.Body)
	}
	got := e.hub.withoutHidden(ctx, items)
	if len(got) != 1 || got[0].Ref != "2" {
		t.Fatalf("hidden: %+v", got)
	}
	items[0].LastViewedAt = 1500 // watched again after the note
	if got := e.hub.withoutHidden(ctx, items); len(got) != 2 {
		t.Fatalf("it comes back: %d", len(got))
	}
}
