package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

func TestIPTVFoldersAndFavourites(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	ben, _ := s.CreateUser(ctx, User{Name: "Ben", Role: RoleAdmin})

	news, err := s.CreateIPTVFolder(ctx, anna.ID, "  News ")
	if err != nil || news.Name != "News" {
		t.Fatalf("create: %+v %v", news, err)
	}
	kids, _ := s.CreateIPTVFolder(ctx, anna.ID, "Kids")
	if _, err := s.CreateIPTVFolder(ctx, anna.ID, "News"); !errors.Is(err, ErrIPTVFolderExists) {
		t.Fatalf("duplicate: %v", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", IPTVFolderNameMax+1), "a\x00b", "two\nlines"} {
		if _, err := s.CreateIPTVFolder(ctx, anna.ID, bad); !errors.Is(err, ErrIPTVFolderName) {
			t.Fatalf("name %q: %v", bad, err)
		}
	}
	// another profile and another box have their own folders
	if _, err := s.CreateIPTVFolder(ctx, ben.ID, "News"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateIPTVFolder(box.With(ctx, "bedroom"), anna.ID, "News"); err != nil {
		t.Fatal(err)
	}

	add := func(ch string, folder int64) {
		t.Helper()
		if err := s.AddIPTVFavourite(ctx, anna.ID, IPTVFavourite{Provider: "p:1", Channel: ch, Name: "Chan " + ch, FolderID: folder}); err != nil {
			t.Fatal(err)
		}
	}
	add("t:a", 0)
	add("t:b", news.ID)
	add("t:c", kids.ID)
	add("t:d", news.ID)
	// starring again keeps folder and place, refreshing the name only
	if err := s.AddIPTVFavourite(ctx, anna.ID, IPTVFavourite{Provider: "p:1", Channel: "t:b", Name: "Renamed", FolderID: 0}); err != nil {
		t.Fatal(err)
	}
	// a folder that is not hers
	benFolders, _ := s.IPTVFolders(ctx, ben.ID)
	if err := s.AddIPTVFavourite(ctx, anna.ID, IPTVFavourite{Provider: "p:1", Channel: "t:z", Name: "z", FolderID: benFolders[0].ID}); !errors.Is(err, ErrIPTVFolderNotFound) {
		t.Fatalf("foreign folder: %v", err)
	}

	got, _ := s.IPTVFavourites(ctx, anna.ID)
	var order []string
	for _, f := range got {
		order = append(order, fmt.Sprintf("%s/%d", f.Channel, f.FolderID))
	}
	want := fmt.Sprintf("t:a/0 t:b/%d t:d/%d t:c/%d", news.ID, news.ID, kids.ID)
	if strings.Join(order, " ") != want || got[1].Name != "Renamed" {
		t.Fatalf("order %v, want %s (%+v)", order, want, got)
	}

	// one folder per channel: moving files it away from the other
	if err := s.MoveIPTVFavourite(ctx, anna.ID, "p:1", "t:b", kids.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveIPTVFavourite(ctx, anna.ID, "p:1", "t:nope", kids.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("move unknown: %v", err)
	}
	if err := s.MoveIPTVFavourite(ctx, anna.ID, "p:1", "t:b", benFolders[0].ID); !errors.Is(err, ErrIPTVFolderNotFound) {
		t.Fatalf("move to a foreign folder: %v", err)
	}

	// folders can be reordered and renamed
	if err := s.ReorderIPTVFolders(ctx, anna.ID, []int64{kids.ID}); err != nil {
		t.Fatal(err)
	}
	fl, _ := s.IPTVFolders(ctx, anna.ID)
	if len(fl) != 2 || fl[0].ID != kids.ID || fl[1].ID != news.ID {
		t.Fatalf("reordered: %+v", fl)
	}
	if err := s.RenameIPTVFolder(ctx, anna.ID, news.ID, "Kids"); !errors.Is(err, ErrIPTVFolderExists) {
		t.Fatalf("rename onto another: %v", err)
	}
	if err := s.RenameIPTVFolder(ctx, anna.ID, news.ID, "Nachrichten"); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameIPTVFolder(ctx, ben.ID, news.ID, "x"); !errors.Is(err, ErrIPTVFolderNotFound) {
		t.Fatalf("rename a foreign folder: %v", err)
	}

	// deleting a folder keeps its channels, in "No folder"
	if err := s.DeleteIPTVFolder(ctx, anna.ID, kids.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.IPTVFavourites(ctx, anna.ID)
	if len(got) != 4 {
		t.Fatalf("favourites after folder delete: %+v", got)
	}
	for _, f := range got {
		if f.Channel != "t:d" && f.FolderID != 0 {
			t.Fatalf("%s still in a folder: %+v", f.Channel, f)
		}
	}
	if err := s.DeleteIPTVFolder(ctx, anna.ID, kids.ID); !errors.Is(err, ErrIPTVFolderNotFound) {
		t.Fatalf("delete twice: %v", err)
	}

	if err := s.RemoveIPTVFavourite(ctx, anna.ID, "p:1", "t:a"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveIPTVFavourite(ctx, anna.ID, "p:1", "t:a"); err != nil {
		t.Fatalf("remove twice: %v", err)
	}
	if got, _ := s.IPTVFavourites(ctx, anna.ID); len(got) != 3 {
		t.Fatalf("after remove: %+v", got)
	}
	// nothing leaked to the other profile or box
	if got, _ := s.IPTVFavourites(ctx, ben.ID); len(got) != 0 {
		t.Fatalf("Ben sees %+v", got)
	}
	if got, _ := s.IPTVFavourites(box.With(ctx, "bedroom"), anna.ID); len(got) != 0 {
		t.Fatalf("bedroom sees %+v", got)
	}
}

func TestIPTVHistoryKeepsTheLastTwelve(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	for i := 0; i < IPTVRecentMax+3; i++ {
		if err := s.RecordIPTVPlay(ctx, u.ID, IPTVPlay{Provider: "p:1", Channel: fmt.Sprintf("t:%02d", i), Name: "c"}); err != nil {
			t.Fatal(err)
		}
	}
	// playing one again moves it to the front instead of listing it twice
	if err := s.RecordIPTVPlay(ctx, u.ID, IPTVPlay{Provider: "p:1", Channel: "t:10", Name: "c", Variant: 2}); err != nil {
		t.Fatal(err)
	}
	h, _ := s.IPTVHistory(ctx, u.ID)
	if len(h) != IPTVRecentMax || h[0].Channel != "t:10" || h[0].Variant != 2 || h[0].PlayedAt.IsZero() {
		t.Fatalf("history: %+v", h)
	}
	seen := map[string]bool{}
	for _, p := range h {
		if seen[p.Channel] {
			t.Fatalf("%s twice", p.Channel)
		}
		seen[p.Channel] = true
	}
	if seen["t:00"] || seen["t:01"] || seen["t:02"] {
		t.Fatalf("the oldest should be gone: %+v", h)
	}
}

func TestIPTVRekeyFavourite(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	f, _ := s.CreateIPTVFolder(ctx, u.ID, "News")
	s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "netcast:lgat", Channel: "name:ORF 1", Name: "ORF 1", FolderID: f.ID})
	if err := s.IPTVRekeyFavourite(ctx, u.ID, "netcast:lgat", "name:ORF 1", "t:orf1.at"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.IPTVFavourites(ctx, u.ID)
	if len(got) != 1 || got[0].Channel != "t:orf1.at" || got[0].FolderID != f.ID || got[0].Name != "ORF 1" {
		t.Fatalf("rekeyed: %+v", got)
	}
	// the real identity already starred: the old one is folded into it
	s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "netcast:lgat", Channel: "name:ORF 2", Name: "ORF 2"})
	s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "netcast:lgat", Channel: "t:orf2.at", Name: "ORF 2"})
	if err := s.IPTVRekeyFavourite(ctx, u.ID, "netcast:lgat", "name:ORF 2", "t:orf2.at"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IPTVFavourites(ctx, u.ID); len(got) != 2 {
		t.Fatalf("folded: %+v", got)
	}
}

// The migration copies what the Netcast page keeps into the new model:
// favourites in "No folder", played channels in the history; netcast_marks
// stays for an older DreamHub; running the import again changes nothing twice.
func TestMigrationCopiesNetcastMarks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dreamhub.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE iptv_favourites") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("favourites migration not found")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, name, role, created_at) VALUES (1, 'Anna', 'admin', '2026-01-01T00:00:00Z'), (2, 'Ben', 'user', '2026-01-01T00:00:00Z')`,
		`INSERT INTO netcast_marks (user_id, box_id, source_id, channel, favourite, variant, played_at) VALUES
			(1, 'main', 'lgat', 'ORF 1', 1, 0, ''),
			(1, 'main', 'lgat', 'ORF 2', 1, 0, '2026-10-01T10:00:00Z'),
			(1, 'main', 'vavooapi', 'F1', 0, 2, '2026-10-02T10:00:00Z'),
			(1, 'bedroom', 'lgat', 'ORF 1', 1, 0, ''),
			(2, 'main', 'lgat', 'ORF 1', 1, 0, '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	check := func(when string) {
		t.Helper()
		fav, _ := s.IPTVFavourites(box.With(ctx, "main"), 1)
		if len(fav) != 2 || fav[0].Name != "ORF 1" || fav[0].Provider != "netcast:lgat" || fav[0].Channel != "name:ORF 1" || fav[0].FolderID != 0 || fav[1].Name != "ORF 2" {
			t.Fatalf("%s: favourites %+v", when, fav)
		}
		if fav, _ := s.IPTVFavourites(box.With(ctx, "bedroom"), 1); len(fav) != 1 {
			t.Fatalf("%s: bedroom %+v", when, fav)
		}
		if fav, _ := s.IPTVFavourites(box.With(ctx, "main"), 2); len(fav) != 1 {
			t.Fatalf("%s: Ben %+v", when, fav)
		}
		h, _ := s.IPTVHistory(box.With(ctx, "main"), 1)
		if len(h) != 2 || h[0].Name != "F1" || h[0].Variant != 2 || h[1].Name != "ORF 2" {
			t.Fatalf("%s: history %+v", when, h)
		}
	}
	check("migrated")
	// the old table is still there and unchanged
	if m, _ := s.NetcastMarks(box.With(ctx, "main"), 1); len(m) != 3 {
		t.Fatalf("netcast_marks: %+v", m)
	}
	// a new play on the old page, then the import again: no duplicate, newer play wins
	play := true
	if err := s.ChangeNetcastMark(box.With(ctx, "main"), 1, NetcastMarkChange{Source: "lgat", Channel: "ORF 2", Played: play}); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportNetcastMarks(ctx); err != nil {
		t.Fatal(err)
	}
	fav, _ := s.IPTVFavourites(box.With(ctx, "main"), 1)
	h, _ := s.IPTVHistory(box.With(ctx, "main"), 1)
	if len(fav) != 2 || len(h) != 2 || h[0].Name != "ORF 2" {
		t.Fatalf("after import again: %+v %+v", fav, h)
	}
	// a favourite the profile has since filed is left where it is
	f, _ := s.CreateIPTVFolder(box.With(ctx, "main"), 1, "News")
	s.MoveIPTVFavourite(box.With(ctx, "main"), 1, "netcast:lgat", "name:ORF 1", f.ID)
	s.ImportNetcastMarks(ctx)
	fav, _ = s.IPTVFavourites(box.With(ctx, "main"), 1)
	if len(fav) != 2 {
		t.Fatalf("after filing: %+v", fav)
	}
	for _, x := range fav {
		if x.Name == "ORF 1" && x.FolderID != f.ID {
			t.Fatalf("the import moved a filed favourite: %+v", x)
		}
	}
}

func TestIPTVHidden(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	ben, _ := s.CreateUser(ctx, User{Name: "Ben", Role: RoleAdmin})
	for _, h := range []IPTVHidden{
		{Kind: IPTVHideGroup, Provider: "p:1", Key: "DE | News", Name: "DE | News"},
		{Kind: IPTVHideChannel, Provider: "p:1", Key: "t:a", Name: "A"},
	} {
		if err := s.IPTVHide(ctx, anna.ID, h); err != nil {
			t.Fatal(err)
		}
	}
	// twice is the same item
	if err := s.IPTVHide(ctx, anna.ID, IPTVHidden{Kind: IPTVHideChannel, Provider: "p:1", Key: "t:a", Name: "A2"}); err != nil {
		t.Fatal(err)
	}
	if err := s.IPTVHide(ctx, anna.ID, IPTVHidden{Kind: "other", Provider: "p:1", Key: "x"}); err == nil {
		t.Fatal("an unknown kind must be refused")
	}
	got, _ := s.IPTVHiddenList(ctx, anna.ID)
	if len(got) != 2 || got[0].Kind != IPTVHideGroup || got[1].Name != "A2" {
		t.Fatalf("hidden: %+v", got)
	}
	if other, _ := s.IPTVHiddenList(ctx, ben.ID); len(other) != 0 {
		t.Fatalf("another profile sees them: %+v", other)
	}
	if other, _ := s.IPTVHiddenList(box.With(ctx, "bedroom"), anna.ID); len(other) != 0 {
		t.Fatalf("another box sees them: %+v", other)
	}
	if err := s.IPTVUnhide(ctx, anna.ID, IPTVHideChannel, "p:1", "t:a"); err != nil {
		t.Fatal(err)
	}
	if err := s.IPTVUnhide(ctx, anna.ID, IPTVHideChannel, "p:1", "t:a"); err != nil {
		t.Fatalf("unhiding twice: %v", err)
	}
	if got, _ := s.IPTVHiddenList(ctx, anna.ID); len(got) != 1 {
		t.Fatalf("after unhide: %+v", got)
	}
}

func TestImportNetcastMarksOnce(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	fav := true
	if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "lgat", Channel: "ORF 1", Favourite: &fav}); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportNetcastMarksOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IPTVFavourites(ctx, anna.ID); len(got) != 1 || got[0].Channel != "name:ORF 1" {
		t.Fatalf("imported: %+v", got)
	}
	// taken away in the new model: a second ask must not bring it back
	if err := s.RemoveIPTVFavourite(ctx, anna.ID, "netcast:lgat", "name:ORF 1"); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportNetcastMarksOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IPTVFavourites(ctx, anna.ID); len(got) != 0 {
		t.Fatalf("came back: %+v", got)
	}
}

func TestIPTVGuideMatches(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	m := IPTVGuideMatch{Provider: "p:1", Channel: "t:ard", GuideURL: "https://g.example/x.xml", GuideID: "ARD.de", GuideName: "Das Erste"}
	if err := s.SetIPTVGuideMatch(ctx, m); err != nil {
		t.Fatal(err)
	}
	m.GuideID = "ARD.de2"
	if err := s.SetIPTVGuideMatch(ctx, m); err != nil {
		t.Fatal(err)
	}
	list, _ := s.IPTVGuideMatches(ctx)
	if len(list) != 1 || list[0].GuideID != "ARD.de2" {
		t.Fatalf("replace: %+v", list)
	}
	// per box
	if other, _ := s.IPTVGuideMatches(box.With(ctx, "bedroom")); len(other) != 0 {
		t.Fatalf("other box sees %+v", other)
	}
	if err := s.SetIPTVGuideMatch(ctx, IPTVGuideMatch{Provider: "p:1"}); err == nil {
		t.Fatal("an empty match is refused")
	}
	if err := s.ClearIPTVGuideMatch(ctx, "p:1", "t:ard"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearIPTVGuideMatch(ctx, "p:1", "t:ard"); err != nil {
		t.Fatalf("clearing twice: %v", err)
	}
	if list, _ := s.IPTVGuideMatches(ctx); len(list) != 0 {
		t.Fatalf("cleared: %+v", list)
	}
}

// IR: a profile's own state is capped, so a signed-in profile cannot grow the
// database (or the answer of /netcast/library) without end.
func TestIPTVProfileStateIsCapped(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser})
	other, _ := s.CreateUser(ctx, User{Name: "Ben", Role: RoleUser})

	for i := 0; i < IPTVFoldersMax; i++ {
		if _, err := s.CreateIPTVFolder(ctx, u.ID, fmt.Sprintf("f%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateIPTVFolder(ctx, u.ID, "one too many"); !errors.Is(err, ErrIPTVLimit) {
		t.Fatalf("folders: %v", err)
	}
	if _, err := s.CreateIPTVFolder(ctx, other.ID, "mine"); err != nil {
		t.Fatalf("another profile has its own share: %v", err)
	}

	tx, _ := s.db.BeginTx(ctx, nil)
	for i := 0; i < IPTVFavouritesMax; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_favourites (user_id, box_id, provider, channel, name) VALUES (?, 'main', 'p:1', ?, 'x')`, u.ID, fmt.Sprint("c", i)); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_hidden (user_id, box_id, kind, provider, key, name, hidden_at) VALUES (?, 'main', 'channel', 'p:1', ?, 'x', '')`, u.ID, fmt.Sprint("c", i)); err != nil {
			t.Fatal(err)
		}
	}
	tx.Commit()
	if err := s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "p:1", Channel: "new", Name: "n"}); !errors.Is(err, ErrIPTVLimit) {
		t.Fatalf("favourites: %v", err)
	}
	// one that is already a favourite can still be renamed, and one can be removed to make room
	if err := s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "p:1", Channel: "c1", Name: "renamed"}); err != nil {
		t.Fatalf("known favourite: %v", err)
	}
	if err := s.IPTVHide(ctx, u.ID, IPTVHidden{Kind: IPTVHideChannel, Provider: "p:1", Key: "new"}); !errors.Is(err, ErrIPTVLimit) {
		t.Fatalf("hidden: %v", err)
	}
	if err := s.IPTVHide(ctx, u.ID, IPTVHidden{Kind: IPTVHideChannel, Provider: "p:1", Key: "c1", Name: "again"}); err != nil {
		t.Fatalf("known hidden: %v", err)
	}
	s.RemoveIPTVFavourite(ctx, u.ID, "p:1", "c2")
	if err := s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "p:1", Channel: "new", Name: "n"}); err != nil {
		t.Fatalf("after room was made: %v", err)
	}
}

// "Kids" and "kids" are one folder to a person: the second is refused, on
// create and on rename, and a folder may still be renamed to its own name in
// another case.
func TestIPTVFolderNamesIgnoreCase(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	kids, err := s.CreateIPTVFolder(ctx, anna.ID, "Kids")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.CreateIPTVFolder(ctx, anna.ID, "News")
	if _, err := s.CreateIPTVFolder(ctx, anna.ID, "kids"); !errors.Is(err, ErrIPTVFolderExists) {
		t.Fatalf("create in another case: %v", err)
	}
	if _, err := s.CreateIPTVFolder(ctx, anna.ID, "ÄRZTE"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateIPTVFolder(ctx, anna.ID, "ärzte"); !errors.Is(err, ErrIPTVFolderExists) {
		t.Fatalf("non-ASCII case: %v", err)
	}
	if err := s.RenameIPTVFolder(ctx, anna.ID, other.ID, "KIDS"); !errors.Is(err, ErrIPTVFolderExists) {
		t.Fatalf("rename onto another case: %v", err)
	}
	if err := s.RenameIPTVFolder(ctx, anna.ID, kids.ID, "KIDS"); err != nil {
		t.Fatalf("a folder may change its own case: %v", err)
	}
}

func TestIPTVSplits(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	if err := s.SetIPTVSplit(ctx, "", "x", true); err == nil {
		t.Error("an empty provider should be refused")
	}
	for i := 0; i < 2; i++ { // twice is no error
		if err := s.SetIPTVSplit(ctx, "netcast:kodi", "name:ZDF", true); err != nil {
			t.Fatal(err)
		}
	}
	s.SetIPTVSplit(ctx, "p:3", "t:a", true)
	got, err := s.IPTVSplits(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	s.SetIPTVSplit(ctx, "netcast:kodi", "name:ZDF", false)
	s.SetIPTVSplit(ctx, "netcast:kodi", "name:ZDF", false)
	if got, _ := s.IPTVSplits(ctx); len(got) != 1 || got[0].Provider != "p:3" {
		t.Fatalf("after removing: %+v", got)
	}
	// another box has its own
	other := box.With(ctx, "bedroom")
	if got, _ := s.IPTVSplits(other); len(got) != 0 {
		t.Errorf("a split leaked into another box: %+v", got)
	}
}

func TestReorderIPTVFavourites(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	f, _ := s.CreateIPTVFolder(ctx, u.ID, "News")
	for _, c := range []string{"a", "b", "c"} {
		if err := s.AddIPTVFavourite(ctx, u.ID, IPTVFavourite{Provider: "netcast:x", Channel: c, Name: c, FolderID: f.ID}); err != nil {
			t.Fatal(err)
		}
	}
	order := func() string {
		favs, _ := s.IPTVFavourites(ctx, u.ID)
		out := ""
		for _, v := range favs {
			if v.FolderID == f.ID {
				out += v.Channel
			}
		}
		return out
	}
	if order() != "abc" {
		t.Fatalf("start: %s", order())
	}
	// c, a named; b not named stays behind them; an unknown key is ignored
	if err := s.ReorderIPTVFavourites(ctx, u.ID, f.ID, []IPTVChannelKey{{"netcast:x", "c"}, {"netcast:x", "zz"}, {"netcast:x", "a"}}); err != nil {
		t.Fatal(err)
	}
	if order() != "cab" {
		t.Fatalf("after: %s", order())
	}
	if err := s.ReorderIPTVFavourites(ctx, u.ID, f.ID+99, nil); !errors.Is(err, ErrIPTVFolderNotFound) {
		t.Fatalf("someone else's folder: %v", err)
	}
}
