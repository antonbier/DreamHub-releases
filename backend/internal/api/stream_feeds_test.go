package api_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	wcmock "github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const webcontrolRadioAll = webcontrol.RadioAll

type feedJSON struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	AddressMode string `json:"addressMode"`
	Address     string `json:"address"`
	GuideDays   int    `json:"guideDays"`
	MaxStreams  int    `json:"maxStreams"`
	Enrich      bool   `json:"enrich"`
	StreamVia   string `json:"streamVia"`
	Radio       bool   `json:"radio"`
	Wake        bool   `json:"wake"`
	Boxes       []struct {
		Box           string   `json:"box"`
		Bouquets      []string `json:"bouquets"`
		StreamAddress string   `json:"streamAddress"`
	} `json:"boxes"`
}

func (e *env) newFeed(t *testing.T, body string) feedJSON {
	t.Helper()
	var f feedJSON
	e.json(t, "POST", "/api/v1/stream/feeds", body, nil, http.StatusCreated, &f)
	return f
}

func TestFeeds_CreateListChangeDelete(t *testing.T) {
	e := newEnv(t)
	f := e.newFeed(t, `{"name":"Shield living room","boxes":[{"box":"main"}]}`)
	if f.ID == 0 || len(f.Key) != 22 || f.AddressMode != "auto" || f.GuideDays != 3 || len(f.Boxes) != 1 || f.Boxes[0].Bouquets == nil {
		t.Fatalf("created: %+v", f)
	}
	other := e.newFeed(t, `{"name":"Second","boxes":[{"box":"main","bouquets":["1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"x\" ORDER BY bouquet"]}],"guideDays":7,"maxStreams":2,"enrich":true}`)
	if other.Key == f.Key {
		t.Fatal("two feeds share a key")
	}

	var list struct {
		Feeds []feedJSON `json:"feeds"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds", "", nil, 200, &list)
	if len(list.Feeds) != 2 || list.Feeds[0].ID != f.ID {
		t.Fatalf("list: %+v", list.Feeds)
	}

	var changed feedJSON
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"name":"Bedroom","addressMode":"own","address":"https://tv.example.org:8443","guideDays":1}`, nil, 200, &changed)
	if changed.Name != "Bedroom" || changed.Address != "https://tv.example.org:8443" || changed.GuideDays != 1 || changed.Key != f.Key || len(changed.Boxes) != 1 {
		t.Fatalf("changed: %+v", changed)
	}

	e.json(t, "DELETE", "/api/v1/stream/feeds/"+itoa(f.ID), "", nil, http.StatusNoContent, nil)
	e.json(t, "DELETE", "/api/v1/stream/feeds/"+itoa(f.ID), "", nil, http.StatusNotFound, nil)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"name":"x"}`, nil, http.StatusNotFound, nil)
}

func TestFeeds_InputIsChecked(t *testing.T) {
	e := newEnv(t)
	const box = `"boxes":[{"box":"main"}]`
	for name, body := range map[string]string{
		"no name":             `{` + box + `}`,
		"blank name":          `{"name":"  ",` + box + `}`,
		"long name":           `{"name":"` + strings.Repeat("a", 81) + `",` + box + `}`,
		"no boxes":            `{"name":"x"}`,
		"empty boxes":         `{"name":"x","boxes":[]}`,
		"unknown box":         `{"name":"x","boxes":[{"box":"nope"}]}`,
		"box twice":           `{"name":"x","boxes":[{"box":"main"},{"box":"main"}]}`,
		"unknown field":       `{"name":"x",` + box + `,"key":"mine"}`,
		"unknown box field":   `{"name":"x","boxes":[{"box":"main","url":"x"}]}`,
		"days":                `{"name":"x",` + box + `,"guideDays":2}`,
		"streams":             `{"name":"x",` + box + `,"maxStreams":99}`,
		"mode":                `{"name":"x",` + box + `,"addressMode":"cloud"}`,
		"auto with address":   `{"name":"x",` + box + `,"address":"1.2.3.4"}`,
		"lan without address": `{"name":"x",` + box + `,"addressMode":"lan"}`,
		"lan with a name":     `{"name":"x",` + box + `,"addressMode":"lan","address":"box.local"}`,
		"own with a path":     `{"name":"x",` + box + `,"addressMode":"own","address":"tv.example.org/feeds"}`,
		"own with a login":    `{"name":"x",` + box + `,"addressMode":"own","address":"me@tv.example.org"}`,
		"own with a bad port": `{"name":"x",` + box + `,"addressMode":"own","address":"tv.example.org:99999"}`,
		"own with a scheme":   `{"name":"x",` + box + `,"addressMode":"own","address":"ftp://tv.example.org"}`,
		"stream address path": `{"name":"x","boxes":[{"box":"main","streamAddress":"a/b"}]}`,
		"bouquet line break":  `{"name":"x","boxes":[{"box":"main","bouquets":["a\nb"]}]}`,
		"not json":            `nope`,
	} {
		resp, b := e.do(t, "POST", "/api/v1/stream/feeds", body, nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
	// What is allowed.
	for name, body := range map[string]string{
		"lan address": `{"name":"x",` + box + `,"addressMode":"lan","address":"192.168.1.20:8765"}`,
		"own name":    `{"name":"x",` + box + `,"addressMode":"own","address":"dreamhub.home.arpa"}`,
		"stream host": `{"name":"x","boxes":[{"box":"main","streamAddress":"dreambox.local"}]}`,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/stream/feeds", body, nil); resp.StatusCode != http.StatusCreated {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
	// A change that would leave the feed invalid is refused as a whole.
	f := e.newFeed(t, `{"name":"ok",`+box+`}`)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"boxes":[{"box":"nope"}]}`, nil, http.StatusBadRequest, nil)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"addressMode":"lan"}`, nil, http.StatusBadRequest, nil)
}

func TestFeeds_AdminOnlyAndNeedsTheCSRFHeader(t *testing.T) {
	e := newEnv(t)
	f := e.newFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	_, viewer, _ := e.household(t)
	// A feed's key is its credential: a viewer neither lists nor changes feeds.
	for _, c := range [][2]string{
		{"GET", "/api/v1/stream/feeds"},
		{"POST", "/api/v1/stream/feeds"},
		{"PATCH", "/api/v1/stream/feeds/" + itoa(f.ID)},
		{"DELETE", "/api/v1/stream/feeds/" + itoa(f.ID)},
	} {
		if resp, _ := e.do(t, c[0], c[1], `{"name":"y"}`, withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
			t.Errorf("viewer %s %s: %d", c[0], c[1], resp.StatusCode)
		}
	}
}

func TestFeeds_CSRFHeaderIsRequiredToChange(t *testing.T) {
	e := newEnv(t)
	resp, _ := e.do(t, "POST", "/api/v1/stream/feeds", `{"name":"x","boxes":[{"box":"main"}]}`, func(r *http.Request) { r.Header.Del("X-DreamHub-Request") })
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without the CSRF header: %d", resp.StatusCode)
	}
}

// The door says nothing about why it is closed: a key that was never made, a
// key that was revoked, a malformed key and a file that does not exist
// answer alike.
func TestFeedDoor_SaysNothingAboutWhy(t *testing.T) {
	e := newEnv(t)
	live := e.newFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	gone := e.newFeed(t, `{"name":"y","boxes":[{"box":"main"}]}`)
	e.json(t, "DELETE", "/api/v1/stream/feeds/"+itoa(gone.ID), "", nil, http.StatusNoContent, nil)

	normalize := func(b []byte) string { // the request id differs per request
		s := string(b)
		i := strings.Index(s, `"requestId"`)
		if i < 0 {
			return s
		}
		return s[:i]
	}
	var want string
	for _, path := range []string{
		"/feeds/AAAAAAAAAAAAAAAAAAAAAA/playlist.m3u", // well-formed, never made
		"/feeds/" + gone.Key + "/playlist.m3u",       // revoked
		"/feeds/short/playlist.m3u",                  // not a key
		"/feeds/" + live.Key + "/nothing.txt",        // a key, no such file
		"/feeds/" + live.Key,                         // a key, no file
		"/feeds/" + live.Key + "/",
		"/feeds/",
	} {
		resp, b := e.do(t, "GET", path, "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d %s", path, resp.StatusCode, b)
			continue
		}
		if want == "" {
			want = normalize(b)
		} else if got := normalize(b); got != want {
			t.Errorf("%s answers differently:\n%s\nvs\n%s", path, got, want)
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, resp.Header.Get("Cache-Control"))
		}
	}
}

// Until a feed has been built from the cache, a known key is told to come back.
func TestFeedDoor_KnownKeyIsPreparing(t *testing.T) {
	e := newEnv(t)
	e.app.FeedCache.Pause = -1
	f := e.newFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	// A profile PIN is set: the door does not ask for a profile, a player has none.
	e.household(t)
	// Hold the background refresh back: the cache is empty until it has run.
	e.app.FeedCache.Forget(f.ID)
	for _, file := range []string{"playlist.m3u", "epg.xml", "epg.xml.gz"} {
		resp, b := e.do(t, "GET", "/feeds/"+f.Key+"/"+file, "", nil)
		if resp.StatusCode == http.StatusOK {
			continue // the background refresh was quicker; covered by the tests below
		}
		if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
			t.Errorf("%s: %d %s", file, resp.StatusCode, b)
		}
		if strings.Contains(string(b), f.Key) {
			t.Errorf("%s: the answer repeats the key: %s", file, b)
		}
	}
	// Only GET and HEAD read a feed.
	if resp, _ := e.do(t, "POST", "/feeds/"+f.Key+"/playlist.m3u", `{}`, nil); resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusServiceUnavailable {
		t.Errorf("POST was served: %d", resp.StatusCode)
	}
}

func (e *env) builtFeed(t *testing.T, body string) feedJSON {
	t.Helper()
	e.app.FeedCache.Pause = -1
	f := e.newFeed(t, body)
	e.app.FeedCache.Refresh(context.Background())
	return f
}

func TestFeedDoor_ServesPlaylistAndGuideFromTheCache(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"Shield","boxes":[{"box":"main"}]}`)

	resp, b := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if resp.StatusCode != 200 || !strings.HasPrefix(string(b), "#EXTM3U") {
		t.Fatalf("playlist: %d %s", resp.StatusCode, b)
	}
	m3u := string(b)
	if !strings.Contains(resp.Header.Get("Content-Type"), "audio/x-mpegurl") || resp.Header.Get("ETag") == "" {
		t.Errorf("headers: %v", resp.Header)
	}
	if strings.Count(m3u, "#EXTINF") == 0 || !strings.Contains(m3u, ":8001/1:0:") || !strings.Contains(m3u, "/feeds/"+f.Key+"/epg.xml.gz") {
		t.Errorf("playlist content:\n%s", m3u)
	}
	if strings.Contains(m3u, "4097:") {
		t.Errorf("an internet entry is in the playlist")
	}

	resp, b = e.do(t, "GET", "/feeds/"+f.Key+"/epg.xml", "", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "<programme ") || !strings.Contains(string(b), "+0000") {
		t.Fatalf("guide: %d %.300s", resp.StatusCode, b)
	}
	gzResp, gz := e.do(t, "GET", "/feeds/"+f.Key+"/epg.xml.gz", "", nil)
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil || gzResp.StatusCode != 200 {
		t.Fatalf("gz: %d %v", gzResp.StatusCode, err)
	}
	plain, _ := io.ReadAll(zr)
	if string(plain) != string(b) {
		t.Error("epg.xml.gz is not epg.xml compressed")
	}

	// A refresh costs a header: If-None-Match gets a 304 without a body.
	etag := resp.Header.Get("ETag")
	resp, b = e.do(t, "GET", "/feeds/"+f.Key+"/epg.xml", "", func(r *http.Request) { r.Header.Set("If-None-Match", etag) })
	if resp.StatusCode != http.StatusNotModified || len(b) != 0 {
		t.Errorf("conditional: %d %d bytes", resp.StatusCode, len(b))
	}
	// HEAD answers the headers only.
	if resp, b = e.do(t, "HEAD", "/feeds/"+f.Key+"/playlist.m3u", "", nil); resp.StatusCode != 200 || len(b) != 0 {
		t.Errorf("HEAD: %d %d bytes", resp.StatusCode, len(b))
	}

	// The read is recorded with the player's name.
	e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", func(r *http.Request) { r.Header.Set("User-Agent", "TiviMate/5") })
	var list struct {
		Feeds []struct {
			LastFetch struct {
				Playlist struct{ Agent string } `json:"playlist"`
				EPG      struct{ Agent string } `json:"epg"`
			} `json:"lastFetch"`
		} `json:"feeds"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds", "", nil, 200, &list)
	if got := list.Feeds[0].LastFetch.Playlist.Agent; got != "TiviMate/5" {
		t.Errorf("playlist agent %q", got)
	}
}

// The files follow the feed: a changed choice shows at the next request, a
// bouquet choice holds only that bouquet.
func TestFeedDoor_FollowsTheFeed(t *testing.T) {
	e := newEnv(t)
	var all struct {
		Bouquets []struct {
			ServiceReference string `json:"serviceReference"`
		} `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/stream/bouquets", "", nil, 200, &all)
	if len(all.Bouquets) == 0 {
		t.Skip("no bouquets in the mock")
	}
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	_, full := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	ref, _ := json.Marshal(all.Bouquets[0].ServiceReference)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"boxes":[{"box":"main","bouquets":[`+string(ref)+`]}]}`, nil, 200, nil)
	e.app.FeedCache.Refresh(context.Background())
	_, one := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if len(one) == 0 || len(one) > len(full) {
		t.Errorf("one bouquet: %d bytes, all: %d", len(one), len(full))
	}
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"name":"Renamed"}`, nil, 200, nil)
	_, again := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if string(again) != string(one) {
		t.Error("a rename changed the playlist")
	}
}

