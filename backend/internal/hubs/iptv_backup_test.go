package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

func openIPTVBackupStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// Favourites and folders go into a backup by profile name and come back on a
// fresh box; a provider is found again by its kind and shown address, and a
// login in its stored address never travels.
func TestIPTVBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := openIPTVBackupStore(t)
	anna, _ := src.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	pid, _ := src.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://u:secret@tv.example/l.m3u"}`})
	gone, _ := src.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Gone", DisplayURL: "http://other.example/l.m3u", Config: `{"url":"http://other.example/l.m3u"}`})
	news, _ := src.CreateIPTVFolder(ctx, anna.ID, "News")
	src.AddIPTVFavourite(ctx, anna.ID, store.IPTVFavourite{Provider: "p:" + itoa(pid), Channel: "t:a", Name: "A", FolderID: news.ID})
	src.AddIPTVFavourite(ctx, anna.ID, store.IPTVFavourite{Provider: "netcast:lgat", Channel: "name:ORF 1", Name: "ORF 1"})
	src.AddIPTVFavourite(ctx, anna.ID, store.IPTVFavourite{Provider: "p:" + itoa(gone), Channel: "t:g", Name: "G"})
	src.DeleteIPTVProvider(ctx, gone) // its favourite has nothing to be found by

	b := &IPTVBackup{Store: src}
	items, err := b.Items(ctx)
	if err != nil || len(items) != 1 || items[0].SizeBytes == 0 || !items[0].DefaultIncluded {
		t.Fatalf("items: %+v %v", items, err)
	}
	raw, err := b.Export(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), `"p:`) {
		t.Fatalf("a login or a database id in the backup: %s", raw)
	}
	var p iptvBackupPayload
	json.Unmarshal(raw, &p)
	if len(p.Profiles) != 1 || len(p.Profiles[0].Favourites) != 2 || p.Profiles[0].Favourites[1].Folder != "News" {
		t.Fatalf("payload: %s", raw)
	}
	// an item list that leaves it out exports nothing
	none, _ := b.Export(ctx, []string{"other"})
	if strings.Contains(string(none), "Anna") {
		t.Fatalf("not asked for: %s", none)
	}

	// a fresh box: Anna exists, Ben (in the file) does not; the playlist is set up again
	dst := openIPTVBackupStore(t)
	anna2, _ := dst.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	pid2, _ := dst.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://tv.example/l.m3u"}`})
	var withBen iptvBackupPayload
	json.Unmarshal(raw, &withBen)
	withBen.Profiles = append(withBen.Profiles, iptvBackupProfile{Name: "Ben", Folders: []string{"X"}, Favourites: []iptvBackupFavourite{{Provider: "netcast:lgat", Channel: "t:x", Name: "x"}}})
	withBen.Profiles[0].Favourites = append(withBen.Profiles[0].Favourites,
		iptvBackupFavourite{Provider: "netcast:lgat", Channel: strings.Repeat("c", 1000), Name: "too long"})
	data, _ := json.Marshal(withBen)
	d := &IPTVBackup{Store: dst}
	for i := 0; i < 2; i++ { // twice: restoring again adds nothing
		if err := d.Restore(ctx, data); err != nil {
			t.Fatal(err)
		}
	}
	favs, _ := dst.IPTVFavourites(ctx, anna2.ID)
	folders, _ := dst.IPTVFolders(ctx, anna2.ID)
	if len(favs) != 2 || len(folders) != 1 || folders[0].Name != "News" {
		t.Fatalf("restored: %+v %+v", favs, folders)
	}
	for _, f := range favs {
		switch f.Channel {
		case "t:a":
			if f.Provider != "p:"+itoa(pid2) || f.FolderID != folders[0].ID {
				t.Fatalf("playlist favourite: %+v", f)
			}
		case "name:ORF 1":
			if f.Provider != "netcast:lgat" || f.FolderID != 0 {
				t.Fatalf("netcast favourite: %+v", f)
			}
		default:
			t.Fatalf("unexpected %+v", f)
		}
	}
	// restoring leaves alone what a profile has done since: a filed favourite stays filed
	other, _ := dst.CreateIPTVFolder(ctx, anna2.ID, "Mine")
	dst.MoveIPTVFavourite(ctx, anna2.ID, "netcast:lgat", "name:ORF 1", other.ID)
	d.Restore(ctx, data)
	favs, _ = dst.IPTVFavourites(ctx, anna2.ID)
	for _, f := range favs {
		if f.Channel == "name:ORF 1" && f.FolderID != other.ID {
			t.Fatalf("restore moved a favourite: %+v", f)
		}
	}
	// a payload of another format is ignored, not an error
	if err := d.Restore(ctx, json.RawMessage(`{"version":99}`)); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(ctx, json.RawMessage(`[1,2`)); err != nil {
		t.Fatal(err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Channels a person took out of a group travel by provider kind and shown
// address like favourites, and come back on a fresh box; they are their own
// item, so a backup of favourites alone leaves them out.
func TestIPTVBackupSplits(t *testing.T) {
	ctx := context.Background()
	src := openIPTVBackupStore(t)
	pid, _ := src.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://u:secret@tv.example/l.m3u"}`})
	src.SetIPTVSplit(ctx, "p:"+itoa(pid), "t:a", true)
	src.SetIPTVSplit(ctx, "netcast:lgat", "name:ORF 1", true)

	b := &IPTVBackup{Store: src}
	items, err := b.Items(ctx)
	if err != nil || len(items) != 1 || items[0].ID != "matching" {
		t.Fatalf("items: %+v %v", items, err)
	}
	raw, _ := b.Export(ctx, nil)
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), `"p:`) {
		t.Fatalf("a login or a database id in the backup: %s", raw)
	}
	only, _ := b.Export(ctx, []string{"favourites"})
	if strings.Contains(string(only), "ORF") {
		t.Fatalf("not asked for: %s", only)
	}

	dst := openIPTVBackupStore(t)
	npid, _ := dst.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: "playlist", Name: "Mine", DisplayURL: "http://tv.example/l.m3u", Config: `{"url":"http://tv.example/l.m3u"}`})
	if err := (&IPTVBackup{Store: dst}).Restore(ctx, raw); err != nil {
		t.Fatal(err)
	}
	got, _ := dst.IPTVSplits(ctx)
	if len(got) != 2 || got[0].Provider != "netcast:lgat" || got[1].Provider != "p:"+itoa(npid) {
		t.Fatalf("restored: %+v", got)
	}
	// restoring twice adds nothing
	(&IPTVBackup{Store: dst}).Restore(ctx, raw)
	if again, _ := dst.IPTVSplits(ctx); len(again) != 2 {
		t.Fatalf("twice: %+v", again)
	}
}

