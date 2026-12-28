package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func TestOpen_MigratesAndIsIdempotent(t *testing.T) {
	s, dir := openTemp(t)
	ctx := context.Background()
	v, err := s.SchemaVersion(ctx)
	if err != nil || v != len(migrations) {
		t.Fatalf("expected schema version %d, got %d (%v)", len(migrations), v, err)
	}
	s.Close()

	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopening must not fail: %v", err)
	}
	defer s2.Close()
	if v2, _ := s2.SchemaVersion(ctx); v2 != v {
		t.Errorf("reopening changed schema version: %d -> %d", v, v2)
	}
}

func TestOpen_RestrictsFilePermissions(t *testing.T) {
	_, dir := openTemp(t)
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		t.Errorf("database must not be readable by group/others, got %o", perm)
	}
}

func TestEnsureDefaultUser_CreatesAdminWithOneDashboardOnce(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u1, err := s.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	u2, err := s.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u1.ID != u2.ID || u1.Role != RoleAdmin {
		t.Fatalf("expected the same admin user twice, got %+v and %+v", u1, u2)
	}
	ds, err := s.Dashboards(ctx, u1.ID)
	if err != nil || len(ds) != 1 {
		t.Fatalf("expected exactly one default dashboard, got %d (%v)", len(ds), err)
	}
}

