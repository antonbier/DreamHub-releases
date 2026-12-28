package hubs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
)

// openCounter is a driver whose file cannot be opened; it counts the tries.
type openCounter struct {
	library.Driver
	opens int
	err   error
}

func (o *openCounter) Open(context.Context, library.Conn, library.VersionRef, string) (*http.Response, error) {
	o.opens++
	return nil, o.err
}

func streamRequest(h *LibraryHub, id, rng string, ctx context.Context) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/x", nil).WithContext(ctx)
	req.SetPathValue("ticket", id)
	req.RemoteAddr = "127.0.0.1:1"
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	rec := httptest.NewRecorder()
	h.Stream(rec, req)
	return rec
}

// E1: seeking to the end of a film made the box's player ask for a range at or past the last
// byte; the server (behind a reverse proxy) did not answer it and the proxy gave 502 about 170
// times in a row, the player retrying each time, and the film never ended. A range that starts
// at or after the known size is the end of the file: it is answered here with 416 and
// `Content-Range: bytes */size` (what a file server says, and the player stops), without asking
// the server.
func TestLibraryStream_ARangePastTheEndIsAnsweredHere(t *testing.T) {
	d := &openCounter{err: library.ErrUnreachable}
	h := newLibEnv(t, nil).hub
	id := h.newTicket(libTicket{driver: d, expires: time.Now().Add(time.Hour), size: 1000})
	for _, rng := range []string{"bytes=1000-", "bytes=5000-", "bytes=1000-2000"} {
		rec := streamRequest(h, id, rng, context.Background())
		if rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Range") != "bytes */1000" {
			t.Errorf("%s: %d %q", rng, rec.Code, rec.Header().Get("Content-Range"))
		}
	}
	if d.opens != 0 {
		t.Errorf("the server was asked %d times for a range past the end", d.opens)
	}
	// a range inside the file still goes to the server (and a server that does not answer is a 502)
	if rec := streamRequest(h, id, "bytes=999-", context.Background()); rec.Code != http.StatusBadGateway || d.opens != 1 {
		t.Errorf("inside the file: %d, %d opens", rec.Code, d.opens)
	}
}

// A player that went away (the request's context is cancelled) is not a server that failed: no
// 502 is written for nobody and the server is not marked as not answering.
func TestLibraryStream_AGoneClientIsNotAServerFailure(t *testing.T) {
	d := &openCounter{err: context.Canceled}
	h := newLibEnv(t, nil).hub
	id := h.newTicket(libTicket{driver: d, expires: time.Now().Add(time.Hour), size: 1000})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := streamRequest(h, id, "bytes=10-", ctx)
	if rec.Code == http.StatusBadGateway {
		t.Errorf("a 502 for a client that is gone")
	}
	if !errors.Is(d.err, context.Canceled) {
		t.Fatal("setup")
	}
}

// E1: a source that stopped answering is named in `off` on every row (the TV says *as last seen*)
// and the cache still fills the row; a row that is empty under a filter for that source is empty
// with the source named in `off`, so the TV can say the server is off instead of *nothing here*.
func TestLibraryTVRows_ADeadSourceIsNamedAndTheCacheStillFillsTheRow(t *testing.T) {
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New())}, plexCfg())
	ctx := context.Background()
	e.hub.Refresh(ctx)
	type rowAnswer struct {
		Items []struct{ K, T string }
		Off   []string `json:"off"`
		Names map[string]string
	}
	var alive rowAnswer
	e.get(t, "/api/v1/library/tv/rows/films", 200, &alive)
	if len(alive.Items) == 0 || len(alive.Off) != 0 {
		t.Fatalf("a source that answers: %+v", alive)
	}
	e.hub.Instances.Note("plex", library.ErrUnreachable) // the server stops answering
	var dead rowAnswer
	e.get(t, "/api/v1/library/tv/rows/films", 200, &dead)
	if len(dead.Items) != len(alive.Items) {
		t.Errorf("the cache fills the row: %d cards, was %d", len(dead.Items), len(alive.Items))
	}
	if len(dead.Off) != 1 || dead.Off[0] != "P" || dead.Names["P"] == "" {
		t.Errorf("the dead source is named: off %v, names %v", dead.Off, dead.Names)
	}
	var none rowAnswer // a filter nothing matches (a decade without a film), the source still named off
	e.get(t, "/api/v1/library/tv/rows/films?decade=1920&src=P", 200, &none)
	if len(none.Items) != 0 || len(none.Off) != 1 {
		t.Errorf("an empty filtered row names the dead source: %+v", none)
	}
}