// The bouquet a folder was made into travels by profile and folder name; the
// channels put there are not kept, so the restored link starts without them.
func TestIPTVBackupFolderLinks(t *testing.T) {
	ctx := context.Background()
	src := openIPTVBackupStore(t)
	u, _ := src.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	f, _ := src.CreateIPTVFolder(ctx, u.ID, "News")
	link := store.IPTVFolderLink{BouquetRef: "1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.news.tv\" ORDER BY bouquet", BouquetName: "News (TV)", Kind: "tv"}
	if err := src.SaveIPTVFolderLink(ctx, u.ID, f.ID, "News", link, []store.IPTVMember{{URLHash: "h", Ident: "i", Name: "n"}}, []uint64{1}); err != nil {
		t.Fatal(err)
	}
	b := &IPTVBackup{Store: src}
	items, _ := b.Items(ctx)
	found := false
	for _, it := range items {
		found = found || it.ID == "links"
	}
	if !found {
		t.Fatalf("items: %+v", items)
	}
	raw, _ := b.Export(ctx, nil)
	only, _ := b.Export(ctx, []string{"favourites"})
	if strings.Contains(string(only), "userbouquet") {
		t.Fatalf("not asked for: %s", only)
	}

	dst := openIPTVBackupStore(t)
	u2, _ := dst.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleAdmin})
	d := &IPTVBackup{Store: dst}
	for i := 0; i < 2; i++ { // twice: the second changes nothing
		if err := d.Restore(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	folders, _ := dst.IPTVFolders(ctx, u2.ID)
	if len(folders) != 1 {
		t.Fatalf("folders: %+v", folders)
	}
	got, err := dst.IPTVFolderLink(ctx, u2.ID, folders[0].ID)
	if err != nil || got.BouquetName != "News (TV)" || got.Kind != "tv" {
		t.Fatalf("link: %+v %v", got, err)
	}
	// forgetting the link leaves nothing behind; deleting a folder takes its link with it
	if err := dst.DeleteIPTVFolder(ctx, u2.ID, folders[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.IPTVFolderLink(ctx, u2.ID, folders[0].ID); !errors.Is(err, store.ErrIPTVLinkNotFound) {
		t.Fatalf("link outlived its folder: %v", err)
	}
}
