package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type matchEnv struct {
	h     *Netcast
	admin store.User
	ctx   context.Context
}

func newMatchEnv(t *testing.T) *matchEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := mock.New()
	m.AddBigData("http://127.0.0.1:1/guide.xml")
	admin := store.User{ID: 2, Role: store.RoleAdmin}
	return &matchEnv{h: &Netcast{Channels: &Channels{WC: m, Store: st}}, admin: admin, ctx: httpx.WithUser(context.Background(), admin)}
}

// idOf finds a channel's identity in a source of the made-up catalogue.
func (e *matchEnv) idOf(t *testing.T, provider, name string) string {
	t.Helper()
	for _, s := range e.h.matchSources(e.ctx) {
		if s.ref != provider {
			continue
		}
		for i, en := range s.entries {
			if en.Name == name {
				return s.ids[i]
			}
		}
	}
	t.Fatalf("%q is not in %s", name, provider)
	return ""
}

func (e *matchEnv) post(t *testing.T, h http.HandlerFunc, body string, user store.User) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", "/x", strings.NewReader(body)).WithContext(httpx.WithUser(e.ctx, user))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func sourceNames(out map[string]any) []string {
	var names []string
	for _, s := range out["sources"].([]any) {
		names = append(names, s.(map[string]any)["providerName"].(string))
	}
	return names
}

func (e *matchEnv) sourcesOf(t *testing.T, provider, name string) (map[string]any, []string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"provider": provider, "channel": e.idOf(t, provider, name)})
	code, out := e.post(t, e.h.channelSources, string(body), e.admin)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	return out, sourceNames(out)
}

// The same channel is found in every list that has it, whatever its
// spelling; look-alikes with another number or another guide id stay apart.
func TestChannelSourcesJoinsTheSameChannel(t *testing.T) {
	e := newMatchEnv(t)
	_, got := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal") // HD / capitals in the other lists
	if len(got) != 3 {
		t.Fatalf("Alpen Journal: %v", got)
	}
	_, got = e.sourcesOf(t, "netcast:bigtv", "Mond Kino") // the small list gives no guide id: the name joins it
	if len(got) != 3 {
		t.Fatalf("Mond Kino: %v", got)
	}
	_, got = e.sourcesOf(t, "netcast:bigtv", "Sonnen Kino") // "Sonnen Kino 2" in the mixed list is another channel
	if len(got) != 2 || got[0] == "Mixed Streams" || got[1] == "Mixed Streams" {
		t.Fatalf("Sonnen Kino: %v", got)
	}
	_, got = e.sourcesOf(t, "netcast:mixtv", "Hafen News 2")
	if len(got) != 1 {
		t.Fatalf("Hafen News 2 is alone: %v", got)
	}
	// a channel only one list has
	small := e.h.matchSources(e.ctx)
	var lone string
	for _, s := range small {
		if s.ref == "netcast:smalltv" {
			lone = s.entries[len(s.entries)-1].Name
		}
	}
	if _, got = e.sourcesOf(t, "netcast:smalltv", lone); len(got) != 1 {
		t.Fatalf("%s: %v", lone, got)
	}
}

// "Not the same channel" takes one entry out, for everyone, and can be undone.
func TestChannelSplit(t *testing.T) {
	e := newMatchEnv(t)
	small := e.idOf(t, "netcast:smalltv", "ALPEN JOURNAL")
	body := `{"provider":"netcast:smalltv","channel":"` + small + `","split":true}`
	if code, _ := e.post(t, e.h.channelSplit, body, e.admin); code != 200 {
		t.Fatalf("split: %d", code)
	}
	if _, got := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal"); len(got) != 2 {
		t.Fatalf("after the split: %v", got)
	}
	out, got := e.sourcesOf(t, "netcast:smalltv", "ALPEN JOURNAL")
	if len(got) != 1 || out["split"] != true {
		t.Fatalf("the split entry stands alone: %v %v", got, out)
	}
	e.post(t, e.h.channelSplit, strings.Replace(body, "true", "false", 1), e.admin)
	if _, got := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal"); len(got) != 3 {
		t.Fatalf("after undoing: %v", got)
	}
	if code, _ := e.post(t, e.h.channelSplit, `{"provider":"x","channel":"y","split":true}`, e.admin); code != 400 {
		t.Errorf("a made-up provider should be refused: %d", code)
	}
}

func TestChannelSourcesLeavesAdultOut(t *testing.T) {
	e := newMatchEnv(t)
	viewer := store.User{ID: 1, Role: store.RoleUser}
	id := e.idOf(t, "netcast:bigtv", "After Dark 01")
	body := `{"provider":"netcast:bigtv","channel":"` + id + `"}`
	_, admin := e.post(t, e.h.channelSources, body, e.admin)
	_, seen := e.post(t, e.h.channelSources, body, viewer)
	if len(admin["sources"].([]any)) != 1 || len(seen["sources"].([]any)) != 0 {
		t.Fatalf("admin %v, viewer %v", admin, seen)
	}
	// and the stream of an adult channel is not played for a viewer either
	if code, _ := e.post(t, e.h.channelPlay, body, viewer); code != http.StatusNotFound {
		t.Errorf("play for a viewer: %d", code)
	}
}

