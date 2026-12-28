package hubs

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

type discAnswer struct {
	Configured bool           `json:"configured"`
	Available  bool           `json:"available"`
	Stale      bool           `json:"stale"`
	Items      []DiscoverItem `json:"items"`
}

// A search outside the library: nothing without a manager, states per title,
// the last answer when it is down, pictures only as TMDB paths through DreamHub.
func TestLibraryDiscover(t *testing.T) {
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
	sm.Catalog = []smock.Title{
		{Kind: "film", TMDB: 603, Name: "The Matrix", Year: 1999, Poster: "/abc.jpg"},
		{Kind: "series", TMDB: 1399, Name: "Matrix Series", Year: 2010, Poster: "../evil"},
	}
	e.hub.Seerr = sm

	var a discAnswer
	e.get(t, "/api/v1/library/discover?q=matrix", 200, &a)
	if a.Configured || len(a.Items) != 0 {
		t.Fatalf("not set up: %+v", a)
	}
	for k, v := range map[string]string{connector.KeyJellyseerrURL: "http://seerr.lan:5055", connector.KeyJellyseerrAPIKey: "key"} {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	sm.Set("film", 603, jellyseerr.Processing)
	e.get(t, "/api/v1/library/discover?q=matrix", 200, &a)
	if !a.Configured || !a.Available || len(a.Items) != 2 {
		t.Fatalf("answer: %+v", a)
	}
	f := a.Items[0]
	if f.State != jellyseerr.Processing || f.Key == "" || len(f.IDs) != 1 || f.Poster != "/abc.jpg" {
		t.Fatalf("film: %+v", f)
	}
	if a.Items[1].Poster != "" {
		t.Fatalf("an odd picture path was passed on: %q", a.Items[1].Poster)
	}
	// Too short: nothing asked.
	e.get(t, "/api/v1/library/discover?q=m", 200, &a)
	if len(a.Items) != 0 || !a.Available {
		t.Fatalf("short: %+v", a)
	}
	// Down: the last answer of the same search, marked stale; a new search has none.
	sm.Down = true
	for k, v := range e.hub.discCache {
		v.at = v.at.Add(-2 * discoverTTL)
		e.hub.discCache[k] = v
	}
	e.get(t, "/api/v1/library/discover?q=matrix", 200, &a)
	if a.Available || !a.Stale || len(a.Items) != 2 {
		t.Fatalf("stale: %+v", a)
	}
	e.get(t, "/api/v1/library/discover?q=other", 200, &a)
	if a.Available || len(a.Items) != 0 {
		t.Fatalf("down, new search: %+v", a)
	}
}
