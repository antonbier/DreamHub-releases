package hubs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	srmock "github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type planAnswer struct {
	Plan plan.Plan `json:"plan"`
}

// T3: a marker made with seasons from 3 and two channels; read back.
func TestLibraryMarkerCreateWithSeasonsAndChannels(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	sr := srmock.New()
	e.hub.SR = sr

	var ch struct {
		Channels []string `json:"channels"`
	}
	e.get(t, "/api/v1/library/markers/channels", 200, &ch)
	if len(ch.Channels) < 3 {
		t.Fatalf("channels: %+v", ch)
	}
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"dark","wlid":"21034","name":"Dark","channels":["Nowhere HD"]}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"dark","wlid":"21034","name":"Dark","seasons":{"mode":"from","from":0}}`, 400, nil)

	var pl planAnswer
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"dark","wlid":"21034","name":"Dark","info":"D 2017-2020","seasons":{"mode":"from","from":2,"episode":3},"channels":["ZDF HD","Das Erste HD"]}`, 200, &pl)
	if sr.Calls["seasons"] != 0 || sr.Calls["create"] != 0 {
		t.Fatalf("a preview wrote: %v", sr.Calls)
	}
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	ms, _ := sr.Markers(ctx)
	m, _ := serienrecorder.FindMarker(ms, "dark")
	ss, _ := sr.MarkerSeasons(ctx, "dark")
	if m.Channels != "Das Erste HD, ZDF HD" || ss.AllSeasonsFrom != 2 || ss.FromEpisode != 3 {
		t.Fatalf("marker %+v seasons %+v", m, ss)
	}
}

// A marker made, the season call failed: a clear half-made failure with what
// the person needs to delete it.
func TestLibraryMarkerCreateHalfMade(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	sr := srmock.New()
	sr.FailSeasons = true
	e.hub.SR = sr
	var pl planAnswer
	e.send(t, "POST", "/api/v1/library/markers/plan", `{"fsid":"dark","wlid":"21034","name":"Dark","info":"D","seasons":{"mode":"specials"}}`, 200, &pl)
	_, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID)
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeLibraryMarkerPartial {
		t.Fatalf("want a partial failure, got %v", err)
	}
	if ms, _ := sr.Markers(ctx); func() bool { _, ok := serienrecorder.FindMarker(ms, "dark"); return !ok }() {
		t.Fatal("the marker should exist")
	}
	// ...and can be deleted by its fsid.
	e.send(t, "POST", "/api/v1/library/markers/remove/plan", `{"fsid":"dark","removeTimer":true}`, 200, &pl)
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if ms, _ := sr.Markers(ctx); len(ms) != 4 {
		t.Fatalf("markers: %d", len(ms))
	}
}

// T4: one rule changed; the whole set is sent, the rest stays; the plan says
// nothing changes for a value that is the same already.
func TestLibraryMarkerRules(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	sr := srmock.New()
	e.hub.SR = sr

	var rules struct {
		Writable bool `json:"writable"`
		Marker   struct{ ID int }
		Settings map[string]any `json:"settings"`
		Seasons  struct{ Mode string }
		Channels []string
	}
	e.get(t, "/api/v1/library/markers/tatort/rules", 200, &rules)
	if !rules.Writable || rules.Seasons.Mode != "all" || len(rules.Channels) != 1 || rules.Settings["leadTime"] == nil {
		t.Fatalf("rules: %+v", rules)
	}
	e.get(t, "/api/v1/library/markers/nope/rules", 404, nil)

	e.send(t, "POST", "/api/v1/library/markers/tatort/rules/plan", `{"settings":{"bogus":1}}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/markers/tatort/rules/plan", `{"settings":{"leadTime":{"enabled":false,"value":"5"}}}`, 409, nil) // already so

	var pl planAnswer
	e.send(t, "POST", "/api/v1/library/markers/tatort/rules/plan", `{"settings":{"leadTime":{"enabled":true,"value":"15"},"tags":["Serie"]},"active":false}`, 200, &pl)
	if sr.Calls["settings"] != 0 {
		t.Fatalf("a preview wrote: %v", sr.Calls)
	}
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	st, _ := sr.MarkerSettings(ctx, rules.Marker.ID)
	lead := st["leadTime"].(map[string]any)
	if lead["enabled"] != true || lead["value"] != "15" || st["followupTime"] == nil || st["recordDir"] == nil {
		t.Fatalf("the whole set must survive: %+v", st)
	}
	ms, _ := sr.Markers(ctx)
	if m, _ := serienrecorder.FindMarker(ms, "tatort"); m.Active {
		t.Fatal("not paused")
	}
	// Seasons and channels on the existing marker.
	e.send(t, "POST", "/api/v1/library/markers/tatort/rules/plan", `{"seasons":{"mode":"from","from":4},"channels":["ZDF HD"],"active":true}`, 200, &pl)
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	ss, _ := sr.MarkerSeasons(ctx, "tatort")
	ms, _ = sr.Markers(ctx)
	if m, _ := serienrecorder.FindMarker(ms, "tatort"); ss.AllSeasonsFrom != 4 || m.Channels != "ZDF HD" || !m.Active {
		t.Fatalf("%+v %+v", ss, m)
	}
}
