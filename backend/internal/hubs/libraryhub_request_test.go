package hubs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type reqAnswer struct {
	Configured bool                        `json:"configured"`
	Available  bool                        `json:"available"`
	States     map[string]jellyseerr.State `json:"states"`
}

// A request is a preview first (saying a download starts elsewhere); the
// preview sends nothing; the apply asks, requests and reads the state back;
// the state is shown only while the manager is set up and answers.
func TestLibraryRequestThroughThePreview(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	user, err := e.st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	for _, s := range (connector.Jellyseerr{}).Settings() {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	e.hub.Settings, e.hub.SettingsUser = svc, user
	sm := smock.New()
	e.hub.Seerr = sm
	set := func(k, v string) {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}

	// Not set up: nothing is shown, nothing can be requested.
	var a reqAnswer
	e.get(t, "/api/v1/library/requests?k=film:603", 200, &a)
	if a.Configured || a.Available || len(a.States) != 0 {
		t.Fatalf("not set up: %+v", a)
	}
	body := `{"kind":"film","tmdb":603,"title":"The Matrix"}`
	e.send(t, "POST", "/api/v1/library/requests/plan", body, 409, nil)

	set(connector.KeyJellyseerrURL, "http://seerr.lan:5055")
	set(connector.KeyJellyseerrAPIKey, "key")
	sm.Set("film", 604, jellyseerr.Processing)
	e.get(t, "/api/v1/library/requests?k=film:603&k=film:604&k=series:x&k=bogus", 200, &a)
	if !a.Configured || !a.Available || a.States["film:603"] != jellyseerr.None || a.States["film:604"] != jellyseerr.Processing || len(a.States) != 2 {
		t.Fatalf("states: %+v", a)
	}

	// Bad bodies, a title without an id, a title requested already.
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"episode","tmdb":1,"title":"x"}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"film","title":"No id"}`, 409, nil)
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"film","tmdb":604,"title":"Busy"}`, 409, nil)

	// The id may come as a title id.
	var pl struct {
		Plan plan.Plan `json:"plan"`
	}
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"film","ids":["imdb:tt1","tmdb:603"],"title":"The Matrix"}`, 200, &pl)
	if len(sm.Requests) != 0 {
		t.Fatalf("a preview requested: %v", sm.Requests)
	}
	after, _ := json.Marshal(pl.Plan.Changes[0].After)
	if string(after) == "" || pl.Plan.Changes[0].After.(map[string]any)["downloadStartsElsewhere"] != true {
		t.Fatalf("the preview must say a download starts elsewhere: %s", after)
	}

	// Requested meanwhile: the plan is stale.
	sm.Set("film", 603, jellyseerr.Pending)
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err == nil {
		t.Fatal("a stale plan applied")
	}
	sm.Set("film", 603, jellyseerr.None)
	e.hub.reqCache = nil
	e.send(t, "POST", "/api/v1/library/requests/plan", body, 200, &pl)
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if len(sm.Requests) != 1 {
		t.Fatalf("requests: %v", sm.Requests)
	}
	e.get(t, "/api/v1/library/requests?k=film:603", 200, &a)
	if a.States["film:603"] != jellyseerr.Pending {
		t.Fatalf("after the request: %+v", a)
	}

	// A series: its seasons are listed, a choice reaches the manager, none means all.
	var ss struct {
		Seasons []jellyseerr.Season `json:"seasons"`
	}
	e.get(t, "/api/v1/library/requests/seasons?tmdb=1399", 200, &ss)
	if len(ss.Seasons) != 3 {
		t.Fatalf("seasons: %+v", ss)
	}
	e.get(t, "/api/v1/library/requests/seasons?tmdb=x", 400, nil)
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"series","tmdb":1399,"title":"S","seasons":[0]}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"film","tmdb":1400,"title":"F","seasons":[1]}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"series","tmdb":1399,"title":"S","seasons":[3,1,3]}`, 200, &pl)
	if got := pl.Plan.Changes[0].After.(map[string]any)["seasons"]; len(got.([]any)) != 2 {
		t.Fatalf("seasons in the preview: %v", got)
	}
	if _, err := e.hub.Plans.Apply(ctx, store.User{}, pl.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if len(sm.SeasonsAsked) != 2 || sm.SeasonsAsked[0] != 1 || sm.SeasonsAsked[1] != 3 {
		t.Fatalf("asked for: %v", sm.SeasonsAsked)
	}

	// A manager that does not answer is "not available", not an error.
	sm.Down = true
	e.hub.reqCache = nil
	a = reqAnswer{}
	e.get(t, "/api/v1/library/requests?k=film:605", 200, &a)
	if !a.Configured || a.Available || len(a.States) != 0 {
		t.Fatalf("down: %+v", a)
	}
	e.send(t, "POST", "/api/v1/library/requests/plan", `{"kind":"film","tmdb":605,"title":"Down"}`, 502, nil)
}

// "Test connection" in Settings → Library: a code per state, nothing changes.
func TestLibraryRequestConnectionTest(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	user, err := e.st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	for _, s := range (connector.Jellyseerr{}).Settings() {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	e.hub.Settings, e.hub.SettingsUser = svc, user
	sm := smock.New()
	e.hub.Seerr = sm
	code := func() string {
		var a struct {
			OK   bool   `json:"ok"`
			Code string `json:"code"`
		}
		e.send(t, "POST", "/api/v1/library/requests/test", `{}`, 200, &a)
		if a.OK != (a.Code == "ok") {
			t.Fatalf("ok and code disagree: %+v", a)
		}
		return a.Code
	}
	if got := code(); got != "not_configured" {
		t.Fatalf("empty settings: %s", got)
	}
	for k, v := range map[string]string{connector.KeyJellyseerrURL: "http://seerr.lan:5055", connector.KeyJellyseerrAPIKey: "key"} {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	if got := code(); got != "ok" {
		t.Fatalf("set up: %s", got)
	}
	b, _ := json.Marshal("wrong")
	if err := svc.Update(ctx, user, map[string]json.RawMessage{connector.KeyJellyseerrAPIKey: b}); err != nil {
		t.Fatal(err)
	}
	if got := code(); got != "unauthorized" {
		t.Fatalf("wrong key: %s", got)
	}
	sm.Down = true
	if got := code(); got != "unreachable" {
		t.Fatalf("down: %s", got)
	}
}
