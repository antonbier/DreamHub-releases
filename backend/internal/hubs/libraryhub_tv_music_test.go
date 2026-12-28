package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
)

// musicDriver is the Plex driver with a small music library on top: 3 albums
// (the cursor pages them 2 + 1), one with 2 songs.
type musicDriver struct {
	library.Driver
	down bool
}

func (m *musicDriver) Albums(_ context.Context, _ library.Conn, cursor string, size int) ([]library.Album, string, error) {
	if m.down {
		return nil, "", library.ErrUnreachable
	}
	all := []library.Album{
		{Ref: "a1", Title: "First", Artist: "Ann", Year: 1999, Tracks: 2, Cover: "/library/metadata/a1/thumb/1"},
		{Ref: "a2", Title: "Second", Artist: "Bob", Tracks: 1},
		{Ref: "a3", Title: "Third", Artist: "Cy"},
	}
	switch cursor {
	case "":
		return all[:2], "0:2", nil
	case "0:2":
		return all[2:], "", nil
	}
	return nil, "", library.ErrNotFound
}

func (m *musicDriver) Tracks(_ context.Context, _ library.Conn, ref string) ([]library.Track, error) {
	if m.down {
		return nil, library.ErrUnreachable
	}
	if ref != "a1" {
		return nil, library.ErrNotFound
	}
	return []library.Track{
		{Ref: "t1", Title: "One", Artist: "Ann", Album: "First", Index: 1, Duration: 61000},
		{Ref: "t2", Title: "Two", Artist: "Ann", Album: "First", Duration: 5000},
	}, nil
}

func (m *musicDriver) Item(ctx context.Context, c library.Conn, ref string) (library.Item, error) {
	if ref == "t1" {
		return library.Item{Ref: "t1", Type: "track", Title: "One", Duration: 61000,
			Versions: []library.Version{{ID: "0", Parts: []library.Part{{Ref: "/library/parts/1/1/f.mp3", Container: "mp3"}}}}}, nil
	}
	return m.Driver.Item(ctx, c, ref)
}

func TestLibraryTVMusic(t *testing.T) {
	md := &musicDriver{Driver: plexdriver.New(pmock.New())}
	cfg := plexCfg()
	cfg.PlayOnBox = true
	e := newLibEnv(t, []library.Driver{md}, cfg)
	ctx := context.Background()
	box := &playBox{}
	e.hub.WC = box
	e.hub.StreamBase = "http://127.0.0.1:8765"
	e.hub.Refresh(ctx)
	user, _ := e.st.EnsureDefaultUser(ctx)

	type page struct {
		V     int       `json:"v"`
		Items []tvAlbum `json:"items"`
		Next  string    `json:"next"`
		Off   []string  `json:"off"`
	}
	var p1, p2 page
	e.get(t, "/api/v1/library/tv/music", 200, &p1)
	if p1.V != 1 || len(p1.Items) != 2 || p1.Next == "" || p1.Items[0].T != "First" || p1.Items[0].A != "Ann" || p1.Items[0].S != "P" {
		t.Fatalf("page 1: %+v", p1)
	}
	if !strings.HasPrefix(p1.Items[0].K, "plex-") || !strings.Contains(p1.Items[0].I, "kind=poster") || p1.Items[1].I != "" {
		t.Fatalf("keys and covers: %+v", p1.Items)
	}
	e.get(t, "/api/v1/library/tv/music?after="+url.QueryEscape(p1.Next), 200, &p2)
	if len(p2.Items) != 1 || p2.Items[0].T != "Third" || p2.Next != "" {
		t.Fatalf("page 2: %+v", p2)
	}
	e.get(t, "/api/v1/library/tv/music?after=garbage", 400, nil)

	// The songs of an album, then one of them plays through tv/play.
	var al struct {
		Items []tvTrack `json:"items"`
		Off   bool      `json:"off"`
	}
	e.get(t, "/api/v1/library/tv/music/"+url.PathEscape(p1.Items[0].K), 200, &al)
	if len(al.Items) != 2 || al.Off || al.Items[0].T != "One" || al.Items[0].D != 61 || al.Items[1].N != 2 {
		t.Fatalf("songs: %+v", al)
	}
	e.get(t, "/api/v1/library/tv/music/"+url.PathEscape(p1.Items[0].K[:len(p1.Items[0].K)-2]+"zz"), 404, nil)
	e.get(t, "/api/v1/library/tv/music/nonsense", 404, nil)

	body := `{"key":` + `"` + al.Items[0].K + `"}`
	r := httptest.NewRequest("POST", "/x", strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
	rec := httptest.NewRecorder()
	e.hub.tvPlay(rec, r)
	var pl struct {
		T    string `json:"t"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pl); rec.Code != http.StatusOK || err != nil || pl.T == "" || pl.Name != "One" {
		t.Fatalf("play a song: %d %s", rec.Code, rec.Body)
	}
	if len(box.played) != 1 || !strings.Contains(box.played[0], "/api/v1/library/stream/"+pl.T) || box.starts[0] != 0 {
		t.Fatalf("the box was told: %v %v", box.played, box.starts)
	}

	// A silent server: no albums, named in `off`; the album page says off.
	md.down = true
	var off page
	e.get(t, "/api/v1/library/tv/music", 200, &off)
	if len(off.Items) != 0 || len(off.Off) != 1 || off.Off[0] != "P" {
		t.Fatalf("off: %+v", off)
	}
	var offAl struct{ Off bool }
	e.get(t, "/api/v1/library/tv/music/"+url.PathEscape(p1.Items[0].K), 200, &offAl)
	if !offAl.Off {
		t.Fatal("an album of a silent server says off")
	}
}

// A server whose driver cannot list music is not asked.
func TestLibraryTVMusicNoDriver(t *testing.T) {
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New())}, plexCfg())
	e.hub.Refresh(context.Background())
	var p struct {
		Items   []tvAlbum `json:"items"`
		Servers int       `json:"servers"`
	}
	e.get(t, "/api/v1/library/tv/music", 200, &p)
	if len(p.Items) != 0 {
		t.Fatalf("%+v", p)
	}
}
