package hubs

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	tmdbmock "github.com/antonbier/DreamHub/backend/internal/tmdb/mock"
	tvmazemock "github.com/antonbier/DreamHub/backend/internal/tvmaze/mock"
)

// The episode lists of the metadata sources, first one that knows the series
// wins and every source says how it went.
func TestMediaSeriesGuideFallsBack(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	for _, c := range []connector.Connector{connector.TMDB{}, connector.TVmaze{}} {
		for _, s := range c.Settings() {
			if err := reg.Register(s); err != nil {
				t.Fatal(err)
			}
		}
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	h := &Media{Settings: svc, Store: st, TMDB: tmdbmock.New(), TVmaze: tvmazemock.New()}
	set := func(key string, v any) {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{key: b}); err != nil {
			t.Fatal(err)
		}
	}
	status := func(g EpisodeGuide) string {
		out := g.Source + ":"
		for _, s := range g.Sources {
			out += " " + s.Name + "=" + s.Status
		}
		return out
	}

	// Nothing connected but TVmaze (on by default, no key needed): TMDB is
	// reported as not connected.
	g := h.SeriesGuide(ctx, user, "Die Täuscher - Traue Keinem!")
	if got := status(g); got != "tvmaze: tmdb=not_connected tvmaze=used" || len(g.Episodes) != 5 {
		t.Errorf("%s (%d episodes)", got, len(g.Episodes))
	}
	// With a key TMDB answers first and TVmaze is skipped.
	set(connector.KeyTMDBAPIKey, "k")
	g = h.SeriesGuide(ctx, user, "The Rookie")
	if got := status(g); got != "tmdb: tmdb=used tvmaze=skipped" || len(g.Episodes) != 4 {
		t.Errorf("%s (%d episodes)", got, len(g.Episodes))
	}
	// TMDB does not know it, TVmaze does.
	g = h.SeriesGuide(ctx, user, "Die Täuscher - Traue Keinem!")
	if got := status(g); got != "tvmaze: tmdb=not_found tvmaze=used" {
		t.Error(got)
	}
	// Neither knows it; TVmaze switched off.
	set(connector.KeyTVmazeEnabled, false)
	g = h.SeriesGuide(ctx, user, "Eine Serie ohne Liste")
	if got := status(g); got != ": tmdb=not_found tvmaze=not_connected" || len(g.Episodes) != 0 {
		t.Error(got)
	}
}
