package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const adultTestList = "#EXTM3U\n" +
	"#EXTINF:-1 tvg-id=\"news\" group-title=\"DE | News\",Nachrichten\nhttp://s.example/n.ts\n" +
	"#EXTINF:-1 group-title=\"XXX | After Dark\",After Dark 01\nhttp://s.example/x1.ts\n" +
	"#EXTINF:-1 group-title=\"Sonstiges\",Hustler TV\nhttp://s.example/x2.ts\n" +
	"#EXTINF:-1 group-title=\"Sonstiges\",Wetter\nhttp://s.example/w.ts\n"

type libraryEnv struct {
	h      *Netcast
	st     *store.Store
	viewer store.User
	admin  store.User
}

func newLibraryEnv(t *testing.T) *libraryEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	viewer, _ := st.CreateUser(ctx, store.User{Name: "Kid", Role: store.RoleUser})
	admin, _ := st.CreateUser(ctx, store.User{Name: "Parent", Role: store.RoleAdmin})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(adultTestList)) }))
	t.Cleanup(srv.Close)
	if _, err := st.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: srv.URL + "/l.m3u", Config: `{"url":"` + srv.URL + `/l.m3u"}`}); err != nil {
		t.Fatal(err)
	}
	ch := &Channels{Store: st, WC: mock.New(), IPTV: &iptv.Fetcher{AllowLoopback: true}}
	return &libraryEnv{h: &Netcast{Channels: ch}, st: st, viewer: viewer, admin: admin}
}

func (e *libraryEnv) call(u store.User, fn http.HandlerFunc, method, path, body string, pathID string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(httpx.WithUser(req.Context(), u))
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	fn(rec, req)
	return rec
}

func (e *libraryEnv) open(t *testing.T, u store.User) (token string, channels []IPTVChannel, groups []iptvGroup) {
	t.Helper()
	rec := e.call(u, e.h.read, "POST", "/api/v1/netcast/read", `{"id":"p:1"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token    string
		Channels []IPTVChannel
		Groups   []iptvGroup
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token, out.Channels, out.Groups
}

// A playlist a person added is a provider the Channels screen can open, and
// its channels carry the identity favourites name them by.
func TestStoredPlaylistIsBrowsable(t *testing.T) {
	e := newLibraryEnv(t)
	rec := e.call(e.admin, e.h.sources, "GET", "/api/v1/netcast/sources", "", "")
	var src struct {
		Available bool
		Sources   []NetcastSourceView
	}
	json.Unmarshal(rec.Body.Bytes(), &src)
	var mine *NetcastSourceView
	for i, s := range src.Sources {
		if s.ID == "p:1" {
			mine = &src.Sources[i]
		}
	}
	if !src.Available || mine == nil || mine.Ref != "p:1" || mine.State != "ready" || mine.Kind != "playlist" || len(src.Sources) != 4 {
		t.Fatalf("sources: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "/l.m3u?") || strings.Contains(rec.Body.String(), "config") {
		t.Fatalf("the sources leak the config: %s", rec.Body)
	}
	_, chs, _ := e.open(t, e.admin)
	if len(chs) != 4 || chs[0].Ref != "t:news" || !strings.HasPrefix(chs[3].Ref, "h:") {
		t.Fatalf("channels: %+v", chs)
	}
	if rec := e.call(e.admin, e.h.read, "POST", "/x", `{"id":"p:99"}`, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown provider: %d", rec.Code)
	}
}

// Adult groups are enforced by the backend: a profile without the permission
// gets a list without them and no route gives out their channels.
func TestAdultIsLeftOutForAProfileThatMayNotSeeIt(t *testing.T) {
	e := newLibraryEnv(t)
	token, chs, groups := e.open(t, e.viewer)
	if len(chs) != 2 {
		t.Fatalf("viewer's channels: %+v", chs)
	}
	for _, c := range chs {
		if strings.Contains(c.Name, "After Dark") || strings.Contains(c.Name, "Hustler") {
			t.Fatalf("adult channel given out: %+v", c)
		}
	}
	for _, g := range groups {
		if strings.Contains(g.Name, "XXX") {
			t.Fatalf("adult group given out: %+v", g)
		}
	}
	// the numbers of the hidden channels are still refused
	for _, id := range []string{"1", "2"} {
		if rec := e.call(e.viewer, e.h.play, "POST", "/p", `{"token":"`+token+`","id":`+id+`}`, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("play %s: %d", id, rec.Code)
		}
		if rec := e.call(e.viewer, e.h.logo, "GET", "/l?token="+token+"&id="+id, "", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("logo %s: %d", id, rec.Code)
		}
	}
	rec := e.call(e.viewer, e.h.guideHandler, "POST", "/g", `{"token":"`+token+`","ids":[0,1,2,3]}`, "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"1"`) || strings.Contains(rec.Body.String(), `"2"`) {
		t.Fatalf("guide: %d %s", rec.Code, rec.Body)
	}
	// another profile's token is no way round it
	if rec := e.call(e.admin, e.h.play, "POST", "/p", `{"token":"`+token+`","id":1}`, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's list: %d", rec.Code)
	}

	// a viewer an admin allowed
	allowed := e.viewer
	allowed.Overrides = map[string]bool{"iptv.adult": true}
	_, chs, groups = e.open(t, allowed)
	if len(chs) != 4 {
		t.Fatalf("allowed viewer's channels: %+v", chs)
	}
	adult := 0
	for _, c := range chs {
		if c.Adult {
			adult++
		}
	}
	var group bool
	for _, g := range groups {
		group = group || (g.Adult && strings.Contains(g.Name, "XXX"))
	}
	if adult != 2 || !group {
		t.Fatalf("adult flags: %d %v", adult, group)
	}
	// the admin may too
	if _, chs, _ = e.open(t, e.admin); len(chs) != 4 {
		t.Fatalf("admin's channels: %+v", chs)
	}
}

