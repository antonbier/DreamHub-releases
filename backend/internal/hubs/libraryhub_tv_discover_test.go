package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// The TV's Discover tab: nothing without a manager, rows with the state on each card, a genre, a picture only as a TMDB path,
// and a request for a title outside the library goes through the same preview as every request.
func TestLibraryTVDiscover(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, nil)
	e.hub.Now = func() time.Time { return time.Now() }
	e.hub.Plans = plan.NewService(e.st, time.Now)
	user, _ := e.st.EnsureDefaultUser(ctx)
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
	sm.GenreNames = map[int]string{28: "Action", 35: "Comedy"}
	sm.Catalog = []smock.Title{
		{Kind: "film", TMDB: 603, Name: "The Matrix", Year: 1999, Poster: "/abc.jpg", Overview: "A hacker learns the truth.", Genres: []int{28}},
		{Kind: "film", TMDB: 604, Name: "Soon", Year: 2027, Poster: "../evil", Upcoming: true, Genres: []int{35}},
		{Kind: "series", TMDB: 1399, Name: "Some Series", Year: 2010, Poster: "/def.jpg"},
	}
	e.hub.Seerr = sm
	call := func(h http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	type answer struct {
		Configured bool     `json:"configured"`
		Items      []tvCard `json:"items"`
		Next       string   `json:"next"`
	}
	read := func(rec *httptest.ResponseRecorder) answer {
		var a answer
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatal(err, rec.Body.String())
		}
		return a
	}
	if a := read(call(e.hub.tvDiscover, "GET", "/api/v1/library/tv/discover", "")); a.Configured || len(a.Items) != 0 {
		t.Fatalf("not set up: %+v", a)
	}
	for k, v := range map[string]string{connector.KeyJellyseerrURL: "http://seerr.lan:5055", connector.KeyJellyseerrAPIKey: "key"} {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	sm.Set("film", 603, jellyseerr.Processing)
	a := read(call(e.hub.tvDiscover, "GET", "/api/v1/library/tv/discover?row=trending", ""))
	if !a.Configured || len(a.Items) != 3 {
		t.Fatalf("trending: %+v", a)
	}
	m := a.Items[0]
	if m.K != "film:603" || m.Rs != "processing" || m.I != "tmdb:/abc.jpg" || m.Ty != "film" || m.Ov == "" {
		t.Fatalf("card: %+v", m)
	}
	if a.Items[1].I != "" { // a path that is not a TMDB picture is never passed on
		t.Fatalf("picture: %+v", a.Items[1])
	}
	if a = read(call(e.hub.tvDiscover, "GET", "/api/v1/library/tv/discover?row=series", "")); len(a.Items) != 1 || a.Items[0].K != "series:1399" {
		t.Fatalf("series: %+v", a)
	}
	if a = read(call(e.hub.tvDiscover, "GET", "/api/v1/library/tv/discover?row=upcoming", "")); len(a.Items) != 1 || a.Items[0].K != "film:604" {
		t.Fatalf("upcoming: %+v", a)
	}
	if a = read(call(e.hub.tvDiscover, "GET", "/api/v1/library/tv/discover?row=films&genre=28", "")); len(a.Items) != 1 || a.Items[0].K != "film:603" {
		t.Fatalf("genre: %+v", a)
	}
	var g struct {
		Items []jellyseerr.Genre `json:"items"`
	}
	rec := call(e.hub.tvDiscoverGenres, "GET", "/api/v1/library/tv/discover/genres?kind=film", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	if len(g.Items) != 2 || g.Items[0].Name != "Action" {
		t.Fatalf("genres: %s", rec.Body.String())
	}
	if rec = call(e.hub.tvDiscoverGenres, "GET", "/api/v1/library/tv/discover/genres?kind=x", ""); rec.Code != 400 {
		t.Fatalf("bad kind: %d", rec.Code)
	}
	// a request for a film outside the library: the state says it can be asked for, the plan is a preview, nothing is asked yet
	r := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
	r.SetPathValue("key", "film:604")
	rec = httptest.NewRecorder()
	e.hub.tvRequestState(rec, r)
	var st struct {
		Can bool   `json:"can"`
		St  string `json:"st"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.Can || st.St != "none" {
		t.Fatalf("state: %s", rec.Body.String())
	}
	rec = call(e.hub.tvRequestPlan, "POST", "/api/v1/library/tv/request/plan", `{"key":"film:604","title":"Soon"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}
	if s, _ := sm.Lookup(ctx, jellyseerr.Conn{URL: "http://seerr.lan:5055", APIKey: "key"}, "film", 604); s != jellyseerr.None {
		t.Fatalf("a plan asked for it: %s", s)
	}
}
