package hubs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
)

const (
	xtTestUser = "alice"
	xtTestPass = "s3cr3t-pw"
)

// xtreamEnv is the library environment plus a made-up Xtream account; guideCalls
// counts the per-channel guide calls it got.
func xtreamEnv(t *testing.T) (*libraryEnv, string, *atomic.Int32) {
	t.Helper()
	e := newLibraryEnv(t)
	var guideCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("username") != xtTestUser || q.Get("password") != xtTestPass {
			fmt.Fprint(w, `{"user_info":{"auth":0}}`)
			return
		}
		switch {
		case r.URL.Path == "/xmltv.php":
			fmt.Fprint(w, `<tv></tv>`)
		case q.Get("action") == "get_live_categories":
			fmt.Fprint(w, `[{"category_id":"1","category_name":"News"}]`)
		case q.Get("action") == "get_live_streams":
			fmt.Fprint(w, `[{"name":"Das Erste","stream_id":101,"epg_channel_id":"ard.de","category_id":"1"},{"name":"No Guide","stream_id":102,"category_id":"1"}]`)
		case q.Get("action") == "get_simple_data_table":
			guideCalls.Add(1)
			if q.Get("stream_id") != "101" {
				fmt.Fprint(w, `{"epg_listings":[]}`)
				return
			}
			now := time.Now()
			title := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
			fmt.Fprintf(w, `{"epg_listings":[{"title":%q,"start_timestamp":"%d","stop_timestamp":"%d"},{"title":%q,"start_timestamp":"%d","stop_timestamp":"%d"}]}`,
				title("Tagesschau"), now.Add(-30*time.Minute).Unix(), now.Add(30*time.Minute).Unix(),
				title("Wetter"), now.Add(30*time.Minute).Unix(), now.Add(40*time.Minute).Unix())
		default:
			fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return e, srv.URL, &guideCalls
}

func (e *libraryEnv) addXtream(t *testing.T, host string) iptvProviderView {
	t.Helper()
	body := fmt.Sprintf(`{"kind":"xtream","name":"Acme","host":%q,"username":%q,"password":%q}`, host, xtTestUser, xtTestPass)
	rec := e.call(e.admin, e.h.Channels.addIPTVProvider, "POST", "/api/v1/channels/iptv/providers", body, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	var v iptvProviderView
	json.Unmarshal(rec.Body.Bytes(), &v)
	return v
}

// The login is read once before anything is stored, and never comes back.
func TestXtreamProviderAddKeepsLoginOnTheServer(t *testing.T) {
	e, host, _ := xtreamEnv(t)
	ch := e.h.Channels
	v := e.addXtream(t, host)
	if v.Kind != "xtream" || v.Channels != 2 || !v.WithLogin || v.Address != host || v.ID == 0 {
		t.Fatalf("view: %+v", v)
	}
	rec := e.call(e.admin, ch.iptvProviders, "GET", "/api/v1/channels/iptv/providers", "", "")
	for _, secret := range []string{xtTestPass, xtTestUser} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("the list leaks the login: %s", rec.Body)
		}
	}
	if !strings.Contains(rec.Body.String(), `"kind":"xtream"`) {
		t.Fatalf("list: %s", rec.Body)
	}

	// the same account twice
	body := fmt.Sprintf(`{"kind":"xtream","host":%q,"username":%q,"password":"x"}`, host, xtTestUser)
	if rec := e.call(e.admin, ch.addIPTVProvider, "POST", "/x", body, ""); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body)
	}
	// a wrong password: refused, stored nowhere, not echoed
	body = fmt.Sprintf(`{"kind":"xtream","host":%q,"username":"bob","password":"hunter2"}`, host)
	rec = e.call(e.admin, ch.addIPTVProvider, "POST", "/x", body, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeIPTVLogin) ||
		strings.Contains(rec.Body.String(), "hunter2") || strings.Contains(rec.Body.String(), "bob") {
		t.Fatalf("wrong login: %d %s", rec.Code, rec.Body)
	}
	// not usable at all
	for name, b := range map[string]string{
		"scheme":   `{"kind":"xtream","host":"javascript:alert(1)","username":"a","password":"b"}`,
		"login in": `{"kind":"xtream","host":"http://u:p@h.example","username":"a","password":"b"}`,
		"no pass":  `{"kind":"xtream","host":"http://h.example","username":"a"}`,
	} {
		if rec := e.call(e.admin, ch.addIPTVProvider, "POST", "/x", b, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if list, _ := e.st.IPTVProviders(context.Background()); len(list) != 2 { // the playlist + the one Xtream
		t.Fatalf("stored: %+v", list)
	}

	// edit: the empty password keeps the stored one; a wrong new one changes nothing
	id := fmt.Sprint(v.ID)
	rec = e.call(e.admin, ch.editIPTVProvider, "PUT", "/x", `{"name":"Renamed","xmltv":true}`, id)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), xtTestPass) || !strings.Contains(rec.Body.String(), `"xmltv":true`) {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	rec = e.call(e.admin, ch.editIPTVProvider, "PUT", "/x", `{"password":"wrong-pw"}`, id)
	if rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "wrong-pw") {
		t.Fatalf("wrong new password: %d %s", rec.Code, rec.Body)
	}
	stored, _ := e.st.IPTVProvider(context.Background(), v.ID)
	c, err := iptvprovider.ParseXtreamConfig(stored.Config)
	if err != nil || c.Password != xtTestPass || !c.XMLTV || stored.Name != "Renamed" || stored.DisplayURL != host {
		t.Fatalf("stored: %+v %v", stored, err)
	}

	// check answers the count, or the refused login
	rec = e.call(e.admin, ch.checkIPTVProvider, "POST", "/x", "", id)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channels":2`) {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
}

