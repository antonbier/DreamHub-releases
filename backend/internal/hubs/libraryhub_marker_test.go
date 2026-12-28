package hubs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	srmock "github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type markerAnswer struct {
	Available bool `json:"available"`
	Writable  bool `json:"writable"`
	Marker    *struct {
		FSID   string `json:"fsid"`
		Active bool   `json:"active"`
	} `json:"marker"`
}

// The marker actions are a preview first; nothing is sent before the apply;
// the apply reads, toggles only when needed and verifies.
func TestLibraryMarkerThroughThePreview(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{jellyfindriver.New(jmock.New(), "jellyfin")}, jellyfinCfg())
	e.hub.Plans = plan.NewService(e.st, time.Now)
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
	s := list.Items[0]
	base := "/api/v1/library/instances/" + s.Instance + "/items/" + s.Ref + "/marker"

	// No plugin client: the page still loads.
	var a markerAnswer
	e.get(t, base, 200, &a)
	if a.Available || a.Marker != nil {
		t.Fatalf("without SerienRecorder: %+v", a)
	}

	sr := srmock.New()
	e.hub.SR = sr
	if err := sr.CreateMarker(ctx, serienrecorder.NewMarker{Name: s.Title, FSID: "fs-1", WLID: "1"}); err != nil {
		t.Fatal(err)
	}
	sr.Calls = nil
	e.get(t, base, 200, &a)
	if !a.Available || !a.Writable || a.Marker == nil || !a.Marker.Active || a.Marker.FSID != "fs-1" {
		t.Fatalf("with a marker: %+v", a)
	}

	apply := func(action string, extra map[string]any, want int) {
		t.Helper()
		body := map[string]any{"action": action}
		for k, v := range extra {
			body[k] = v
		}
		b, _ := json.Marshal(body)
		var pl struct {
			Plan plan.Plan `json:"plan"`
		}
		sent := func() int { return sr.Calls["toggle"] + sr.Calls["create"] + sr.Calls["delete"] }
		before := sent()
		e.send(t, "POST", base+"/plan", string(b), want, &pl)
		if sent() != before {
			t.Fatalf("a preview sent %v", sr.Calls)
		}
		if want != 200 {
			return
		}
		if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (found, active bool) {
		var a markerAnswer
		e.get(t, base, 200, &a)
		return a.Marker != nil, a.Marker != nil && a.Marker.Active
	}

	apply("resume", nil, 409) // already active: nothing to change
	apply("pause", nil, 200)
	if _, act := state(); act || sr.Calls["toggle"] != 1 {
		t.Fatalf("paused? calls %v", sr.Calls)
	}
	apply("pause", nil, 409)
	apply("resume", nil, 200)
	if _, act := state(); !act || sr.Calls["toggle"] != 2 {
		t.Fatalf("resumed? calls %v", sr.Calls)
	}
	apply("create", map[string]any{"fsid": "x"}, 409) // there is one
	apply("remove", map[string]any{"removeTimer": true}, 200)
	if found, _ := state(); found || sr.Calls["delete"] != 1 {
		t.Fatalf("removed? calls %v", sr.Calls)
	}
	apply("pause", nil, 404)  // no marker
	apply("create", nil, 400) // needs the fsid
	apply("create", map[string]any{"fsid": "fs-2", "wlid": "2"}, 200)
	if found, act := state(); !found || !act {
		t.Fatal("created marker should be active and found by the series' title")
	}
	apply("bogus", nil, 400)

	// An API version the writes were not read from: refused, nothing sent.
	sr.APIVersion = "2.13"
	sr.Calls = nil
	apply("pause", nil, 409)
	e.get(t, base, 200, &a)
	if !a.Available || a.Writable {
		t.Fatalf("unknown API version: %+v", a)
	}
	if len(sr.Calls) != 0 {
		t.Fatalf("sent %v", sr.Calls)
	}
}

