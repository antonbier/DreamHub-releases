package hubs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func (e *libEnv) send(t *testing.T, method, path, body string, want int, out any) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readAll(resp)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, resp.StatusCode, data, want)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
}

// A follow is the person's intent for a title: the same follow from either
// server of a merged series, kept with its box, never an action.
func TestLibraryFollowIsPerTitleAndKeepsItsBox(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New()), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
	e.hub.Store = e.st
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
	var a, b *index.Row
	for k := range list.Items {
		switch {
		case a == nil:
			a = &list.Items[k]
		case b == nil && list.Items[k].Instance != a.Instance:
			b = &list.Items[k]
		}
	}
	if a == nil || b == nil {
		t.Fatal("no series on two servers")
	}
	lc, err := e.hub.Index.PlanLink(ctx, "link", index.Ref{Instance: a.Instance, Ref: a.Ref}, &index.Ref{Instance: b.Instance, Ref: b.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.hub.Index.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	pa := "/api/v1/library/instances/" + a.Instance + "/items/" + a.Ref + "/follow"
	pb := "/api/v1/library/instances/" + b.Instance + "/items/" + b.Ref + "/follow"
	var st struct {
		Follow *store.Follow `json:"follow"`
		Levels []string      `json:"levels"`
	}
	e.get(t, pa, 200, &st)
	if st.Follow != nil || len(st.Levels) != 3 {
		t.Fatalf("before: %+v", st)
	}
	// Created with the default level and the selected box.
	e.send(t, "PUT", pa, `{}`, 200, &st)
	if st.Follow == nil || st.Follow.Level != store.FollowTell || st.Follow.RecordBoxID == "" {
		t.Fatalf("created: %+v", st.Follow)
	}
	box := st.Follow.RecordBoxID
	// A followed series is remembered implicitly: one heart, no second step.
	var wl struct {
		Watchlist []watchView `json:"watchlist"`
	}
	e.get(t, "/api/v1/library/watchlist", 200, &wl)
	if len(wl.Watchlist) != 1 || wl.Watchlist[0].Source != "follow" || len(wl.Watchlist[0].Sources) != 2 {
		t.Fatalf("a followed series is not remembered: %+v", wl.Watchlist)
	}
	// The other server's page is the same follow.
	e.get(t, pb, 200, &st)
	if st.Follow == nil || st.Follow.Level != store.FollowTell {
		t.Fatalf("from the other server: %+v", st.Follow)
	}
	// A change keeps the box and the entry it was made on.
	e.send(t, "PUT", pb, `{"level":"suggest","daily":true,"paused":true}`, 200, &st)
	if st.Follow.Level != store.FollowSuggest || !st.Follow.Daily || !st.Follow.Paused || st.Follow.RecordBoxID != box || st.Follow.Instance != a.Instance {
		t.Fatalf("changed: %+v", st.Follow)
	}
	var all struct {
		Follows []followView `json:"follows"`
	}
	e.get(t, "/api/v1/library/follows", 200, &all)
	if len(all.Follows) != 1 || len(all.Follows[0].Sources) != 2 {
		t.Fatalf("follows: %+v", all.Follows)
	}
	// Refusals: a level that would act, a film, an unknown item.
	e.send(t, "PUT", pa, `{"level":"auto"}`, 400, nil)
	e.send(t, "PUT", pa, `{"level":"nonsense"}`, 400, nil)
	e.send(t, "PUT", "/api/v1/library/instances/"+a.Instance+"/items/nope/follow", `{}`, 404, nil)
	e.send(t, "DELETE", pa, ``, 200, nil)
	e.get(t, pb, 200, &st)
	if st.Follow != nil {
		t.Fatalf("after stop: %+v", st.Follow)
	}
	// Following nothing changed on any server or in the index.
	var films struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &films)
	for _, r := range films.Items {
		e.send(t, "PUT", "/api/v1/library/instances/"+r.Instance+"/items/"+r.Ref+"/follow", `{}`, 400, nil)
		break
	}
}

