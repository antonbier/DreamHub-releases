package tv

import (
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

const allBlocks = "tiles,grid,listdetail,detail,filterbar,dialog,settings,states"

func TestParseHandshake(t *testing.T) {
	h, err := ParseHandshake("v=1; blocks=" + allBlocks)
	if err != nil || h.V != 1 || !h.Blocks["grid"] || !h.Blocks["states"] || len(h.Blocks) != 8 {
		t.Fatalf("got %+v, %v", h, err)
	}
	// Spaces, capitals and an unknown key do not matter; a repeated block counts once.
	h, err = ParseHandshake(" V=1 ;blocks= grid , Grid,settings ; extra=x ")
	if err != nil || h.V != 1 || len(h.Blocks) != 2 {
		t.Fatalf("lenient parse: %+v, %v", h, err)
	}
	// No blocks at all is a plugin that can draw nothing, not an error.
	h, err = ParseHandshake("v=1")
	if err != nil || len(h.Blocks) != 0 {
		t.Fatalf("no blocks: %+v, %v", h, err)
	}
	if _, err := ParseHandshake(""); err != ErrHandshakeMissing {
		t.Errorf("empty: %v, want missing", err)
	}
	for _, bad := range []string{"blocks=grid", "v=x", "v=0", "v=-1", "v=1;blocks", "v=99999999999999999999", "grid"} {
		if _, err := ParseHandshake(bad); err != ErrHandshakeInvalid {
			t.Errorf("%q: %v, want invalid", bad, err)
		}
	}
}

func hs(t *testing.T, s string) Handshake {
	t.Helper()
	h, err := ParseHandshake(s)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func ids(ps []Page) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func TestPagesForAKnownPlugin(t *testing.T) {
	set := perm.ForRole("user")
	a := Pages(set, hs(t, "v=1; blocks="+allBlocks))
	if a.V != 1 || a.Update || len(a.Pages) < 2 {
		t.Fatalf("answer: %+v", a)
	}
	got := ids(a.Pages)
	if got[0] != "home" || got[1] != "tonight" || got[2] != "mediathek" || got[len(got)-1] != "settings" {
		t.Errorf("menu order: %v", got)
	}
	if h := a.Pages[0]; h.Block != "tiles" || h.Source != "/api/v1/tv/home" || h.Title != "tv.page.home" || h.Needs.V != 1 {
		t.Errorf("home: %+v", h)
	}
	if n := a.Pages[1]; n.Block != "listdetail" || n.Source != "/api/v1/tv/tonight" || n.Title != "tv.page.tonight" || n.Needs.V != 1 {
		t.Errorf("tonight: %+v", n)
	}
	m := a.Pages[2]
	if m.Block != "grid" || m.Title == "" || m.Icon == "" || m.Source != "/api/v1/library/tv/rows/{id}" || m.Needs.V != 1 {
		t.Errorf("mediathek: %+v", m)
	}
	if len(m.Tabs) != 4 || m.Tabs[0] != "films" || m.Tabs[3] != "watchlist" {
		t.Errorf("mediathek tabs: %v", m.Tabs)
	}
	s := a.Pages[len(a.Pages)-1]
	if s.Block != "settings" || s.Source != "/api/v1/tv/settings" {
		t.Errorf("settings page: %+v", s)
	}
}

func TestPagesHideWhatThePluginCannotDrawOrMayNotOpen(t *testing.T) {
	set := perm.ForRole("user")
	// An unknown block hides the page that needs it; the others stay.
	a := Pages(set, hs(t, "v=1; blocks=settings,tiles"))
	if got := ids(a.Pages); len(got) != 1 || got[0] != "settings" {
		t.Errorf("without grid: %v", got)
	}
	// A plugin that knows no blocks gets no pages, and is told nothing is wrong
	// with its version (it is the blocks that are missing).
	a = Pages(set, hs(t, "v=1"))
	if len(a.Pages) != 0 || a.Update {
		t.Errorf("no blocks: %+v", a)
	}
	// A profile without the right to watch does not get the Mediathek.
	a = Pages(perm.Set{}, hs(t, "v=1; blocks="+allBlocks))
	for _, id := range ids(a.Pages) {
		if id == "mediathek" {
			t.Errorf("a profile without the library right got the Mediathek")
		}
	}
}

func TestPagesAnswerAVersionMismatch(t *testing.T) {
	set := perm.ForRole("user")
	// A plugin that speaks a newer contract than the backend: nothing is listed,
	// the answer says the backend is the old side.
	a := Pages(set, hs(t, "v=2; blocks="+allBlocks))
	if !a.Update || a.Older != "backend" || len(a.Pages) != 0 || a.V != 1 {
		t.Errorf("v=2: %+v", a)
	}
	// A page that needs a higher contract version than the plugin has is left
	// out and the answer says the plugin is the old side.
	orig := catalogue
	defer func() { catalogue = orig }()
	catalogue = append([]Page{{ID: "future", Title: "tv.page.future", Icon: "x", Block: "grid", Source: "/x",
		Needs: Needs{V: 2, Blocks: []string{"grid"}}, Rights: []string{"watch"}}}, orig...)
	a = Pages(set, hs(t, "v=1; blocks="+allBlocks))
	if !a.Update || a.Older != "plugin" {
		t.Errorf("future page: %+v", a)
	}
	for _, id := range ids(a.Pages) {
		if id == "future" {
			t.Errorf("a page of a higher version was listed")
		}
	}
	if len(a.Pages) < 2 {
		t.Errorf("the pages the plugin can draw must stay: %v", ids(a.Pages))
	}
}

func TestSettingsSectionAndDefaults(t *testing.T) {
	sec := SettingsSection()
	want := map[string]bool{KeyProfile: true, KeyAutoSignIn: true, KeyPinRemember: true,
		KeyNextEpisode: true, KeyNextEpisodeWait: true, KeyConfirmExit: true, KeyLargeText: true, KeyForYouAI: true,
		KeyHomeParts: true, KeyHomeTiles: true, KeyMediathekHidden: true, KeyHomePhoneURL: true,
		KeyOnboarded: true, KeyOnboardingLater: true}
	if sec.ID != "tv" || len(sec.Fields) != len(want) {
		t.Fatalf("section: %+v", sec)
	}
	reg := settings.NewRegistry()
	if err := reg.Register(sec); err != nil {
		t.Fatal(err)
	}
	for _, f := range sec.Fields {
		if !want[f.Key] {
			t.Errorf("unexpected key %s", f.Key)
		}
		if f.Scope != settings.ScopeGlobal {
			t.Errorf("%s: a TV setting is the box's, not a person's", f.Key)
		}
	}
	for _, f := range sec.Fields {
		switch f.Key {
		case KeyForYouAI:
			if f.Default != false {
				t.Errorf("the AI row must be off by default")
			}
		case KeyAutoSignIn:
			if f.Default != true {
				t.Errorf("automatic sign-in default: %v", f.Default)
			}
		case KeyPinRemember:
			if f.Default != int64(0) {
				t.Errorf("pin remember default: %v (0 = always ask)", f.Default)
			}
		}
	}
}

func TestSchemaListsEverySettingWithItsValue(t *testing.T) {
	vals := settings.Values{KeyProfile: int64(3), KeyAutoSignIn: true, KeyPinRemember: int64(4),
		KeyNextEpisode: true, KeyNextEpisodeWait: int64(10), KeyForYouAI: false}
	profiles := []ProfileChoice{{ID: 3, Name: "Living room"}, {ID: 1, Name: "Anna"}}
	s := BuildSettings(vals, profiles)
	if s.V != 1 || len(s.Sections) < 2 {
		t.Fatalf("schema: %+v", s)
	}
	seen := map[string]Item{}
	for _, sec := range s.Sections {
		if sec.ID == "" || sec.Title == "" || len(sec.Items) == 0 {
			t.Errorf("section %+v", sec)
		}
		for _, it := range sec.Items {
			if !strings.HasPrefix(it.Label, "tv.setting.") || it.Type == "" {
				t.Errorf("item %+v", it)
			}
			seen[it.Key] = it
		}
	}
	if len(seen) != 8 {
		t.Fatalf("items: %v", seen)
	}
	if it := seen[KeyAutoSignIn]; it.Type != "switch" {
		t.Errorf("autoSignIn type %s", it.Type)
	}
	if it := seen[KeyNextEpisodeWait]; it.Type != "number" || it.Min == nil || it.Max == nil || *it.Min >= *it.Max {
		t.Errorf("wait: %+v", it)
	}
	if it := seen[KeyProfile]; it.Type != "choice" || len(it.Choices) != 3 || it.Choices[0].Value != "0" || it.Choices[1].Value != "3" || it.Choices[1].Label != "Living room" {
		t.Errorf("profile: %+v", it)
	}
	if s.Values[KeyProfile] != int64(3) || s.Values[KeyAutoSignIn] != true || s.Values[KeyNextEpisodeWait] != int64(10) || s.Values[KeyForYouAI] != false {
		t.Errorf("values: %v", s.Values)
	}
	if len(s.Values) != 8 { // the two of start page B are not part of the TV's list
		t.Errorf("values: %v", s.Values)
	}
}

func TestPartsOfKeepsKnownPartsInOrder(t *testing.T) {
	for in, want := range map[string]string{
		"continue,tiles,new": "continue,tiles,new",
		"new, continue":      "new,continue",
		"tiles,tiles,bogus":  "tiles",
		"":                   "",
	} {
		if got := strings.Join(PartsOf(in), ","); got != want {
			t.Errorf("PartsOf(%q) = %q, want %q", in, got, want)
		}
	}
	if got := SplitList("a, b,a,,c,d", 3); strings.Join(got, ",") != "a,b,c" {
		t.Errorf("SplitList: %v", got)
	}
}

func TestFoldersNegotiation(t *testing.T) {
	set := perm.ForRole("user")
	full := "v=1; blocks=" + allBlocks + ",folders"
	if !hs(t, full).CanFolders() || hs(t, "v=1; blocks="+allBlocks).CanFolders() {
		t.Fatal("CanFolders must need the folders block")
	}
	for _, drop := range []string{"grid", "listdetail", "filterbar", "states"} {
		blocks := strings.Replace(","+allBlocks+",folders", ","+drop+",", ",", 1)
		if hs(t, "v=1; blocks="+blocks).CanFolders() {
			t.Errorf("without %s the folders must not be offered", drop)
		}
	}
	a := Pages(set, hs(t, full))
	if !a.UseFolders() {
		t.Fatal("UseFolders refused a menu with the Mediathek")
	}
	for _, p := range a.Pages {
		if p.ID == "recordings" {
			t.Error("the separate Recordings page must go")
		}
		if p.ID == "mediathek" && strings.Join(p.Tabs, ",") != "films,series,recordings,continue,watchlist" {
			t.Errorf("tabs: %v", p.Tabs)
		}
	}
	// The catalogue is not touched by the copy.
	b := Pages(set, hs(t, "v=1; blocks="+allBlocks))
	if len(ids(b.Pages)) <= len(ids(a.Pages)) || strings.Join(b.Pages[2].Tabs, ",") != "films,series,continue,watchlist" {
		t.Errorf("a later old plugin saw the change: %v %v", ids(b.Pages), b.Pages[2].Tabs)
	}
	// Without a Mediathek nothing changes, so the recordings stay reachable.
	only := Pages(set, hs(t, "v=1; blocks=listdetail,states"))
	before := ids(only.Pages)
	if only.UseFolders() || strings.Join(ids(only.Pages), ",") != strings.Join(before, ",") {
		t.Errorf("no Mediathek: %v", ids(only.Pages))
	}
}
