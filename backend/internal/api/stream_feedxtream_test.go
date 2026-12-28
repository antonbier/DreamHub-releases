package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
)

// xtreamPath is a player_api.php (or another Xtream file) address with the
// login in its query, the way players send it.
func xtreamPath(file, user, pass string, extra ...string) string {
	q := url.Values{}
	q.Set("username", user)
	q.Set("password", pass)
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/" + file + "?" + q.Encode()
}

// X2: the account says nothing about why a login fails. A wrong user, a
// wrong, revoked, malformed or missing password all get the same answer;
// the files and the streams answer the door's one 404.
func TestXtream_LoginSaysNothingAboutWhy(t *testing.T) {
	e := newEnv(t)
	live := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	gone := e.newFeed(t, `{"name":"y","boxes":[{"box":"main"}]}`)
	e.json(t, "DELETE", "/api/v1/stream/feeds/"+itoa(gone.ID), "", nil, http.StatusNoContent, nil)
	user := itoa(live.ID)

	type login struct{ user, pass string }
	misses := []login{
		{user, "AAAAAAAAAAAAAAAAAAAAAA"}, // well-formed, never made
		{itoa(gone.ID), gone.Key},        // revoked
		{user, "short"},                  // not a key
		{user, ""},                       // no password
		{"", live.Key},                   // no user
		{itoa(live.ID + 100), live.Key},  // the key with another user
		{"admin", live.Key},
	}
	var want string
	for _, m := range misses {
		resp, b := e.do(t, "GET", xtreamPath("player_api.php", m.user, m.pass), "", nil)
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%+v: %d %q", m, resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
		if want == "" {
			want = string(b)
		} else if string(b) != want {
			t.Errorf("%+v answers differently: %s vs %s", m, b, want)
		}
		if strings.Contains(string(b), live.Key) || strings.Contains(string(b), gone.Key) {
			t.Errorf("%+v: the answer repeats a key: %s", m, b)
		}
		// An action does not get past a failed login.
		if _, b := e.do(t, "GET", xtreamPath("player_api.php", m.user, m.pass, "action", "get_live_streams"), "", nil); string(b) != want {
			t.Errorf("%+v: get_live_streams answers %s", m, b)
		}
	}
	var r struct {
		UserInfo struct {
			Auth json.Number `json:"auth"`
		} `json:"user_info"`
	}
	if err := json.Unmarshal([]byte(want), &r); err != nil || r.UserInfo.Auth != "0" {
		t.Errorf("a failed login: %s", want)
	}

	normalize := func(b []byte) string {
		s := string(b)
		if i := strings.Index(s, `"requestId"`); i >= 0 {
			return s[:i]
		}
		return s
	}
	var door string
	for _, m := range misses {
		paths := []string{xtreamPath("xmltv.php", m.user, m.pass), xtreamPath("get.php", m.user, m.pass, "type", "m3u_plus")}
		// An empty segment is cleaned by the router (307) before any handler
		// sees the path, whatever the login; it says nothing about it.
		if m.user != "" && m.pass != "" {
			paths = append(paths, "/live/"+url.PathEscape(m.user)+"/"+url.PathEscape(m.pass)+"/1.ts")
		}
		for _, p := range paths {
			resp, b := e.getNoRedirect(t, "GET", p)
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s: %d %s", p, resp.StatusCode, b)
				continue
			}
			if door == "" {
				door = normalize(b)
			} else if normalize(b) != door {
				t.Errorf("%s answers differently: %s vs %s", p, b, door)
			}
		}
	}
	// Only GET and HEAD.
	if resp, _ := e.do(t, "POST", xtreamPath("player_api.php", user, live.Key), "", nil); resp.StatusCode == http.StatusOK {
		t.Error("POST was answered")
	}
}

type xtStream struct {
	Num        int    `json:"num"`
	Name       string `json:"name"`
	StreamType string `json:"stream_type"`
	StreamID   int    `json:"stream_id"`
	Icon       string `json:"stream_icon"`
	EPG        string `json:"epg_channel_id"`
	Category   string `json:"category_id"`
	Categories []int  `json:"category_ids"`
}

