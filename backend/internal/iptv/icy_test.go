package iptv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseStreamTitle(t *testing.T) {
	cases := map[string]string{
		"StreamTitle='Duo - Lied';StreamUrl='';\x00\x00": "Duo - Lied",
		"StreamTitle='Rock 'n' Roll';":                   "Rock 'n' Roll",
		"StreamTitle='';":                                "",
		"nothing here":                                   "",
		"StreamTitle='  spaced  ';":                      "spaced",
	}
	for in, want := range cases {
		if got := ParseStreamTitle(in); got != want {
			t.Errorf("ParseStreamTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStreamTitle(t *testing.T) {
	const every = 16
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Icy-MetaData") != "1" {
			t.Error("no Icy-MetaData header")
		}
		if strings.HasSuffix(r.URL.Path, "/plain") {
			w.Write([]byte("audio"))
			return
		}
		w.Header().Set("icy-metaint", "16")
		body := "StreamTitle='Song A';"
		block := append([]byte(body), make([]byte, 32-len(body))...)
		w.Write(make([]byte, every))
		w.Write([]byte{2})
		w.Write(block)
		w.Write(make([]byte, every))
	}))
	defer srv.Close()
	f := &Fetcher{AllowLoopback: true}
	got, err := f.StreamTitle(context.Background(), srv.URL+"/radio")
	if err != nil || got != "Song A" {
		t.Fatalf("title %q, err %v", got, err)
	}
	if got, err := f.StreamTitle(context.Background(), srv.URL+"/plain"); err != nil || got != "" {
		t.Errorf("a stream without metadata: %q, %v", got, err)
	}
	if _, err := (&Fetcher{}).StreamTitle(context.Background(), srv.URL+"/radio"); err == nil {
		t.Error("loopback must be refused by the host rules")
	}
	if _, err := f.StreamTitle(context.Background(), "rtsp://x/y"); err == nil {
		t.Error("only http(s)")
	}
}

func TestParseChannelNumber(t *testing.T) {
	pl, _ := Parse(strings.NewReader("#EXTM3U\n#EXTINF:-1 tvg-chno=\"7\" group-title=\"A\",Seven\nhttp://x/1\n#EXTINF:-1 tvg-chno=\"x\",Nope\nhttp://x/2\n#EXTINF:-1,None\nhttp://x/3\n"))
	got := []int{}
	for _, e := range pl.Entries {
		got = append(got, e.Chno)
	}
	if len(got) != 3 || got[0] != 7 || got[1] != 0 || got[2] != 0 {
		t.Errorf("channel numbers: %v", got)
	}
}
