package tv

import "testing"

// A preset is only values of D2 and D5: every tile is a known target, at most six, nothing twice, and the hidden
// tabs are a value HiddenTabs keeps whole (never all five).
func TestPresetsAreValidShortcutValues(t *testing.T) {
	for _, p := range Presets {
		if len(p.Tiles) == 0 || len(p.Tiles) > 6 {
			t.Errorf("%s: %d tiles", p.ID, len(p.Tiles))
		}
		seen := map[string]bool{}
		for _, id := range p.Tiles {
			if _, ok := TargetOf(id); !ok || seen[id] {
				t.Errorf("%s: tile %q unknown or twice", p.ID, id)
			}
			seen[id] = true
		}
		if got := Join(HiddenTabs(Join(p.Hidden))); got != Join(p.Hidden) {
			t.Errorf("%s: hidden %v is not kept whole (%q)", p.ID, p.Hidden, got)
		}
		if MatchingPreset(map[string]any{KeyHomeTiles: Join(p.Tiles), KeyMediathekHidden: Join(p.Hidden)}) != p.ID {
			t.Errorf("%s does not match itself", p.ID)
		}
	}
	if MatchingPreset(map[string]any{}) != "" {
		t.Error("nothing set matches no preset")
	}
}
