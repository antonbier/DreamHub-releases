package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// X6: a feed as an HDHomeRun-style network tuner, under its door
// (/feeds/<key>/…) and, for one feed, at the root of the tuner port.

type tunerDiscover struct {
	FriendlyName string
	DeviceID     string
	TunerCount   int
	BaseURL      string
	LineupURL    string
}

// noCSRF sends a POST as a media server does: without DreamHub's header.
func noCSRF(r *http.Request) { r.Header.Del("X-DreamHub-Request") }

type tunerLineupEntry struct {
	GuideNumber, GuideName, URL string
}

func TestTuner_UnderTheFeedsDoor(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"Plex living room","streamVia":"relay","boxes":[{"box":"main"}]}`)
	base := "/feeds/" + f.Key

	var d tunerDiscover
	e.json(t, "GET", base+"/discover.json", "", nil, http.StatusOK, &d)
	if d.FriendlyName != "Plex living room" || d.TunerCount != 2 || !strings.HasSuffix(d.BaseURL, base) || d.LineupURL != d.BaseURL+"/lineup.json" {
		t.Fatalf("discover: %+v", d)
	}
	if !regexp.MustCompile(`^[0-9A-F]{8}$`).MatchString(d.DeviceID) || strings.Contains(d.DeviceID, f.Key) {
		t.Errorf("device id %q", d.DeviceID)
	}
	// Stable per feed, different between feeds.
	var again tunerDiscover
	e.json(t, "GET", base+"/discover.json", "", nil, http.StatusOK, &again)
	g := e.builtFeed(t, `{"name":"Other","maxStreams":3,"boxes":[{"box":"main"}]}`)
	var other tunerDiscover
	e.json(t, "GET", "/feeds/"+g.Key+"/discover.json", "", nil, http.StatusOK, &other)
	if again.DeviceID != d.DeviceID || other.DeviceID == d.DeviceID || other.TunerCount != 3 {
		t.Errorf("device ids %q %q %q, tuners %d", d.DeviceID, again.DeviceID, other.DeviceID, other.TunerCount)
	}

	var lineup []tunerLineupEntry
	e.json(t, "GET", base+"/lineup.json", "", nil, http.StatusOK, &lineup)
	if len(lineup) == 0 {
		t.Fatal("empty lineup")
	}
	// GuideNumber is tvg-chno, and the guide carries it as a display-name.
	_, m3u := e.do(t, "GET", base+"/playlist.m3u", "", nil)
	_, epg := e.do(t, "GET", base+"/epg.xml", "", nil)
	seen := map[string]bool{}
	for _, c := range lineup {
		if seen[c.GuideNumber] {
			t.Errorf("GuideNumber %s twice", c.GuideNumber)
		}
		seen[c.GuideNumber] = true
		if !strings.Contains(string(m3u), `tvg-chno="`+c.GuideNumber+`"`) || !strings.Contains(string(epg), "<display-name>"+c.GuideNumber+"</display-name>") {
			t.Errorf("%s %q is not in the playlist and guide by its number", c.GuideNumber, c.GuideName)
		}
		if !strings.Contains(c.URL, base+"/stream/") || !strings.HasSuffix(c.URL, ".ts") {
			t.Errorf("stream URL %q", c.URL)
		}
	}
	// The lineup's address is the feed's X1 stream (here the relay; HEAD takes no tuner).
	u := lineup[0].URL[strings.Index(lineup[0].URL, "/feeds/"):]
	if resp, _ := e.getNoRedirect(t, "HEAD", u); resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "video/mp2t" {
		t.Errorf("stream HEAD: %d", resp.StatusCode)
	}

	var st map[string]any
	e.json(t, "GET", base+"/lineup_status.json", "", nil, http.StatusOK, &st)
	if st["ScanInProgress"] != float64(0) {
		t.Errorf("lineup_status: %v", st)
	}
	// The scan request is a no-op a server may send without DreamHub's header.
	if resp, b := e.do(t, "POST", base+"/lineup.post?scan=start&source=Cable", "", noCSRF); resp.StatusCode != http.StatusOK {
		t.Errorf("lineup.post: %d %s", resp.StatusCode, b)
	}
}

// The tuner's answers are behind the key like every other feed file, and
// the scan request opens no other POST.
func TestTuner_SaysNothingAboutWhy(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	for _, p := range []string{
		"/feeds/AAAAAAAAAAAAAAAAAAAAAA/discover.json",
		"/feeds/AAAAAAAAAAAAAAAAAAAAAA/lineup.json",
		"/feeds/short/lineup.json",
		"/feeds/" + f.Key + "/device.xml",
	} {
		if resp, _ := e.do(t, "GET", p, "", nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := e.do(t, "POST", "/feeds/AAAAAAAAAAAAAAAAAAAAAA/lineup.post", "", noCSRF); resp.StatusCode != http.StatusNotFound {
		t.Errorf("lineup.post of no feed: %d", resp.StatusCode)
	}
	// Any other POST under the door still needs DreamHub's header, and with
	// it is not served.
	if resp, _ := e.do(t, "POST", "/feeds/"+f.Key+"/playlist.m3u", "", noCSRF); resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST playlist without the header: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/feeds/"+f.Key+"/discover.json", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST discover.json: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/feeds/"+f.Key+"/x/lineup.post", "", noCSRF); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a deeper lineup.post passed the CSRF check: %d", resp.StatusCode)
	}
}

func TestTunerPort_OneFeedAtItsRoot(t *testing.T) {
	e := newEnv(t)
	tp := e.app.TunerPort
	srv := httptest.NewServer(tp.Handler())
	defer srv.Close()
	get := func(path string, edit func(*http.Request)) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if edit != nil {
			edit(req)
		}
		resp, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// No feed holds the port: nothing is served.
	f := e.builtFeed(t, `{"name":"Plex","streamVia":"redirect","boxes":[{"box":"main"}]}`)
	if resp, _ := get("/discover.json", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("no feed holds the port: %d", resp.StatusCode)
	}

	var on feedJSON
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"tunerPort":true}`, nil, http.StatusOK, &on)
	resp, b := get("/discover.json", nil)
	var d tunerDiscover
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &d) != nil || d.BaseURL != srv.URL || d.LineupURL != srv.URL+"/lineup.json" {
		t.Fatalf("discover on the port: %d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), f.Key) {
		t.Error("the port's answer holds the key")
	}
	resp, b = get("/lineup.json", nil)
	var lineup []tunerLineupEntry
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &lineup) != nil || len(lineup) == 0 {
		t.Fatalf("lineup on the port: %d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), f.Key) || !strings.HasPrefix(lineup[0].URL, srv.URL+"/stream/") {
		t.Errorf("lineup on the port: %s", b)
	}
	// The description a server reads after discovery (SSDP) is there, without the key.
	resp, b = get("/device.xml", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "<friendlyName>Plex</friendlyName>") || !strings.Contains(string(b), "<URLBase>"+srv.URL+"</URLBase>") || strings.Contains(string(b), f.Key) {
		t.Errorf("device.xml on the port: %d %s", resp.StatusCode, b)
	}
	// The stream follows the feed's "Streams go": a redirect to port 8001.
	resp, _ = get(strings.TrimPrefix(lineup[0].URL, srv.URL), nil)
	if resp.StatusCode != http.StatusFound || !strings.Contains(resp.Header.Get("Location"), ":8001/") {
		t.Errorf("stream on the port: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Nothing else of the feed is there: not its files, not the door, not the API.
	for _, p := range []string{"/playlist.m3u", "/epg.xml", "/feeds/" + f.Key + "/playlist.m3u", "/api/v1/health", "/stream/nope.ts", "/"} {
		if resp, _ := get(p, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s on the port: %d", p, resp.StatusCode)
		}
	}
	// The Host-header check applies there too.
	if resp, _ := get("/discover.json", func(r *http.Request) { r.Host = "evil.example.com" }); resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("a foreign Host header: %d", resp.StatusCode)
	}
	// Only the scan request may POST.
	for path, want := range map[string]int{"/lineup.post": http.StatusOK, "/discover.json": http.StatusNotFound} {
		req, _ := http.NewRequest("POST", srv.URL+path, nil)
		if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != want {
			t.Errorf("POST %s: %v %v", path, resp.StatusCode, err)
		}
	}

	// Only one feed may hold the port.
	g := e.newFeed(t, `{"name":"Second","boxes":[{"box":"main"}]}`)
	resp, b = e.do(t, "PATCH", "/api/v1/stream/feeds/"+itoa(g.ID), `{"tunerPort":true}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadRequest || code != "invalid_feed" {
		t.Errorf("a second feed on the port: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/stream/feeds", `{"name":"Third","tunerPort":true,"boxes":[{"box":"main"}]}`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a new feed on the port: %d", resp.StatusCode)
	}
	// The holder may save again; switched off, the port serves nothing.
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"name":"Plex 2","tunerPort":true}`, nil, http.StatusOK, nil)
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"tunerPort":false}`, nil, http.StatusOK, nil)
	if resp, _ := get("/discover.json", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("after switching off: %d", resp.StatusCode)
	}
	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(g.ID), `{"tunerPort":true}`, nil, http.StatusOK, nil)
}

// The port listens only while a feed switches it on.
func TestTunerPort_ListensOnlyWhileAFeedWantsIt(t *testing.T) {
	envTunerAddr = "127.0.0.1:0"
	e := newEnv(t)
	envTunerAddr = ""
	tp := e.app.TunerPort
	ctx := context.Background()

	var st struct {
		TunerPort *struct {
			Port      int  `json:"port"`
			Listening bool `json:"listening"`
			Failed    bool `json:"failed"`
		} `json:"tunerPort"`
	}
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	tp.Sync(ctx)
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, http.StatusOK, &st)
	if st.TunerPort == nil || st.TunerPort.Listening {
		t.Fatalf("no feed wants it: %+v", st.TunerPort)
	}

	e.json(t, "PATCH", "/api/v1/stream/feeds/"+itoa(f.ID), `{"tunerPort":true}`, nil, http.StatusOK, nil)
	tp.Sync(ctx)
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, http.StatusOK, &st)
	if !st.TunerPort.Listening || st.TunerPort.Port == 0 {
		t.Fatalf("a feed wants it: %+v", st.TunerPort)
	}
	resp, err := http.Get("http://127.0.0.1:" + itoa(int64(st.TunerPort.Port)) + "/discover.json")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("the port: %v %v", err, resp)
	}
	resp.Body.Close()
	port := st.TunerPort.Port

	e.json(t, "DELETE", "/api/v1/stream/feeds/"+itoa(f.ID), "", nil, http.StatusNoContent, nil)
	tp.Sync(ctx)
	if _, err := http.Get("http://127.0.0.1:" + itoa(int64(port)) + "/discover.json"); err == nil {
		t.Error("the port still answers after its feed was deleted")
	}
	if s := tp.Status(); s.Listening {
		t.Errorf("status after delete: %+v", s)
	}
}

// Switched off in the configuration, the status says nothing about a port.
func TestTunerPort_OffInTheConfiguration(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	_, b := e.do(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil)
	if strings.Contains(string(b), "tunerPort") {
		t.Errorf("status: %s", b)
	}
}
