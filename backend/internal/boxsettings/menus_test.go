package boxsettings

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestMenuOf(t *testing.T) {
	for key, want := range map[string]string{
		"avsetup": MenuAV, "usage": MenuSystem, "harddisk": MenuRecording, "tree.settings.recording": MenuRecording,
		"tree.settings.AdvancedMovieSelection": MenuRecording, "tree.settings.cec": MenuCEC, "tree.settings.Nims": MenuReception,
		"tree.settings.plugins.autotimer": MenuTimer, "tree.settings.plugins.serienRec": MenuTimer, "tree.settings.plugins.Webinterface": MenuNetwork,
		"tree.settings.plugins.imdb": MenuPlugins, "tree.gp.geminiGlobal": MenuPlugins, "tree.settings.ParentalControl": MenuParental,
		"tree.settings.seek": MenuTimeshift, "tree.settings.neverheardof": MenuSystem, "tree.settings.plugins.neverheardof": MenuPlugins,
	} {
		if got := MenuOf(key); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
}

// A box with a config tree gets menus; a box whose list is short and clean keeps it as it is.
func TestBuildSetsMenusOnlyWithATree(t *testing.T) {
	menus := []webcontrol.ConfigSection{{Key: "avsetup", Title: "A/V"}, {Key: "vti_timer", Title: "Timer"}}
	c := Build(menus, map[string][]webcontrol.ConfigItem{}, nil)
	for _, s := range c.Sections() {
		if s.Menu != "" {
			t.Errorf("a box without a tree keeps its own list: %+v", s)
		}
	}
	withTree := append(append([]webcontrol.ConfigSection{}, menus...), webcontrol.ConfigSection{Key: "tree.settings.cec", Title: "cec", Group: webcontrol.GroupTree})
	for _, s := range Build(withTree, map[string][]webcontrol.ConfigItem{}, nil).Sections() {
		if s.Menu == "" {
			t.Errorf("a box with a tree puts every section under a menu: %+v", s)
		}
	}
}
