package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type sourceListBody struct {
	Sources []struct {
		Ref      string  `json:"ref"`
		Name     string  `json:"name"`
		Hidden   bool    `json:"hidden"`
		Profiles []int64 `json:"profiles"`
	} `json:"sources"`
}

func callAs(h http.HandlerFunc, u store.User, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(httpx.WithUser(req.Context(), u))
	h(rec, req)
	return rec
}

// Order, hidden and "who sees it" decide what a profile is given: the list of
// sources, a read, and what search looks in. Manage sources still shows all.
func TestSourceSettingsAreEnforced(t *testing.T) {
	h, srv := providerHub(t)
	ctx := context.Background()
	admin, _ := h.Store.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	kid, _ := h.Store.CreateUser(ctx, store.User{Name: "Kid", Role: store.RoleUser})
	n := &Netcast{Channels: h}
	var refs []string
	for _, name := range []string{"One", "Two", "Three"} {
		rec := callProviders(h, h.addIPTVProvider, "POST", "/api/v1/channels/iptv/providers", `{"kind":"playlist","name":"`+name+`","url":"`+srv.URL+`/`+strings.ToLower(name)+`.m3u"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("add %s: %d %s", name, rec.Code, rec.Body)
		}
		var p struct{ Ref string }
		json.Unmarshal(rec.Body.Bytes(), &p)
		refs = append(refs, p.Ref)
	}
	names := func(u store.User) string {
		rec := callAs(n.sources, u, "GET", "/api/v1/netcast/sources", "")
		var got sourceListBody
		json.Unmarshal(rec.Body.Bytes(), &got)
		var out []string
		for _, s := range got.Sources {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(kid); got != "One,Three,Two" && got != "One,Two,Three" {
		t.Fatalf("without settings every source is shown: %q", got)
	}

	// Three first, Two hidden, One for Anna only.
	body := `{"sources":[{"ref":"` + refs[2] + `"},{"ref":"` + refs[1] + `","hidden":true},{"ref":"` + refs[0] + `","profiles":[` + itoa(admin.ID) + `]}]}`
	if rec := callAs(n.sourceSettingsPut, admin, "PUT", "/api/v1/netcast/source-settings", body); rec.Code != http.StatusNoContent {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if got := names(admin); got != "Three,One" {
		t.Fatalf("admin sees %q", got)
	}
	if got := names(kid); got != "Three" {
		t.Fatalf("the kid sees %q", got)
	}
	// a read of a source the profile does not see is refused; a visible one opens
	read := func(u store.User, ref string) int {
		return callAs(n.read, u, "POST", "/api/v1/netcast/read", `{"id":"`+ref+`"}`).Code
	}
	if c := read(kid, refs[0]); c != http.StatusNotFound {
		t.Fatalf("a source for Anna only, read by the kid: %d", c)
	}
	if c := read(kid, refs[1]); c != http.StatusNotFound {
		t.Fatalf("a hidden source: %d", c)
	}
	if c := read(kid, refs[2]); c != http.StatusOK {
		t.Fatalf("a shown source: %d", c)
	}
	// Manage sources lists all of them, in the order chosen, with the switches
	rec := callAs(n.sourceSettingsGet, admin, "GET", "/api/v1/netcast/source-settings", "")
	var all sourceListBody
	json.Unmarshal(rec.Body.Bytes(), &all)
	if len(all.Sources) != 3 || all.Sources[0].Name != "Three" || !all.Sources[1].Hidden || len(all.Sources[2].Profiles) != 1 {
		t.Fatalf("manage list: %s", rec.Body)
	}
	// refusals: an unknown source, an unknown profile, nothing at all
	for _, bad := range []string{`{"sources":[{"ref":"p:999"}]}`, `{"sources":[{"ref":"` + refs[0] + `","profiles":[999]}]}`, `{"sources":[]}`, `{"sources":[{"ref":"` + refs[0] + `"},{"ref":"` + refs[0] + `"}]}`} {
		if rec := callAs(n.sourceSettingsPut, admin, "PUT", "/api/v1/netcast/source-settings", bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, rec.Code)
		}
	}
	// removing a source takes its setting along
	h.Store.DeleteIPTVProvider(ctx, 1)
	if set, _ := h.Store.IPTVSourceSettings(ctx); len(set) != 2 {
		t.Fatalf("settings after a removal: %v", set)
	}
}

func TestIPTVBackupSourceSettings(t *testing.T) {
	ctx := context.Background()
	src := openIPTVBackupStore(t)
	anna, _ := src.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	pid, _ := src.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://tv.example/l.m3u"}`})
	src.PutIPTVSourceSettings(ctx, []store.IPTVSourceSetting{
		{Ref: "netcast:lgat", Position: 1, Hidden: true},
		{Ref: "p:" + itoa(pid), Position: 2, Profiles: []int64{anna.ID}},
	})
	b := &IPTVBackup{Store: src}
	items, _ := b.Items(ctx)
	if len(items) != 1 || items[0].ID != "sources" {
		t.Fatalf("items: %+v", items)
	}
	raw, _ := b.Export(ctx, nil)
	if strings.Contains(string(raw), `"p:`) {
		t.Fatalf("a database id in the backup: %s", raw)
	}
	dst := openIPTVBackupStore(t)
	anna2, _ := dst.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	pid2, _ := dst.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://tv.example/l.m3u"}`})
	for i := 0; i < 2; i++ {
		if err := (&IPTVBackup{Store: dst}).Restore(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := dst.IPTVSourceSettings(ctx)
	mine := got["p:"+itoa(pid2)]
	if len(got) != 2 || !got["netcast:lgat"].Hidden || mine.Position != 2 || len(mine.Profiles) != 1 || mine.Profiles[0] != anna2.ID {
		t.Fatalf("restored: %+v", got)
	}
}
