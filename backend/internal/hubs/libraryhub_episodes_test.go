package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type presenceAnswer struct {
	Servers  []episodeServer `json:"servers"`
	Box      bool            `json:"box"`
	Episodes []episodeRow    `json:"episodes"`
}

// Present more than once, and the episodes per server: two series on two
// servers are linked by the person; the filter then lists only that title
// and the episode route matches by season and number, naming a server that
// cannot be asked.
func TestLibraryPresentMoreThanOnceAndEpisodeBoxes(t *testing.T) {
	ctx := context.Background()
	run := func(t *testing.T) (*libEnv, index.Row, index.Row) {
		e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New()), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
		e.hub.MayUse = func(store.User, string) bool { return true }
		e.hub.Refresh(ctx)
		var list struct {
			Items []index.Row `json:"items"`
		}
		e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
		var a, b *index.Row
		for k := range list.Items {
			switch {
			case a == nil:
				a = &list.Items[k]
			case b == nil && list.Items[k].Instance != a.Instance:
				b = &list.Items[k]
			}
		}
		if a == nil || b == nil {
			t.Fatal("no series on two servers")
		}
		return e, *a, *b
	}
	t.Run("filter", func(t *testing.T) {
		e, a, b := run(t)
		var before struct {
			Items []index.Row `json:"items"`
			Total int         `json:"total"`
		}
		e.get(t, "/api/v1/library/items?multi=1&limit=200", 200, &before)
		for _, r := range before.Items {
			if len(r.Sources) > 1 {
				continue
			}
			t.Fatalf("a title on one server in the filter: %s", r.Title)
		}
		lc, err := e.hub.Index.PlanLink(ctx, "link", index.Ref{Instance: a.Instance, Ref: a.Ref}, &index.Ref{Instance: b.Instance, Ref: b.Ref})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.hub.Index.ApplyLink(ctx, lc); err != nil {
			t.Fatal(err)
		}
		var after struct {
			Items []index.Row `json:"items"`
			Total int         `json:"total"`
		}
		e.get(t, "/api/v1/library/items?multi=1&limit=200", 200, &after)
		if after.Total != before.Total+1 {
			t.Fatalf("total %d -> %d, want one more", before.Total, after.Total)
		}
		var all struct {
			Total int `json:"total"`
		}
		e.get(t, "/api/v1/library/items?limit=200", 200, &all)
		if after.Total >= all.Total {
			t.Errorf("the filter keeps %d of %d", after.Total, all.Total)
		}
	})
	t.Run("episodes", func(t *testing.T) {
		e, a, b := run(t)
		lc, err := e.hub.Index.PlanLink(ctx, "link", index.Ref{Instance: a.Instance, Ref: a.Ref}, &index.Ref{Instance: b.Instance, Ref: b.Ref})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.hub.Index.ApplyLink(ctx, lc); err != nil {
			t.Fatal(err)
		}
		var got presenceAnswer
		e.get(t, "/api/v1/library/instances/"+a.Instance+"/items/"+a.Ref+"/episodes", 200, &got)
		if len(got.Servers) != 2 || got.Servers[0].Status != "ok" || got.Servers[1].Status != "ok" {
			t.Fatalf("servers %+v", got.Servers)
		}
		if len(got.Episodes) == 0 {
			t.Fatal("no episodes")
		}
		last := [2]int{-1, -1}
		for _, ep := range got.Episodes {
			if ep.Index == 0 || len(ep.On) == 0 || len(ep.On) > 2 {
				t.Errorf("episode %+v", ep)
			}
			if k := [2]int{ep.Season, ep.Index}; k[0] < last[0] || (k[0] == last[0] && k[1] <= last[1]) {
				t.Errorf("order: %v after %v", k, last)
			} else {
				last = k
			}
		}
		// One server off: named, never silent; the other still answers.
		e.hub.Instances.Note("jellyfin", library.ErrUnreachable)
		got = presenceAnswer{}
		e.get(t, "/api/v1/library/instances/"+a.Instance+"/items/"+a.Ref+"/episodes", 200, &got)
		off := 0
		for _, s := range got.Servers {
			if s.Status == skipOffline {
				off++
			}
		}
		if off != 1 || len(got.Servers) != 2 {
			t.Errorf("servers %+v", got.Servers)
		}
		// A role without the right for one kind.
		e.hub.MayUse = func(_ store.User, kind string) bool { return kind != "plex" }
		e.hub.Instances.Note("jellyfin", nil)
		got = presenceAnswer{}
		e.get(t, "/api/v1/library/instances/"+a.Instance+"/items/"+a.Ref+"/episodes", 200, &got)
		for _, s := range got.Servers {
			if s.Kind == "plex" && s.Status != skipNoRight {
				t.Errorf("plex %+v", s)
			}
		}
		e.get(t, "/api/v1/library/instances/"+a.Instance+"/items/nope/episodes", 404, nil)
	})
}

