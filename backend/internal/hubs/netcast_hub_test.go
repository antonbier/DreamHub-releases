package hubs

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"bytes"
	"context"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// A box without the Netcast plugin (a Solo2) has none of its files: the page
// is then left out of the navigation. A box that cannot be asked is not a
// reason to hide it.
func TestNetcastPresent(t *testing.T) {
	m := mock.New()
	h := &Netcast{Channels: &Channels{WC: m}}
	if !h.Present(context.Background()) {
		t.Error("a box with Netcast's files has it")
	}
	for _, p := range []string{"/etc/enigma2/netcastserver_gemini.json", "/etc/enigma2/netcastserver_plutotv.json", "/etc/enigma2/netcastepg_gemini.json"} {
		delete(m.Files, p)
	}
	h2 := &Netcast{Channels: &Channels{WC: m}}
	if h2.Present(context.Background()) {
		t.Error("a box without any source file has no Netcast")
	}
}

// Vavoo's logo host refuses the box, so a channel without a reachable logo
// gets the picon the box has under its name.
func TestNetcastPiconByName(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if err := os.WriteFile(filepath.Join(dir, "skycinemapremierenhd.png"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Netcast{Channels: &Channels{PiconDirs: []string{dir}}}
	if got := h.piconByName("SKY CINEMA PREMIEREN [SAT] []"); !bytes.Equal(got, b.Bytes()) {
		t.Errorf("name with notes: %d bytes", len(got))
	}
	if h.piconByName("Unknown Channel") != nil || h.piconByName("[SAT]") != nil {
		t.Error("no picon, no answer")
	}
}

func TestNetcastPlay_StartsTheVavooProxyOnlyForVavoo(t *testing.T) {
	m := mock.New()
	calls := 0
	h := &Netcast{Channels: &Channels{WC: m, Now: func() time.Time { return time.Unix(1, 0) }}, VavooProxy: func(context.Context) error { calls++; return nil }}
	user := store.User{ID: 1}
	sess := &iptvSession{token: "t", userID: user.ID, read: time.Unix(1, 0), pl: &iptv.Playlist{Entries: []iptv.Entry{
		{Name: "Vavoo ch", URL: netcastVavooProxy + "https%3A%2F%2Fvavoo.to%2Fplay%2Fabc"},
		{Name: "Plain", URL: "https://tv.example/a.m3u8"},
	}}}
	h.Channels.keepIPTV(sess)
	play := func(id int) map[string]any {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/netcast/play", strings.NewReader(`{"token":"t","id":`+strconv.Itoa(id)+`}`))
		req = req.WithContext(httpx.WithUser(req.Context(), user))
		h.play(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if out := play(1); calls != 0 || out["warning"] != nil {
		t.Errorf("a plain stream needs no proxy: %d %v", calls, out)
	}
	if out := play(0); calls != 1 || out["warning"] != nil {
		t.Errorf("a Vavoo channel makes sure of it: %d %v", calls, out)
	}
	h.VavooProxy = func(context.Context) error { return errors.New("no") }
	if out := play(0); out["warning"] != "vavoo_proxy" {
		t.Errorf("a failed start warns: %v", out)
	}
}

// The plugin is installed but none of its source files can be found: the page
// stays and says so (a box lost Netcast from the menu).
func TestNetcastSelfCheck_InstalledButNoSource(t *testing.T) {
	ctx := context.Background()
	m := mock.New()
	for _, p := range []string{"/etc/enigma2/netcastserver_gemini.json", "/etc/enigma2/netcastserver_plutotv.json", "/etc/enigma2/netcastepg_gemini.json"} {
		m.WriteBoxFile(ctx, p, nil) // make sure the map exists
		delete(m.Files, p)
	}
	h := &Netcast{Channels: &Channels{WC: m}}
	if h.Present(ctx) {
		t.Fatal("nothing of the plugin on the box: no page")
	}
	rec := httptest.NewRecorder()
	h.sources(rec, httptest.NewRequest("GET", "/api/v1/netcast/sources", nil))
	var none struct {
		Available, Installed bool
		Problem              string
	}
	json.Unmarshal(rec.Body.Bytes(), &none)
	if none.Installed || none.Problem != "" {
		t.Fatalf("a box without Netcast: %+v", none)
	}

	// the plugin's settings are there (gpsettings), its sources are not
	m.Files["/etc/enigma2/gpsettings"] = []byte("config.geminiGlobal.debug=false\nconfig.gemininetcast.bitrate=128\n")
	h = &Netcast{Channels: &Channels{WC: m}}
	if !h.Present(ctx) {
		t.Fatal("installed plugin: the page must stay")
	}
	rec = httptest.NewRecorder()
	h.sources(rec, httptest.NewRequest("GET", "/api/v1/netcast/sources", nil))
	var got struct {
		Available, Installed bool
		Problem              string
		Sources              []NetcastSourceView
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Available || !got.Installed || got.Problem != ProblemNetcastNoSources || len(got.Sources) != 0 {
		t.Fatalf("installed, no source: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "bitrate") {
		t.Fatal("the settings file must not leak into the answer")
	}

	// the same box once a source file is found: no problem is reported
	m.Files["/etc/enigma2/netcastserver_gemini.json"] = []byte(`{"serverlist":[{"id":"kodi","name":"Kodi","mainUrl":"https://iptv.example/k.m3u","mediatype":"playlist_live"}]}`)
	rec = httptest.NewRecorder()
	(&Netcast{Channels: &Channels{WC: m}}).sources(rec, httptest.NewRequest("GET", "/api/v1/netcast/sources", nil))
	got.Problem, got.Sources = "", nil
	json.Unmarshal(rec.Body.Bytes(), &got)
	if !got.Available || !got.Installed || got.Problem != "" || len(got.Sources) != 1 {
		t.Fatalf("with a source: %s", rec.Body.String())
	}
}

// The Netcast sources of the box are providers, read-only and with no login on show.
func TestNetcastProviders(t *testing.T) {
	m := mock.New()
	h := &Channels{WC: m}
	ps, err := h.netcastProviders(context.Background())
	if err != nil || len(ps) != 3 {
		t.Fatalf("providers: %v %v", ps, err)
	}
	var kodi, pluto bool
	for _, p := range ps {
		switch p.ID() {
		case "kodi":
			kodi = true
			chs, err := p.Channels(context.Background())
			if err != nil || len(chs) != 2 {
				t.Fatalf("kodi channels: %v %v", chs, err)
			}
		case "pluto":
			pluto = true
			if !p.Info().WithLogin {
				t.Fatal("the Pluto source has a login in its file: say so")
			}
		}
	}
	if !kodi || !pluto {
		t.Fatalf("providers: %v", ps)
	}
	if _, err := (&Channels{}).netcastProviders(context.Background()); err == nil {
		t.Fatal("a box that serves no files has no Netcast providers")
	}
}
