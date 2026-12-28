package hubs

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

// stalledClient answers Open with a body that never produces a byte, like a
// server whose data has stopped arriving mid-film.
type stalledClient struct {
	jellyfin.Client
	body *blockingReader
}

func (c stalledClient) Open(context.Context, jellyfin.Conn, string, string, string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: c.body}, nil
}

func TestJellyfinStream_GivesUpOnAStalledServer(t *testing.T) {
	old := streamStallTimeout
	streamStallTimeout = 30 * time.Millisecond
	defer func() { streamStallTimeout = old }()

	src := newBlockingReader()
	h := &Jellyfin{Client: stalledClient{body: src}, Now: time.Now}
	id := h.newTicket(jfTicket{itemID: "abc", expires: time.Now().Add(time.Hour)})
	req := httptest.NewRequest("GET", "/api/v1/jellyfin/stream/"+id+"/file.mkv", nil)
	req.SetPathValue("ticket", id)
	req.RemoteAddr = "127.0.0.1:5000"
	done := make(chan struct{})
	go func() {
		h.Stream(httptest.NewRecorder(), req)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream hung on a stalled server")
	}
	select {
	case <-src.closed:
	default:
		t.Error("the stalled body wasn't closed")
	}
}

func TestJellyfinStream_OnlyTheMachineItselfAndOnlyATicket(t *testing.T) {
	h := &Jellyfin{Client: stalledClient{body: newBlockingReader()}, Now: time.Now}
	id := h.newTicket(jfTicket{itemID: "abc", expires: time.Now().Add(time.Hour)})
	for _, c := range []struct {
		addr, ticket string
		want         int
	}{{"192.168.1.9:5000", id, 403}, {"127.0.0.1:5000", "nope", 404}} {
		req := httptest.NewRequest("GET", "/x", nil)
		req.SetPathValue("ticket", c.ticket)
		req.RemoteAddr = c.addr
		rec := httptest.NewRecorder()
		h.Stream(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s ticket %q: %d, want %d", c.addr, c.ticket, rec.Code, c.want)
		}
	}
}

func TestJellyfinTickets_AreBoundedAndExpire(t *testing.T) {
	now := time.Now()
	h := &Jellyfin{Now: func() time.Time { return now }}
	old := h.newTicket(jfTicket{expires: now.Add(time.Minute)})
	now = now.Add(time.Hour)
	for i := 0; i < maxTickets+5; i++ {
		h.newTicket(jfTicket{expires: now.Add(time.Duration(i+1) * time.Minute)})
	}
	if _, ok := h.tickets[old]; ok || len(h.tickets) > maxTickets {
		t.Errorf("expired and surplus tickets go: %d tickets", len(h.tickets))
	}
}

// fakeFileServer is a minimal server's /Videos/{id}/stream: it honours Range,
// checks the key the way the dialect sends it and can cut the connection
// after some bytes, like a server that went away mid-film.
func fakeFileServer(t *testing.T, cutAfter int) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var ranges []string
	data := bytes.Repeat([]byte("0123456789"), 1000) // 10 000 bytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), `Token="k"`) {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()
		if cutAfter > 0 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
			w.Write(data[:cutAfter])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // the connection drops
		}
		http.ServeContent(w, r, "f.mkv", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(srv.Close)
	return srv, &ranges
}

func streamFrom(h *Jellyfin, id, rng string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/v1/jellyfin/stream/"+id+"/file.mkv", nil)
	req.SetPathValue("ticket", id)
	req.RemoteAddr = "127.0.0.1:5000"
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	rec := httptest.NewRecorder()
	h.Stream(rec, req)
	return rec
}

func TestJellyfinStream_RangeSecondViewerAndAServerThatGoesAway(t *testing.T) {
	good, ranges := fakeFileServer(t, 0)
	h := &Jellyfin{Client: jellyfin.NewHTTPClient("test"), Now: time.Now}
	conn := jellyfin.Conn{URL: good.URL, APIKey: "k"}
	a := h.newTicket(jfTicket{conn: conn, itemID: "0123456789abcdef0123456789abcdef", expires: time.Now().Add(time.Hour)})
	b := h.newTicket(jfTicket{conn: conn, itemID: "fedcba9876543210fedcba9876543210", expires: time.Now().Add(time.Hour)})

	// The box's Range request goes through; the answer is the server's partial one.
	rec := streamFrom(h, a, "bytes=9990-")
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 10 || rec.Header().Get("Content-Range") != "bytes 9990-9999/10000" {
		t.Errorf("range: %d %d %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Range"))
	}
	if got := *ranges; len(got) != 1 || got[0] != "bytes=9990-" {
		t.Errorf("the server saw %v", got)
	}
	// A second viewer, a second ticket, concurrently, neither disturbs the other.
	var wg sync.WaitGroup
	for _, id := range []string{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r := streamFrom(h, id, ""); r.Code != 200 || r.Body.Len() != 10000 {
				t.Errorf("ticket %s: %d %d", id, r.Code, r.Body.Len())
			}
		}()
	}
	wg.Wait()
	// A range past the end is the server's 416, passed on.
	if r := streamFrom(h, a, "bytes=20000-"); r.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("past the end: %d", r.Code)
	}

	// A server that drops the connection mid-film: the handler returns with
	// what came (no panic, no hang); the box sees a short body.
	cut, _ := fakeFileServer(t, 2000)
	c := h.newTicket(jfTicket{conn: jellyfin.Conn{URL: cut.URL, APIKey: "k"}, itemID: "0123456789abcdef0123456789abcdef", expires: time.Now().Add(time.Hour)})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- streamFrom(h, c, "") }()
	select {
	case r := <-done:
		if r.Body.Len() >= 10000 {
			t.Errorf("a cut stream is not complete: %d", r.Body.Len())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hung on a server that went away")
	}

	// A revoked key: the box gets an error, not the server's page.
	bad := h.newTicket(jfTicket{conn: jellyfin.Conn{URL: good.URL, APIKey: "revoked"}, itemID: "0123456789abcdef0123456789abcdef", expires: time.Now().Add(time.Hour)})
	if r := streamFrom(h, bad, ""); r.Code != http.StatusBadGateway {
		t.Errorf("a revoked key: %d", r.Code)
	}
}

type rejectingClient struct {
	jellyfin.Client
	err error
}

func (c rejectingClient) Open(context.Context, jellyfin.Conn, string, string, string) (*http.Response, error) {
	return nil, c.err
}

// A key revoked after the ticket was made is told apart from an offline server (R4-4-01).
func TestJellyfinStream_RevokedKeyIsNotOffline(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{{jellyfin.ErrUnauthorized, CodeJellyfinUnauthorized}, {jellyfin.ErrUnreachable, CodeJellyfinOffline}} {
		h := &Jellyfin{Client: rejectingClient{err: c.err}, Now: time.Now}
		id := h.newTicket(jfTicket{itemID: "abc", expires: time.Now().Add(time.Hour)})
		req := httptest.NewRequest("GET", "/x", nil)
		req.SetPathValue("ticket", id)
		req.RemoteAddr = "127.0.0.1:5000"
		rec := httptest.NewRecorder()
		h.Stream(rec, req)
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}
