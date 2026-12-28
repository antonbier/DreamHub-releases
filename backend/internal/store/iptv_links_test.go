package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// The scope check of the link table is rebuilt for the scopes 'source' and
// 'group' without losing a link that was there (a folder's or a list's), and
// the database is copied before the migration runs.
func TestIPTVLinkTableRebuildKeepsTheLinks(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "dreamhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE iptv_folder_bouquets_new") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("rebuild migration not found")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO iptv_sources (box_id, name, url, display_url, bouquet_ref, bouquet_name, kind, created_at) VALUES ('main', 'Fav', 'folder:1:7', '', 'r', 'Fav (TV)', 'tv', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO iptv_folder_bouquets (box_id, user_id, scope, scope_key, source_id, created_at) VALUES ('main', 1, 'folder', '7', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if matches, _ := filepath.Glob(filepath.Join(dir, "dreamhub.db.pre-migration-*")); len(matches) != 1 {
		t.Errorf("no copy of the database before the migration: %v", matches)
	}
	l, err := s.IPTVFolderLink(ctx, 1, 7)
	if err != nil || l.BouquetRef != "r" {
		t.Fatalf("the folder's link is gone: %+v %v", l, err)
	}
	if err := s.SaveIPTVScopeLink(ctx, 1, "p:3", "Films", "Films", IPTVFolderLink{BouquetRef: "g", BouquetName: "Films (TV)", Kind: "tv"}, nil, nil); err != nil {
		t.Fatalf("a group's link is refused: %v", err)
	}
}

func TestIPTVScopeLinks(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	link := IPTVFolderLink{BouquetRef: "1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"a\"", BouquetName: "Source (TV)", Kind: "tv"}
	m := []IPTVMember{{URLHash: "h1", Ident: "t:a", Name: "A"}}
	if _, err := s.IPTVScopeLink(ctx, 1, "p:3", ""); !errors.Is(err, ErrIPTVLinkNotFound) {
		t.Fatalf("a link out of nothing: %v", err)
	}
	if err := s.SaveIPTVScopeLink(ctx, 1, "p:3", "", "Mine", link, m, []uint64{1, 2}); err != nil {
		t.Fatal(err)
	}
	got, err := s.IPTVScopeLink(ctx, 1, "p:3", "")
	if err != nil || got.Scope != IPTVScopeSource || got.BouquetName != "Source (TV)" {
		t.Fatalf("source link: %+v %v", got, err)
	}
	// a group of the same source is a link of its own; another profile has none
	if err := s.SaveIPTVScopeLink(ctx, 1, "p:3", "News | DE", "News", IPTVFolderLink{BouquetRef: "n", BouquetName: "News (TV)", Kind: "tv"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if g, err := s.IPTVScopeLink(ctx, 1, "p:3", "News | DE"); err != nil || g.Scope != IPTVScopeGroup || g.BouquetRef != "n" {
		t.Fatalf("group link: %+v %v", g, err)
	}
	if _, err := s.IPTVScopeLink(ctx, 2, "p:3", ""); !errors.Is(err, ErrIPTVLinkNotFound) {
		t.Fatalf("another profile sees the link: %v", err)
	}
	// making more of it into the same bouquet adds; another bouquet replaces
	if err := s.SaveIPTVScopeLink(ctx, 1, "p:3", "", "Mine", link, []IPTVMember{{URLHash: "h2", Ident: "t:b", Name: "B"}}, nil); err != nil {
		t.Fatal(err)
	}
	if mem, _ := s.IPTVMembers(ctx, got.SourceID); len(mem) != 2 {
		t.Fatalf("members after adding: %+v", mem)
	}
	if err := s.SaveIPTVScopeLink(ctx, 1, "p:3", "", "Mine", IPTVFolderLink{BouquetRef: "other", BouquetName: "Other (TV)", Kind: "tv"}, m, nil); err != nil {
		t.Fatal(err)
	}
	if mem, _ := s.IPTVMembers(ctx, got.SourceID); len(mem) != 1 {
		t.Fatalf("members after another bouquet: %+v", mem)
	}
	all, err := s.IPTVScopeLinks(ctx, 1)
	if err != nil || len(all) != 2 {
		t.Fatalf("links: %+v %v", all, err)
	}
	// a link is no remembered list
	if lists, _ := s.IPTVSources(ctx); len(lists) != 0 {
		t.Fatalf("a link shows as a remembered list: %+v", lists)
	}
	if err := s.ForgetIPTVScopeLink(ctx, 1, "p:3", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IPTVScopeLink(ctx, 1, "p:3", ""); !errors.Is(err, ErrIPTVLinkNotFound) {
		t.Fatalf("after forgetting: %v", err)
	}
	if _, err := s.IPTVScopeLink(ctx, 1, "p:3", "News | DE"); err != nil {
		t.Fatalf("forgetting the source took the group: %v", err)
	}
}

// Removing a source takes the links of the source and of its groups with it,
// and no other source's.
func TestIPTVRemovingAProviderForgetsItsLinks(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.SaveIPTVProvider(ctx, IPTVProvider{Kind: "playlist", Name: "A", DisplayURL: "http://a/l.m3u", Config: `{"url":"http://a/l.m3u"}`})
	if err != nil {
		t.Fatal(err)
	}
	ref := fmt.Sprintf("p:%d", id)
	other := fmt.Sprintf("p:%d", id+10) // another source, whose number starts with the same digits
	l := IPTVFolderLink{BouquetRef: "r", BouquetName: "R (TV)", Kind: "tv"}
	for _, c := range [][2]string{{ref, ""}, {ref, "Films"}, {other, ""}, {other, "Films"}} {
		if err := s.SaveIPTVScopeLink(ctx, 1, c[0], c[1], "x", IPTVFolderLink{BouquetRef: l.BouquetRef + c[0] + c[1], BouquetName: l.BouquetName, Kind: "tv"}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteIPTVProvider(ctx, id); err != nil {
		t.Fatal(err)
	}
	left, _ := s.IPTVScopeLinks(ctx, 1)
	if len(left) != 2 || left[0].Key != other || left[1].Key != other+"|Films" {
		t.Fatalf("links left: %+v", left)
	}
}