func TestSettings_WriteReadDeleteAndLog(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.EnsureDefaultUser(ctx)

	err := s.WriteSettings(ctx, []SettingWrite{
		{UserID: u.ID, Key: "general.language", Value: json.RawMessage(`"de"`)},
		{UserID: GlobalScope, Key: "auth.enabled", Value: json.RawMessage(`false`)},
	}, ChangeEntry{UserID: u.ID, Action: "settings.update", Summary: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Setting(ctx, u.ID, "general.language"); string(v) != `"de"` {
		t.Errorf("expected per-user value, got %s", v)
	}
	if _, err := s.Setting(ctx, GlobalScope, "general.language"); err != ErrNotFound {
		t.Errorf("user setting must not leak into global scope")
	}

	if err := s.WriteSettings(ctx, []SettingWrite{{UserID: u.ID, Key: "general.language"}},
		ChangeEntry{UserID: u.ID, Action: "settings.update", Summary: "reset"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setting(ctx, u.ID, "general.language"); err != ErrNotFound {
		t.Errorf("nil value must delete the setting")
	}

	changes, err := s.Changes(ctx, 10)
	if err != nil || len(changes) != 2 || changes[0].Summary != "reset" {
		t.Fatalf("expected 2 log entries, newest first, got %+v (%v)", changes, err)
	}
}

func TestSaveDashboardLayout(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.EnsureDefaultUser(ctx)
	ds, _ := s.Dashboards(ctx, u.ID)

	if err := s.SaveDashboardLayout(ctx, u.ID, ds[0].ID, json.RawMessage(`{bad`)); err != ErrInvalidLayout {
		t.Errorf("expected ErrInvalidLayout, got %v", err)
	}
	if err := s.SaveDashboardLayout(ctx, u.ID+1, ds[0].ID, json.RawMessage(`[]`)); err != ErrNotFound {
		t.Errorf("another user's dashboard must not be writable, got %v", err)
	}
	layout := json.RawMessage(`[{"tile":"storage","w":1}]`)
	if err := s.SaveDashboardLayout(ctx, u.ID, ds[0].ID, layout); err != nil {
		t.Fatal(err)
	}
	ds, _ = s.Dashboards(ctx, u.ID)
	if string(ds[0].Layout) != string(layout) {
		t.Errorf("layout not saved: %s", ds[0].Layout)
	}
}

// The multi-box migration (docs/MULTIDEVICE_PLAN.md, M1) gives everything
// that existed to the first box, "main", and keeps a copy of the database
// as it was.
func TestMigration_BoxesKeepsEarlierDataOnTheFirstBox(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	// A database at the schema before multi-box support.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	last := -1 // the index of the multi-box migration
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE boxes (") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("multi-box migration not found")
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
		`INSERT INTO users (id, name, role, created_at) VALUES (7, 'Anna', 'admin', 'x')`,
		`INSERT INTO timer_owners (service_ref, begin_at, user_id, created_at) VALUES ('1:0:1:AA', 1000, 7, 'x')`,
		`INSERT INTO channel_snapshot VALUES ('1:0:1:AA', 'ARD', 'ARD', 'tv', 1, 2, 1, 1)`,
		`INSERT INTO channel_backups VALUES ('bk1', 'x', 'before', 7)`,
		`INSERT INTO adscan_logos VALUES ('1:0:1:AA', '{}', 'x', '')`,
		`INSERT INTO adscan_results VALUES ('/media/hdd/movie/a.ts', '1:0:1:AA', '{}', 'x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	main, other := box.With(ctx, "main"), box.With(ctx, "bedroom")

	if bs, err := s.Boxes(ctx); err != nil || len(bs) != 1 || bs[0].ID != "main" {
		t.Fatalf("boxes: %v %v", bs, err)
	}
	if id, err := s.TimerOwner(main, "1:0:1:AA", 1000); err != nil || id != 7 {
		t.Errorf("timer owner on main: %d %v", id, err)
	}
	if _, err := s.TimerOwner(other, "1:0:1:AA", 1000); !errors.Is(err, ErrNotFound) {
		t.Errorf("timer owner on another box: %v", err)
	}
	if ch, _, err := s.SeenChannels(main); err != nil || len(ch) != 1 {
		t.Errorf("channels on main: %v %v", ch, err)
	}
	if ch, _, _ := s.SeenChannels(other); len(ch) != 0 {
		t.Errorf("channels on another box: %v", ch)
	}
	if bk, _ := s.ChannelBackups(main); len(bk) != 1 {
		t.Errorf("backups on main: %v", bk)
	}
	if _, ok, _ := s.AdScanLogo(main, "1:0:1:AA"); !ok {
		t.Error("logo on main")
	}
	if _, ok, _ := s.AdScanResult(main, "/media/hdd/movie/a.ts"); !ok {
		t.Error("result on main")
	}
	if _, ok, _ := s.AdScanResult(other, "/media/hdd/movie/a.ts"); ok {
		t.Error("result on another box")
	}
	// The copy of the database as it was holds the old schema.
	backup := fmt.Sprintf("%s.pre-migration-%d", path, last)
	old, err := sql.Open("sqlite", "file:"+backup)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var n int
	if err := old.QueryRow(`SELECT COUNT(*) FROM timer_owners`).Scan(&n); err != nil || n != 1 {
		t.Errorf("backup: %d rows, %v", n, err)
	}
	if _, err := old.Exec(`SELECT box_id FROM timer_owners`); err == nil {
		t.Error("the backup should still have the old schema")
	}
}

func TestOpen_FreshDatabaseNeedsNoBackup(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	matches, _ := filepath.Glob(filepath.Join(dir, "*.pre-migration-*"))
	if len(matches) != 0 {
		t.Errorf("unexpected backup of an empty database: %v", matches)
	}
}

func TestBoxes_SaveAndDeleteRemovesTheirData(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.SaveBox(ctx, Box{ID: "bedroom", Name: "Bedroom", URL: "http://192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	bs, _ := s.Boxes(ctx)
	if len(bs) != 2 || bs[1].ID != "bedroom" || bs[1].Position != 1 {
		t.Fatalf("boxes: %+v", bs)
	}
	s.SaveAdScanResult(box.With(ctx, "bedroom"), "/a.ts", "", []byte(`{}`))
	if err := s.DeleteBox(ctx, "bedroom"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.AdScanResult(box.With(ctx, "bedroom"), "/a.ts"); ok {
		t.Error("a removed box's data must go with it")
	}
	if err := s.DeleteBox(ctx, "bedroom"); !errors.Is(err, ErrBoxNotFound) {
		t.Errorf("deleting twice: %v", err)
	}
}

// Profiles that differ only in case: Create refuses the second one; a pair
// made before that stays editable when the name is not changed.
func TestUsers_CaseVariantNameIsTakenButAnExistingPairStaysEditable(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, err := s.CreateUserLike(ctx, User{Name: "Anna", Role: RoleUser, Color: "blue"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUserLike(ctx, User{Name: "anna", Role: RoleUser, Color: "blue"}, 0); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("a case variant must be taken, got %v", err)
	}
	// A legacy pair, made straight in the table.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO users (name, role, created_at) VALUES ('ANNA', 'user', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	a.Color = "green"
	if err := s.UpdateUser(ctx, a); err != nil {
		t.Fatalf("an unchanged name must not be checked again: %v", err)
	}
	a.Name = "aNNa"
	if err := s.UpdateUser(ctx, a); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("a changed name that matches another is taken, got %v", err)
	}
}

func TestOpen_RefusesADatabaseFromANewerVersion(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+3)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "newer DreamHub") {
		t.Fatalf("want a clear refusal, got %v", err)
	}
}

// J7 review: a database from before the Jellyfin / Emby connector gets its
// cache table on the next start and keeps what it had (plex_cache included).
func TestMigration_JellyfinCacheOnAnOldDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE jellyfin_cache (") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("the jellyfin_cache migration was not found")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO plex_cache (key, data, synced_at) VALUES ('libraries', '[]', 5)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, _, ok, err := s.JellyfinCache(ctx, "libraries"); err != nil || ok {
		t.Fatalf("a fresh table: %v %v", ok, err)
	}
	if err := s.PutJellyfinCache(ctx, "libraries", `["a"]`, 9); err != nil {
		t.Fatal(err)
	}
	if data, at, ok, err := s.JellyfinCache(ctx, "libraries"); err != nil || !ok || data != `["a"]` || at != 9 {
		t.Errorf("stored and read: %q %d %v %v", data, at, ok, err)
	}
	if _, at, ok, _ := s.PlexCache(ctx, "libraries"); !ok || at != 5 {
		t.Errorf("Plex's cache is untouched: %d %v", at, ok)
	}
}

// A database from before the library index keeps its caches and gains the
// index tables, empty (the one-time import is the index package's job).
func TestMigration_LibraryIndexOnAnOldDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE library_item (") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("the library index migration was not found")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO plex_cache (key, data, synced_at) VALUES ('machine', '"M"', 5)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jellyfin_cache (key, data, synced_at) VALUES ('machine', '"J"', 6)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if data, at, ok, err := s.PlexCache(ctx, "machine"); err != nil || !ok || data != `"M"` || at != 5 {
		t.Fatalf("plex cache lost: %v %v %q", ok, err, data)
	}
	if _, _, ok, _ := s.JellyfinCache(ctx, "machine"); !ok {
		t.Fatal("jellyfin cache lost")
	}
	for _, table := range []string{"library_section", "library_item", "library_genre", "library_detail", "library_children",
		"library_continue", "library_instance_state", "library_link", "library_import", "library_fts"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d rows, %v", table, n, err)
		}
	}
	// The search table follows the rows (insert, rename, delete).
	if _, err := s.db.Exec(`INSERT INTO library_item (instance_id, item_id, section_id, kind, title, norm_title, sort_title) VALUES ('i','1','s','film','Zürcher','zurcher','zurcher')`); err != nil {
		t.Fatal(err)
	}
	match := func(q string) int {
		var n int
		s.db.QueryRow(`SELECT COUNT(*) FROM library_fts WHERE library_fts MATCH ?`, q).Scan(&n)
		return n
	}
	if match(`"zur"*`) != 1 {
		t.Fatal("not searchable after insert")
	}
	s.db.Exec(`UPDATE library_item SET norm_title = 'matrix' WHERE item_id = '1'`)
	if match(`"zur"*`) != 0 || match(`"mat"*`) != 1 {
		t.Fatal("search not updated after a rename")
	}
	s.db.Exec(`DELETE FROM library_item`)
	if match(`"mat"*`) != 0 {
		t.Fatal("search not updated after a delete")
	}
}

// M1: a fresh database has not been onboarded, an old one counts as onboarded (no wizard after an update).
func TestMigration_TVOnboardedOnlyForExistingInstallations(t *testing.T) {
	ctx := context.Background()
	fresh, _ := openTemp(t)
	if got, _ := fresh.Settings(ctx, GlobalScope); got["tv.onboarded"] != nil {
		t.Errorf("a fresh database must not have the setting: %v", got["tv.onboarded"])
	}

	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	last := len(migrations) - 1 // the onboarded migration is the last one at the time of M1
	for last > 0 && !strings.Contains(migrations[last], "tv.onboarded") {
		last--
	}
	if !strings.Contains(migrations[last], "tv.onboarded") {
		t.Fatal("the tv.onboarded migration was not found")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (name, role, created_at) VALUES ('Anna', 'admin', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("%v (adjust the insert to the users table)", err)
	}
	db.Close()
	old, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	got, _ := old.Settings(ctx, GlobalScope)
	if string(got["tv.onboarded"]) != "true" {
		t.Errorf("an existing installation counts as onboarded, got %q", got["tv.onboarded"])
	}
}

// P2: the migration of tv.onboarded on a database of the release before the wizard (0.13.1 and its schema), by what the
// database holds. An empty one (a file made but never set up) stays un-onboarded; every other sign of use is onboarded.
func TestMigration_TVOnboardedByWhatTheOldDatabaseHolds(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string // "" = the setting does not exist
	}{
		{"empty", ``, ""},
		{"a user", `INSERT INTO users (name, role, created_at) VALUES ('Anna', 'admin', '2026-01-01T00:00:00Z')`, "true"},
		{"a setting only", `INSERT INTO settings (user_id, key, value, updated_at) VALUES (0, 'ui.language', '"de"', '2026-01-01T00:00:00Z')`, "true"},
		{"a change log line only", `INSERT INTO change_log (at, action, summary) VALUES ('2026-01-01T00:00:00Z', 'x', 'y')`, "true"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, FileName))
			if err != nil {
				t.Fatal(err)
			}
			last := len(migrations) - 1
			for last > 0 && !strings.Contains(migrations[last], "tv.onboarded") {
				last--
			}
			for i := 0; i < last; i++ {
				if _, err := db.Exec(migrations[i]); err != nil {
					t.Fatalf("migration %d: %v", i+1, err)
				}
			}
			if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
				t.Fatal(err)
			}
			if c.sql != "" {
				if _, err := db.Exec(c.sql); err != nil {
					t.Fatal(err)
				}
			}
			db.Close()
			st, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			got, _ := st.Settings(context.Background(), GlobalScope)
			if string(got["tv.onboarded"]) != c.want {
				t.Errorf("%s: tv.onboarded = %q, want %q", c.name, got["tv.onboarded"], c.want)
			}
			// A second start does not change the answer (the migration ran once).
			st.Close()
			st2, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer st2.Close()
			got, _ = st2.Settings(context.Background(), GlobalScope)
			if string(got["tv.onboarded"]) != c.want {
				t.Errorf("%s after a second start: %q", c.name, got["tv.onboarded"])
			}
		})
	}
}
