package immich

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fake is a small Immich: two albums (one shared), a video and a picture.
func fake(t *testing.T, key string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("x-api-key") != key {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			if strings.Contains(r.URL.RawQuery, "key=") {
				t.Error("the key must not be in the URL")
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api/albums", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("shared") == "true" {
			_, _ = w.Write([]byte(`[{"id":"bbbbbbbb-0000","albumName":"Shared","assetCount":1,"endDate":"2025-01-01T00:00:00.000Z"},{"id":"aaaaaaaa-0000","albumName":"Dup","assetCount":9}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"aaaaaaaa-0000","albumName":"Holiday","assetCount":3,"albumThumbnailAssetId":"cccccccc-0001","startDate":"2024-07-01T10:00:00.000Z","endDate":"2024-07-14T10:00:00.000Z"},{"id":"../etc","albumName":"bad"}]`))
	}))
	mux.HandleFunc("/api/albums/aaaaaaaa-0000", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"aaaaaaaa-0000","albumName":"Holiday","assetCount":3,"assets":[
{"id":"cccccccc-0001","type":"IMAGE","fileCreatedAt":"2024-07-01T10:00:00.000Z","exifInfo":{"description":" Beach "}},
{"id":"cccccccc-0002","type":"VIDEO","fileCreatedAt":"2024-07-02T10:00:00.000Z"},
{"id":"cccccccc-0003","type":"IMAGE","isTrashed":true},
{"id":"cccccccc-0004","type":"IMAGE","fileCreatedAt":"2024-07-03T10:00:00.000Z"}]}`))
	}))
	// the Immich 2 shape: the album lists no pictures, the search does (two pages)
	mux.HandleFunc("/api/albums/ffffffff-0000", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"ffffffff-0000","albumName":"Two","assetCount":3,"assets":[]}`))
	}))
	mux.HandleFunc("/api/search/metadata", auth(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AlbumIDs []string `json:"albumIds"`
			Page     int      `json:"page"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != http.MethodPost || len(body.AlbumIDs) != 1 || body.AlbumIDs[0] != "ffffffff-0000" {
			t.Errorf("search %s %+v", r.Method, body)
		}
		if body.Page == 1 {
			_, _ = w.Write([]byte(`{"assets":{"items":[{"id":"eeeeeeee-0001","type":"IMAGE"},{"id":"eeeeeeee-0002","type":"IMAGE"}],"nextPage":"2"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"assets":{"items":[{"id":"eeeeeeee-0003","type":"IMAGE"}],"nextPage":null}}`))
	}))
	mux.HandleFunc("/api/assets/cccccccc-0001/thumbnail", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("size") != "preview" {
			t.Errorf("size %q", r.URL.Query().Get("size"))
		}
		w.Header().Set("Content-Type", "image/webp")
		_, _ = w.Write([]byte("PIC"))
	}))
	return httptest.NewServer(mux)
}

func TestAlbumsAndAssets(t *testing.T) {
	s := fake(t, "k")
	defer s.Close()
	c := Conn{URL: s.URL + "/", APIKey: " k "}
	al, err := c.Albums(context.Background())
	if err != nil || len(al) != 2 {
		t.Fatalf("albums: %v %v", al, err)
	}
	// Newest end date first; the bad id and the duplicate are dropped.
	if al[1].ID != "aaaaaaaa-0000" || al[1].Cover != "cccccccc-0001" || al[1].Start == 0 || al[0].Name != "Shared" {
		t.Errorf("albums: %+v", al)
	}
	a, assets, err := c.Album(context.Background(), "aaaaaaaa-0000")
	if err != nil || a.Count != 2 || len(assets) != 2 || assets[0].Title != "Beach" || assets[1].ID != "cccccccc-0004" {
		t.Errorf("album: %+v %+v %v", a, assets, err)
	}
	b, ct, err := c.Image(context.Background(), "cccccccc-0001", "")
	if err != nil || string(b) != "PIC" || ct != "image/webp" {
		t.Errorf("image: %q %q %v", b, ct, err)
	}
}

func TestErrors(t *testing.T) {
	s := fake(t, "k")
	defer s.Close()
	ctx := context.Background()
	if err := (Conn{URL: s.URL, APIKey: "wrong"}).Ping(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("wrong key: %v", err)
	}
	if err := (Conn{URL: s.URL}).Ping(ctx); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no key: %v", err)
	}
	if err := (Conn{URL: "ftp://x", APIKey: "k"}).Ping(ctx); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("bad scheme: %v", err)
	}
	if _, _, err := (Conn{URL: s.URL, APIKey: "k"}).Album(ctx, "../x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if _, _, err := (Conn{URL: s.URL, APIKey: "k"}).Album(ctx, "dddddddd-0000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing album: %v", err)
	}
	s.Close()
	err := (Conn{URL: s.URL, APIKey: "secretkey"}).Ping(ctx)
	if !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), "secretkey") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("down: %v", err)
	}
	if (Conn{URL: "http://u:p@host:1/x?y=1", APIKey: "k"}).base() != "http://host:1/x" {
		t.Error("the address loses login and query")
	}
}

func TestAlbumWithoutAssetsUsesTheSearch(t *testing.T) {
	s := fake(t, "k")
	defer s.Close()
	c := Conn{URL: s.URL, APIKey: "k"}
	al, as, err := c.Album(context.Background(), "ffffffff-0000")
	if err != nil || len(as) != 3 || al.Count != 3 || as[2].ID != "eeeeeeee-0003" {
		t.Fatalf("album: %+v %+v %v", al, as, err)
	}
}

// The timeline over several albums: Immich answers a request naming two albums only with pictures in both,
// so the client asks one album at a time and merges (rc101: the timeline stayed empty).
func TestTimelineMergesAlbumsAndPagesByDate(t *testing.T) {
	var bodies []map[string]any
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		ids, _ := body["albumIds"].([]any)
		if len(ids) > 1 {
			_, _ = w.Write([]byte(`{"assets":{"items":[],"nextPage":null}}`)) // the real server: in all of them
			return
		}
		item := func(id, day string) string {
			return `{"id":"` + id + `","type":"IMAGE","fileCreatedAt":"` + day + `"}`
		}
		switch {
		case len(ids) == 1 && ids[0] == "aaaaaaaa-0000":
			_, _ = w.Write([]byte(`{"assets":{"items":[` + item("cccccccc-0a", "2024-07-04T10:00:00.000Z") + `,` + item("cccccccc-0c", "2024-07-02T10:00:00.000Z") + `],"nextPage":"2"}}`))
		case len(ids) == 1 && ids[0] == "aaaaaaaa-0001":
			_, _ = w.Write([]byte(`{"assets":{"items":[` + item("cccccccc-0b", "2024-07-03T10:00:00.000Z") + `,` + item("cccccccc-0c", "2024-07-02T10:00:00.000Z") + `],"nextPage":null}}`))
		default:
			t.Errorf("unexpected %v", body)
		}
	}))
	defer srv.Close()
	c := Conn{URL: srv.URL, APIKey: "k"}
	out, next, err := c.Timeline(context.Background(), []string{"aaaaaaaa-0000", "aaaaaaaa-0001"}, 0, 3)
	if err != nil || len(out) != 3 || out[0].ID != "cccccccc-0a" || out[1].ID != "cccccccc-0b" || out[2].ID != "cccccccc-0c" {
		t.Fatalf("merged newest first, a picture in two albums once: %+v %v", out, err)
	}
	if next != out[2].Taken || next == 0 {
		t.Errorf("a full page: the cursor is the day it ended on: %d %+v", next, out)
	}
	for _, b := range bodies {
		if _, has := b["takenBefore"]; has {
			t.Errorf("the first page has no takenBefore: %v", b)
		}
	}
	bodies = nil
	if _, _, err := c.Timeline(context.Background(), []string{"aaaaaaaa-0000"}, next, 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := bodies[0]["takenBefore"].(string); got != "2024-07-02T10:00:00.000Z" {
		t.Errorf("the next page asks from the cursor: %v", bodies[0])
	}
	// every album refused: the error, not an empty timeline
	bad := Conn{URL: "http://127.0.0.1:1", APIKey: "k"}
	if _, _, err := bad.Timeline(context.Background(), []string{"aaaaaaaa-0000", "aaaaaaaa-0001"}, 0, 3); err == nil {
		t.Error("an unreachable server is an error")
	}
	if out, next, err := c.Timeline(context.Background(), []string{}, 0, 3); err != nil || len(out) != 0 || next != 0 {
		t.Errorf("no album: %v %v %v", out, next, err)
	}
}