func TestLibraryRoutes(t *testing.T) {
	e := newLibraryEnv(t)
	u := e.viewer
	get := func() (out struct {
		Folders    []libraryFolder
		Favourites []libraryFavourite
		Recent     []libraryPlay
		Hidden     []libraryHidden
		AdultOK    bool `json:"adultAllowed"`
	}) {
		t.Helper()
		rec := e.call(u, e.h.library, "GET", "/api/v1/netcast/library", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("library: %d %s", rec.Code, rec.Body)
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	expect := func(rec *httptest.ResponseRecorder, code int) {
		t.Helper()
		if rec.Code != code {
			t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, code)
		}
	}

	rec := e.call(u, e.h.libraryFolderCreate, "POST", "/f", `{"name":" News "}`, "")
	expect(rec, 200)
	var f libraryFolder
	json.Unmarshal(rec.Body.Bytes(), &f)
	if f.Name != "News" || f.ID == 0 {
		t.Fatalf("folder: %+v", f)
	}
	expect(e.call(u, e.h.libraryFolderCreate, "POST", "/f", `{"name":"News"}`, ""), 409)
	expect(e.call(u, e.h.libraryFolderCreate, "POST", "/f", `{"name":"  "}`, ""), 400)

	expect(e.call(u, e.h.libraryFavourite, "POST", "/fav", `{"provider":"p:1","channel":"t:news","name":"Nachrichten","on":true}`, ""), 204)
	expect(e.call(u, e.h.libraryMove, "POST", "/mv", `{"provider":"p:1","channel":"t:news","folderId":`+itoa(f.ID)+`}`, ""), 204)
	expect(e.call(u, e.h.libraryMove, "POST", "/mv", `{"provider":"p:1","channel":"t:news","folderId":999}`, ""), 404)
	expect(e.call(u, e.h.libraryMove, "POST", "/mv", `{"provider":"p:1","channel":"t:nope","folderId":0}`, ""), 404)
	// a malformed provider reference is refused
	expect(e.call(u, e.h.libraryFavourite, "POST", "/fav", `{"provider":"../etc","channel":"x","on":true}`, ""), 400)
	expect(e.call(u, e.h.libraryFavourite, "POST", "/fav", `{"provider":"p:1","channel":"","on":true}`, ""), 400)
	// a folder of another profile
	other := e.call(e.admin, e.h.libraryFolderCreate, "POST", "/f", `{"name":"Mine"}`, "")
	var of libraryFolder
	json.Unmarshal(other.Body.Bytes(), &of)
	expect(e.call(u, e.h.libraryMove, "POST", "/mv", `{"provider":"p:1","channel":"t:news","folderId":`+itoa(of.ID)+`}`, ""), 404)
	expect(e.call(u, e.h.libraryFolderDelete, "DELETE", "/f/"+itoa(of.ID), "", itoa(of.ID)), 404)

	lib := get()
	if len(lib.Folders) != 1 || len(lib.Favourites) != 1 || lib.Favourites[0].FolderID != f.ID || lib.AdultOK {
		t.Fatalf("library: %+v", lib)
	}

	// a migrated favourite gets its real identity
	e.st.AddIPTVFavourite(context.Background(), u.ID, store.IPTVFavourite{Provider: "p:1", Channel: "name:Wetter", Name: "Wetter"})
	expect(e.call(u, e.h.libraryRekey, "POST", "/rk", `{"provider":"p:1","name":"Wetter","channel":"h:abc"}`, ""), 204)
	found := false
	for _, fv := range get().Favourites {
		found = found || fv.Channel == "h:abc"
	}
	if !found {
		t.Fatalf("rekey: %+v", get().Favourites)
	}

	expect(e.call(u, e.h.libraryHide, "POST", "/h", `{"kind":"group","provider":"p:1","key":"DE | News","name":"DE | News","hidden":true}`, ""), 204)
	expect(e.call(u, e.h.libraryHide, "POST", "/h", `{"kind":"channel","provider":"p:1","key":"t:news","name":"Nachrichten","hidden":true}`, ""), 204)
	expect(e.call(u, e.h.libraryHide, "POST", "/h", `{"kind":"channel","provider":"p:1","key":"","hidden":true}`, ""), 400)
	expect(e.call(u, e.h.libraryHide, "POST", "/h", `{"kind":"other","provider":"p:1","key":"x","hidden":true}`, ""), 400)
	if len(get().Hidden) != 2 {
		t.Fatalf("hidden: %+v", get().Hidden)
	}
	expect(e.call(u, e.h.libraryHide, "POST", "/h", `{"kind":"channel","provider":"p:1","key":"t:news","hidden":false}`, ""), 204)
	if len(get().Hidden) != 1 {
		t.Fatalf("after unhide: %+v", get().Hidden)
	}

	// deleting a folder keeps its channels, in "No folder"
	expect(e.call(u, e.h.libraryFolderRename, "PUT", "/f/x", `{"name":"Nachrichten"}`, itoa(f.ID)), 204)
	expect(e.call(u, e.h.libraryFolderDelete, "DELETE", "/f/x", "", itoa(f.ID)), 204)
	lib = get()
	if len(lib.Folders) != 0 || len(lib.Favourites) != 2 || lib.Favourites[0].FolderID != 0 {
		t.Fatalf("after delete: %+v", lib)
	}
	expect(e.call(u, e.h.libraryFavourite, "POST", "/fav", `{"provider":"p:1","channel":"t:news","on":false}`, ""), 204)
	if len(get().Favourites) != 1 {
		t.Fatalf("after unstar: %+v", get().Favourites)
	}
}

// Playing from the screen is noted in the profile's history with the
// channel's identity.
func TestPlayRecordsHistory(t *testing.T) {
	e := newLibraryEnv(t)
	token, _, _ := e.open(t, e.viewer)
	if rec := e.call(e.viewer, e.h.play, "POST", "/p", `{"token":"`+token+`","id":0}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("play: %d %s", rec.Code, rec.Body)
	}
	hist, _ := e.st.IPTVHistory(context.Background(), e.viewer.ID)
	if len(hist) != 1 || hist[0].Provider != "p:1" || hist[0].Channel != "t:news" || hist[0].Name != "Nachrichten" {
		t.Fatalf("history: %+v", hist)
	}
}

// Search leaves adult channels out for a profile that may not see them.
func TestSearchLeavesAdultOut(t *testing.T) {
	m := mock.New()
	m.AddBigData("http://127.0.0.1:1/guide.xml")
	h := &Netcast{Channels: &Channels{WC: m}}
	viewer := store.User{ID: 1, Role: store.RoleUser}
	admin := store.User{ID: 2, Role: store.RoleAdmin}
	ctx := context.Background()
	got, err := h.Search(httpx.WithUser(ctx, admin), "after dark")
	if err != nil || len(got) == 0 {
		t.Fatalf("the admin finds them: %v %v", got, err)
	}
	got, err = h.Search(httpx.WithUser(ctx, viewer), "after dark")
	if err != nil || len(got) != 0 {
		t.Fatalf("the viewer must not: %v %v", got, err)
	}
}

// A folder becomes a list the Bouquets tab can plan from: its favourites,
// found in the profile's own open lists, adult channels left out for a
// profile that may not see them, and never another profile's folder.
func TestFolderList(t *testing.T) {
	e := newLibraryEnv(t)
	ctx := context.Background()
	_, chs, _ := e.open(t, e.admin)
	ref := map[string]string{}
	for _, c := range chs {
		ref[c.Name] = c.Ref
	}
	for _, u := range []store.User{e.viewer, e.admin} {
		f, err := e.st.CreateIPTVFolder(ctx, u.ID, "News")
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"Nachrichten", "Hustler TV", "Wetter"} {
			if err := e.st.AddIPTVFavourite(ctx, u.ID, store.IPTVFavourite{Provider: "p:1", Channel: ref[n], Name: n, FolderID: f.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}
	folderOf := func(u store.User) string {
		fs, _ := e.st.IPTVFolders(ctx, u.ID)
		return strconv.FormatInt(fs[0].ID, 10)
	}
	type listed struct {
		Token            string
		Name             string
		Channels         []IPTVChannel
		Missing          []string
		MissingProviders []string
		Held             int
		FolderID         int64
	}
	get := func(u store.User, id string) (*httptest.ResponseRecorder, listed) {
		rec := e.call(u, e.h.libraryFolderList, "POST", "/f", "", id)
		var out listed
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// the viewer opened the list first, so it is there to take channels from
	e.open(t, e.viewer)
	rec, out := get(e.viewer, folderOf(e.viewer))
	if rec.Code != http.StatusOK || out.Name != "News" || len(out.Channels) != 2 || out.Token == "" {
		t.Fatalf("viewer's folder: %d %s", rec.Code, rec.Body)
	}
	for _, c := range out.Channels {
		if strings.Contains(c.Name, "Hustler") {
			t.Fatalf("adult channel given out: %+v", c)
		}
	}
	if len(out.Missing) != 0 {
		t.Fatalf("a channel left out for the adult filter is not 'missing': %v", out.Missing)
	}
	// ... but it is counted, so the page can say that one was left out
	if out.Held != 1 || out.FolderID == 0 {
		t.Fatalf("held/folderId: %d %d", out.Held, out.FolderID)
	}
	// numbers refer to the new list, which the same profile can use
	if s, ok := e.h.Channels.iptvSession(out.Token, e.viewer); !ok || len(s.pl.Entries) != 2 || len(s.refs) != 2 || matchKey(s, 0) != "p:1\x00"+s.refs[0] {
		t.Fatalf("session not kept as expected")
	}
	// not another profile's folder, not another profile's token
	if rec, _ := get(e.admin, folderOf(e.viewer)); rec.Code != http.StatusNotFound {
		t.Fatalf("someone else's folder: %d", rec.Code)
	}
	if _, ok := e.h.Channels.iptvSession(out.Token, e.admin); ok {
		t.Fatal("token usable by another profile")
	}
	// a channel whose list is not open is reported, not guessed
	e2 := newLibraryEnv(t)
	f, _ := e2.st.CreateIPTVFolder(ctx, e2.admin.ID, "X")
	_ = e2.st.AddIPTVFavourite(ctx, e2.admin.ID, store.IPTVFavourite{Provider: "p:1", Channel: "t:news", Name: "Nachrichten", FolderID: f.ID})
	rec = e2.call(e2.admin, e2.h.libraryFolderList, "POST", "/f", "", strconv.FormatInt(f.ID, 10))
	var gone listed
	json.Unmarshal(rec.Body.Bytes(), &gone)
	if rec.Code != http.StatusOK || len(gone.Channels) != 0 || len(gone.Missing) != 1 || len(gone.MissingProviders) != 1 || gone.MissingProviders[0] != "p:1" {
		t.Fatalf("closed list: %d %s", rec.Code, rec.Body)
	}
}

// A folder can hold the same channel from two providers; the page warns, since
// the bouquet made from it would hold it twice.
func TestDuplicateNames(t *testing.T) {
	es := []iptv.Entry{{Name: "Das Erste"}, {Name: "ZDF"}, {Name: " das erste "}, {Name: "ZDF"}, {Name: "ZDF"}, {Name: ""}, {Name: ""}}
	got := duplicateNames(es)
	if len(got) != 2 || got[0] != "das erste" || got[1] != "ZDF" {
		t.Fatalf("duplicates: %q", got)
	}
	if d := duplicateNames(nil); d == nil || len(d) != 0 {
		t.Fatalf("none must be an empty list, not null: %#v", d)
	}
}