// An Xtream account is browsable like any provider and its channel's guide is
// asked of the account on demand — once per few minutes — without any address
// or login on the way out.
func TestXtreamChannelsAndGuideOnDemand(t *testing.T) {
	e, host, calls := xtreamEnv(t)
	v := e.addXtream(t, host)
	ref := fmt.Sprintf("p:%d", v.ID)

	rec := e.call(e.admin, e.h.sources, "GET", "/api/v1/netcast/sources", "", "")
	if !strings.Contains(rec.Body.String(), `"ref":"`+ref+`"`) || !strings.Contains(rec.Body.String(), `"kind":"xtream"`) {
		t.Fatalf("sources: %s", rec.Body)
	}
	rec = e.call(e.admin, e.h.read, "POST", "/x", fmt.Sprintf(`{"id":%q}`, ref), "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), xtTestPass) || strings.Contains(rec.Body.String(), "/live/") {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Token    string
		Channels []IPTVChannel
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Channels) != 2 || list.Channels[0].Ref != "x:101" || list.Channels[0].Group != "News" {
		t.Fatalf("channels: %+v", list.Channels)
	}

	guide := func(id int) map[string]any {
		rec := e.call(e.admin, e.h.guideChannel, "POST", "/x", fmt.Sprintf(`{"token":%q,"id":%d}`, list.Token, id), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("guide: %d %s", rec.Code, rec.Body)
		}
		for _, secret := range []string{xtTestPass, xtTestUser, host, "get_simple_data_table"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("the guide answer leaks %q: %s", secret, rec.Body)
			}
		}
		var o map[string]any
		json.Unmarshal(rec.Body.Bytes(), &o)
		return o
	}
	o := guide(0)
	progs, _ := o["programmes"].([]any)
	src, _ := o["source"].(map[string]any)
	if len(progs) != 2 || progs[0].(map[string]any)["title"] != "Tagesschau" || src["name"] != "Acme" {
		t.Fatalf("guide: %v", o)
	}
	guide(0)
	if calls.Load() != 1 {
		t.Fatalf("the account was asked %d times for one channel", calls.Load())
	}
	// a channel the account has no programme for is marked, not refused
	o = guide(1)
	if p, _ := o["programmes"].([]any); len(p) != 0 {
		t.Fatalf("no guide: %v", o)
	}
}

// xmltv.php is a guide source only once the switch is on, and only the
// handle (not its address, which holds the login) is shown.
func TestXtreamXMLTVIsAnOptionalGuideSource(t *testing.T) {
	e, host, _ := xtreamEnv(t)
	v := e.addXtream(t, host)
	ctx := context.Background()
	if got := e.h.xtreamGuideSources(ctx); len(got) != 0 {
		t.Fatalf("off by default: %+v", got)
	}
	e.call(e.admin, e.h.Channels.editIPTVProvider, "PUT", "/x", `{"xmltv":true}`, fmt.Sprint(v.ID))
	got := e.h.xtreamGuideSources(ctx)
	if len(got) != 1 || got[0].Name != "Acme" || !strings.HasPrefix(got[0].URL, host+"/xmltv.php?") {
		t.Fatalf("on: %+v", got)
	}
	if id := got[0].ID(); strings.Contains(id, xtTestPass) || strings.Contains(id, "xmltv") {
		t.Fatalf("handle: %s", id)
	}
	if all := e.h.guideSources(ctx); len(all) == 0 {
		t.Fatal("guideSources lacks it")
	}
	e.call(e.admin, e.h.Channels.editIPTVProvider, "PUT", "/x", `{"xmltv":false}`, fmt.Sprint(v.ID))
	if got := e.h.xtreamGuideSources(ctx); len(got) != 0 {
		t.Fatalf("off again: %+v", got)
	}
}
