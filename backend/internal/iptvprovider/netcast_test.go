package iptvprovider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/netcast"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

func TestNetcastPlaylistSource(t *testing.T) {
	m := mock.New()
	n := NewNetcast(m, nil, netcast.Source{ID: "kodi", Name: "Kodi IPTV", MediaType: "playlist_live", Fetch: "https://iptv.example/kodi/playlist.m3u"})
	if n.Kind() != KindNetcast || n.ID() != "kodi" || n.Name() != "Kodi IPTV" {
		t.Fatalf("identity: %s %s %s", n.Kind(), n.ID(), n.Name())
	}
	ctx := context.Background()
	if err := n.Check(ctx); err != nil {
		t.Fatal(err)
	}
	chs, err := n.Channels(ctx)
	if err != nil || len(chs) != 2 {
		t.Fatalf("channels: %v %v", chs, err)
	}
	// a tvg-id is the channel's identity; one without is a hash, not a position
	if chs[0].ID != "t:one.de" || chs[0].Group != "News" || chs[0].GuideID != "one.de" || !strings.HasPrefix(chs[1].ID, "h:") {
		t.Fatalf("ids: %+v", chs)
	}
	// an https address is the plugin's own kind of entry, an http one stays plain
	if s := chs[1].Streams[0]; s.Via != "kodi" || s.ViaURL != "tv.example/live/toon.m3u8" || s.URL != "https://tv.example/live/toon.m3u8" {
		t.Fatalf("https stream: %+v", s)
	}
	if s := chs[0].Streams[0]; s.Via != "" || s.URL != "http://tv.example:8080/live/one.m3u8" {
		t.Fatalf("http stream: %+v", s)
	}
	gs, _ := n.Groups(ctx)
	if len(gs) != 2 || gs[0].Name != "News" || gs[0].Count != 1 {
		t.Fatalf("groups: %+v", gs)
	}
	got, err := n.Streams(ctx, chs[0])
	if err != nil || len(got) != 1 {
		t.Fatalf("streams: %v %v", got, err)
	}
	if _, err := n.Guide(ctx, chs[0], time.Time{}, time.Time{}); !errors.Is(err, ErrNoGuide) {
		t.Fatalf("guide: %v", err)
	}
}

func TestNetcastApiSources(t *testing.T) {
	m := mock.New()
	ctx := context.Background()
	sam := NewNetcast(m, nil, netcast.Source{ID: NetcastSamsungID, Name: "Samsung TV Plus", MediaType: "api"})
	chs, err := sam.Channels(ctx)
	if err != nil || len(chs) != 3 { // the three the plugin leaves out are not there
		t.Fatalf("samsung: %d %v", len(chs), err)
	}
	for _, c := range chs {
		if strings.Contains(c.Name, "Sony One") || c.Streams[0].Via != NetcastSamsungID {
			t.Fatalf("samsung channel: %+v", c)
		}
	}
	pluto := NewNetcast(m, nil, netcast.Source{ID: NetcastPlutoID, Name: "Pluto TV", MediaType: "api", HasLogin: true})
	chs, err = pluto.Channels(ctx)
	if err != nil || len(chs) != 2 || chs[0].Group != "Pluto TV" {
		t.Fatalf("pluto: %v %v", chs, err)
	}
	if info := pluto.Info(); !info.WithLogin || info.Kind != KindNetcast {
		t.Fatalf("info: %+v", info)
	}
}

func TestNetcastSourceWithoutAChannelList(t *testing.T) {
	m := mock.New()
	// the others' films and series have no channel list DreamHub can use
	n := NewNetcast(m, nil, netcast.Source{ID: "filmsapi", Name: "Films", MediaType: "api"})
	if _, err := n.Channels(context.Background()); !errors.Is(err, ErrNetcastUnsupported) {
		t.Fatalf("api source: %v", err)
	}
	// a hostile id never becomes a path
	n = NewNetcast(m, nil, netcast.Source{ID: "../../etc/passwd", MediaType: "playlist"})
	if _, err := n.Channels(context.Background()); err == nil {
		t.Fatal("a source id with a path was read")
	}
}

// A playlist source the plugin has not downloaded yet is loaded from the
// address in its own file; with a login (no Fetch) it is not, and the error
// never holds an address.
func TestNetcastFetchesWhatThePluginHasNotCached(t *testing.T) {
	m := mock.New()
	srv := server(t, list, 200)
	f := &iptv.Fetcher{AllowLoopback: true}
	n := NewNetcast(m, f, netcast.Source{ID: "fresh", Name: "Fresh", MediaType: "playlist_live", Fetch: srv.URL + "/l.m3u"})
	chs, err := n.Channels(context.Background())
	if err != nil || len(chs) != 4 {
		t.Fatalf("fetched: %d %v", len(chs), err)
	}
	if got := n.Info().DisplayURL; strings.Contains(got, "?") || !strings.HasPrefix(got, "http://127.0.0.1") {
		t.Fatalf("display: %q", got)
	}

	// the source has a login in its file: Fetch is empty, nothing is loaded
	login := NewNetcast(m, f, netcast.Source{ID: "paid", Name: "Paid", MediaType: "playlist_live", HasLogin: true})
	_, err = login.Channels(context.Background())
	if !errors.Is(err, webcontrol.ErrNotFound) {
		t.Fatalf("login source: %v", err)
	}
	// a fetcher that refuses (loopback not allowed) says so without the address
	refused := NewNetcast(m, &iptv.Fetcher{}, netcast.Source{ID: "fresh", MediaType: "playlist", Fetch: "http://u:secret@127.0.0.1:9/l.m3u"})
	if _, err := refused.Channels(context.Background()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("refused: %v", err)
	}
}

func TestNetcastVavooList(t *testing.T) {
	m := mock.New()
	m.WriteBoxFile(context.Background(), "/data/Netcast/server/vavoo.livetv.json", []byte(`{"Germany":{"Das Erste":{"logo":"https://l.example/a.png","tvgid":"ard.de","streams":[
		{"url":"https://vavoo.to/play/1","type":"HLS-Vavoo","name":"Das Erste RAW"},{"url":"https://vavoo.to/play/2","type":"HLS-Vavoo","name":"Das Erste"}]}}}`))
	n := NewNetcast(m, nil, netcast.Source{ID: NetcastVavooID, Name: "Vavoo", MediaType: "api"})
	chs, err := n.Channels(context.Background())
	if err != nil || len(chs) != 1 || len(chs[0].Streams) != 2 {
		t.Fatalf("vavoo: %+v %v", chs, err)
	}
	// the plain stream first, the RAW one last; both through the plugin's proxy
	if !strings.HasPrefix(chs[0].Streams[0].URL, NetcastVavooProxy) || chs[0].Streams[0].Name != "Das Erste" || chs[0].Streams[1].Name != "Das Erste RAW" {
		t.Fatalf("streams: %+v", chs[0].Streams)
	}
}
