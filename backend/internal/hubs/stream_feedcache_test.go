package hubs

import (
	"errors"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func TestFeedBaseURL(t *testing.T) {
	rb := reqBase{Scheme: "http", Host: "192.168.1.5:8765"}
	for _, c := range []struct {
		f    store.Feed
		want string
	}{
		{store.Feed{AddressMode: "auto"}, "http://192.168.1.5:8765"},
		{store.Feed{AddressMode: "lan", Address: "192.168.1.9"}, "http://192.168.1.9:8765"},
		{store.Feed{AddressMode: "lan", Address: "192.168.1.9:80"}, "http://192.168.1.9:80"},
		{store.Feed{AddressMode: "own", Address: "tv.example.org"}, "http://tv.example.org"},
		{store.Feed{AddressMode: "own", Address: "https://tv.example.org:8443"}, "https://tv.example.org:8443"},
	} {
		if got := baseURL(c.f, rb); got != c.want {
			t.Errorf("%+v: %s, want %s", c.f, got, c.want)
		}
	}
}

func TestFeedStreamURL(t *testing.T) {
	rb := reqBase{Host: "192.168.1.5:8765"}
	const ref = "1:0:19:283D:3FB:1:C00000:0:0:0:"
	for _, c := range []struct {
		snap, override string
		f              store.Feed
		want           string
	}{
		{"10.0.0.2", "", store.Feed{}, "http://10.0.0.2:8001/" + ref},
		{"", "", store.Feed{AddressMode: "auto"}, "http://192.168.1.5:8001/" + ref}, // the box DreamHub runs on
		{"", "", store.Feed{AddressMode: "lan", Address: "192.168.1.9"}, "http://192.168.1.9:8001/" + ref},
		{"10.0.0.2", "dreambox.local", store.Feed{}, "http://dreambox.local:8001/" + ref},
		{"10.0.0.2", "box:9000", store.Feed{}, "http://box:9000/" + ref},
	} {
		if got := streamURL(c.snap, c.override, c.f, rb, ref); got != c.want {
			t.Errorf("%+v: %s, want %s", c, got, c.want)
		}
	}
}

// A box known by a name is resolved to an IP; the box DreamHub runs on and a
// loopback address use the host the request came to.
func TestFeedStreamHost(t *testing.T) {
	c := &FeedCache{Lookup: func(h string) ([]string, error) {
		if h == "gone.local" {
			return nil, errors.New("no such host")
		}
		return []string{"fe80::1", "192.168.1.55"}, nil
	}}
	for _, tc := range []struct {
		e    boxes.Entry
		want string
	}{
		{boxes.Entry{Box: store.Box{URL: "http://dreambox.local"}}, "192.168.1.55"},
		{boxes.Entry{Box: store.Box{URL: "http://192.168.1.7:80"}}, "192.168.1.7"},
		{boxes.Entry{Box: store.Box{URL: "http://127.0.0.1"}}, ""},
		{boxes.Entry{Box: store.Box{URL: "http://localhost:8080"}}, ""},
		{boxes.Entry{Box: store.Box{URL: "http://192.168.1.7"}, Local: true}, ""},
		{boxes.Entry{Box: store.Box{URL: "http://gone.local"}}, "gone.local"},
	} {
		if got := c.streamHost(tc.e); got != tc.want {
			t.Errorf("%s (local %v): %q, want %q", tc.e.URL, tc.e.Local, got, tc.want)
		}
	}
}

// In the container the first box is local too, yet its streams are on the
// box's own address: a feed written with the container's address would send
// a player to a port nobody listens on (found with Plex on an Unraid host).
func TestStreamHostInTheContainerIsTheBox(t *testing.T) {
	c := &FeedCache{Container: true}
	e := boxes.Entry{Box: store.Box{URL: "http://192.168.1.7"}, Local: true}
	if got := c.streamHost(e); got != "192.168.1.7" {
		t.Errorf("container, local box: %q, want the box's address", got)
	}
	e.URL = "http://127.0.0.1"
	if got := c.streamHost(e); got != "" {
		t.Errorf("container, loopback address: %q, want empty", got)
	}
}

func TestEtagMatches(t *testing.T) {
	for in, want := range map[string]bool{`"a"`: true, `W/"a"`: true, `"b", "a"`: true, `*`: true, `"b"`: false, ``: false} {
		if etagMatches(in, `"a"`) != want {
			t.Errorf("%q", in)
		}
	}
}

// A Plex-style server tunes an HDHomeRun by "auto/v<number>", not by the
// address in the lineup; both must reach the same channel.
func TestTunerChannelStream(t *testing.T) {
	built := &builtFeed{xtream: &xtreamIndex{streams: []xtreamStream{
		{id: 1, ch: feeds.Channel{ID: "main_a", Number: 9}},
		{id: 2, ch: feeds.Channel{ID: "main_r", Number: 10, Radio: true}},
	}}}
	for _, tc := range []struct {
		file, want string
		ok         bool
	}{
		{"auto/v9", "main_a.ts", true},
		{"tuner0/v9", "main_a.ts", true},
		{"auto/v10", "", false}, // radio is not on the tuner
		{"auto/v99", "", false},
		{"auto/v", "", false},
		{"auto/x9", "", false},
		{"other/v9", "", false},
		{"lineup.json", "", false},
	} {
		got, ok := tunerChannelStream(built, tc.file)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: %q %v, want %q %v", tc.file, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := tunerChannelStream(nil, "auto/v9"); ok {
		t.Error("a feed not built yet has no channel")
	}
}
