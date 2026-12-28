package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// The box's recordings are merged into a season of the server: shared episodes play from the box and keep the
// server's title, box-only ones are added in order, unnumbered ones come last.
func TestTVBoxMergesIntoTheServersSeason(t *testing.T) {
	server := []library.Item{
		{Ref: "e1", Title: "Pilot", Index: 1, ParentIndex: 2},
		{Ref: "e3", Title: "Third", Index: 3, ParentIndex: 2},
	}
	box := &tvBoxSet{inst: "box-1", ref: "r1", marks: map[string]bool{"/m/a.ts": true}, seasons: map[int][]index.BoxRec{2: {
		{Path: "/m/a.ts", Title: "Show - S2E3", Season: 2, Episode: 3, Length: 2700},
		{Path: "/m/b.ts", Title: "Show - S2E2 - Middle", Season: 2, Episode: 2, Length: 2700},
		{Path: "/m/c.ts", Title: "Show - Repeat", Season: 2},
	}}}
	got := box.merge(2, "Show", server, "plex-1")
	if len(got) != 4 {
		t.Fatalf("want 4 episodes, got %d: %+v", len(got), got)
	}
	if got[0].Src != "P" && got[0].K != "plex-1:e1" {
		t.Errorf("episode 1 stays on the server: %+v", got[0])
	}
	if got[1].Src != "B" || got[1].K != "box-1:r1#/m/b.ts" {
		t.Errorf("episode 2 is the box's own: %+v", got[1])
	}
	if got[2].T != "Third" || got[2].Src != "B" || got[2].W != 2 {
		t.Errorf("episode 3 keeps the server's title, plays from the box, is seen: %+v", got[2])
	}
	if got[3].Src != "B" || got[3].N != "" {
		t.Errorf("the unnumbered recording comes last: %+v", got[3])
	}
	var none *tvBoxSet
	if n := len(none.merge(2, "Show", server, "plex-1")); n != 2 {
		t.Errorf("without a box the server's list is unchanged: %d", n)
	}
}

func TestTVBoxEpisodeTitleDropsTheShowWhateverThePunctuation(t *testing.T) {
	for in, want := range map[string]string{
		"Law & Order Special Victims Unit - S01E01 - Lohntag": "Lohntag",
		"Law & Order: Special Victims Unit - Ein tiefer Fall": "Ein tiefer Fall",
		"Tatort":          "Tatort",
		"Show - S2E3":     "Show - S2E3",
		"Mord an der Uni": "Mord an der Uni",
	} {
		show := "Law & Order: Special Victims Unit"
		if in == "Tatort" || in == "Show - S2E3" {
			show = "Other"
		}
		if got := tvBoxEpisodeTitle(show, in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
