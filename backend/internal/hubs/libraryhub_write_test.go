package hubs

import (
	"context"
	"encoding/json"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibraryStream_OnlyTheMachineItselfAndOnlyATicket(t *testing.T) {
	h := &LibraryHub{}
	id := h.newTicket(libTicket{expires: time.Now().Add(time.Hour)})
	for _, c := range []struct {
		addr, ticket string
		want         int
	}{{"192.168.1.9:5000", id, 403}, {"127.0.0.1:5000", "nope", 404}, {"[::1]:5000", "nope", 404}, {"", id, 403}} {
		req := httptest.NewRequest("GET", "/x", nil)
		req.SetPathValue("ticket", c.ticket)
		req.RemoteAddr = c.addr
		rec := httptest.NewRecorder()
		h.Stream(rec, req)
		if rec.Code != c.want {
			t.Errorf("%q ticket %q: %d, want %d", c.addr, c.ticket, rec.Code, c.want)
		}
	}
}

func TestLibraryTickets_AreBoundedAndExpire(t *testing.T) {
	now := time.Now()
	h := &LibraryHub{Now: func() time.Time { return now }}
	old := h.newTicket(libTicket{expires: now.Add(time.Minute)})
	now = now.Add(time.Hour)
	for i := 0; i < libMaxTickets+5; i++ {
		h.newTicket(libTicket{expires: now.Add(time.Duration(i+1) * time.Minute)})
	}
	if _, ok := h.tickets.m[old]; ok || len(h.tickets.m) > libMaxTickets {
		t.Errorf("expired and surplus tickets go: %d tickets", len(h.tickets.m))
	}
	// An expired ticket is not served.
	exp := h.newTicket(libTicket{expires: now.Add(-time.Second)})
	req := httptest.NewRequest("GET", "/x", nil)
	req.SetPathValue("ticket", exp)
	req.RemoteAddr = "127.0.0.1:1"
	rec := httptest.NewRecorder()
	h.Stream(rec, req)
	if rec.Code != 404 {
		t.Errorf("an expired ticket: %d", rec.Code)
	}
}

func TestLibraryKindRight(t *testing.T) {
	if kindRight("plex") != "plex.use" || kindRight("jellyfin") != "jellyfin.use" {
		t.Errorf("the right follows the kind: %s %s", kindRight("plex"), kindRight("jellyfin"))
	}
}

func TestLibraryDisplayTitle(t *testing.T) {
	got := libDisplayTitle(libItemForTest())
	if !strings.Contains(got, "Dark S02E01 · Folge 1") {
		t.Errorf("%q", got)
	}
}

func libItemForTest() library.Item {
	return library.Item{Type: "episode", ShowTitle: "Dark", ParentIndex: 2, Index: 1, Title: "Folge 1"}
}

// A second "Sync now" while one is queued or running starts nothing: every
// sync is a full read of the server, so a double click must not queue a line
// of them.
func TestLibrarySyncNow_OneAtATime(t *testing.T) {
	c := libCases()[0]
	e := newLibEnv(t, []library.Driver{c.driver}, c.cfg)
	var list struct {
		Instances []struct{ ID string } `json:"instances"`
	}
	e.get(t, "/api/v1/library/instances", 200, &list)
	if len(list.Instances) != 1 {
		t.Fatalf("instances: %+v", list.Instances)
	}
	id := list.Instances[0].ID
	post := func() string {
		req := httptest.NewRequest("POST", "/api/v1/library/instances/"+id+"/sync", nil)
		req = req.WithContext(httpx.WithUser(req.Context(), store.User{Name: "Anna", Role: store.RoleAdmin}))
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		e.hub.syncNow(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("sync: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	e.hub.syncing.Store(id, true) // one is on its way
	if b := post(); !strings.Contains(b, `"started":false`) {
		t.Errorf("a second sync started: %s", b)
	}
	e.hub.syncing.Delete(id)
	if b := post(); !strings.Contains(b, `"started":true`) {
		t.Errorf("the first sync did not start: %s", b)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, busy := e.hub.syncing.Load(id); !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sync never finished")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// htmlPictures is a server that answers a picture request with a page.
type htmlPictures struct{ library.Driver }

func (htmlPictures) Image(context.Context, library.Conn, library.ImageRef, int, int) ([]byte, string, error) {
	return []byte("<html><script>alert(1)</script></html>"), "image/jpeg", nil
}

// Pictures come from another machine: what is not a picture is neither stored
// nor served from DreamHub's address, and a real one is marked nosniff.
func TestLibraryImage_OnlyRealPicturesAreServed(t *testing.T) {
	c := libCases()[0]
	e := newLibEnv(t, []library.Driver{htmlPictures{c.driver}}, c.cfg)
	e.hub.Refresh(context.Background())
	var rows viewRows
	e.get(t, "/api/v1/library/items?tab=films", 200, &rows)
	if len(rows.Items) == 0 {
		t.Fatal("no film in the mock")
	}
	k := url.QueryEscape(rows.Items[0].Instance + ":" + rows.Items[0].Ref)
	e.get(t, "/api/v1/library/image?w=240&k="+k, 404, nil)
	if n := dirFiles(t, e.hub.Images.Dir); n != 0 {
		t.Errorf("a page was stored as a picture: %d files", n)
	}
	// A real picture goes out with nosniff.
	rec := httptest.NewRecorder()
	writeImage(rec, []byte("\x89PNG\r\n\x1a\n"), "image/png")
	if rec.Code != 200 || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("png: %d %v", rec.Code, rec.Header())
	}
	rec = httptest.NewRecorder()
	writeImage(rec, []byte("<svg onload=alert(1)>"), "image/svg+xml")
	if rec.Code != 404 {
		t.Errorf("svg: %d", rec.Code)
	}
}

func dirFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// U4: a ticket made for the browser is fetched from any address and plays the
// file; a ticket made for the box is still the machine's alone.
func TestLibraryWebPlay_AFileForTheBrowserAndTheBoxStaysLoopbackOnly(t *testing.T) {
	c := libCases()[0]
	e := newLibEnv(t, []library.Driver{c.driver}, c.cfg)
	e.hub.Refresh(context.Background())
	var rows viewRows
	e.get(t, "/api/v1/library/items?tab=films", 200, &rows)
	if len(rows.Items) == 0 {
		t.Fatal("no film in the mock")
	}
	f := rows.Items[0]
	var out struct {
		URL       string `json:"url"`
		Container string `json:"container"`
		Title     string `json:"title"`
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/x", strings.NewReader(body))
		req = req.WithContext(httpx.WithUser(req.Context(), store.User{Name: "Anna", Role: store.RoleAdmin}))
		req.SetPathValue("id", f.Instance)
		req.SetPathValue("ref", f.Ref)
		rec := httptest.NewRecorder()
		e.hub.webPlay(rec, req)
		return rec
	}
	first := post(`{}`)
	if first.Code != 200 {
		t.Fatalf("web-play: %d %s", first.Code, first.Body)
	}
	if err := json.Unmarshal(first.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.URL, "/api/v1/library/stream/") || out.Title == "" {
		t.Fatalf("%+v", out)
	}
	ticket := strings.Split(strings.TrimPrefix(out.URL, "/api/v1/library/stream/"), "/")[0]
	req := httptest.NewRequest("GET", out.URL, nil)
	req.SetPathValue("ticket", ticket)
	req.RemoteAddr = "192.168.1.50:4000"
	rec := httptest.NewRecorder()
	e.hub.Stream(rec, req)
	if rec.Code != 200 && rec.Code != 206 || rec.Body.Len() == 0 {
		t.Fatalf("the browser could not fetch its file: %d (%d bytes)", rec.Code, rec.Body.Len())
	}
	// Nothing to play: no such version.
	if bad := post(`{"media":9}`); bad.Code != 409 {
		t.Fatalf("a version that does not exist: %d", bad.Code)
	}
}
