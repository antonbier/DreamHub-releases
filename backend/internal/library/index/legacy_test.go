package index

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// An old database holds plex_cache and jellyfin_cache the way the old hubs
// wrote them. The import takes them over with no server reachable: no driver
// and no mock server is involved here, only the cached JSON.
func TestImportLegacyOnAnOldDatabaseWithTheServersOff(t *testing.T) {
	x, s := newIndex(t)
	ctx := context.Background()
	put := func(fn func(context.Context, string, string, int64) error, key string, v any, at int64) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := fn(ctx, key, string(b), at); err != nil {
			t.Fatal(err)
		}
	}
	// What the old Plex hub cached, taken from the mock's own data.
	pm, pc := pmock.New(), plex.Conn{URL: pmock.URL, Token: pmock.Token}
	libs, _ := pm.Libraries(ctx, pc)
	put(s.PutPlexCache, "machine", "MACHINE-ONE", 100)
	put(s.PutPlexCache, "libraries", libs, 100)
	films := 0
	for _, l := range libs {
		items, _ := pm.Items(ctx, pc, l.ID)
		put(s.PutPlexCache, "items:"+l.ID, items, 111)
		if l.Type == "movie" {
			films = len(items)
		}
	}
	deck, _ := pm.OnDeck(ctx, pc)
	put(s.PutPlexCache, "ondeck", deck, 120)
	kids, _ := pm.Children(ctx, pc, "201")
	put(s.PutPlexCache, "children:201", kids, 130)

	// And the Jellyfin hub's.
	jm := jmock.New()
	jc := jellyfin.Conn{URL: jmock.URL, APIKey: jmock.APIKey, UserID: jmock.UserID, Kind: jellyfin.ServerJellyfin}
	jlibs, _ := jm.Libraries(ctx, jc)
	put(s.PutJellyfinCache, "machine", "jf-server", 200)
	put(s.PutJellyfinCache, "libraries", jlibs, 200)
	jitems := 0
	for _, l := range jlibs {
		items, _ := jm.Items(ctx, jc, l.ID)
		put(s.PutJellyfinCache, "items:"+l.ID, items, 210)
		jitems += len(items)
	}

	res, err := x.ImportLegacy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Instances) != 2 || res.Items == 0 {
		t.Fatalf("%+v", res)
	}
	st, _ := x.State(ctx, "plex-machine-one")
	if st.Items == 0 || st.LastSweepAt != 0 || st.Epoch != 1 {
		t.Fatalf("plex state %+v (the first sweep must still run)", st)
	}
	p, err := x.List(ctx, Query{Instance: "plex-machine-one", Tab: "films", Limit: 200})
	if err != nil || len(p.Items) != films || p.Total != films {
		t.Fatalf("films: %v %d of %d", err, len(p.Items), films)
	}
	if p.Items[0].Poster == "" && p.Items[len(p.Items)-1].Poster == "" {
		t.Log("no poster refs in the mock films") // not an error: the mock may carry none
	}
	if p.Meta[0].SyncedAt != 0 {
		t.Fatal("an imported index must not claim a complete sweep")
	}
	secs, _ := x.Sections(ctx, "plex-machine-one")
	var at int64
	for _, sec := range secs {
		if sec.Kind == "movie" {
			at = sec.SyncedAt
		}
	}
	if len(secs) == 0 || at != 111 {
		t.Fatalf("sections %+v", secs)
	}
	if c, at, _ := x.Continue(ctx, "plex-machine-one"); len(c) != len(deck) || (len(deck) > 0 && at == 0) {
		t.Fatalf("continue %d of %d", len(c), len(deck))
	}
	if c, _, ok, _ := x.Children(ctx, "plex-machine-one", "201"); !ok || len(c) != len(kids) {
		t.Fatalf("children %d of %d", len(c), len(kids))
	}
	if n, _ := x.Count(ctx, "jellyfin-jf-server"); n == 0 || n > jitems {
		t.Fatalf("jellyfin rows %d of %d", n, jitems)
	}
	if r, _ := x.Search(ctx, p.Items[0].Title, 50, nil); len(r) == 0 {
		t.Fatalf("imported rows are not searchable by %q", p.Items[0].Title)
	}

	// Once: a second run reads nothing and a changed cache is not taken twice.
	put(s.PutPlexCache, "items:"+libs[0].ID, []plex.Item{}, 999)
	res2, err := x.ImportLegacy(ctx)
	if err != nil || len(res2.Instances) != 0 {
		t.Fatalf("second import: %+v %v", res2, err)
	}
	if n, _ := x.Count(ctx, "plex-machine-one"); n != st.Items {
		t.Fatalf("rows changed on the second run: %d vs %d", n, st.Items)
	}
	// The old tables stay for an older DreamHub.
	if _, _, ok, _ := s.PlexCache(ctx, "machine"); !ok {
		t.Fatal("the old cache was removed")
	}
}

func TestImportLegacyWithNothingCachedDoesNothing(t *testing.T) {
	x, _ := newIndex(t)
	res, err := x.ImportLegacy(context.Background())
	if err != nil || len(res.Instances) != 0 || len(res.Skipped) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
}

// A cache without a server id cannot be attributed to an instance: it is
// skipped (the first sweep fills the index), not guessed.
func TestImportLegacyWithoutAMachineIdIsSkipped(t *testing.T) {
	x, s := newIndex(t)
	ctx := context.Background()
	s.PutPlexCache(ctx, "libraries", `[{"id":"1","title":"Films","type":"movie"}]`, 1)
	s.PutPlexCache(ctx, "items:1", `[{"ratingKey":"1","type":"movie","title":"X"}]`, 1)
	res, err := x.ImportLegacy(ctx)
	if err != nil || len(res.Instances) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	var n int
	x.db.QueryRow(`SELECT COUNT(*) FROM library_item`).Scan(&n)
	if n != 0 {
		t.Fatal("rows without an instance")
	}
}

var _ = store.FileName