// The watchlist keeps intent only: a library entry or a title from elsewhere,
// the same entry however it is remembered, and where it is now is derived.
func TestLibraryWatchlistRemembersIntentOnly(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New()), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
	e.hub.Store = e.st
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &list)
	if len(list.Items) == 0 {
		t.Fatal("no film")
	}
	f := list.Items[0]
	var out struct {
		Entry watchView `json:"entry"`
	}
	// A library entry: title, year and key come from the index; it is on a server.
	e.send(t, "POST", "/api/v1/library/watchlist", `{"instance":"`+f.Instance+`","ref":"`+f.Ref+`","source":"library"}`, 200, &out)
	if out.Entry.Title != f.Title || out.Entry.TitleKey != f.TitleKey || len(out.Entry.Sources) == 0 || out.Entry.Where == nil {
		t.Fatalf("library entry: %+v", out.Entry)
	}
	// Again: the same entry, not a second one.
	e.send(t, "POST", "/api/v1/library/watchlist", `{"instance":"`+f.Instance+`","ref":"`+f.Ref+`"}`, 200, nil)
	// A title nobody has: remembered by name, nowhere yet; the same title with
	// the same words is the same entry.
	out.Entry = watchView{}
	e.send(t, "POST", "/api/v1/library/watchlist", `{"kind":"film","title":"Ein Film, den niemand hat","year":2031}`, 200, &out)
	if len(out.Entry.Sources) != 0 || out.Entry.Where != nil || out.Entry.OnBox {
		t.Fatalf("absent title: %+v", out.Entry)
	}
	e.send(t, "POST", "/api/v1/library/watchlist", `{"kind":"film","title":"EIN film den niemand hat","year":2031}`, 200, nil)
	// An id gives the key the index would give it.
	out.Entry = watchView{}
	e.send(t, "POST", "/api/v1/library/watchlist", `{"kind":"series","title":"X","ids":["tvdb:99999"]}`, 200, &out)
	if out.Entry.TitleKey != "series:tvdb:99999" {
		t.Fatalf("key: %q", out.Entry.TitleKey)
	}
	var all struct {
		Watchlist []watchView `json:"watchlist"`
	}
	e.get(t, "/api/v1/library/watchlist", 200, &all)
	if len(all.Watchlist) != 3 {
		t.Fatalf("list: %d entries", len(all.Watchlist))
	}
	// Refusals.
	e.send(t, "POST", "/api/v1/library/watchlist", `{"kind":"episode","title":"x"}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/watchlist", `{"kind":"film","title":"  "}`, 400, nil)
	e.send(t, "POST", "/api/v1/library/watchlist", `{"instance":"`+f.Instance+`","ref":"nope"}`, 404, nil)
	e.send(t, "DELETE", "/api/v1/library/watchlist", ``, 400, nil)
	e.send(t, "DELETE", "/api/v1/library/watchlist?key="+f.TitleKey, ``, 200, nil)
	e.send(t, "DELETE", "/api/v1/library/watchlist?key="+f.TitleKey, ``, 200, nil) // not an error
	e.get(t, "/api/v1/library/watchlist", 200, &all)
	if len(all.Watchlist) != 2 {
		t.Fatalf("after forget: %d entries", len(all.Watchlist))
	}
	// Nothing on the servers changed: the library still has the film.
	if _, ok, _ := e.hub.Index.Get(ctx, f.Instance, f.Ref); !ok {
		t.Fatal("the film is gone from the index")
	}
}

// D2: what the profiles starred in the library is on the household's list,
// once; forgetting it afterwards is not undone by the next read.
func TestLibraryFavouritesMoveIntoTheWatchlistOnce(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New()), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
	e.hub.Store = e.st
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &list)
	f := list.Items[0]
	u, err := e.st.CreateUser(ctx, store.User{Name: "kid", Role: store.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetFavourite(ctx, u.ID, store.Favourite{Kind: store.FavLibrary, Key: f.Instance + "/" + f.Ref, Title: f.Title}, true); err != nil {
		t.Fatal(err)
	}
	var all struct {
		Watchlist []watchView `json:"watchlist"`
	}
	e.get(t, "/api/v1/library/watchlist", 200, &all)
	if len(all.Watchlist) != 1 || all.Watchlist[0].TitleKey != f.TitleKey {
		t.Fatalf("the favourite did not move: %+v", all.Watchlist)
	}
	e.send(t, "DELETE", "/api/v1/library/watchlist?key="+f.TitleKey, ``, 200, nil)
	e.get(t, "/api/v1/library/watchlist", 200, &all)
	if len(all.Watchlist) != 0 {
		t.Fatalf("a forgotten title came back: %+v", all.Watchlist)
	}
}
