package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// fakeRegistry is the installation's list of boxes.
type fakeRegistry struct {
	mu  sync.Mutex
	ids []string
	off map[string]bool
}

func (f *fakeRegistry) List() []boxes.Entry {
	var out []boxes.Entry
	for i, id := range f.ids {
		out = append(out, boxes.Entry{Box: store.Box{ID: id, Name: "Box " + id}, Local: i == 0})
	}
	return out
}

func (f *fakeRegistry) Online(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.off[id]
}

func (f *fakeRegistry) setOff(id string, off bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.off == nil {
		f.off = map[string]bool{}
	}
	f.off[id] = off
}

// asProfile gives a request the profile that may use the boxes named in the
// X-Profile-Boxes header (none named: every box).
func asProfile(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("X-Profile-Boxes"); h != "" {
			r = r.WithContext(httpx.WithUser(r.Context(), store.User{Boxes: strings.Split(h, ",")}))
		}
		next.ServeHTTP(w, r)
	})
}

func newBoxesEnv(t *testing.T, fb *fakeBoxes, reg *fakeRegistry, drivers ...library.Driver) *libEnv {
	t.Helper()
	var e *libEnv
	if len(drivers) > 0 {
		e = newLibEnv(t, drivers, plexCfg())
	} else {
		e = newLibEnv(t, nil)
	}
	e.hub.Store = e.st
	e.hub.Recordings = fb
	e.hub.BoxSources = reg
	e.setNow(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	mux := http.NewServeMux()
	e.hub.Mount(mux)
	srv := httptest.NewServer(asProfile(withBox(mux)))
	t.Cleanup(srv.Close)
	e.srv = srv
	return e
}

// waitTitles asks for the list until its titles are the wanted ones: the
// boxes that are not the selected one are read in the background.
func waitTitles(t *testing.T, e *libEnv, path string, want ...string) []string {
	t.Helper()
	var got []string
	for i := 0; i < 100; i++ {
		var p index.Page
		e.get(t, path, 200, &p)
		got = titlesOf(p)
		if len(got) == len(want) {
			ok := true
			seen := map[string]bool{}
			for _, g := range got {
				seen[g] = true
			}
			for _, w := range want {
				ok = ok && seen[w]
			}
			if ok {
				return got
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: wanted %v, got %v", path, want, got)
	return nil
}

func twoBoxes() (*fakeBoxes, *fakeRegistry) {
	return &fakeBoxes{recs: map[string][]boxmatch.Recording{
			"main":   {rec("Fabled", "Drama, USA 2011", 30)},
			"second": {rec("Zorro", "Spielfilm, USA 1975", 40)},
		}, off: map[string]bool{}},
		&fakeRegistry{ids: []string{"main", "second"}}
}

func TestLibraryEveryBoxIsASource(t *testing.T) {
	fb, reg := twoBoxes()
	e := newBoxesEnv(t, fb, reg)
	// Asked for the first box, the library lists the second box's recordings too.
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	waitTitles(t, e, "/api/v1/library/items?box=second", "Fabled", "Zorro")
	// Each box is a chip of its own.
	waitTitles(t, e, "/api/v1/library/items?box=main&instance=box-second", "Zorro")
	waitTitles(t, e, "/api/v1/library/items?box=main&instance=box", "Fabled")
	// Search finds a recording of a box that is not the selected one.
	var found struct{ Items []index.Row }
	e.get(t, "/api/v1/library/search?box=main&q=zorro", 200, &found)
	if len(found.Items) != 1 {
		t.Fatalf("search missed the other box: %+v", found.Items)
	}
}

func TestLibraryAProfileSeesOnlyTheBoxesItMayUse(t *testing.T) {
	fb, reg := twoBoxes()
	e := newBoxesEnv(t, fb, reg)
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/library/items?box=main", nil)
	req.Header.Set("X-Profile-Boxes", "main")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var p index.Page
	if err := jsonDecode(resp, &p); err != nil {
		t.Fatal(err)
	}
	if got := titlesOf(p); len(got) != 1 || got[0] != "Fabled" {
		t.Fatalf("a profile that may use only main sees %v", got)
	}
	// Nor does the box list name the other box, and the chip finds nothing.
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/v1/library/boxes?box=main", nil)
	req.Header.Set("X-Profile-Boxes", "main")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var list struct{ Boxes []libBoxView }
	if err := jsonDecode(resp2, &list); err != nil || len(list.Boxes) != 1 || list.Boxes[0].ID != "main" {
		t.Fatalf("box list %+v %v", list, err)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/v1/library/items?box=main&instance=box-second", nil)
	req.Header.Set("X-Profile-Boxes", "main")
	resp3, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	var chip index.Page
	if err := jsonDecode(resp3, &chip); err != nil || len(chip.Items) != 0 {
		t.Fatalf("the chip of a box the profile may not use listed %v", titlesOf(chip))
	}
}

func TestLibraryBoxSwitchHidesAndDoesNotReadTheBox(t *testing.T) {
	fb, reg := twoBoxes()
	e := newBoxesEnv(t, fb, reg)
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	var list struct{ Boxes []libBoxView }
	e.get(t, "/api/v1/library/boxes?box=main", 200, &list)
	if len(list.Boxes) != 2 || !list.Boxes[0].Shown || !list.Boxes[1].Shown || !list.Boxes[0].Selected || list.Boxes[1].Entries != 1 || list.Boxes[1].SyncedAt == 0 {
		t.Fatalf("boxes %+v", list.Boxes)
	}
	e.send(t, "POST", "/api/v1/library/boxes/second/show?box=main", `{"show":false}`, 200, nil)
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled")
	e.get(t, "/api/v1/library/boxes?box=main", 200, &list)
	if list.Boxes[1].Shown {
		t.Fatalf("the switch did not stick: %+v", list.Boxes[1])
	}
	// A hidden box is not read, even when its entries are old.
	before := fb.calls["second"]
	e.setNow(time.Date(2026, 11, 22, 14, 0, 0, 0, time.UTC))
	var p index.Page
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	time.Sleep(100 * time.Millisecond)
	fb.mu.Lock()
	after := fb.calls["second"]
	fb.mu.Unlock()
	if after != before {
		t.Fatalf("a hidden box was read: %d -> %d", before, after)
	}
	// Switched on again, it shows at once (what was read is kept).
	e.send(t, "POST", "/api/v1/library/boxes/second/show?box=main", `{"show":true}`, 200, nil)
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	// The selected box cannot go off; an unknown box is refused; a bad body too.
	e.send(t, "POST", "/api/v1/library/boxes/main/show?box=main", `{"show":false}`, 409, nil)
	e.send(t, "POST", "/api/v1/library/boxes/ghost/show?box=main", `{"show":false}`, 404, nil)
	e.send(t, "POST", "/api/v1/library/boxes/second/show?box=main", `{}`, 400, nil)
	// Looking from the second box, the first can be hidden and the second cannot.
	e.send(t, "POST", "/api/v1/library/boxes/main/show?box=second", `{"show":false}`, 200, nil)
	waitTitles(t, e, "/api/v1/library/items?box=second", "Zorro")
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
}

func TestLibraryABoxThatDoesNotAnswerShowsItsLastKnownState(t *testing.T) {
	fb, reg := twoBoxes()
	e := newBoxesEnv(t, fb, reg)
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	reg.setOff("second", true)
	fb.mu.Lock()
	before := fb.calls["second"]
	fb.mu.Unlock()
	e.setNow(time.Date(2026, 11, 22, 15, 0, 0, 0, time.UTC)) // old enough to be read again
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro")
	time.Sleep(100 * time.Millisecond)
	fb.mu.Lock()
	after := fb.calls["second"]
	fb.mu.Unlock()
	if after != before {
		t.Fatalf("a box that does not answer was read: %d -> %d", before, after)
	}
	var list struct{ Boxes []libBoxView }
	e.get(t, "/api/v1/library/boxes?box=main", 200, &list)
	b := list.Boxes[1]
	if b.Online || !b.Stale || b.SyncedAt == 0 || b.Entries != 1 {
		t.Fatalf("the offline box says %+v", b)
	}
	if list.Boxes[0].Stale {
		t.Fatalf("the selected box is not stale: %+v", list.Boxes[0])
	}
	// Back again: read again, and not stale.
	reg.setOff("second", false)
	fb.mu.Lock()
	fb.recs["second"] = append(fb.recs["second"], rec("Alien", "Spielfilm, USA 1979", 50))
	fb.mu.Unlock()
	waitTitles(t, e, "/api/v1/library/items?box=main", "Fabled", "Zorro", "Alien")
}

func TestLibraryABoxNeverReadAndOffIsSimplyAbsent(t *testing.T) {
	fb, reg := twoBoxes()
	reg.setOff("second", true)
	e := newBoxesEnv(t, fb, reg)
	var p index.Page
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	time.Sleep(100 * time.Millisecond)
	e.get(t, "/api/v1/library/items?box=main", 200, &p)
	if got := titlesOf(p); len(got) != 1 || got[0] != "Fabled" {
		t.Fatalf("%v", got)
	}
	if fb.calls["second"] != 0 {
		t.Fatalf("an unreachable box was read")
	}
	var list struct{ Boxes []libBoxView }
	e.get(t, "/api/v1/library/boxes?box=main", 200, &list)
	if b := list.Boxes[1]; b.Online || b.Stale || b.SyncedAt != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestLibraryMoreThanOneSourceCountsOnlyShownBoxes(t *testing.T) {
	ctx := context.Background()
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{
		"main":   {{Path: "/m/dark1.ts", Folder: "/m/", Title: "Dark", Text: "Staffel 1, Folge 2", Time: 20, Size: 5}},
		"second": {{Path: "/s/dark1.ts", Folder: "/s/", Title: "Dark", Text: "Staffel 1, Folge 3", Time: 20, Size: 5}},
	}, off: map[string]bool{}}
	reg := &fakeRegistry{ids: []string{"main", "second"}}
	e := newBoxesEnv(t, fb, reg, plexdriver.New(pmock.New()))
	e.hub.Refresh(ctx)
	multi := func(want int) index.Page { // one title with want sources
		var p index.Page
		for i := 0; i < 100; i++ {
			e.get(t, "/api/v1/library/items?box=main&multi=1&tab=series", 200, &p)
			if len(p.Items) == 1 && len(p.Items[0].Sources) == want {
				return p
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("multi: wanted one title on %d sources, got %+v", want, p.Items)
		return p
	}
	multi(3) // the server and two boxes
	e.send(t, "POST", "/api/v1/library/boxes/second/show?box=main", `{"show":false}`, 200, nil)
	multi(2) // a hidden box no longer counts as a source
	// With the second box and the server both gone from view, nothing is on more than one source.
	e.send(t, "POST", "/api/v1/library/boxes/second/show?box=main", `{"show":true}`, 200, nil)
	multi(3)
}

func jsonDecode(resp *http.Response, out any) error {
	return json.NewDecoder(resp.Body).Decode(out)
}

func TestLibraryReadsAtMostAFewBoxesAndOneAtATime(t *testing.T) {
	recs := map[string][]boxmatch.Recording{}
	reg := &fakeRegistry{}
	for i := 0; i < 12; i++ {
		id := "b" + string(rune('a'+i))
		reg.ids = append(reg.ids, id)
		recs[id] = []boxmatch.Recording{rec("Film "+id, "Drama, USA 2011", int64(10+i))}
	}
	e := newBoxesEnv(t, &fakeBoxes{recs: recs, off: map[string]bool{}}, reg)
	if got := len(e.hub.shownBoxes(box.With(context.Background(), "ba"))); got != maxShownBoxes {
		t.Fatalf("%d boxes shown, the limit is %d", got, maxShownBoxes)
	}
	// The selected box is shown even when it is past the limit.
	late := e.hub.shownBoxes(box.With(context.Background(), "bl"))
	if len(late) != maxShownBoxes+1 || !late[len(late)-1].Selected {
		t.Fatalf("%+v", late)
	}
}

// A box switched on past the limit of eight is not listed or read; the box list says so
// instead of claiming it is in the library (found in the UX 4 run).
func TestLibraryBoxListSaysWhichBoxesPastTheLimitAreLeftOut(t *testing.T) {
	reg := &fakeRegistry{}
	recs := map[string][]boxmatch.Recording{}
	for i := 0; i < 11; i++ {
		id := "b" + string(rune('a'+i))
		reg.ids = append(reg.ids, id)
		recs[id] = []boxmatch.Recording{rec("Film "+id, "Drama, USA 2011", int64(10+i))}
	}
	e := newBoxesEnv(t, &fakeBoxes{recs: recs, off: map[string]bool{}}, reg)
	resp, err := http.Get(e.srv.URL + "/api/v1/library/boxes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Boxes []struct {
			ID     string `json:"id"`
			Shown  bool   `json:"shown"`
			Capped bool   `json:"capped"`
		} `json:"boxes"`
	}
	if err := jsonDecode(resp, &out); err != nil {
		t.Fatal(err)
	}
	capped := 0
	for i, b := range out.Boxes {
		if b.Capped {
			capped++
			if i < maxShownBoxes {
				t.Fatalf("box %d (%s) is capped but within the limit", i, b.ID)
			}
		}
	}
	if len(out.Boxes) != 11 || capped != 3 {
		t.Fatalf("%d boxes, %d capped", len(out.Boxes), capped)
	}
}

// Nobody has to open the library for the other boxes to be read: a timer of its own does it
// (UXR-4 of the UX 4 run). Hidden boxes and boxes that do not answer are left alone.
func TestLibraryTheBoxWatchReadsTheBoxesWithoutARequest(t *testing.T) {
	fb, reg := twoBoxes()
	reg.ids = append(reg.ids, "third", "fourth")
	fb.recs["third"] = []boxmatch.Recording{rec("Heidi", "Spielfilm, D 1952", 50)}
	fb.recs["fourth"] = []boxmatch.Recording{rec("Vertigo", "Spielfilm, USA 1958", 60)}
	reg.setOff("fourth", true)
	e := newBoxesEnv(t, fb, reg)
	// "third" is switched off for the library.
	e.send(t, "POST", "/api/v1/library/boxes/third/show?box=main", `{"show":false}`, 200, nil)
	e.hub.boxWatchStep(context.Background())
	for _, id := range []string{"main", "second"} {
		if st, _ := e.hub.Index.BoxState(context.Background(), id); st.SyncedAt == 0 || st.Recordings != 1 {
			t.Fatalf("%s was not read by the watch: %+v", id, st)
		}
	}
	for _, id := range []string{"third", "fourth"} {
		if st, _ := e.hub.Index.BoxState(context.Background(), id); st.SyncedAt != 0 {
			t.Fatalf("%s should not be read (hidden or off): %+v", id, st)
		}
	}
}
