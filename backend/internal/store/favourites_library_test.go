package store

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

func bindSlot(t *testing.T, s *Store, slot, id string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO library_slot (slot, instance_id, bound_at) VALUES (?, ?, 1)
		ON CONFLICT (slot) DO UPDATE SET instance_id = excluded.instance_id`, slot, id); err != nil {
		t.Fatal(err)
	}
}

func favKeys(t *testing.T, list []Favourite, err error) []string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, f := range list {
		out = append(out, f.Kind+":"+f.Key)
	}
	return out
}

// An old database: Plex and Jellyfin favourites per box, the servers not
// known yet (off at the upgrade). Nothing changes until a slot is bound; then
// the rows become installation-wide library rows, the same item on two boxes
// one row, other kinds and other profiles untouched; a second run is a no-op.
func TestMigrationFavouritesOnAnOldDatabase(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	ben, _ := s.CreateUser(ctx, User{Name: "Ben", Role: RoleAdmin})
	main, other := box.With(ctx, "main"), box.With(ctx, "other")
	for _, c := range []context.Context{main, other} {
		if err := s.SetFavourite(c, anna.ID, Favourite{Kind: FavPlex, Key: "1234", Title: "Heat"}, true); err != nil {
			t.Fatal(err)
		}
	}
	s.SetFavourite(main, anna.ID, Favourite{Kind: FavPlex, Key: "55", Title: "Dark"}, true)
	s.SetFavourite(main, anna.ID, Favourite{Kind: FavJellyfin, Key: "abc", Title: "Zodiac"}, true)
	s.SetFavourite(main, anna.ID, Favourite{Kind: FavRecording, Key: "Tatort", Title: "Tatort"}, true)
	s.SetFavourite(main, ben.ID, Favourite{Kind: FavPlex, Key: "1234", Title: "Heat"}, true)

	// Not bound: as before, per box.
	got := shaped(t, s, main, anna.ID)
	if len(got) != 4 || got[0] != "plex:1234" {
		t.Fatalf("before the bind: %v", got)
	}
	if got := shaped(t, s, other, anna.ID); len(got) != 1 {
		t.Fatalf("other box before: %v", got)
	}

	bindSlot(t, s, "plex", "plex-aaa")
	raw, err := s.FavouritesRaw(main, anna.ID)
	keys := favKeys(t, raw, err)
	want := map[string]bool{"library:plex-aaa/1234": true, "library:plex-aaa/55": true, "jellyfin:abc": true, "recording:Tatort": true}
	if len(keys) != 4 {
		t.Fatalf("after the bind: %v", keys)
	}
	for _, k := range keys {
		if !want[k] {
			t.Errorf("unexpected %s in %v", k, keys)
		}
	}
	// The other box sees the installation-wide ones, no second row of Heat.
	rawOther, err := s.FavouritesRaw(other, anna.ID)
	if k := favKeys(t, rawOther, err); len(k) != 2 {
		t.Fatalf("other box after: %v", k)
	}
	// Ben's is rewritten for Ben only.
	rawBen, err := s.FavouritesRaw(main, ben.ID)
	if k := favKeys(t, rawBen, err); len(k) != 1 || k[0] != "library:plex-aaa/1234" {
		t.Fatalf("ben: %v", k)
	}
	// The default listing keeps the old shape for screens that have not moved.
	if got := shaped(t, s, main, anna.ID); len(got) != 4 || got[0] != "plex:1234" || got[1] != "plex:55" {
		t.Fatalf("old shape: %v", got)
	}
	// Jellyfin binds later.
	bindSlot(t, s, "jellyfin", "jellyfin-bbb")
	rawJ, err := s.FavouritesRaw(main, anna.ID)
	keys = favKeys(t, rawJ, err)
	if len(keys) != 4 || !contains(keys, "library:jellyfin-bbb/abc") {
		t.Fatalf("jellyfin: %v", keys)
	}
	// A second run changes nothing.
	if err := s.MigrateFavourites(ctx); err != nil {
		t.Fatal(err)
	}
	rawAgain, err := s.FavouritesRaw(main, anna.ID)
	if k2 := favKeys(t, rawAgain, err); len(k2) != 4 {
		t.Fatalf("again: %v", k2)
	}
}

func shaped(t *testing.T, s *Store, ctx context.Context, uid int64) []string {
	t.Helper()
	list, err := s.Favourites(ctx, uid)
	return favKeys(t, list, err)
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// With the server known, the old kind is stored as a library favourite and
// can be unstarred in either form.
func TestFavouriteOfAKnownServerIsStoredAsLibrary(t *testing.T) {
	s, _ := openTemp(t)
	ctx := box.With(context.Background(), "main")
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	bindSlot(t, s, "plex", "plex-aaa")
	if err := s.SetFavourite(ctx, u.ID, Favourite{Kind: FavPlex, Key: "7", Title: "Heat"}, true); err != nil {
		t.Fatal(err)
	}
	raw, err := s.FavouritesRaw(ctx, u.ID)
	if k := favKeys(t, raw, err); len(k) != 1 || k[0] != "library:plex-aaa/7" {
		t.Fatalf("%v", k)
	}
	// Starred on a box, seen on another.
	raw, err = s.FavouritesRaw(box.With(context.Background(), "other"), u.ID)
	if k := favKeys(t, raw, err); len(k) != 1 {
		t.Fatalf("other box: %v", k)
	}
	// The new kind directly; unstar through the old.
	if err := s.SetFavourite(ctx, u.ID, Favourite{Kind: FavLibrary, Key: "jellyfin-x/9", Title: "Dark"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFavourite(ctx, u.ID, Favourite{Kind: FavPlex, Key: "7"}, false); err != nil {
		t.Fatal(err)
	}
	raw, err = s.FavouritesRaw(ctx, u.ID)
	if k := favKeys(t, raw, err); len(k) != 1 || k[0] != "library:jellyfin-x/9" {
		t.Fatalf("after unstar: %v", k)
	}
	list, _ := s.Favourites(ctx, u.ID) // a server no slot is bound to stays in the new shape
	if len(list) != 1 || list[0].Kind != FavLibrary {
		t.Fatalf("%+v", list)
	}
}
