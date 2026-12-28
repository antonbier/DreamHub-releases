package iptvprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

const (
	xtUser = "alice"
	xtPass = "s3cr3t&pw"
)

// xtreamMock is a made-up Xtream server following the published player_api
// notes: auth in user_info, categories, live streams, the live stream path.
func xtreamMock(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path)
		mu.Unlock()
		if r.URL.Path != "/player_api.php" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("username") != xtUser || q.Get("password") != xtPass {
			fmt.Fprint(w, `{"user_info":{"auth":0}}`)
			return
		}
		switch q.Get("action") {
		case "":
			fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active"},"server_info":{"url":"x"}}`)
		case "get_live_categories":
			fmt.Fprint(w, `[{"category_id":"1","category_name":"News","parent_id":0},{"category_id":2,"category_name":"Kids","parent_id":0}]`)
		case "get_live_streams":
			fmt.Fprint(w, `[
			 {"num":1,"name":"Das Erste","stream_type":"live","stream_id":101,"stream_icon":"http://logo.example/ard.png","epg_channel_id":"ard.de","category_id":"1"},
			 {"num":2,"name":"Toon","stream_type":"live","stream_id":"102","stream_icon":"","epg_channel_id":null,"category_id":2},
			 {"num":3,"name":"Orphan","stream_type":"live","stream_id":103,"category_id":"99"},
			 {"num":4,"name":"Broken","stream_type":"live","category_id":"1"}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func newXtream(url, user, pass string) *Xtream {
	return NewXtream(&iptv.Fetcher{AllowLoopback: true}, url, user, pass)
}

func TestXtreamChannelsGroupsStreams(t *testing.T) {
	srv, _ := xtreamMock(t)
	x := newXtream(srv.URL, xtUser, xtPass)
	if x.Kind() != KindXtream {
		t.Fatal(x.Kind())
	}
	chs, err := x.Channels(context.Background())
	if err != nil || len(chs) != 3 { // "Broken" has no stream_id and is dropped
		t.Fatalf("channels: %+v %v", chs, err)
	}
	a := chs[0]
	if a.ID != "x:101" || a.Name != "Das Erste" || a.Group != "News" || a.GuideID != "ard.de" || a.Logo != "http://logo.example/ard.png" {
		t.Fatalf("first: %+v", a)
	}
	if want := srv.URL + "/live/alice/s3cr3t&pw/101.ts"; len(a.Streams) != 1 || a.Streams[0].URL != want {
		t.Fatalf("stream: %+v", a.Streams)
	}
	if chs[1].ID != "x:102" || chs[1].Group != "Kids" {
		t.Fatalf("second: %+v", chs[1])
	}
	if chs[2].Group != "" { // category the server does not list
		t.Fatalf("orphan group: %q", chs[2].Group)
	}
	gs, err := x.Groups(context.Background())
	if err != nil || len(gs) != 3 || gs[0].Name != "News" || gs[0].Count != 1 {
		t.Fatalf("groups: %+v %v", gs, err)
	}
	st, _ := x.Streams(context.Background(), a)
	if len(st) != 1 || st[0].URL != a.Streams[0].URL {
		t.Fatalf("streams: %+v", st)
	}
}

func TestXtreamCheck(t *testing.T) {
	srv, _ := xtreamMock(t)
	if err := newXtream(srv.URL, xtUser, xtPass).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := newXtream(srv.URL, xtUser, "wrong").Check(context.Background())
	if !errors.Is(err, ErrLogin) {
		t.Fatalf("bad login: %v", err)
	}
	// a server that answers 401/403 for a bad login is a status error, not a hang
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer bad.Close()
	if err := newXtream(bad.URL, xtUser, xtPass).Check(context.Background()); err == nil {
		t.Fatal("403 must fail")
	}
}

// The login never reaches Info or any error text.
func TestXtreamNeverShowsTheLogin(t *testing.T) {
	srv, _ := xtreamMock(t)
	x := newXtream(srv.URL+"/", xtUser, xtPass)
	info := x.Info()
	b, _ := json.Marshal(info)
	for _, secret := range []string{xtUser, xtPass, "password=", "username="} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("Info shows %q: %s", secret, b)
		}
	}
	if !info.WithLogin || info.Kind != KindXtream || info.DisplayURL != srv.URL {
		t.Fatalf("info: %+v", info)
	}
	// errors from a wrong login, a dead host and a blocked host
	for _, p := range []*Xtream{
		newXtream(srv.URL, xtUser, "wrong"),
		newXtream("http://127.0.0.1:1", xtUser, xtPass),
		NewXtream(iptv.NewFetcher(), srv.URL, xtUser, xtPass), // loopback blocked
	} {
		for _, err := range []error{p.Check(context.Background()), func() error { _, e := p.Channels(context.Background()); return e }()} {
			if err == nil {
				t.Fatal("expected an error")
			}
			if strings.Contains(err.Error(), xtPass) || strings.Contains(err.Error(), xtUser) {
				t.Fatalf("error shows the login: %v", err)
			}
		}
	}
}

func TestXtreamAddressRules(t *testing.T) {
	for _, bad := range []string{"", "ftp://h/", "javascript:alert(1)", "http://", "http://u:p@h:8080", "http://h/?password=x", "//h"} {
		if _, err := FromRecord(&iptv.Fetcher{}, KindXtream, mustJSON(map[string]string{"host": bad, "username": "u", "password": "p"})); err == nil {
			t.Fatalf("accepted host %q", bad)
		}
	}
	for _, bad := range []map[string]string{{"host": "http://h"}, {"host": "http://h", "username": "u"}, {"host": "http://h", "password": "p"}} {
		if _, err := FromRecord(&iptv.Fetcher{}, KindXtream, mustJSON(bad)); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	// a bare host:port is read as http
	p, err := FromRecord(&iptv.Fetcher{}, KindXtream, mustJSON(map[string]string{"host": "iptv.example:8080", "username": "u", "password": "p"}))
	if err != nil || p.Info().DisplayURL != "http://iptv.example:8080" {
		t.Fatalf("bare host: %+v %v", p, err)
	}
	// credentials with path characters stay one path segment in a stream address
	x := NewXtream(&iptv.Fetcher{}, "http://h", "a/b", "c d?")
	if got := x.streamURL("7"); got != "http://h/live/a%2Fb/c%20d%3F/7.ts" {
		t.Fatalf("stream url: %s", got)
	}
}

func TestXtreamHasNoGuideYet(t *testing.T) {
	if _, err := newXtream("http://h", "u", "p").Guide(context.Background(), Channel{}, timeZero, timeZero); !errors.Is(err, ErrNoGuide) {
		t.Fatal(err)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

var timeZero = time.Time{}

func TestXtreamGuideOnDemand(t *testing.T) {
	now := time.Now()
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = q.Get("action") + " " + q.Get("stream_id")
		fmt.Fprintf(w, `{"epg_listings":[
		 {"title":"TmV3cw==","start_timestamp":"%d","stop_timestamp":"%d"},
		 {"title":"plain title","start_timestamp":%d,"stop_timestamp":%d},
		 {"title":"old","start_timestamp":"%d","stop_timestamp":"%d"},
		 {"title":"bad","start_timestamp":"x","stop_timestamp":"y"}]}`,
			now.Add(time.Hour).Unix(), now.Add(2*time.Hour).Unix(),
			now.Unix(), now.Add(time.Hour).Unix(),
			now.Add(-90*24*time.Hour).Unix(), now.Add(-89*24*time.Hour).Unix())
	}))
	defer srv.Close()
	x := newXtream(srv.URL, xtUser, xtPass)
	got, err := x.Guide(context.Background(), Channel{ID: "x:101"}, now.Add(-time.Hour), now.Add(24*time.Hour))
	if err != nil || len(got) != 2 || got[0].Title != "plain title" || got[1].Title != "News" {
		t.Fatalf("guide: %+v %v", got, err)
	}
	if asked != "get_simple_data_table 101" {
		t.Fatalf("asked: %q", asked)
	}
	if _, err := x.Guide(context.Background(), Channel{ID: "h:abc"}, now, now); !errors.Is(err, ErrNoGuide) {
		t.Fatalf("foreign id: %v", err)
	}
	if u := x.XMLTVURL(); !strings.HasPrefix(u, srv.URL+"/xmltv.php?") || !strings.Contains(u, "username=alice") {
		t.Fatalf("xmltv: %s", u)
	}
}
