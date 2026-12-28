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

func TestIPTVProviders(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.SaveIPTVProvider(ctx, IPTVProvider{Kind: "playlist", Name: "tv.example", DisplayURL: "http://tv.example/l.m3u",
		Config: `{"url":"http://u:p@tv.example/l.m3u"}`})
	if err != nil || id == 0 {
		t.Fatalf("save: %d %v", id, err)
	}
	got, err := s.IPTVProvider(ctx, id)
	if err != nil || got.Config == "" || got.Kind != "playlist" || got.CreatedAt.IsZero() {
		t.Fatalf("provider: %+v %v", got, err)
	}
	// the listing never carries the config (it may hold a login)
	list, _ := s.IPTVProviders(ctx)
	if len(list) != 1 || list[0].Config != "" || list[0].DisplayURL != "http://tv.example/l.m3u" {
		t.Fatalf("list: %+v", list)
	}
	// another box sees nothing of it
	other := box.With(ctx, "bedroom")
	if l, _ := s.IPTVProviders(other); len(l) != 0 {
		t.Fatalf("other box: %+v", l)
	}
	if _, err := s.IPTVProvider(other, id); !errors.Is(err, ErrIPTVProviderNotFound) {
		t.Fatalf("other box get: %v", err)
	}
	if err := s.DeleteIPTVProvider(other, id); !errors.Is(err, ErrIPTVProviderNotFound) {
		t.Fatalf("other box delete: %v", err)
	}
	if err := s.DeleteIPTVProvider(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IPTVProvider(ctx, id); !errors.Is(err, ErrIPTVProviderNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

// Remembering a playlist makes (or finds) its provider, the same address on
// the same box being one provider however many bouquets it fills.
func TestSaveIPTVSourceMakesProvider(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	src := IPTVSource{Name: "tv.example", URL: "http://u:p@tv.example/l.m3u", DisplayURL: "http://tv.example/l.m3u",
		BouquetRef: "ref1", BouquetName: "One", Kind: "tv"}
	id1, err := s.SaveIPTVSource(ctx, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	src.BouquetRef, src.BouquetName = "ref2", "Two"
	id2, err := s.SaveIPTVSource(ctx, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.IPTVSource(ctx, id1)
	b, _ := s.IPTVSource(ctx, id2)
	if a.ProviderID == 0 || a.ProviderID != b.ProviderID {
		t.Fatalf("providers: %d %d", a.ProviderID, b.ProviderID)
	}
	if l, _ := s.IPTVProviders(ctx); len(l) != 1 {
		t.Fatalf("providers: %+v", l)
	}
	p, _ := s.IPTVProvider(ctx, a.ProviderID)
	if !strings.Contains(p.Config, "u:p@tv.example") {
		t.Fatalf("config: %q", p.Config)
	}
	// forgetting a remembered playlist keeps the provider
	if err := s.DeleteIPTVSource(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.IPTVProviders(ctx); len(l) != 1 {
		t.Fatalf("providers after forget: %+v", l)
	}
}

// The migration turns the playlists remembered before providers existed into
// providers, per box and per address, and leaves the old table readable.
func TestMigrationRemembersPlaylistsAsProviders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dreamhub.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE iptv_providers") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("provider migration not found")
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
		`INSERT INTO iptv_sources (id, box_id, name, url, display_url, bouquet_ref, bouquet_name, kind, created_at) VALUES
			(1, 'main', 'A', 'http://u:p@a.example/l.m3u', 'http://a.example/l.m3u', 'r1', 'B1', 'tv', '2026-01-01T00:00:00Z'),
			(2, 'main', 'A', 'http://u:p@a.example/l.m3u', 'http://a.example/l.m3u', 'r2', 'B2', 'tv', '2026-01-02T00:00:00Z'),
			(3, 'main', 'C', 'http://c.example/l.m3u', 'http://c.example/l.m3u', 'r1', 'B1', 'tv', '2026-01-03T00:00:00Z'),
			(4, 'bedroom', 'A', 'http://u:p@a.example/l.m3u', 'http://a.example/l.m3u', 'r1', 'B1', 'tv', '2026-01-04T00:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v", err)
		}
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	main := box.With(ctx, "main")
	list, err := s.IPTVProviders(main)
	if err != nil || len(list) != 2 {
		t.Fatalf("main providers: %+v %v", list, err)
	}
	if l, _ := s.IPTVProviders(box.With(ctx, "bedroom")); len(l) != 1 {
		t.Fatalf("bedroom providers: %+v", l)
	}
	one, _ := s.IPTVSource(main, 1)
	two, _ := s.IPTVSource(main, 2)
	three, _ := s.IPTVSource(main, 3)
	if one.ProviderID == 0 || one.ProviderID != two.ProviderID || three.ProviderID == one.ProviderID {
		t.Fatalf("links: %d %d %d", one.ProviderID, two.ProviderID, three.ProviderID)
	}
	p, err := s.IPTVProvider(main, one.ProviderID)
	if err != nil || p.Kind != "playlist" || p.Name != "A" || p.DisplayURL != "http://a.example/l.m3u" || !strings.Contains(p.Config, "u:p@a.example") {
		t.Fatalf("provider: %+v %v", p, err)
	}
	// the migration keeps a copy of the database it came from
	if _, err := filepath.Glob(path + ".pre-migration-*"); err != nil {
		t.Fatal(err)
	}
}