// X2: one feed is one account (the feed's number as the user, its key as
// the password) with the feed's channels, groups and guide.
func TestXtream_Account(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"Shield","boxes":[{"box":"main"}]}`)
	user := itoa(f.ID)
	api := func(extra ...string) string { return xtreamPath("player_api.php", user, f.Key, extra...) }

	var info struct {
		UserInfo struct {
			Username       string   `json:"username"`
			Auth           int      `json:"auth"`
			Status         string   `json:"status"`
			MaxConnections string   `json:"max_connections"`
			Formats        []string `json:"allowed_output_formats"`
		} `json:"user_info"`
		ServerInfo struct {
			URL      string `json:"url"`
			Port     string `json:"port"`
			Protocol string `json:"server_protocol"`
			Timezone string `json:"timezone"`
			Now      int64  `json:"timestamp_now"`
		} `json:"server_info"`
	}
	e.json(t, "GET", api(), "", nil, 200, &info)
	u, _ := url.Parse(e.srv.URL)
	if info.UserInfo.Auth != 1 || info.UserInfo.Username != user || info.UserInfo.Status != "Active" || len(info.UserInfo.Formats) == 0 {
		t.Errorf("user_info: %+v", info.UserInfo)
	}
	if info.ServerInfo.Timezone != "UTC" || info.ServerInfo.URL != u.Hostname() || info.ServerInfo.Port != u.Port() || info.ServerInfo.Protocol != "http" || info.ServerInfo.Now == 0 {
		t.Errorf("server_info: %+v", info.ServerInfo)
	}

	var cats []struct {
		ID   string `json:"category_id"`
		Name string `json:"category_name"`
	}
	e.json(t, "GET", api("action", "get_live_categories"), "", nil, 200, &cats)
	if len(cats) == 0 {
		t.Fatal("no categories")
	}
	var streams []xtStream
	e.json(t, "GET", api("action", "get_live_streams"), "", nil, 200, &streams)
	if len(streams) == 0 {
		t.Fatal("no streams")
	}
	ids := map[int]bool{}
	for i, s := range streams {
		if s.StreamID <= 0 || ids[s.StreamID] || s.EPG == "" || s.Num != i+1 || s.StreamType != "live" || s.Category == "" {
			t.Errorf("stream %d: %+v", i, s)
		}
		ids[s.StreamID] = true
	}
	// A category filter keeps that category's channels.
	var one []xtStream
	e.json(t, "GET", api("action", "get_live_streams", "category_id", cats[0].ID), "", nil, 200, &one)
	if len(one) == 0 || len(one) > len(streams) {
		t.Errorf("category %s: %d of %d", cats[0].ID, len(one), len(streams))
	}
	for _, s := range one {
		if !strings.Contains(","+joinInts(s.Categories)+",", ","+cats[0].ID+",") {
			t.Errorf("%+v is not in category %s", s, cats[0].ID)
		}
	}
	// Films and series come with X3; until then they are empty lists, not errors.
	for _, a := range []string{"get_vod_categories", "get_vod_streams", "get_series_categories", "get_series"} {
		if _, b := e.do(t, "GET", api("action", a), "", nil); strings.TrimSpace(string(b)) != "[]" {
			t.Errorf("%s: %s", a, b)
		}
	}

	// The guide file is the feed's guide, and its channel ids are the epg_channel_ids.
	_, xml := e.do(t, "GET", xtreamPath("xmltv.php", user, f.Key), "", nil)
	_, feedXML := e.do(t, "GET", "/feeds/"+f.Key+"/epg.xml", "", nil)
	if string(xml) != string(feedXML) || !strings.Contains(string(xml), `<channel id="`+streams[0].EPG+`"`) {
		t.Errorf("xmltv.php differs from epg.xml or lacks %s", streams[0].EPG)
	}
	resp, m3u := e.do(t, "GET", xtreamPath("get.php", user, f.Key, "type", "m3u_plus", "output", "ts"), "", nil)
	_, feedM3U := e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
	if resp.StatusCode != 200 || string(m3u) != string(feedM3U) {
		t.Errorf("get.php: %d, same as playlist.m3u: %v", resp.StatusCode, string(m3u) == string(feedM3U))
	}

	// The short guide: titles in Base64, UTC times and Unix seconds.
	withGuide := 0
	for _, s := range streams {
		var epg struct {
			Listings []struct {
				Title   string `json:"title"`
				Start   string `json:"start"`
				StartTS string `json:"start_timestamp"`
				StopTS  string `json:"stop_timestamp"`
			} `json:"epg_listings"`
		}
		e.json(t, "GET", api("action", "get_short_epg", "stream_id", strconv.Itoa(s.StreamID), "limit", "2"), "", nil, 200, &epg)
		if len(epg.Listings) == 0 {
			continue
		}
		withGuide++
		if len(epg.Listings) > 2 {
			t.Errorf("limit 2: %d listings", len(epg.Listings))
		}
		l := epg.Listings[0]
		title, err := base64.StdEncoding.DecodeString(l.Title)
		start, _ := strconv.ParseInt(l.StartTS, 10, 64)
		stop, _ := strconv.ParseInt(l.StopTS, 10, 64)
		if err != nil || len(title) == 0 || start == 0 || stop <= start || l.Start != time.Unix(start, 0).UTC().Format("2006-01-02 15:04:05") {
			t.Errorf("listing: %+v", l)
		}
		break
	}
	if withGuide == 0 {
		t.Error("no stream has a short guide")
	}
	if _, b := e.do(t, "GET", api("action", "get_short_epg", "stream_id", "999999999999"), "", nil); !strings.Contains(string(b), `"epg_listings":[]`) {
		t.Errorf("unknown stream id: %s", b)
	}

	// An action this server does not know: a panel answers an empty list, so a
	// player probing a newer one shows nothing instead of an error.
	if resp, b := e.do(t, "GET", api("action", "get_something_newer"), "", nil); resp.StatusCode != 200 || strings.TrimSpace(string(b)) != "[]" {
		t.Errorf("unknown get_ action: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "GET", api("action", "delete_everything"), "", nil); resp.StatusCode != 400 {
		t.Errorf("an action that is no get_: %d", resp.StatusCode)
	}

	// The stream: a feed whose streams go to the box redirects to its port 8001.
	resp, _ = e.getNoRedirect(t, "GET", "/live/"+user+"/"+f.Key+"/"+strconv.Itoa(streams[0].StreamID)+".ts")
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || !strings.Contains(loc, ":8001/1:0:") {
		t.Errorf("stream: %d %q", resp.StatusCode, loc)
	}
	for _, p := range []string{
		"/live/" + user + "/" + f.Key + "/999999999.ts",
		"/live/" + user + "/" + f.Key + "/abc.ts",
		"/live/" + user + "/" + f.Key + "/",
		"/live/" + itoa(f.ID+1) + "/" + f.Key + "/" + strconv.Itoa(streams[0].StreamID) + ".ts",
	} {
		if resp, _ := e.getNoRedirect(t, "GET", p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}

	// The ids stay what they were after a refresh, so a player's favourites hold.
	e.app.FeedCache.Refresh(context.Background())
	var again []xtStream
	e.json(t, "GET", api("action", "get_live_streams"), "", nil, 200, &again)
	if len(again) != len(streams) || again[0].StreamID != streams[0].StreamID || again[len(again)-1].StreamID != streams[len(streams)-1].StreamID {
		t.Error("stream ids moved after a refresh")
	}

	// A read of the channel list is recorded like the playlist's.
	e.do(t, "GET", api("action", "get_live_streams"), "", func(r *http.Request) { r.Header.Set("User-Agent", "TiviMate/5") })
	var list struct {
		Feeds []struct {
			LastFetch struct {
				Playlist struct{ Agent string } `json:"playlist"`
			} `json:"lastFetch"`
		} `json:"feeds"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds", "", nil, 200, &list)
	if got := list.Feeds[0].LastFetch.Playlist.Agent; got != "TiviMate/5" {
		t.Errorf("agent %q", got)
	}
}

