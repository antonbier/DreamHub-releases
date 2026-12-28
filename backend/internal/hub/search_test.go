package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type stubProvider struct {
	results []SearchResult
	err     error
}

func (p stubProvider) Search(context.Context, string) ([]SearchResult, error) {
	return p.results, p.err
}

func TestSearch_GroupsResultsAndFillsHubFields(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{{Title: "Die Kanzlei", Path: "/timers"}}})

	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "kanzlei", 0)
	if len(out) != 1 {
		t.Fatalf("got %d results, want 1: %+v", len(out), out)
	}
	if out[0].HubID != IDTimer || out[0].HubLabel != "hub.timer" {
		t.Errorf("hub fields not filled in: %+v", out[0])
	}
}

func TestSearch_SkipsADisabledHub(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{{Title: "match"}}})

	v := allEnabled(r)
	v[EnabledKey(IDTimer)] = false
	if out := r.Search(context.Background(), v, allOK(), perm.ForRole(store.RoleAdmin), "q", 0); len(out) != 0 {
		t.Errorf("a disabled hub's provider must not be queried, got %+v", out)
	}
}

func TestSearch_SkipsAHubTheRoleCannotSee(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "device match"}}})

	if out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleUser), "q", 0); len(out) != 0 {
		t.Errorf("DeviceHub is admin-only; a plain user must not see its results, got %+v", out)
	}
}

func TestSearch_SkipsAnUnavailableHub(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDMedia, stubProvider{results: []SearchResult{{Title: "media match"}}})

	// MediaHub's own WebControl dependency isn't optional, so making it
	// unreachable is a reliable way to get a genuinely unavailable hub
	// (DeviceHub's own dependencies are both optional, see hub_test.go).
	reps := allOK()
	reps[connector.IDWebControl] = connector.Report{State: connector.Unreachable, Problem: &status.Problem{Code: status.CodeConnectorUnreachable}}
	if out := r.Search(context.Background(), allEnabled(r), reps, perm.ForRole(store.RoleAdmin), "q", 0); len(out) != 0 {
		t.Errorf("an unavailable hub's provider must not be queried, got %+v", out)
	}
}

func TestSearch_AProviderErrorDoesNotFailTheRest(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{err: errors.New("webcontrol unavailable")})
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "ok"}}})

	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "q", 0)
	if len(out) != 1 || out[0].Title != "ok" {
		t.Errorf("a failing provider must be skipped, not fail the whole search: %+v", out)
	}
}

func TestSearch_CapsWhatOneHubContributes(t *testing.T) {
	r := v1Registry(t, true)
	var many []SearchResult
	for i := 0; i < 20; i++ {
		many = append(many, SearchResult{Title: "match"})
	}
	r.AddSearchProvider(IDTimer, stubProvider{results: many})
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "device"}}})

	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "q", 0)
	if len(out) != searchPerHub+1 {
		t.Errorf("got %d results, want %d from the busy hub plus the other hub's", len(out), searchPerHub)
	}
}

// slowProvider ignores its context, as a provider stuck on the box would.
type slowProvider struct{ release chan struct{} }

func (p slowProvider) Search(context.Context, string) ([]SearchResult, error) {
	<-p.release
	return []SearchResult{{Title: "late"}}, nil
}

func TestSearch_ASlowProviderIsLeftOut(t *testing.T) {
	r := v1Registry(t, true)
	release := make(chan struct{})
	defer close(release)
	r.AddSearchProvider(IDTimer, slowProvider{release})
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "quick"}}})

	start := time.Now()
	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "q", 0)
	if len(out) != 1 || out[0].Title != "quick" {
		t.Errorf("the quick hub's answer must come without the slow one: %+v", out)
	}
	if time.Since(start) > searchTimeout+time.Second {
		t.Errorf("search waited %v", time.Since(start))
	}
}

// A short budget gives the quick hubs' answer at once and names the slow hub,
// which is then asked again on its own.
func TestSearch_AShortBudgetNamesTheLateHubAndOnlyAsksAgain(t *testing.T) {
	r := v1Registry(t, true)
	release := make(chan struct{})
	defer close(release)
	r.AddSearchProvider(IDTimer, slowProvider{release})
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "quick"}}})
	ctx, pm := context.Background(), perm.ForRole(store.RoleAdmin)

	start := time.Now()
	out, late := r.SearchWith(ctx, allEnabled(r), allOK(), pm, "q", SearchOptions{Budget: 50 * time.Millisecond})
	if time.Since(start) > time.Second {
		t.Errorf("a 50 ms budget waited %v", time.Since(start))
	}
	if len(out) != 1 || out[0].Title != "quick" {
		t.Errorf("quick hub: %+v", out)
	}
	if len(late) != 1 || late[0] != IDTimer {
		t.Errorf("late = %v, want [%s]", late, IDTimer)
	}

	// Asked again on its own, the late hub is the only one asked.
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{{Title: "slow but here"}}})
	out, late = r.SearchWith(ctx, allEnabled(r), allOK(), pm, "q", SearchOptions{Only: []string{IDTimer}})
	if len(out) != 1 || out[0].Title != "slow but here" || len(late) != 0 {
		t.Errorf("only the timer hub: %+v late %v", out, late)
	}

	// A caller that left is no hub's fault.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, late = r.SearchWith(gone, allEnabled(r), allOK(), pm, "q", SearchOptions{}); len(late) != 0 {
		t.Errorf("a cancelled search names late hubs: %v", late)
	}
}

