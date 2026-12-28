package tv

import (
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/perm"
)

func TestHiddenTabs(t *testing.T) {
	cases := map[string]string{
		"":                              "",
		"recordings, bogus,films,films": "films,recordings", // fixed order, no doubles, no unknown ids
		"films,series,recordings,continue,watchlist": "", // never all five: the setting is ignored
		"series": "series",
	}
	for in, want := range cases {
		if got := strings.Join(HiddenTabs(in), ","); got != want {
			t.Errorf("HiddenTabs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUseFoldersHidden(t *testing.T) {
	set := perm.ForRole("user")
	a := Pages(set, hs(t, "v=1; blocks="+allBlocks+",folders"))
	if !a.UseFolders("series", "continue") {
		t.Fatal("UseFolders refused")
	}
	for _, p := range a.Pages {
		if p.ID == "mediathek" && strings.Join(p.Tabs, ",") != "films,recordings,watchlist" {
			t.Errorf("tabs: %v", p.Tabs)
		}
	}
}

func TestTileTargets(t *testing.T) {
	for _, id := range []string{"mediathek:films", "mediathek:series", "mediathek:recordings", "mediathek:continue",
		"mediathek:watchlist", "tonight", "boxes", "apps", "photos", "music", "discover", "recording"} {
		if _, ok := TargetOf(id); !ok {
			t.Errorf("target %s unknown", id)
		}
	}
	if tg, _ := TargetOf("mediathek:recordings"); tg.Page != "mediathek" || tg.Tab != "recordings" || tg.Title == "" || tg.Icon == "" {
		t.Errorf("tab target: %+v", tg)
	}
	if tg, _ := TargetOf("evening"); tg.ID != "tonight" || tg.Page != "tonight" {
		t.Errorf("evening is the old name of tonight: %+v", tg)
	}
	for _, id := range []string{"settings", "mediathek:bogus", "", "mediathek:discover"} {
		if _, ok := TargetOf(id); ok {
			t.Errorf("%q must not be a target", id)
		}
	}
}
