package iptvprovider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

const list = `#EXTM3U
#EXTINF:-1 tvg-id="ard.de" tvg-logo="http://logo.example/ard.png" group-title="News",Das Erste
http://stream.example/ard.m3u8
#EXTINF:-1 tvg-id="ard.de" group-title="News",Das Erste (copy)
http://stream.example/ard2.m3u8
#EXTINF:-1 group-title="Kids",Toon
http://stream.example/toon.m3u8
#EXTINF:-1,Loose
http://stream.example/loose.m3u8
`

func server(t *testing.T, body string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newPlaylist(url string) *Playlist {
	return NewPlaylist(&iptv.Fetcher{AllowLoopback: true}, url)
}

func TestPlaylistChannels(t *testing.T) {
	srv := server(t, list, 200)
	p := newPlaylist(srv.URL + "/l.m3u")
	if p.Kind() != KindPlaylist {
		t.Fatal(p.Kind())
	}
	chs, err := p.Channels(context.Background())
	if err != nil || len(chs) != 4 {
		t.Fatalf("channels: %v %v", chs, err)
	}
	if chs[0].ID != "t:ard.de" || chs[0].Name != "Das Erste" || chs[0].Group != "News" || chs[0].GuideID != "ard.de" ||
		chs[0].Logo != "http://logo.example/ard.png" || len(chs[0].Streams) != 1 {
		t.Fatalf("first: %+v", chs[0])
	}
	ids := map[string]bool{}
	for _, c := range chs {
		if c.ID == "" || ids[c.ID] {
			t.Fatalf("identity missing or twice: %+v", chs)
		}
		ids[c.ID] = true
	}
	// stable: the same list read again gives the same identities
	again, _ := p.Channels(context.Background())
	for i := range chs {
		if chs[i].ID != again[i].ID {
			t.Fatalf("not stable: %s vs %s", chs[i].ID, again[i].ID)
		}
	}
	// a position in the list is not part of the identity: drop the first
	// channel and the others keep theirs
	srv2 := server(t, strings.Replace(list, "#EXTINF:-1 group-title=\"Kids\",Toon\nhttp://stream.example/toon.m3u8\n", "", 1), 200)
	shorter, _ := newPlaylist(srv2.URL + "/l.m3u").Channels(context.Background())
	if len(shorter) != 3 || shorter[2].ID != chs[3].ID {
		t.Fatalf("shorter: %+v", shorter)
	}
}

func TestPlaylistGroups(t *testing.T) {
	srv := server(t, list, 200)
	g, err := newPlaylist(srv.URL).Groups(context.Background())
	if err != nil || len(g) != 3 {
		t.Fatalf("groups: %v %v", g, err)
	}
	if g[0].Name != "News" || g[0].Count != 2 || g[1].Name != "Kids" || g[2].Name != "" {
		t.Fatalf("groups: %+v", g)
	}
}

func TestPlaylistStreamsAndGuide(t *testing.T) {
	srv := server(t, list, 200)
	p := newPlaylist(srv.URL)
	chs, _ := p.Channels(context.Background())
	st, err := p.Streams(context.Background(), chs[0])
	if err != nil || len(st) != 1 || st[0].URL != "http://stream.example/ard.m3u8" || st[0].Resolve {
		t.Fatalf("streams: %+v %v", st, err)
	}
	if _, err := p.Guide(context.Background(), chs[0], time.Now(), time.Now()); !errors.Is(err, ErrNoGuide) {
		t.Fatalf("guide: %v", err)
	}
}

func TestPlaylistCheck(t *testing.T) {
	if err := newPlaylist(server(t, list, 200).URL).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := newPlaylist(server(t, "", 404).URL).Check(context.Background()); err == nil {
		t.Fatal("a 404 must not pass")
	}
	if err := newPlaylist(server(t, "<html>no</html>", 200).URL).Check(context.Background()); err == nil {
		t.Fatal("html must not pass")
	}
}

// The address may hold a login: it must be in no error text and not in what
// Info returns.
func TestPlaylistNeverShowsTheLogin(t *testing.T) {
	srv := server(t, "", 500)
	raw := strings.Replace(srv.URL, "http://", "http://user:s3cret@", 1) + "/get.php?username=user&password=s3cret"
	p := NewPlaylist(&iptv.Fetcher{AllowLoopback: true}, raw)
	for name, err := range map[string]error{
		"check": p.Check(context.Background()),
		"channels": func() error {
			_, err := p.Channels(context.Background())
			return err
		}(),
	} {
		if err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	info := p.Info()
	if strings.Contains(info.DisplayURL, "s3cret") || strings.Contains(info.DisplayURL, "password") || !info.WithLogin {
		t.Fatalf("info: %+v", info)
	}
}

func TestPlaylistRefusesInnerAddresses(t *testing.T) {
	p := NewPlaylist(iptv.NewFetcher(), "http://127.0.0.1:1/l.m3u")
	if err := p.Check(context.Background()); err == nil {
		t.Fatal("loopback must be refused")
	}
}

func TestFromRecord(t *testing.T) {
	f := &iptv.Fetcher{AllowLoopback: true}
	p, err := FromRecord(f, KindPlaylist, `{"url":"http://tv.example/l.m3u"}`)
	if err != nil || p.Kind() != KindPlaylist {
		t.Fatalf("%v %v", p, err)
	}
	if _, err := FromRecord(f, "stalker", `{}`); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("unknown kind: %v", err)
	}
	if _, err := FromRecord(f, KindPlaylist, `not json`); err == nil {
		t.Fatal("bad config must fail")
	}
	if _, err := FromRecord(f, KindPlaylist, `{}`); err == nil {
		t.Fatal("a playlist without an address must fail")
	}
}

func TestFileProvider(t *testing.T) {
	body := []byte("#EXTM3U\n#EXTINF:-1 tvg-id=\"a\" group-title=\"News\",Alpha\nhttp://s.example/a.ts\n")
	p, err := FromRecord(&iptv.Fetcher{}, KindFile, FileConfig(body))
	if err != nil || p.Kind() != KindFile {
		t.Fatalf("%v %v", p, err)
	}
	if info := p.Info(); info.DisplayURL != "" || info.WithLogin {
		t.Fatalf("info: %+v", info)
	}
	chs, err := p.Channels(context.Background())
	if err != nil || len(chs) != 1 || chs[0].Name != "Alpha" || chs[0].Group != "News" {
		t.Fatalf("%+v %v", chs, err)
	}
	if err := p.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := FromRecord(&iptv.Fetcher{}, KindFile, `{}`); err == nil {
		t.Fatal("a file source without a list must fail")
	}
	if err := NewFile([]byte("<html>")).Check(context.Background()); err == nil {
		t.Fatal("a page is no list")
	}
}
