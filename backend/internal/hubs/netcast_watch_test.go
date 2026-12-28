package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const watchMP4 = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"

// Watch here: HLS and a video file come back as a relay address under a
// ticket that never shows the stream's own address; an HLS playlist is
// rewritten so segments and keys come through the ticket; MPEG-TS, a
// protected stream, a channel list and a dead address say why they do not play.
func TestChannelWatch(t *testing.T) {
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/l.m3u":
			w.Write([]byte("#EXTM3U\n" +
				"#EXTINF:-1,Hls\n" + base + "/secret-user/live/index.m3u8\n" +
				"#EXTINF:-1,Video\n" + base + "/v.mp4\n" +
				"#EXTINF:-1,Ts\n" + base + "/t.bin\n" +
				"#EXTINF:-1,Drm\n" + base + "/drm.m3u8\n" +
				"#EXTINF:-1,Dead\n" + base + "/dead\n" +
				"#EXTINF:-1,Rtsp\nrtsp://example.invalid/x\n"))
		case "/secret-user/live/index.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg1.ts\n#EXTINF:6,\n" + base + "/other/seg2.ts?token=abc\n#EXTINF:6,\nftp://x/seg3.ts\n"))
		case "/secret-user/live/seg1.ts":
			w.Header().Set("Content-Type", "video/mp2t")
			w.Write([]byte("segment-one"))
		case "/secret-user/live/key.bin":
			w.Write([]byte("0123456789abcdef"))
		case "/other/seg2.ts":
			w.Write([]byte("segment-two"))
		case "/v.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte(watchMP4 + strings.Repeat("x", 100)))
		case "/t.bin":
			w.Header().Set("Content-Type", "video/mp2t")
			w.Write(make([]byte, 400))
		case "/drm.m3u8":
			w.Write([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"x\"\n#EXTINF:6,\ns.ts\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	base = srv.URL
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	admin, _ := st.CreateUser(context.Background(), store.User{Name: "Parent", Role: store.RoleAdmin})
	ctx := httpx.WithUser(context.Background(), admin)
	if _, err := st.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: srv.URL + "/l.m3u", Config: `{"url":"` + srv.URL + `/l.m3u"}`}); err != nil {
		t.Fatal(err)
	}
	h := &Netcast{Channels: &Channels{Store: st, WC: mock.New(), IPTV: &iptv.Fetcher{AllowLoopback: true}}}
	var provider string
	ids := map[string]string{}
	for _, s := range h.matchSources(ctx) {
		for i, e := range s.entries {
			if strings.HasPrefix(e.URL, srv.URL) || strings.HasPrefix(e.URL, "rtsp:") {
				provider = s.ref
				ids[e.Name] = s.ids[i]
			}
		}
	}
	if len(ids) != 6 {
		t.Fatalf("channels: %v", ids)
	}
	watch := func(name string) map[string]any {
		body, _ := json.Marshal(map[string]string{"provider": provider, "channel": ids[name]})
		req := httptest.NewRequest("POST", "/x", strings.NewReader(string(body))).WithContext(ctx)
		rec := httptest.NewRecorder()
		h.channelWatch(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), srv.URL) || strings.Contains(rec.Body.String(), "secret-user") {
			t.Fatalf("%s: the answer shows the address: %s", name, rec.Body)
		}
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	relay := func(url, rng string) *httptest.ResponseRecorder {
		parts := strings.Split(strings.TrimPrefix(url, watchPath), "/")
		req := httptest.NewRequest("GET", url, nil)
		req.SetPathValue("ticket", parts[0])
		req.SetPathValue("n", parts[1])
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		rec := httptest.NewRecorder()
		h.Relay(rec, req)
		return rec
	}

	for name, why := range map[string]string{"Ts": "ts", "Drm": "encrypted", "Dead": "gone", "Rtsp": "unchecked"} {
		if out := watch(name); out["playable"] != false || out["why"] != why {
			t.Errorf("%s: %v, want why %s", name, out, why)
		}
	}

	out := watch("Video")
	if out["playable"] != true || out["kind"] != "video" {
		t.Fatalf("video: %v", out)
	}
	rec := relay(out["url"].(string), "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "video/mp4" || !strings.Contains(rec.Body.String(), "ftyp") {
		t.Errorf("video relay: %d %s", rec.Code, rec.Header())
	}

	out = watch("Hls")
	if out["playable"] != true || out["kind"] != "hls" {
		t.Fatalf("hls: %v", out)
	}
	url := out["url"].(string)
	rec = relay(url, "")
	pl := rec.Body.String()
	if rec.Code != 200 || strings.Contains(pl, "http") || strings.Contains(pl, "seg1.ts") || strings.Contains(pl, "token=abc") || strings.Contains(pl, "ftp:") {
		t.Fatalf("playlist: %d\n%s", rec.Code, pl)
	}
	var lines []string
	for _, l := range strings.Split(pl, "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 2 || !strings.Contains(pl, `URI="1"`) {
		t.Fatalf("playlist lines %v\n%s", lines, pl)
	}
	prefix := url[:strings.LastIndex(url, "/")+1]
	if seg := relay(prefix+lines[0], ""); seg.Code != 200 || seg.Body.String() != "segment-one" || seg.Header().Get("Content-Type") != "video/mp2t" {
		t.Errorf("segment 1: %d %q", seg.Code, seg.Body)
	}
	if seg := relay(prefix+lines[1], ""); seg.Body.String() != "segment-two" {
		t.Errorf("segment 2: %d %q", seg.Code, seg.Body)
	}
	if key := relay(prefix+"1", ""); key.Body.String() != "0123456789abcdef" {
		t.Errorf("key: %q", key.Body)
	}
	// a number the playlist never named, an unknown ticket, a made-up number
	if r := relay(prefix+"99", ""); r.Code != 404 {
		t.Errorf("an address nobody named: %d", r.Code)
	}
	if r := relay(watchPath+"00000000000000000000000000000000/0", ""); r.Code != 404 {
		t.Errorf("an unknown ticket: %d", r.Code)
	}
	req := httptest.NewRequest("GET", "/x", nil)
	req.SetPathValue("ticket", prefix)
	req.SetPathValue("n", "abc")
	rr := httptest.NewRecorder()
	h.Relay(rr, req)
	if rr.Code != 404 {
		t.Errorf("a ticket number that is no number: %d", rr.Code)
	}

	// an unknown channel and an unknown stream
	if code := func() int {
		req := httptest.NewRequest("POST", "/x", strings.NewReader(`{"provider":"`+provider+`","channel":"nope"}`)).WithContext(ctx)
		rec := httptest.NewRecorder()
		h.channelWatch(rec, req)
		return rec.Code
	}(); code != 404 {
		t.Errorf("an unknown channel: %d", code)
	}
}

// The ticket list stays small, and an idle ticket is gone.
func TestWatchTicketsExpire(t *testing.T) {
	var c watchTickets
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	first := c.mint("http://a/", now)
	for i := 0; i < watchTicketsMax; i++ {
		c.mint("http://b/", now.Add(1))
	}
	if _, ok := c.resolve(first, 0, now.Add(2)); ok {
		t.Error("the oldest ticket should have made room")
	}
	id := c.mint("http://c/", now)
	if _, ok := c.resolve(id, 0, now.Add(watchTicketIdle+1)); ok {
		t.Error("an idle ticket still works")
	}
}
