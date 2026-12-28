package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

const providerTestList = "#EXTM3U\n#EXTINF:-1 tvg-id=\"a\" group-title=\"News\",Alpha\nhttp://s.example/a.ts\n#EXTINF:-1,Beta\nhttp://s.example/b.ts\n"

func providerHub(t *testing.T) (*Channels, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.m3u" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/page.html" {
			w.Write([]byte("<html>no</html>"))
			return
		}
		w.Write([]byte(providerTestList))
	}))
	t.Cleanup(srv.Close)
	return &Channels{Store: st, IPTV: &iptv.Fetcher{AllowLoopback: true}}, srv
}

func callProviders(h *Channels, fn http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if i := strings.Index(path, "/providers/"); i >= 0 {
		id, _, _ := strings.Cut(path[i+len("/providers/"):], "/")
		req.SetPathValue("id", id)
	}
	fn(rec, req)
	return rec
}

// A provider is added after its address answered with a list; the answer and
// the list never hold the login.
func TestIPTVProviderAddListEditRemove(t *testing.T) {
	h, srv := providerHub(t)
	withLogin := strings.Replace(srv.URL, "http://", "http://user:s3cret@", 1) + "/l.m3u?token=abc"

	rec := callProviders(h, h.addIPTVProvider, "POST", "/api/v1/channels/iptv/providers", `{"kind":"playlist","name":"Mine","url":"`+withLogin+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cret") || strings.Contains(rec.Body.String(), "abc") {
		t.Fatalf("add leaks the login: %s", rec.Body)
	}
	var added iptvProviderView
	json.Unmarshal(rec.Body.Bytes(), &added)
	if added.ID == 0 || added.Name != "Mine" || !added.WithLogin || added.Channels != 2 || added.Kind != "playlist" {
		t.Fatalf("view: %+v", added)
	}

	// the same address twice is refused
	rec = callProviders(h, h.addIPTVProvider, "POST", "/x", `{"kind":"playlist","name":"Again","url":"`+withLogin+`"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body)
	}

	rec = callProviders(h, h.iptvProviders, "GET", "/api/v1/channels/iptv/providers", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "s3cret") || strings.Contains(rec.Body.String(), "abc") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var list struct{ Providers []iptvProviderView }
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Providers) != 1 || list.Providers[0].ID != added.ID {
		t.Fatalf("list: %s", rec.Body)
	}

	// rename keeps the address (and its login); a new address is checked first
	rec = callProviders(h, h.editIPTVProvider, "PUT", "/api/v1/channels/iptv/providers/1", `{"name":"Renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	stored, _ := h.Store.IPTVProvider(context.Background(), added.ID)
	if stored.Name != "Renamed" || !strings.Contains(stored.Config, "s3cret") {
		t.Fatalf("stored: %+v", stored)
	}
	rec = callProviders(h, h.editIPTVProvider, "PUT", "/api/v1/channels/iptv/providers/1", `{"url":"`+srv.URL+`/missing.m3u"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("bad new address: %d %s", rec.Code, rec.Body)
	}
	stored, _ = h.Store.IPTVProvider(context.Background(), added.ID)
	if !strings.Contains(stored.Config, "s3cret") {
		t.Fatal("a failed edit changed the provider")
	}
	rec = callProviders(h, h.editIPTVProvider, "PUT", "/api/v1/channels/iptv/providers/1", `{"url":"`+srv.URL+`/other.m3u"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("new address: %d %s", rec.Code, rec.Body)
	}

	rec = callProviders(h, h.removeIPTVProvider, "DELETE", "/api/v1/channels/iptv/providers/1", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", rec.Code)
	}
	rec = callProviders(h, h.removeIPTVProvider, "DELETE", "/api/v1/channels/iptv/providers/1", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("remove twice: %d", rec.Code)
	}
}

// Nothing is stored for an address that does not answer, is no list, leads to
// this box, or is not http(s); an unknown type is refused.
func TestIPTVProviderAddRefusals(t *testing.T) {
	h, srv := providerHub(t)
	cases := map[string]struct {
		body string
		code int
	}{
		"missing":  {`{"kind":"playlist","url":"` + srv.URL + `/missing.m3u"}`, http.StatusBadGateway},
		"not list": {`{"kind":"playlist","url":"` + srv.URL + `/page.html"}`, http.StatusUnprocessableEntity},
		"scheme":   {`{"kind":"playlist","url":"file:///etc/passwd"}`, http.StatusBadRequest},
		"kind":     {`{"kind":"xtream","url":"` + srv.URL + `/l.m3u"}`, http.StatusBadRequest},
		"netcast":  {`{"kind":"netcast","url":"` + srv.URL + `/l.m3u"}`, http.StatusBadRequest},
		"no url":   {`{"kind":"playlist"}`, http.StatusBadRequest},
		"body":     {`nope`, http.StatusBadRequest},
	}
	for name, c := range cases {
		if rec := callProviders(h, h.addIPTVProvider, "POST", "/x", c.body); rec.Code != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// this box itself is refused when loopback is not allowed
	h.IPTV = iptv.NewFetcher()
	if rec := callProviders(h, h.addIPTVProvider, "POST", "/x", `{"kind":"playlist","url":"`+srv.URL+`/l.m3u"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("loopback: %d %s", rec.Code, rec.Body)
	}
	if list, _ := h.Store.IPTVProviders(context.Background()); len(list) != 0 {
		t.Fatalf("stored after refusals: %+v", list)
	}
}

// Only the checks of one provider: a good one answers with its channel count,
// a gone one says so without its address.
func TestIPTVProviderCheck(t *testing.T) {
	h, srv := providerHub(t)
	id, _ := h.Store.SaveIPTVProvider(context.Background(), store.IPTVProvider{Kind: "playlist", Name: "Ok", DisplayURL: "x", Config: `{"url":"` + srv.URL + `/l.m3u"}`})
	id2, _ := h.Store.SaveIPTVProvider(context.Background(), store.IPTVProvider{Kind: "playlist", Name: "Gone", DisplayURL: "x", Config: `{"url":"` + strings.Replace(srv.URL, "http://", "http://u:pw@", 1) + `/missing.m3u"}`})
	rec := callProviders(h, h.checkIPTVProvider, "POST", "/api/v1/channels/iptv/providers/"+itoa(id)+"/check", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channels":2`) {
		t.Fatalf("ok: %d %s", rec.Code, rec.Body)
	}
	rec = callProviders(h, h.checkIPTVProvider, "POST", "/api/v1/channels/iptv/providers/"+itoa(id2)+"/check", "")
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "pw") {
		t.Fatalf("gone: %d %s", rec.Code, rec.Body)
	}
}

func TestProviderNameDropsControlCharacters(t *testing.T) {
	if got := providerName("Movies\x00\n 24/7 ", "https://x.example/a.m3u"); got != "Movies 24/7" {
		t.Fatalf("name %q", got)
	}
	if got := providerName("\n\t", "https://x.example/a.m3u"); got != "x.example" {
		t.Fatalf("empty name falls back to the host, got %q", got)
	}
}

func TestSameAddress(t *testing.T) {
	const base = "https://u:p@mix.example/mix.m3u?x=1"
	for _, same := range []string{base, "HTTPS://u:p@MIX.example/mix.m3u?x=1", base + "#top", " " + base + " "} {
		if !sameAddress(base, same) {
			t.Errorf("%q should be the same list as %q", same, base)
		}
	}
	for _, other := range []string{"https://u:p@mix.example/Mix.m3u?x=1", "https://u:p@mix.example/mix.m3u?x=2", "http://u:p@mix.example/mix.m3u?x=1", "https://v:p@mix.example/mix.m3u?x=1"} {
		if sameAddress(base, other) {
			t.Errorf("%q is another list than %q", other, base)
		}
	}
}

// A file is kept as a source of its own: listed without its content, renamed
// but not given an address, replaced by another file, checked and removed;
// a bad file stores nothing.
func TestIPTVProviderFromAFile(t *testing.T) {
	h, _ := providerHub(t)
	ctx := context.Background()

	rec := callProviders(h, h.addIPTVFileProvider, "POST", "/api/v1/channels/iptv/providers/file?name=My+file", providerTestList)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	var added iptvProviderView
	json.Unmarshal(rec.Body.Bytes(), &added)
	if added.ID == 0 || added.Kind != "file" || added.Name != "My file" || added.Channels != 2 || added.Address != "" {
		t.Fatalf("view: %+v", added)
	}
	if strings.Contains(rec.Body.String(), "s.example") {
		t.Fatalf("the answer holds the list: %s", rec.Body)
	}

	rec = callProviders(h, h.iptvProviders, "GET", "/api/v1/channels/iptv/providers", "")
	if strings.Contains(rec.Body.String(), "s.example") || !strings.Contains(rec.Body.String(), `"kind":"file"`) {
		t.Fatalf("list: %s", rec.Body)
	}

	// the file has no address to change; renaming works
	if rec = callProviders(h, h.editIPTVProvider, "PUT", "/api/v1/channels/iptv/providers/1", `{"url":"http://x.example/l.m3u"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("address: %d %s", rec.Code, rec.Body)
	}
	if rec = callProviders(h, h.editIPTVProvider, "PUT", "/api/v1/channels/iptv/providers/1", `{"name":"Renamed"}`); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if stored, _ := h.Store.IPTVProvider(ctx, added.ID); stored.Name != "Renamed" || stored.Kind != "file" || !strings.Contains(stored.Config, "s.example") {
		t.Fatalf("stored: %+v", stored)
	}

	// replace: a bad file changes nothing, a good one is read from now on
	if rec = callProviders(h, h.replaceIPTVFile, "PUT", "/api/v1/channels/iptv/providers/1/file", "<html>no</html>"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("replace with a page: %d %s", rec.Code, rec.Body)
	}
	if rec = callProviders(h, h.replaceIPTVFile, "PUT", "/api/v1/channels/iptv/providers/1/file", "#EXTM3U\n#EXTINF:-1,Gamma\nhttp://s.example/c.ts\n"); rec.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body)
	}
	rec = callProviders(h, h.checkIPTVProvider, "POST", "/api/v1/channels/iptv/providers/1/check", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channels":1`) {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}

	// only a file has a file to replace
	callProviders(h, h.addIPTVProvider, "POST", "/x", `{"kind":"playlist","url":"`+"http://127.0.0.1:1/x.m3u"+`"}`)
	rec = callProviders(h, h.addIPTVFileProvider, "POST", "/api/v1/channels/iptv/providers/file", "not a list")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad file: %d %s", rec.Code, rec.Body)
	}
	if list, _ := h.Store.IPTVProviders(ctx); len(list) != 1 {
		t.Fatalf("a bad file was stored: %+v", list)
	}

	if rec = callProviders(h, h.removeIPTVProvider, "DELETE", "/api/v1/channels/iptv/providers/1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", rec.Code)
	}
}

// A source from a file opens like any other and is listed as a source.
func TestIPTVFileSourceOpensAndIsListed(t *testing.T) {
	h, _ := providerHub(t)
	ctx := context.Background()
	admin, _ := h.Store.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	rec := callProviders(h, h.addIPTVFileProvider, "POST", "/api/v1/channels/iptv/providers/file?name=F", providerTestList)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	n := &Netcast{Channels: h}
	rec = callAs(n.sources, admin, "GET", "/api/v1/netcast/sources", "")
	if !strings.Contains(rec.Body.String(), `"kind":"file"`) || strings.Contains(rec.Body.String(), "s.example") {
		t.Fatalf("sources: %s", rec.Body)
	}
	rec = callAs(n.read, admin, "POST", "/api/v1/netcast/read", `{"id":"p:1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	var l struct {
		Channels []struct{ Name string }
	}
	json.Unmarshal(rec.Body.Bytes(), &l)
	if len(l.Channels) != 2 || l.Channels[0].Name != "Alpha" || strings.Contains(rec.Body.String(), "a.ts") {
		t.Fatalf("list: %s", rec.Body)
	}
}
