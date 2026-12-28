package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

const pagesBlocks = "tiles,grid,listdetail,detail,filterbar,dialog,settings,states"

type pagesAnswer struct {
	Pages []struct {
		ID   string   `json:"id"`
		Tabs []string `json:"tabs"`
	} `json:"pages"`
	Discover bool `json:"discover"`
}

func (a pagesAnswer) ids() string {
	var s []string
	for _, p := range a.Pages {
		s = append(s, p.ID)
	}
	return strings.Join(s, ",")
}

func (a pagesAnswer) tabs(id string) string {
	for _, p := range a.Pages {
		if p.ID == id {
			return strings.Join(p.Tabs, ",")
		}
	}
	return "-"
}

// getPages calls the pages route through the hub's mux, as a plugin with the given handshake.
func getPages(t *testing.T, th *TVHub, e *libEnv, handshake string) (pagesAnswer, string) {
	t.Helper()
	ctx := box.With(context.Background(), "main")
	user, _ := e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("GET", "/api/v1/tv/pages", nil).WithContext(httpx.WithUser(ctx, user))
	r.Header.Set("X-DreamHub-TV", handshake)
	w := httptest.NewRecorder()
	http.HandlerFunc(th.pages).ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("pages: %d %s", w.Code, w.Body.String())
	}
	var a pagesAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a, w.Body.String()
}

// The folder tab is negotiated: only a plugin with the folders block, on a backend that can read the locations, gets
// five tabs and no separate Recordings page; every other pair keeps today's answer byte for byte, whatever came before.
func TestTVPagesFolderNegotiation(t *testing.T) {
	f := newFolderFixture(t)
	capable := &TVHub{Library: f.e.hub}
	// the same hub on a box without file access (the library's recordings do not read locations)
	plain := newBoxEnv(t, f.fb.fakeBoxes)
	incapable := &TVHub{Library: plain.hub}

	oldH, newH := "v=1; blocks="+pagesBlocks, "v=1; blocks="+pagesBlocks+",folders"

	// old plugin, either backend: the four tabs and Recordings in More, identical bytes
	a, oldBody := getPages(t, capable, f.e, oldH)
	if a.tabs("mediathek") != "films,series,continue,watchlist" || !strings.Contains(a.ids(), "recordings") || a.Discover {
		t.Errorf("old plugin, new backend: %s %s", a.ids(), a.tabs("mediathek"))
	}
	_, oldOnPlain := getPages(t, incapable, plain, oldH)
	if oldBody != oldOnPlain {
		t.Errorf("an old plugin must see the same answer from both backends:\n%s\n%s", oldBody, oldOnPlain)
	}

	// new plugin, folder-capable backend
	a, _ = getPages(t, capable, f.e, newH)
	if a.tabs("mediathek") != "films,series,recordings,continue,watchlist" || strings.Contains(a.ids(), "recordings,") && strings.Contains(a.ids(), ",recordings") {
		t.Errorf("new pair: %s %s", a.ids(), a.tabs("mediathek"))
	}
	for _, p := range a.Pages {
		if p.ID == "recordings" {
			t.Errorf("the Recordings page stays in the menu: %s", a.ids())
		}
	}

	// new plugin, backend without file operations: the legacy entry stays
	a, body := getPages(t, incapable, plain, newH)
	if a.tabs("mediathek") != "films,series,continue,watchlist" || !strings.Contains(a.ids(), "recordings") {
		t.Errorf("new plugin, no file ops: %s %s", a.ids(), a.tabs("mediathek"))
	}
	if body != oldOnPlain {
		t.Errorf("without file operations a new plugin gets the old answer")
	}

	// a plugin that lacks one of the other blocks keeps the legacy entry as well
	for _, drop := range []string{"grid", "listdetail", "filterbar", "states"} {
		hsr := strings.Replace(newH, drop+",", "", 1)
		hsr = strings.Replace(hsr, ","+drop, "", 1)
		a, _ = getPages(t, capable, f.e, hsr)
		if strings.Contains(a.tabs("mediathek"), "recordings") {
			t.Errorf("without %s the folder tab must not be offered", drop)
		}
	}

	// alternating clients on one hub do not leak state into each other
	for i := 0; i < 3; i++ {
		if a, _ = getPages(t, capable, f.e, newH); a.tabs("mediathek") != "films,series,recordings,continue,watchlist" {
			t.Fatalf("round %d new: %s", i, a.tabs("mediathek"))
		}
		if _, b := getPages(t, capable, f.e, oldH); b != oldBody {
			t.Fatalf("round %d old answer changed", i)
		}
	}
}

// The request manager's entry is a flag of its own for a new plugin (BLUE → Mehr), and the tab for an old one.
func TestTVPagesDiscoveryFlag(t *testing.T) {
	ctx := context.Background()
	f := newFolderFixture(t)
	user, _ := f.e.st.EnsureDefaultUser(ctx)
	reg := settings.NewRegistry()
	for _, s := range (connector.Jellyseerr{}).Settings() {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, f.e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	f.e.hub.Settings, f.e.hub.SettingsUser, f.e.hub.Seerr = svc, user, smock.New()
	th := &TVHub{Library: f.e.hub}
	oldH, newH := "v=1; blocks="+pagesBlocks, "v=1; blocks="+pagesBlocks+",folders"

	if a, _ := getPages(t, th, f.e, newH); a.Discover {
		t.Error("not set up: no discovery")
	}
	for k, v := range map[string]string{connector.KeyJellyseerrURL: "http://seerr.lan:5055", connector.KeyJellyseerrAPIKey: "key"} {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := getPages(t, th, f.e, newH)
	if !a.Discover || strings.Contains(a.tabs("mediathek"), "discover") {
		t.Errorf("new plugin: flag %v, tabs %s", a.Discover, a.tabs("mediathek"))
	}
	a, body := getPages(t, th, f.e, oldH)
	if a.tabs("mediathek") != "films,series,continue,watchlist,discover" || a.Discover || strings.Contains(body, `"discover":`) {
		t.Errorf("old plugin: tabs %s flag %v", a.tabs("mediathek"), a.Discover)
	}
}
