package hubs

import (
	"context"
	"fmt"
	"testing"
	"time"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type fakeGuides struct {
	g     EpisodeGuide
	asked int
}

func (f *fakeGuides) SeriesGuide(context.Context, store.User, string) EpisodeGuide {
	f.asked++
	return f.g
}

// What a guide lists as aired and on no server: the UTC calendar day decides
// "new" (seven days) against "missing", and specials, undated and future
// episodes count for nothing.
func TestGuideGaps(t *testing.T) {
	now := time.Date(2026, 11, 17, 0, 30, 0, 0, time.FixedZone("late", -10*3600)) // 10:30 UTC the same day
	guide := []naming.EpisodeInfo{
		{Season: 1, Number: 1, AirDate: "2026-01-01"}, // have
		{Season: 1, Number: 2, AirDate: "2026-01-08"}, // missing
		{Season: 2, Number: 1, AirDate: "2026-11-10"}, // fresh: exactly 7 days
		{Season: 2, Number: 2, AirDate: "2026-11-09"}, // missing: 8 days
		{Season: 2, Number: 3, AirDate: "2026-11-17"}, // fresh: today in UTC
		{Season: 2, Number: 4, AirDate: "2026-11-18"}, // future
		{Season: 2, Number: 5},                        // undated
		{Season: 0, Number: 1, AirDate: "2020-01-01"}, // special
	}
	missing, fresh, gap := guideGaps(guide, map[[2]int]bool{{1, 1}: true}, now)
	if missing != 2 || fresh != 2 {
		t.Fatalf("missing %d fresh %d, want 2 and 2", missing, fresh)
	}
	for _, k := range [][2]int{{1, 2}, {2, 1}, {2, 2}, {2, 3}} {
		if !gap[k] {
			t.Errorf("%v not a gap", k)
		}
	}
	if len(gap) != 4 {
		t.Errorf("gaps %v", gap)
	}
}

// The episode route with a guide: the guide's episodes join the servers' by
// number, the ones no server has are marked, a daily follow gets no guide, and
// the chain says how every source went.
func TestLibraryEpisodesWithGuide(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New())}, plexCfg())
	e.hub.Store = e.st
	e.hub.MayUse = func(store.User, string) bool { return true }
	e.setNow(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC))
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
	if len(list.Items) == 0 {
		t.Fatal("no series")
	}
	a := list.Items[0]
	path := "/api/v1/library/instances/" + a.Instance + "/items/" + a.Ref
	var base presenceAnswer
	e.get(t, path+"/episodes", 200, &base)
	if len(base.Episodes) == 0 {
		t.Fatal("no episodes on the server")
	}
	first := base.Episodes[0]

	g := &fakeGuides{g: EpisodeGuide{
		Source: "tmdb",
		Episodes: []naming.EpisodeInfo{
			{Season: first.Season, Number: first.Index, Name: "From the guide", AirDate: "2020-01-01"},
			{Season: 9, Number: 1, Name: "Long ago", AirDate: "2026-01-01"},
			{Season: 9, Number: 2, Name: "This week", AirDate: "2026-11-15"},
			{Season: 9, Number: 3, Name: "To come", AirDate: "2027-01-01"},
		},
		Sources: []EpisodeGuideSource{{Name: "tmdb", Status: GuideUsed}, {Name: "tvmaze", Status: GuideSkipped}},
	}}
	e.hub.Guides = g
	var got struct {
		presenceAnswer
		Chain   []chainStep `json:"chain"`
		Guide   string      `json:"guide"`
		Daily   bool        `json:"daily"`
		Missing int         `json:"missing"`
		Fresh   int         `json:"fresh"`
	}
	e.get(t, path+"/episodes", 200, &got)
	if got.Missing != 1 || got.Fresh != 1 || got.Guide != "tmdb" {
		t.Errorf("missing %d fresh %d guide %q", got.Missing, got.Fresh, got.Guide)
	}
	byKey := map[[2]int]episodeRow{}
	for _, r := range got.Episodes {
		byKey[[2]int{r.Season, r.Index}] = r
	}
	if r := byKey[[2]int{first.Season, first.Index}]; len(r.On) == 0 || r.Missing || r.Title != first.Title {
		t.Errorf("an episode a server has: %+v", r)
	}
	if r := byKey[[2]int{9, 1}]; len(r.On) != 0 || !r.Missing || r.Title != "Long ago" {
		t.Errorf("a missing episode: %+v", r)
	}
	if r := byKey[[2]int{9, 3}]; len(r.On) != 0 || r.Missing {
		t.Errorf("an episode to come is not missing: %+v", r)
	}
	want := []chainStep{{"serienrecorder", chainNoList}, {"tmdb", GuideUsed}, {"tvmaze", GuideSkipped}, {"omdb", chainNoList}, {"servers", GuideUsed}}
	if fmt.Sprint(got.Chain) != fmt.Sprint(want) {
		t.Errorf("chain %v, want %v", got.Chain, want)
	}

	// A daily series: no guide is asked, nothing is missing.
	e.send(t, "PUT", path+"/follow", `{"level":"tell","daily":true,"paused":false}`, 200, nil)
	asked := g.asked
	got.Episodes, got.Chain = nil, nil
	e.get(t, path+"/episodes", 200, &got)
	if g.asked != asked || !got.Daily || got.Missing != 0 || got.Guide != "" {
		t.Errorf("daily: asked %d→%d daily %v missing %d guide %q", asked, g.asked, got.Daily, got.Missing, got.Guide)
	}
	for _, r := range got.Episodes {
		if r.Season == 9 {
			t.Errorf("a guide episode on a daily series: %+v", r)
		}
	}
}