func TestSearch_KeepsNavigationOrderWhenAskedTogether(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{{Title: "timer"}}})
	r.AddSearchProvider(IDDevice, stubProvider{results: []SearchResult{{Title: "device"}}})
	r.AddSearchProvider(IDMedia, stubProvider{results: []SearchResult{{Title: "media"}}})

	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "q", 0)
	if len(out) != 3 {
		t.Fatalf("got %+v", out)
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].HubID == out[i].HubID {
			t.Errorf("results must be grouped by hub: %+v", out)
		}
	}
}

func TestSearch_PerHubLimitIsAskedFor(t *testing.T) {
	r := v1Registry(t, true)
	var many []SearchResult
	for i := 0; i < 30; i++ {
		many = append(many, SearchResult{Title: "t", Path: "/timers"})
	}
	r.AddSearchProvider(IDTimer, stubProvider{results: many})
	ask := func(limit int) int {
		return len(r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "t", limit))
	}
	if got := ask(0); got != searchPerHub {
		t.Fatalf("default: got %d, want %d", got, searchPerHub)
	}
	if got := ask(20); got != 20 {
		t.Fatalf("limit 20: got %d", got)
	}
	if got := ask(1000); got != 30 {
		t.Fatalf("limit above max: got %d, want all 30", got)
	}
}

func TestSearch_ActionsFollowPermissions(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{{Title: "x", Path: "/timers",
		Actions: []SearchAction{{ID: "play", Perm: perm.Control}, {ID: "open"}}}}})
	for role, want := range map[store.Role]int{store.RoleAdmin: 2} {
		out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(role), "x", 0)
		if len(out) != 1 || len(out[0].Actions) != want {
			t.Fatalf("%s: %+v", role, out)
		}
	}
	// A set without Control loses the play action only.
	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.Set{perm.Watch: true, perm.TimersPlan: true, perm.TimersManage: true}, "x", 0)
	if len(out) == 1 && (len(out[0].Actions) != 1 || out[0].Actions[0].ID != "open") {
		t.Fatalf("actions: %+v", out[0].Actions)
	}
}

func TestSearch_NoMatchIsAnEmptyListNotNull(t *testing.T) {
	r := NewRegistry()
	out := r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(store.RoleAdmin), "q", 0)
	if out == nil {
		t.Fatal("the API would send null and the UI would break")
	}
}

func TestSearch_LeavesOutResultsThePermissionsDoNotCover(t *testing.T) {
	r := v1Registry(t, true)
	r.AddSearchProvider(IDTimer, stubProvider{results: []SearchResult{
		{Title: "for everyone"},
		{Title: "admins only", Perm: perm.System},
	}})
	titles := func(role store.Role) []string {
		var got []string
		for _, x := range r.Search(context.Background(), allEnabled(r), allOK(), perm.ForRole(role), "q", 0) {
			got = append(got, x.Title)
		}
		return got
	}
	if got := titles(store.RoleAdmin); len(got) != 2 {
		t.Errorf("admin: %v", got)
	}
	if got := titles(store.RoleUser); len(got) != 1 || got[0] != "for everyone" {
		t.Errorf("viewer: %v", got)
	}
}

func TestAreaOfAndCounts(t *testing.T) {
	for id, want := range map[string]string{IDTimer: AreaTV, IDGuide: AreaTV, IDPlex: AreaLibrary, IDJellyfin: AreaLibrary, IDDevice: AreaDreamHub, IDApps: AreaDreamHub} {
		if got := AreaOf(id); got != want {
			t.Errorf("AreaOf(%s) = %s, want %s", id, got, want)
		}
	}
	rs := []SearchResult{{HubID: IDTimer}, {HubID: IDPlex}, {HubID: IDPlex}}
	if c := AreaCounts(rs); c[AreaTV] != 1 || c[AreaLibrary] != 2 || c[AreaDreamHub] != 0 {
		t.Errorf("counts %+v", c)
	}
	if len(InArea(rs, AreaLibrary)) != 2 || len(InArea(rs, "")) != 3 {
		t.Error("InArea")
	}
}