// A request never calls the box: a box that has gone dark still answers
// from its last good copy.
func TestFeedDoor_NeverCallsTheBoxOnARequest(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	_, before := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	e.wc.SetChaos(&wcmock.Chaos{FailRate: 1})
	e.app.FeedCache.Refresh(context.Background()) // fails; the copy stays
	resp, after := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if resp.StatusCode != 200 || string(after) != string(before) {
		t.Errorf("after the box went dark: %d, same=%v", resp.StatusCode, string(after) == string(before))
	}
}

// A feed's picon route serves only channels of that feed and says nothing
// else (no file names, no paths).
func TestFeedDoor_PiconsStayInsideTheFeed(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	for _, p := range []string{"picon/nope.png", "picon/..%2F..%2Fetc%2Fpasswd", "picon/", "picon/x"} {
		resp, _ := e.do(t, "GET", "/feeds/"+f.Key+"/"+p, "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

func TestFeedDoor_HostCheckStillApplies(t *testing.T) {
	e := newEnv(t)
	f := e.newFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	resp, _ := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", func(r *http.Request) { r.Host = "evil.example.com" })
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("a foreign Host header: %d", resp.StatusCode)
	}
}

func TestFeedStatus_PreviewComesFromTheCache(t *testing.T) {
	e := newEnv(t)
	f := e.newFeed(t, `{"name":"Shield","boxes":[{"box":"main","bouquets":["1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"gone\" ORDER BY bouquet"]}]}`)
	var st struct {
		Ready    bool `json:"ready"`
		Channels int  `json:"channels"`
		Boxes    []struct {
			Box     string   `json:"box"`
			Ready   bool     `json:"ready"`
			Missing []string `json:"missing"`
		} `json:"boxes"`
	}
	e.app.FeedCache.Forget(f.ID)
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, 200, &st)
	if len(st.Boxes) != 1 || st.Boxes[0].Box != "main" {
		t.Fatalf("boxes: %+v", st.Boxes)
	}
	e.app.FeedCache.Pause = -1
	e.app.FeedCache.Refresh(context.Background())
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, 200, &st)
	if !st.Boxes[0].Ready || len(st.Boxes[0].Missing) != 1 {
		t.Errorf("a bouquet the box does not have must be reported: %+v", st.Boxes[0])
	}
	e.json(t, "GET", "/api/v1/stream/feeds/99999/status", "", nil, http.StatusNotFound, nil)
}

