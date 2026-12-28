package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// A radio tile names the song the stream sends; a TV channel is never opened,
// a second look within the keeping time does not open the stream again, and
// another profile's token is no way in.
func TestRadioTitles(t *testing.T) {
	var opened atomic.Int32
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/l.m3u":
			w.Write([]byte("#EXTM3U\n#EXTINF:-1 radio=\"true\" group-title=\"Radio\",Station A\n" + base + "/a\n" +
				"#EXTINF:-1 radio=\"true\" group-title=\"Radio\",Station B\n" + base + "/b\n" +
				"#EXTINF:-1 group-title=\"TV\",Channel\n" + base + "/tv\n"))
		case "/a":
			opened.Add(1)
			w.Header().Set("icy-metaint", "16")
			body := "StreamTitle='Nice Song';"
			w.Write(make([]byte, 16))
			w.Write([]byte{2})
			w.Write(append([]byte(body), make([]byte, 32-len(body))...))
			w.Write(make([]byte, 16))
		default:
			w.Write([]byte("audio"))
		}
	}))
	defer srv.Close()
	base = srv.URL
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	admin, _ := st.CreateUser(ctx, store.User{Name: "Parent", Role: store.RoleAdmin})
	other, _ := st.CreateUser(ctx, store.User{Name: "Kid", Role: store.RoleUser})
	if _, err := st.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: srv.URL + "/l.m3u", Config: `{"url":"` + srv.URL + `/l.m3u"}`}); err != nil {
		t.Fatal(err)
	}
	e := &libraryEnv{h: &Netcast{Channels: &Channels{Store: st, WC: mock.New(), IPTV: &iptv.Fetcher{AllowLoopback: true}}}, st: st, admin: admin, viewer: other}
	token, chs, _ := e.open(t, admin)
	if len(chs) != 3 || !chs[0].Radio || chs[2].Radio {
		t.Fatalf("channels: %+v", chs)
	}
	ask := func(u store.User, ids string) (int, []radioTitleOut) {
		rec := e.call(u, e.h.radioTitles, "POST", "/r", `{"token":"`+token+`","ids":`+ids+`}`, "")
		var out struct{ Titles []radioTitleOut }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Titles
	}
	code, titles := ask(admin, "[0,1,2]")
	if code != http.StatusOK || len(titles) != 1 || titles[0].ID != 0 || titles[0].Title != "Nice Song" {
		t.Fatalf("titles: %d %+v", code, titles)
	}
	if _, titles = ask(admin, "[0]"); len(titles) != 1 || opened.Load() != 1 {
		t.Errorf("the second look opened the stream again: %d", opened.Load())
	}
	if code, _ = ask(other, "[0]"); code != http.StatusGone {
		t.Errorf("another profile's token: %d", code)
	}
	if code, _ = ask(admin, "[99]"); code != http.StatusBadRequest {
		t.Errorf("unknown id: %d", code)
	}
	if code, _ = ask(admin, "[]"); code != http.StatusBadRequest {
		t.Errorf("no ids: %d", code)
	}
}