// A change on the box between preview and apply makes the plan stale.
func TestLibraryMarkerPlanGoesStale(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{jellyfindriver.New(jmock.New(), "jellyfin")}, jellyfinCfg())
	e.hub.Plans = plan.NewService(e.st, time.Now)
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
	s := list.Items[0]
	sr := srmock.New()
	e.hub.SR = sr
	_ = sr.CreateMarker(ctx, serienrecorder.NewMarker{Name: s.Title, FSID: "fs-1"})
	var pl struct {
		Plan plan.Plan `json:"plan"`
	}
	e.send(t, "POST", "/api/v1/library/instances/"+s.Instance+"/items/"+s.Ref+"/marker/plan", `{"action":"pause"}`, 200, &pl)
	_ = sr.ToggleMarker(ctx, "fs-1") // someone paused it on the box meanwhile
	sr.Calls = nil
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err == nil {
		t.Fatal("stale plan applied")
	}
	if len(sr.Calls) != 0 {
		t.Fatalf("stale apply sent %v", sr.Calls)
	}
}

// "Make a marker" (V2): the plugin's search, then a preview, then the create.
// The preview sends nothing; a search of one letter asks nothing; a marker
// that exists is refused; one made meanwhile makes the plan stale.
func TestLibraryMarkerSearchAndCreate(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	type hit struct {
		Name   string `json:"name"`
		FSID   string `json:"fsid"`
		WLID   string `json:"wlid"`
		Marker int    `json:"marker"`
	}
	type answer struct {
		Available bool  `json:"available"`
		Writable  bool  `json:"writable"`
		Hits      []hit `json:"hits"`
		Next      int   `json:"next"`
	}
	var a answer
	e.get(t, "/api/v1/library/markers/search?q=tatort", 200, &a)
	if a.Available || len(a.Hits) != 0 {
		t.Fatalf("no plugin: %+v", a)
	}
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"tatort","wlid":"3125","name":"Tatort","info":"D 1970-"}`, 409, nil)

	sr := srmock.New()
	e.hub.SR = sr
	e.get(t, "/api/v1/library/markers/search?q=t", 200, &a)
	if !a.Available || !a.Writable || len(a.Hits) != 0 || sr.Calls["search"] != 0 {
		t.Fatalf("one letter asked the plugin: %+v %v", a, sr.Calls)
	}
	e.get(t, "/api/v1/library/markers/search?q=tatort", 200, &a)
	// The fixture already tracks "Tatort" (flag 1); the second hit is free.
	if len(a.Hits) != 2 || a.Hits[0].FSID != "tatort" || a.Hits[0].WLID != "3125" || a.Hits[0].Marker != 1 || a.Hits[1].Marker != 0 {
		t.Fatalf("hits: %+v", a)
	}

	// Bad bodies; an existing marker is refused with its own code.
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"name":"No id"}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"x","name":" "}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"tatort","wlid":"3125","name":"Tatort"}`, 409, nil)

	var pl struct {
		Plan plan.Plan `json:"plan"`
	}
	body := `{"fsid":"tatort-ukraine","wlid":"47273","name":"Tatort Ukraine","info":"D 2023-"}`
	e.send(t, "POST", "/api/v1/library/markers/plan", body, 200, &pl)
	if sr.Calls["create"] != 0 {
		t.Fatalf("a preview created: %v", sr.Calls)
	}
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if sr.Calls["create"] != 1 {
		t.Fatalf("calls: %v", sr.Calls)
	}
	e.get(t, "/api/v1/library/markers/search?q=tatort", 200, &a)
	if a.Hits[0].Marker != 1 || a.Hits[1].Marker != 1 {
		t.Fatalf("the found series should carry the marker flag: %+v", a.Hits)
	}
	e.send(t, "POST", "/api/v1/library/markers/plan", body, 409, nil)

	// Someone makes the marker on the box between preview and apply: stale.
	other := `{"fsid":"dark","wlid":"21034","name":"Dark","info":"D 2017-2020"}`
	e.send(t, "POST", "/api/v1/library/markers/plan", other, 200, &pl)
	_ = sr.CreateMarker(ctx, serienrecorder.NewMarker{FSID: "dark", WLID: "21034", Name: "Dark"})
	sr.Calls = nil
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err == nil {
		t.Fatal("stale plan applied")
	}
	if len(sr.Calls) != 0 {
		t.Fatalf("stale apply sent %v", sr.Calls)
	}
}