type matrixLookup struct{}

func (matrixLookup) Find(_ context.Context, _, title string, _ int) ([]boxmatch.Candidate, error) {
	if title == "Ohne Jahr" {
		return []boxmatch.Candidate{{Title: title, Year: 1999, Runtime: 100 * time.Minute, IDs: []string{"tmdb:9"}}}, nil
	}
	return nil, nil
}

// The capability matrix as far as stage 3 reaches: SerienRecorder (markers)
// on or off × TMDB (the box film lookup) on or off × 0, 1 or 2 servers. Each
// switch changes exactly what it should: the servers decide the instances
// and their titles, SerienRecorder decides whether a series recording is an
// entry, the lookup whether a film without a year is; none breaks another,
// and every combination answers the list, the box chip and the filter.
func TestLibraryCapabilityMatrix(t *testing.T) {
	ctx := context.Background()
	recs := []boxmatch.Recording{
		rec("Fabled", "Drama, USA 2011", 30),
		rec("Ohne Jahr", "Spielfilm", 20),
		rec("Hollis Creek", "", 10),
	}
	recs[1].Duration = 100 * time.Minute
	for _, sr := range []bool{false, true} {
		for _, tmdb := range []bool{false, true} {
			for servers := 0; servers <= 2; servers++ {
				name := fmt.Sprintf("serienrecorder=%v tmdb=%v servers=%d", sr, tmdb, servers)
				t.Run(name, func(t *testing.T) {
					var drivers []library.Driver
					var cfgs []instances.Config
					if servers >= 1 {
						drivers = append(drivers, plexdriver.New(pmock.New()))
						cfgs = append(cfgs, plexCfg())
					}
					if servers >= 2 {
						drivers = append(drivers, jellyfindriver.New(jmock.New(), "jellyfin"))
						cfgs = append(cfgs, jellyfinCfg())
					}
					e := newLibEnv(t, drivers, cfgs...)
					e.hub.MayUse = func(store.User, string) bool { return true }
					e.hub.Recordings = &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": recs}}
					if sr {
						e.hub.Markers = func(context.Context) []string { return []string{"Hollis Creek"} }
					}
					if tmdb {
						e.hub.BoxLookup = matrixLookup{}
					}
					e.setNow(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC))
					mux := http.NewServeMux()
					e.hub.Mount(mux)
					srv := httptest.NewServer(withBox(mux))
					t.Cleanup(srv.Close)
					e.srv = srv
					e.hub.Refresh(ctx)

					var inst struct {
						Instances []json.RawMessage `json:"instances"`
					}
					e.get(t, "/api/v1/library/instances", 200, &inst)
					if len(inst.Instances) != servers {
						t.Errorf("%d instances, want %d", len(inst.Instances), servers)
					}
					var box index.Page
					e.get(t, "/api/v1/library/items?box=main&instance=box", 200, &box)
					want := 1 // Fabled has its year in the guide text
					if sr {
						want++
					}
					if tmdb {
						want++
					}
					if len(box.Items) != want {
						t.Errorf("box entries %v, want %d", titlesOf(box), want)
					}
					var info boxView
					e.get(t, "/api/v1/library/box?box=main", 200, &info)
					if info.Entries != want || info.Unmatched != 3-want {
						t.Errorf("chip %+v, want %d entries", info, want)
					}
					var all, multi index.Page
					e.get(t, "/api/v1/library/items?box=main&limit=200", 200, &all)
					e.get(t, "/api/v1/library/items?box=main&multi=1&limit=200", 200, &multi)
					if servers == 0 && len(all.Items) != want {
						t.Errorf("without a server the library is the box: %v", titlesOf(all))
					}
					if servers > 0 && len(all.Items) <= want {
						t.Errorf("the servers' titles are missing: %d", len(all.Items))
					}
					// Nothing is on two servers until the person links it (a
					// probable box match never joins): the filter is empty.
					if len(multi.Items) != 0 {
						t.Errorf("present more than once without a link: %v", titlesOf(multi))
					}
				})
			}
		}
	}
}