func TestFeedEnrichment(t *testing.T) {
	e := newEnv(t)
	e.app.FeedCache.Pause = -1
	plain := e.newFeed(t, `{"name":"Plain","boxes":[{"box":"main"}]}`)
	rich := e.newFeed(t, `{"name":"Rich","boxes":[{"box":"main"}],"enrich":true}`)
	e.app.FeedCache.Refresh(context.Background())

	epg := func(f feedJSON) string {
		resp, b := e.do(t, "GET", "/feeds/"+f.Key+"/epg.xml", "", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("guide: %d", resp.StatusCode)
		}
		return string(b)
	}
	// Without a TMDB key nothing is fetched: no poster, no genre.
	if g := epg(rich); strings.Contains(g, "<icon src=\"http://") && strings.Contains(g, "/art/") {
		t.Errorf("a poster without a key")
	}

	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1","tmdb.enrich":true}}`, nil)
	e.app.FeedCache.Refresh(context.Background())
	g := epg(rich)
	if !strings.Contains(g, "/feeds/"+rich.Key+"/art/") || !strings.Contains(g, "<category>") {
		t.Fatalf("an enriched guide has a poster and a genre:\n%.1500s", g)
	}
	if p := epg(plain); strings.Contains(p, "/art/") || strings.Contains(p, "<category>") {
		t.Errorf("a feed without the switch is enriched")
	}

	// The poster is served from the cache, for this feed only.
	i := strings.Index(g, "/feeds/"+rich.Key+"/art/")
	art := g[i : i+strings.Index(g[i:], `"`)]
	resp, b := e.do(t, "GET", art, "", nil)
	if resp.StatusCode != 200 || http.DetectContentType(b) != "image/png" {
		t.Errorf("poster: %d", resp.StatusCode)
	}
	other := strings.Replace(art, rich.Key, plain.Key, 1)
	if resp, _ := e.do(t, "GET", other, "", nil); resp.StatusCode != 404 {
		t.Errorf("another feed's poster: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/feeds/"+rich.Key+"/art/..%2Fx.png", "", nil); resp.StatusCode != 404 {
		t.Errorf("a path: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/feeds/"+rich.Key+"/art/not-in-the-guide.png", "", nil); resp.StatusCode != 404 {
		t.Errorf("a poster the guide does not name: %d", resp.StatusCode)
	}

	// The next refresh stays inside the day's budget: no title is searched twice.
	n := e.tmdb.Searches.Load()
	e.app.FeedCache.Refresh(context.Background())
	if m := e.tmdb.Searches.Load(); m != n {
		t.Errorf("searches grew from %d to %d on a second refresh", n, m)
	}
}

// noRedirect is a player that does not follow a redirect, so the test sees it.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (e *env) getNoRedirect(t *testing.T, method, path string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, nil)
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// streamPaths are the feed's own stream addresses in its playlist, as paths.
func streamPaths(t *testing.T, m3u, key string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(m3u, "\n") {
		if i := strings.Index(line, "/feeds/"+key+"/stream/"); i >= 0 {
			out = append(out, strings.TrimSpace(line[i:]))
		}
	}
	return out
}

// X1: a "redirect" feed writes DreamHub's stream addresses into the playlist
// and sends the player on to the box's port 8001; only the feed's channels.
func TestFeedStream_Redirect(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","streamVia":"redirect","boxes":[{"box":"main"}]}`)
	_, b := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	m3u := string(b)
	paths := streamPaths(t, m3u, f.Key)
	if len(paths) == 0 || strings.Contains(m3u, ":8001/") {
		t.Fatalf("playlist of a redirect feed:\n%s", m3u)
	}
	resp, body := e.getNoRedirect(t, "GET", paths[0])
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || !strings.Contains(loc, ":8001/1:0:") || !strings.HasSuffix(loc, ":") {
		t.Fatalf("redirect: %d %q", resp.StatusCode, loc)
	}
	if strings.Contains(string(body), f.Key) {
		t.Error("the answer repeats the key")
	}
	// Anything that is not a channel of the feed is the door's one 404.
	base := "/feeds/" + f.Key + "/stream/"
	for _, p := range []string{base + "nope.ts", base + strings.TrimSuffix(strings.TrimPrefix(paths[0], base), ".ts"), base, base + ".ts", "/feeds/AAAAAAAAAAAAAAAAAAAAAA/stream/x.ts"} {
		if resp, _ := e.getNoRedirect(t, "GET", p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	// A feed that writes the box's address keeps doing so; its stream path still redirects.
	g := e.builtFeed(t, `{"name":"y","boxes":[{"box":"main"}]}`)
	if g.StreamVia != "box" {
		t.Errorf("default streamVia %q", g.StreamVia)
	}
	_, gb := e.do(t, "GET", "/feeds/"+g.Key+"/playlist.m3u", "", nil)
	if !strings.Contains(string(gb), ":8001/1:0:") || len(streamPaths(t, string(gb), g.Key)) != 0 {
		t.Errorf("a box feed's playlist:\n%s", gb)
	}
}

// X1: a "relay" feed passes the box's stream through DreamHub, with the
// box's login; HEAD takes no tuner; a box that sends nothing is "no tuner".
func TestFeedStream_Relay(t *testing.T) {
	box := wcmock.New()
	ts := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 50)
	file := filepath.Join(t.TempDir(), "live.ts")
	os.WriteFile(file, ts, 0o600)
	box.StreamFile = file
	e := newEnvWith(t, box)
	f := e.builtFeed(t, `{"name":"x","streamVia":"relay","maxStreams":1,"boxes":[{"box":"main"}]}`)
	_, b := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	paths := streamPaths(t, string(b), f.Key)
	if len(paths) == 0 {
		t.Fatalf("playlist:\n%s", b)
	}

	resp, _ := e.getNoRedirect(t, "HEAD", paths[0])
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "video/mp2t" || box.LastStreamed != "" {
		t.Errorf("HEAD: %d %q, streamed %q", resp.StatusCode, resp.Header.Get("Content-Type"), box.LastStreamed)
	}
	resp, got := e.getNoRedirect(t, "GET", paths[0])
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, ts) || !strings.HasPrefix(box.LastStreamed, "1:0:") {
		t.Errorf("relay: %d %d bytes, streamed %q", resp.StatusCode, len(got), box.LastStreamed)
	}

	os.WriteFile(file, nil, 0o600)
	resp, got = e.getNoRedirect(t, "GET", paths[0])
	if code, _, _ := errCode(t, got); resp.StatusCode != http.StatusServiceUnavailable || code != "stream_no_tuner" {
		t.Errorf("an empty stream: %d %s", resp.StatusCode, got)
	}
}

func TestFeeds_StreamViaIsChecked(t *testing.T) {
	e := newEnv(t)
	resp, b := e.do(t, "POST", "/api/v1/stream/feeds", `{"name":"x","streamVia":"proxy","boxes":[{"box":"main"}]}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadRequest || code != "invalid_feed" {
		t.Errorf("unknown streamVia: %d %s", resp.StatusCode, b)
	}
	f := e.newFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	var changed feedJSON
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"streamVia":"relay"}`, nil, 200, &changed)
	if changed.StreamVia != "relay" {
		t.Errorf("changed: %+v", changed)
	}
}

// X4: a feed carries radio stations only when it says so. They are marked
// radio="true", come from the box's radio bouquets (all of them, or the
// chosen ones), and "All radio stations" stands in when the box's radio
// bouquets are empty, as on the reference box.
func TestFeedRadio(t *testing.T) {
	e := newEnv(t)
	dlf := wcmock.RadioDLF.ServiceReference
	f := e.builtFeed(t, `{"name":"Shield","boxes":[{"box":"main"}]}`)
	_, b := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if strings.Contains(string(b), `radio="true"`) || strings.Contains(string(b), dlf) {
		t.Fatalf("radio without the option:\n%s", b)
	}

	var changed feedJSON
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"radio":true}`, nil, 200, &changed)
	if !changed.Radio {
		t.Fatalf("radio not stored: %+v", changed)
	}
	e.app.FeedCache.Refresh(context.Background())
	_, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	m3u := string(b)
	if n := strings.Count(m3u, `radio="true"`); n != 4 {
		t.Errorf("want the 4 stations of the radio favourites marked, got %d:\n%s", n, m3u)
	}
	if !strings.Contains(m3u, `group-title="`+wcmock.FavouritesRadio.ServiceName+`"`) || !strings.Contains(m3u, ":8001/"+dlf) {
		t.Errorf("radio group or stream:\n%s", m3u)
	}
	for _, line := range strings.Split(m3u, "\n") {
		if strings.Contains(line, `radio="true"`) && !strings.Contains(line, wcmock.FavouritesRadio.ServiceName) {
			t.Errorf("a TV channel is marked as radio: %s", line)
		}
	}
	var st struct {
		Channels int `json:"channels"`
		Radio    int `json:"radio"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, 200, &st)
	if st.Radio != 4 || st.Channels <= 4 {
		t.Errorf("status: %+v", st)
	}

	// A choice of bouquets: a radio bouquet counts only with the option on.
	fav, _ := json.Marshal(wcmock.FavouritesRadio.ServiceReference)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"radio":false,"boxes":[{"box":"main","bouquets":[`+string(fav)+`]}]}`, nil, 200, nil)
	e.app.FeedCache.Refresh(context.Background())
	if _, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil); strings.Contains(string(b), "#EXTINF") {
		t.Errorf("a radio bouquet without the option:\n%s", b)
	}
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"radio":true}`, nil, 200, nil)
	e.app.FeedCache.Refresh(context.Background())
	if _, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil); strings.Count(string(b), "#EXTINF") != 4 {
		t.Errorf("only the chosen radio bouquet:\n%s", b)
	}

	// "All radio stations" by choice: once per name, no data services.
	all, _ := json.Marshal(webcontrolRadioAll)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"boxes":[{"box":"main","bouquets":[`+string(all)+`]}]}`, nil, 200, nil)
	e.app.FeedCache.Refresh(context.Background())
	_, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if n := strings.Count(string(b), `,BAYERN 3`); n != 1 || strings.Contains(string(b), `tvg-name="."`) || strings.Count(string(b), `radio="true"`) != 4 {
		t.Errorf("all radio stations:\n%s", b)
	}

	// Every bouquet, and the box's radio bouquets are empty: all radio stations.
	if err := e.wc.RemoveBouquet(context.Background(), wcmock.FavouritesRadio.ServiceReference, true); err != nil {
		t.Fatal(err)
	}
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"boxes":[{"box":"main"}]}`, nil, 200, nil)
	e.app.FeedCache.Refresh(context.Background())
	_, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if strings.Count(string(b), `radio="true"`) != 4 || !strings.Contains(string(b), `group-title="Radio"`) {
		t.Errorf("fallback to all radio stations:\n%s", b)
	}
}