func TestChannelPlayAndTest(t *testing.T) {
	e := newMatchEnv(t)
	id := e.idOf(t, "netcast:mixtv", "Alpen Journal HD")
	if code, out := e.post(t, e.h.channelPlay, `{"provider":"netcast:mixtv","channel":"`+id+`"}`, e.admin); code != 200 || out["played"] != "Alpen Journal HD" {
		t.Fatalf("play: %d %v", code, out)
	}
	if code, _ := e.post(t, e.h.channelPlay, `{"provider":"netcast:mixtv","channel":"`+id+`","variant":5}`, e.admin); code != 400 {
		t.Errorf("an unknown stream: %d", code)
	}
	if code, _ := e.post(t, e.h.channelTest, `{"provider":"netcast:mixtv","channel":"nope"}`, e.admin); code != 404 {
		t.Errorf("an unknown channel: %d", code)
	}
}

// A source that cannot be read (the one that answers 503) is left out; the
// others still answer.
func TestChannelSourcesSurvivesABrokenSource(t *testing.T) {
	e := newMatchEnv(t)
	for _, s := range e.h.matchSources(e.ctx) {
		if s.ref == "netcast:failtv" {
			t.Fatal("the broken source has channels?")
		}
	}
	if _, got := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal"); len(got) == 0 {
		t.Fatal("nothing found")
	}
}

// channelsSame lists the channels that are in more than one source, once per
// group, and leaves out a channel only one source has.
func TestChannelsSameListsTheGroups(t *testing.T) {
	e := newMatchEnv(t)
	req := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(e.ctx, e.admin))
	rec := httptest.NewRecorder()
	e.h.channelsSame(rec, req)
	var out struct {
		Groups [][]struct{ Provider, Channel string }
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Groups) == 0 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	alpen := e.idOf(t, "netcast:bigtv", "Alpen Journal")
	found := false
	for _, g := range out.Groups {
		if len(g) < 2 {
			t.Fatalf("a group of one: %v", g)
		}
		for _, m := range g {
			if m.Provider == "netcast:bigtv" && m.Channel == alpen {
				found = len(g) == 3
			}
		}
	}
	if !found {
		t.Errorf("Alpen Journal is not listed with its three sources: %s", rec.Body)
	}
}

// A source the box has not downloaded (state "fetch"), once opened from its
// own address, is known to the channel sheet too — it did not use to be.
func TestChannelSourcesKnowsAnOpenedFetchSource(t *testing.T) {
	e := newMatchEnv(t)
	pl := &iptv.Playlist{Entries: []iptv.Entry{{Name: "Zebra Kanal", URL: "http://example.invalid/z.m3u8"}}}
	if got := len(e.h.matchSources(e.ctx)); got == 0 {
		t.Fatal("no sources at all")
	}
	e.h.Channels.keepFetchedList(e.ctx, "fetchtv", "Fetch TV", pl)
	var found bool
	for _, s := range e.h.matchSources(e.ctx) {
		found = found || s.ref == "netcast:fetchtv"
	}
	if !found {
		t.Fatal("the opened list is not among the sources")
	}
	_, got := e.sourcesOf(t, "netcast:fetchtv", "Zebra Kanal")
	if len(got) != 1 || got[0] != "Fetch TV" {
		t.Fatalf("sources: %v", got)
	}
}

// The sheet gets an alias for the logo's reference, never the stream address,
// and the logo handlers turn it back.
func TestChannelSourcesLogoAlias(t *testing.T) {
	e := newMatchEnv(t)
	dir := t.TempDir()
	SetLogoDir(dir)
	t.Cleanup(func() { SetLogoDir("") })
	out, _ := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal")
	src := out["sources"].([]any)[0].(map[string]any)
	alias, _ := src["logoRef"].(string)
	if !strings.HasPrefix(alias, "iptv:") || strings.Contains(alias, "http") {
		t.Fatalf("logoRef: %q", alias)
	}
	real := e.h.Channels.logoRefOf(alias)
	if real == alias || !strings.Contains(real, "%3a//") && !strings.Contains(real, "http") {
		t.Fatalf("alias does not resolve: %q", real)
	}
	if got := e.h.Channels.logoRefOf("iptv:unknown"); got != "" {
		t.Fatalf("unknown alias: %q", got)
	}
}

func TestProviderOfRef(t *testing.T) {
	for ref, want := range map[string]string{
		"8193:256:0:7300:B5:4C:5F1B68:0:0:0:netcastserver_kodi%3a//host/a.m3u8:Das Erste HD": "netcast:kodi",
		"4097:0:1:0:0:0:0:0:0:0:http%3a//x/y":                                                "",
		"8193:256:0:1:2:3:4:0:0:0:netcastserver_bad id%3a//x":                                "",
	} {
		if got := providerOfRef(ref); got != want {
			t.Errorf("%q: %q, want %q", ref, got, want)
		}
	}
}
