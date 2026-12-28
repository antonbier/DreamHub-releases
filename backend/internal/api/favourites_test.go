package api_test

import (
	"net/http"
	"strings"
	"testing"
)

type favList struct {
	Favourites []struct {
		Kind  string `json:"kind"`
		Key   string `json:"key"`
		Title string `json:"title"`
	} `json:"favourites"`
}

func TestFavourites_AProfileStarsAndUnstars(t *testing.T) {
	e := newEnv(t)
	var l favList
	e.json(t, "GET", "/api/v1/favourites", "", nil, 200, &l)
	if len(l.Favourites) != 0 {
		t.Fatalf("starts empty: %+v", l)
	}
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"recording","key":"Tatort","title":"Tatort","favourite":true}`, nil, 204, nil)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"plex","key":"1234","title":"Heat","favourite":true}`, nil, 204, nil)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"plex","key":"1234","title":"Heat (1995)","favourite":true}`, nil, 204, nil) // again: a new title, not a second one
	e.json(t, "GET", "/api/v1/favourites", "", nil, 200, &l)
	if len(l.Favourites) != 2 || l.Favourites[1].Title != "Heat (1995)" {
		t.Fatalf("favourites: %+v", l)
	}
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"jellyfin","key":"abc123","title":"Dark","favourite":true}`, nil, 204, nil)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"jellyfin","key":"abc123","favourite":false}`, nil, 204, nil)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"emby","key":"abc123","favourite":true}`, nil, 400, nil)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"recording","key":"Tatort","favourite":false}`, nil, 204, nil)
	e.json(t, "GET", "/api/v1/favourites", "", nil, 200, &l)
	if len(l.Favourites) != 1 || l.Favourites[0].Key != "1234" {
		t.Errorf("after unstar: %+v", l)
	}
}

func TestFavourites_AreEachProfilesOwn(t *testing.T) {
	e := newEnv(t)
	admin, viewer, _ := e.household(t)
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"recording","key":"Tatort","favourite":true}`, withProfile(viewer), 204, nil)
	var l favList
	e.json(t, "GET", "/api/v1/favourites", "", withProfile(admin), 200, &l)
	if len(l.Favourites) != 0 {
		t.Errorf("the admin sees the viewer's favourites: %+v", l)
	}
	e.json(t, "GET", "/api/v1/favourites", "", withProfile(viewer), 200, &l)
	if len(l.Favourites) != 1 || l.Favourites[0].Title != "Tatort" { // no title: the key stands in
		t.Errorf("the viewer's own: %+v", l)
	}
}

func TestFavourites_RefuseWhatIsNotOne(t *testing.T) {
	e := newEnv(t)
	for name, body := range map[string]string{
		"unknown kind": `{"kind":"song","key":"x","favourite":true}`,
		"no key":       `{"kind":"plex","key":"  ","favourite":true}`,
		"no decision":  `{"kind":"plex","key":"x"}`,
		"too long":     `{"kind":"plex","key":"` + strings.Repeat("x", 201) + `","favourite":true}`,
	} {
		if resp, b := e.do(t, "PUT", "/api/v1/favourites", body, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
}

func TestFavourites_AreCapped(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 100; i++ {
		e.json(t, "PUT", "/api/v1/favourites", `{"kind":"plex","key":"k`+itoa(int64(i))+`","favourite":true}`, nil, 204, nil)
	}
	if resp, _ := e.do(t, "PUT", "/api/v1/favourites", `{"kind":"plex","key":"one-more","favourite":true}`, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("a 101st: %d", resp.StatusCode)
	}
	// one already there can still be refreshed
	e.json(t, "PUT", "/api/v1/favourites", `{"kind":"plex","key":"k5","title":"new","favourite":true}`, nil, 204, nil)
}