// X5: a feed with "wake" switches a box that is off on with Wake-on-LAN when
// a player asks for a stream through DreamHub, waits for it and then serves
// the stream. HEAD, a feed without the option, a box without Wake-on-LAN
// and a "box" feed (which never reaches DreamHub) send nothing.
func TestFeedStream_WakesTheBox(t *testing.T) {
	box := wcmock.New()
	ts := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 20)
	file := filepath.Join(t.TempDir(), "live.ts")
	os.WriteFile(file, ts, 0o600)
	box.StreamFile = file
	e := newEnvWith(t, box)
	var sent []string
	online := true // the box answers its next poll once the packet is out
	e.app.BoxManager.SendWOL = func(mac string) error {
		sent = append(sent, mac)
		if online {
			e.app.Boxes.SetOnline("main", true)
		}
		return nil
	}
	e.app.FeedCache.WakeWait = 200 * time.Millisecond

	relay := e.builtFeed(t, `{"name":"x","streamVia":"relay","wake":true,"boxes":[{"box":"main"}]}`)
	if !relay.Wake {
		t.Fatalf("wake not stored: %+v", relay)
	}
	_, b := e.do(t, "GET", "/feeds/"+relay.Key+"/playlist.m3u", "", nil)
	path := streamPaths(t, string(b), relay.Key)[0]

	// No Wake-on-LAN set up for the box: nothing is sent, the stream is tried as before.
	e.app.Boxes.SetOnline("main", false)
	e.getNoRedirect(t, "GET", path)
	if len(sent) != 0 {
		t.Fatalf("sent without Wake-on-LAN set up: %v", sent)
	}
	e.json(t, "PATCH", "/api/v1/boxes/main", `{"wakeMethod":"wol","wakeMac":"aa:bb:cc:dd:ee:ff"}`, nil, 200, nil)
	var st struct {
		Boxes []struct {
			Box  string `json:"box"`
			Wake bool   `json:"wake"`
		} `json:"boxes"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(relay.ID)+"/status", "", nil, 200, &st)
	if len(st.Boxes) != 1 || !st.Boxes[0].Wake {
		t.Errorf("status does not say the box can be woken: %+v", st)
	}

	// HEAD probes take no tuner and wake nothing.
	e.app.Boxes.SetOnline("main", false)
	if resp, _ := e.getNoRedirect(t, "HEAD", path); resp.StatusCode != http.StatusOK || len(sent) != 0 {
		t.Fatalf("HEAD: %d, sent %v", resp.StatusCode, sent)
	}
	// GET wakes the box, waits until it answers and relays.
	resp, got := e.getNoRedirect(t, "GET", path)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, ts) || len(sent) != 1 || sent[0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("wake and relay: %d %d bytes, sent %v", resp.StatusCode, len(got), sent)
	}
	// A box that is on is not woken.
	e.getNoRedirect(t, "GET", path)
	if len(sent) != 1 {
		t.Errorf("woke a box that is on: %v", sent)
	}

	// A box that does not come up in time: 503 box_waking with Retry-After,
	// and the packet is not sent again for every retry.
	online = false
	e.app.FeedCache.ForgetWake("main")
	e.app.Boxes.SetOnline("main", false)
	sent = nil
	resp, got = e.getNoRedirect(t, "GET", path)
	if code, _, _ := errCode(t, got); resp.StatusCode != http.StatusServiceUnavailable || code != "box_waking" || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("not up in time: %d %s", resp.StatusCode, got)
	}
	if strings.Contains(string(got), relay.Key) {
		t.Error("the answer repeats the key")
	}
	e.getNoRedirect(t, "GET", path)
	if len(sent) != 1 {
		t.Errorf("packets for a box being woken: %v", sent)
	}

	// A redirect feed wakes too before it sends the player on.
	online = true
	redirect := e.builtFeed(t, `{"name":"r","streamVia":"redirect","wake":true,"boxes":[{"box":"main"}]}`)
	_, b = e.do(t, "GET", "/feeds/"+redirect.Key+"/playlist.m3u", "", nil)
	e.app.FeedCache.ForgetWake("main")
	sent = nil
	resp, _ = e.getNoRedirect(t, "GET", streamPaths(t, string(b), redirect.Key)[0])
	if resp.StatusCode != http.StatusFound || len(sent) != 1 {
		t.Errorf("redirect: %d, sent %v", resp.StatusCode, sent)
	}

	// Without the option nothing is sent.
	plain := e.builtFeed(t, `{"name":"p","streamVia":"relay","boxes":[{"box":"main"}]}`)
	_, b = e.do(t, "GET", "/feeds/"+plain.Key+"/playlist.m3u", "", nil)
	e.app.FeedCache.ForgetWake("main")
	e.app.Boxes.SetOnline("main", false)
	sent = nil
	e.getNoRedirect(t, "GET", streamPaths(t, string(b), plain.Key)[0])
	if len(sent) != 0 {
		t.Errorf("woke without the option: %v", sent)
	}
}
