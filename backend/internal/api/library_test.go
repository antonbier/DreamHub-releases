package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// The library routes belong to no single hub: they need the watch right only
// (reads), and every server shows up through them whatever its kind.
func TestLibraryRoutes_ThroughTheRouter(t *testing.T) {
	e := newEnv(t)
	connectPlex(t, e)
	_, viewer, _ := e.household(t)

	var list struct {
		Instances []struct {
			ID, Kind, Name string
			Online         bool
		} `json:"instances"`
	}
	e.json(t, "GET", "/api/v1/library/instances", "", withProfile(viewer), 200, &list)
	if len(list.Instances) != 1 || !strings.HasPrefix(list.Instances[0].ID, "plex-") || list.Instances[0].Kind != "plex" {
		t.Fatalf("instances: %+v", list.Instances)
	}
	// A key is never part of an answer.
	resp, b := e.do(t, "GET", "/api/v1/library/instances", "", withProfile(viewer))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(b), "mock-plex-token") {
		t.Fatalf("instances: %d %s", resp.StatusCode, b)
	}
	for _, path := range []string{"/api/v1/library/items", "/api/v1/library/continue", "/api/v1/library/search?q=x", "/api/v1/library/tv/home"} {
		if resp, b := e.do(t, "GET", path, "", withProfile(viewer)); resp.StatusCode != http.StatusOK {
			t.Errorf("viewer GET %s: %d %s", path, resp.StatusCode, b)
		}
	}
	// The writing routes are declared (not admin-only by default); the right
	// of the server's kind is checked inside, see TestLibraryWrites_*.
	writes := 0
	for _, r := range e.routes {
		if strings.Contains(r.Pattern, "/api/v1/library/") && !strings.HasPrefix(r.Pattern, "GET ") {
			writes++
			if !r.Declared {
				t.Errorf("%s: a writing route must declare its right", r.Pattern)
			}
		}
	}
	if writes != 33 {
		t.Errorf("writing library routes: %d, want 33 (the TV request plan, the TV menu's seen note, continue hide and trash plan, marker remove plan and marker rules plan, the TV's watchlist, watchlist add and forget, request plan and connection test, marker create plan, watched, plan, the TV's watched plan and play, watched on all, follow set and stop, marker plan, play, web play, box seen, box switch, scan, sync, add and change plans, accounts, Plex sign-in)", writes)
	}
	// A route nobody declared is not served.
	if resp, _ := e.do(t, "POST", "/api/v1/library/instances", `{}`, nil); resp.StatusCode == http.StatusOK {
		t.Error("POST /library/instances must not exist yet")
	}
}

// The request manager is wired into the library (it was not once: the address
// and key were saved, and every answer said "not set up"). With them saved,
// the connection test and the search outside the library reach it.
func TestLibraryRequestManagerIsWired(t *testing.T) {
	e := newEnv(t)
	var a struct {
		OK   bool   `json:"ok"`
		Code string `json:"code"`
	}
	e.json(t, "POST", "/api/v1/library/requests/test", `{}`, nil, 200, &a)
	if a.Code != "not_configured" {
		t.Fatalf("nothing saved: %+v", a)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyseerr.url":"http://seerr.lan:5055","jellyseerr.apiKey":"key"}}`, nil)
	e.json(t, "POST", "/api/v1/library/requests/test", `{}`, nil, 200, &a)
	if !a.OK || a.Code != "ok" {
		t.Fatalf("saved: %+v", a)
	}
	var d struct {
		Configured bool `json:"configured"`
		Available  bool `json:"available"`
	}
	e.json(t, "GET", "/api/v1/library/discover?q=matrix", "", nil, 200, &d)
	if !d.Configured || !d.Available {
		t.Fatalf("discover: %+v", d)
	}
}