// X2: DreamHub's own Xtream client (internal/iptvprovider) logs in, reads
// the channels and a guide — a test partner, not a real player.
func TestXtream_OwnClientReadsTheAccount(t *testing.T) {
	e := newEnv(t)
	f := e.builtFeed(t, `{"name":"x","streamVia":"relay","boxes":[{"box":"main"}]}`)
	x := iptvprovider.NewXtream(&iptv.Fetcher{AllowLoopback: true}, e.srv.URL, itoa(f.ID), f.Key)
	ctx := context.Background()
	if err := x.Check(ctx); err != nil {
		t.Fatal(err)
	}
	chs, err := x.Channels(ctx)
	if err != nil || len(chs) == 0 {
		t.Fatalf("channels: %d %v", len(chs), err)
	}
	if chs[0].Group == "" || chs[0].GuideID == "" || len(chs[0].Streams) == 0 || !strings.Contains(chs[0].Streams[0].URL, "/live/") {
		t.Errorf("channel: %+v", chs[0])
	}
	got := 0
	now := fixedNow // the clock of the feed cache in these tests
	for _, ch := range chs {
		if p, err := x.Guide(ctx, ch, now.Add(-3*time.Hour), now.Add(72*time.Hour)); err == nil && len(p) > 0 && p[0].Title != "" {
			got++
			break
		}
	}
	if got == 0 {
		t.Error("no channel has a guide through the client")
	}
	// A wrong password is a refused login, not an error of another kind.
	bad := iptvprovider.NewXtream(&iptv.Fetcher{AllowLoopback: true}, e.srv.URL, itoa(f.ID), "AAAAAAAAAAAAAAAAAAAAAA")
	if err := bad.Check(ctx); err != iptvprovider.ErrLogin {
		t.Errorf("wrong password: %v", err)
	}
}

func joinInts(l []int) string {
	s := make([]string, len(l))
	for i, n := range l {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ",")
}