// The capability matrix grown to the chain (stage 4): which metadata source is
// connected × 1 and 2 servers. Every case still lists the servers' episodes,
// and the chain names what each source did — never silent.
func TestLibraryEpisodeChainMatrix(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		g    EpisodeGuide
		want string
	}{
		{"no guides", EpisodeGuide{}, "serienrecorder:no_list omdb:no_list servers:used"},
		{"neither connected", EpisodeGuide{Sources: []EpisodeGuideSource{{"tmdb", GuideNotConnected}, {"tvmaze", GuideNotConnected}}},
			"serienrecorder:no_list tmdb:not_connected tvmaze:not_connected omdb:no_list servers:used"},
		{"tmdb knows it", EpisodeGuide{Source: "tmdb", Episodes: []naming.EpisodeInfo{{Season: 1, Number: 1, AirDate: "2020-01-01"}},
			Sources: []EpisodeGuideSource{{"tmdb", GuideUsed}, {"tvmaze", GuideSkipped}}},
			"serienrecorder:no_list tmdb:used tvmaze:skipped omdb:no_list servers:used"},
		{"tvmaze after tmdb missed", EpisodeGuide{Source: "tvmaze", Episodes: []naming.EpisodeInfo{{Season: 1, Number: 1, AirDate: "2020-01-01"}},
			Sources: []EpisodeGuideSource{{"tmdb", GuideNotFound}, {"tvmaze", GuideUsed}}},
			"serienrecorder:no_list tmdb:not_found tvmaze:used omdb:no_list servers:used"},
	}
	for _, c := range cases {
		for servers := 1; servers <= 2; servers++ {
			t.Run(fmt.Sprintf("%s servers=%d", c.name, servers), func(t *testing.T) {
				drivers := []library.Driver{plexdriver.New(pmock.New())}
				cfgs := []instances.Config{plexCfg()}
				if servers == 2 {
					drivers = append(drivers, jellyfindriver.New(jmock.New(), "jellyfin"))
					cfgs = append(cfgs, jellyfinCfg())
				}
				e := newLibEnv(t, drivers, cfgs...)
				e.hub.Store = e.st
				e.hub.MayUse = func(store.User, string) bool { return true }
				e.setNow(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC))
				e.hub.Guides = &fakeGuides{g: c.g}
				e.hub.Refresh(ctx)
				var list struct {
					Items []index.Row `json:"items"`
				}
				e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
				a := list.Items[0]
				var got struct {
					presenceAnswer
					Chain []chainStep `json:"chain"`
				}
				e.get(t, "/api/v1/library/instances/"+a.Instance+"/items/"+a.Ref+"/episodes", 200, &got)
				if len(got.Episodes) == 0 {
					t.Error("the servers' episodes are missing")
				}
				var line string
				for _, s := range got.Chain {
					line += " " + s.Name + ":" + s.Status
				}
				if line[1:] != c.want {
					t.Errorf("chain %q, want %q", line[1:], c.want)
				}
			})
		}
	}
}
