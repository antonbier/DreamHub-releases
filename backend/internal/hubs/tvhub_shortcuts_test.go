package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

func shortcutHub(t *testing.T) (*TVHub, *libEnv, func(key, val string)) {
	t.Helper()
	ctx := context.Background()
	f := newFolderFixture(t)
	user, _ := f.e.st.EnsureDefaultUser(ctx)
	reg := settings.NewRegistry()
	if err := reg.Register(tv.SettingsSection()); err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewService(ctx, f.e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	th := &TVHub{Library: f.e.hub, Settings: svc, SettingsUser: user}
	set := func(k, v string) {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	return th, f.e, set
}

type homeTilesAnswer struct {
	Tiles []struct {
		ID, Kind, Page, Icon, Title string
		Target                      *struct{ Page, Tab string }
		Fact                        *struct {
			Kind  string
			Count int
		}
	}
}

func getHomeTiles(t *testing.T, th *TVHub, e *libEnv) homeTilesAnswer {
	t.Helper()
	return getHomeTilesFor(t, th, e, "v=1; blocks=tiles,shortcuts,"+strings.Join(tv.FoldersBlocks, ","))
}

func getHomeTilesFor(t *testing.T, th *TVHub, e *libEnv, handshake string) homeTilesAnswer {
	t.Helper()
	ctx := box.With(context.Background(), "main")
	user, _ := e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("GET", "/api/v1/tv/home", nil)
	if handshake != "" {
		r.Header.Set(tv.HandshakeHeader, handshake)
	}
	r = r.WithContext(httpx.WithUser(ctx, user))
	w := httptest.NewRecorder()
	http.HandlerFunc(th.home).ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("home: %d %s", w.Code, w.Body.String())
	}
	var a homeTilesAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a homeTilesAnswer) ids() string {
	var s []string
	for _, x := range a.Tiles {
		s = append(s, x.ID)
	}
	return strings.Join(s, ",")
}

func TestTVHomeShortcutTiles(t *testing.T) {
	th, e, set := shortcutHub(t)

	// default: as before, with the new fields on the built-in tiles
	a := getHomeTiles(t, th, e)
	if a.ids() != "recording,evening" || a.Tiles[0].Target == nil || a.Tiles[0].Target.Page != "tonight" || a.Tiles[0].Title == "" {
		t.Fatalf("default tiles: %+v", a.Tiles)
	}

	// shortcuts in the setting's order; unknown, duplicate (evening = tonight), not-open (no other box) ones are left out
	set(tv.KeyHomeTiles, "mediathek:recordings,evening,bogus,tonight,boxes,mediathek:recordings,mediathek:films,settings,recording")
	a = getHomeTiles(t, th, e)
	if a.ids() != "mediathek:recordings,evening,mediathek:films,recording" {
		t.Fatalf("tiles: %s", a.ids())
	}
	if tg := a.Tiles[0].Target; tg == nil || tg.Page != "mediathek" || tg.Tab != "recordings" || a.Tiles[0].Icon == "" || a.Tiles[0].Fact != nil {
		t.Errorf("tab tile: %+v", a.Tiles[0])
	}
	if a.Tiles[1].Kind != "evening" {
		t.Errorf("an old plugin draws the evening tile by its kind: %+v", a.Tiles[1])
	}

	// the new id of the same page works too, and at most six tiles
	set(tv.KeyHomeTiles, "tonight,mediathek:films,mediathek:series,mediathek:recordings,mediathek:continue,mediathek:watchlist,recording")
	a = getHomeTiles(t, th, e)
	if a.ids() != "tonight,mediathek:films,mediathek:series,mediathek:recordings,mediathek:continue,mediathek:watchlist" {
		t.Fatalf("six: %s", a.ids())
	}
}

// K5 (K-08): unknown ids before a valid one must not use up the input cap.
func TestTVHomeShortcutTilesManyUnknown(t *testing.T) {
	th, e, set := shortcutHub(t)
	var ids []string
	for i := 0; i < 30; i++ {
		ids = append(ids, "bogus"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	set(tv.KeyHomeTiles, strings.Join(ids, ",")+",mediathek:films")
	if a := getHomeTiles(t, th, e); a.ids() != "mediathek:films" {
		t.Fatalf("tiles: %s", a.ids())
	}
}

func TestTVPagesHiddenTabs(t *testing.T) {
	th, e, set := shortcutHub(t)
	oldH, newH := "v=1; blocks="+pagesBlocks, "v=1; blocks="+pagesBlocks+",folders,shortcuts"
	_, oldBody := getPages(t, th, e, oldH)

	set(tv.KeyMediathekHidden, "recordings,series")
	a, _ := getPages(t, th, e, newH)
	if a.tabs("mediathek") != "films,continue,watchlist" {
		t.Errorf("hidden: %s", a.tabs("mediathek"))
	}
	if _, b := getPages(t, th, e, oldH); b != oldBody {
		t.Error("an old plugin must not see hidden tabs")
	}
	// K5a (K-01): a plugin with the folders but without `shortcuts` still gets all five tabs
	if a, _ := getPages(t, th, e, "v=1; blocks="+pagesBlocks+",folders"); a.tabs("mediathek") != "films,series,recordings,continue,watchlist" {
		t.Errorf("folders without shortcuts: %s", a.tabs("mediathek"))
	}
	set(tv.KeyMediathekHidden, "films,series,recordings,continue,watchlist")
	if a, _ = getPages(t, th, e, newH); a.tabs("mediathek") != "films,series,recordings,continue,watchlist" {
		t.Errorf("all hidden is ignored: %s", a.tabs("mediathek"))
	}
}

// K5a (K-01): a plugin that does not name `shortcuts` (or sends no handshake) gets the tiles of before.
func TestTVHomeTilesLegacy(t *testing.T) {
	th, e, set := shortcutHub(t)
	set(tv.KeyHomeTiles, "mediathek:series,recording,tonight,evening")
	for _, hs := range []string{"", "v=1; blocks=tiles,folders"} {
		a := getHomeTilesFor(t, th, e, hs)
		if a.ids() != "recording,evening" {
			t.Fatalf("%q tiles: %s", hs, a.ids())
		}
		for _, x := range a.Tiles {
			if x.Target != nil || x.Title != "" || x.Fact != nil {
				t.Errorf("%q: new fields on %s: %+v", hs, x.ID, x)
			}
		}
	}
	if a := getHomeTiles(t, th, e); a.ids() != "mediathek:series,recording,tonight" {
		t.Errorf("new plugin: %s", a.ids())
	}
}

// K5c (K-04): without folder mode there is no Aufnahmen tab, so its shortcut is not offered (the legacy Recordings page stays in the menu).
func TestTVHomeRecordingsShortcutNeedsFolders(t *testing.T) {
	th, e, set := shortcutHub(t)
	set(tv.KeyHomeTiles, "mediathek:recordings,mediathek:films")
	if a := getHomeTilesFor(t, th, e, "v=1; blocks=tiles,shortcuts"); a.ids() != "mediathek:films" {
		t.Fatalf("without the folders block: %s", a.ids())
	}
	if a := getHomeTiles(t, th, e); a.ids() != "mediathek:recordings,mediathek:films" {
		t.Fatalf("with it: %s", a.ids())
	}
}
