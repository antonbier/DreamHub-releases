package jellyseerr

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPClient(t *testing.T) {
	var posted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/auth/me":
			w.Write([]byte(`{"id":1}`))
		case r.URL.Path == "/api/v1/status":
			w.Write([]byte(`{"version":"2.1.0"}`))
		case r.URL.Path == "/api/v1/movie/603":
			w.Write([]byte(`{"mediaInfo":{"status":3,"requests":[{"status":2}]}}`))
		case r.URL.Path == "/api/v1/movie/604":
			w.Write([]byte(`{"mediaInfo":{"status":1,"requests":[{"status":3}]}}`))
		case r.URL.Path == "/api/v1/tv/1399":
			w.Write([]byte(`{}`))
		case r.URL.Path == "/api/v1/request" && r.Method == http.MethodPost:
			b := make([]byte, 200)
			n, _ := r.Body.Read(b)
			posted = string(b[:n])
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := NewHTTPClient()
	good, ctx := Conn{URL: srv.URL + "/", APIKey: "k"}, context.Background()

	if v, err := c.Version(ctx, good); err != nil || v != "2.1.0" {
		t.Errorf("version: %q %v", v, err)
	}
	if _, err := c.Version(ctx, Conn{URL: srv.URL, APIKey: "bad"}); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("a wrong key: %v", err)
	}
	if _, err := c.Version(ctx, Conn{}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("not configured: %v", err)
	}
	if _, err := c.Version(ctx, Conn{URL: "http://127.0.0.1:1", APIKey: "k"}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("unreachable: %v", err)
	}
	for _, tc := range []struct {
		kind string
		id   int64
		want State
	}{{Film, 603, Processing}, {Film, 604, Declined}, {Series, 1399, None}} {
		if s, err := c.Lookup(ctx, good, tc.kind, tc.id); err != nil || s != tc.want {
			t.Errorf("lookup %s %d: %q %v", tc.kind, tc.id, s, err)
		}
	}
	if _, err := c.Lookup(ctx, good, Film, 9); !errors.Is(err, ErrUnknownTitle) {
		t.Errorf("unknown title: %v", err)
	}
	if err := c.Request(ctx, good, Series, 1399, nil); err != nil || posted != `{"mediaId":1399,"mediaType":"tv","seasons":"all"}` {
		t.Errorf("request: %v %q", err, posted)
	}
}

func TestParseTMDB(t *testing.T) {
	if n, ok := ParseTMDB([]string{"imdb:tt1", "tmdb:603"}); !ok || n != 603 {
		t.Errorf("%d %v", n, ok)
	}
	if _, ok := ParseTMDB([]string{"tmdb:", "tmdb:x", "tvdb:5"}); ok {
		t.Error("no tmdb id here")
	}
}

func TestHTTPClientSearch(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		query = r.URL.RawQuery
		w.Write([]byte(`{"page":2,"totalPages":3,"results":[
			{"id":603,"mediaType":"movie","title":"The Matrix","releaseDate":"1999-03-31","posterPath":"/m.jpg","mediaInfo":{"status":5}},
			{"id":1399,"mediaType":"tv","name":"Game of Thrones","firstAirDate":"2011-04-17","mediaInfo":{"status":1,"requests":[{"status":3}]}},
			{"id":287,"mediaType":"person","name":"Someone"},
			{"id":0,"mediaType":"movie","title":"No id"}]}`))
	}))
	defer srv.Close()
	c, ctx := NewHTTPClient(), context.Background()
	p, err := c.Search(ctx, Conn{URL: srv.URL, APIKey: "k"}, " matrix & more ", 2)
	if err != nil || p.Page != 2 || p.TotalPages != 3 || len(p.Results) != 2 {
		t.Fatalf("search: %+v %v", p, err)
	}
	if query != "query=matrix%20%26%20more&page=2" {
		t.Errorf("query: %q", query)
	}
	m, g := p.Results[0], p.Results[1]
	if m.Kind != Film || m.Year != 1999 || m.State != Available || m.Poster != "/m.jpg" {
		t.Errorf("film: %+v", m)
	}
	if g.Kind != Series || g.Title != "Game of Thrones" || g.State != Declined {
		t.Errorf("series: %+v", g)
	}
	if _, err := c.Search(ctx, Conn{URL: srv.URL, APIKey: "bad"}, "x", 1); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("a wrong key: %v", err)
	}
	if p, err := c.Search(ctx, Conn{URL: srv.URL, APIKey: "k"}, "  ", 1); err != nil || len(p.Results) != 0 {
		t.Errorf("empty search: %+v %v", p, err)
	}
}

func TestHTTPClientListRequestsAndTitle(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/api/v1/request":
			query = r.URL.RawQuery
			w.Write([]byte(`{"pageInfo":{"results":4},"results":[
				{"id":9,"status":2,"type":"movie","createdAt":"2026-11-01T10:00:00.000Z","updatedAt":"2026-11-02T10:00:00.000Z","media":{"mediaType":"movie","tmdbId":603,"status":5},"requestedBy":{"displayName":"Someone"}},
				{"id":8,"status":3,"type":"tv","createdAt":"2026-11-01T10:00:00.000Z","declineReason":"  not now ","media":{"mediaType":"tv","tmdbId":1399,"status":1},"seasons":[{"seasonNumber":0},{"seasonNumber":2}]},
				{"id":7,"status":1,"type":"movie","media":{"mediaType":"movie","tmdbId":11,"status":2}},
				{"id":6,"status":2,"type":"music","media":{"tmdbId":5}}]}`))
		case "/api/v1/movie/603":
			w.Write([]byte(`{"title":"The Matrix","releaseDate":"1999-03-31","posterPath":"/m.jpg"}`))
		case "/api/v1/tv/1399":
			w.Write([]byte(`{"name":"Game of Thrones","firstAirDate":"2011-04-17"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, ctx, conn := NewHTTPClient(), context.Background(), Conn{URL: srv.URL, APIKey: "k"}
	rs, err := c.ListRequests(ctx, conn, 500)
	if err != nil || len(rs) != 3 {
		t.Fatalf("requests: %+v %v", rs, err)
	}
	if query != "take=100&skip=0&filter=all&sort=modified" {
		t.Errorf("a long list is bounded: %q", query)
	}
	a, d, w := rs[0], rs[1], rs[2]
	if a.Kind != Film || a.Status != ReqApproved || a.Media != Available || a.At == 0 || a.TMDB != 603 {
		t.Errorf("approved: %+v", a)
	}
	if d.Kind != Series || d.Status != ReqDeclined || d.Reason != "not now" || len(d.Seasons) != 1 || d.Seasons[0] != 2 {
		t.Errorf("declined: %+v", d)
	}
	if w.Status != ReqWaiting || w.Media != Pending {
		t.Errorf("waiting: %+v", w)
	}
	if _, err := c.ListRequests(ctx, Conn{URL: srv.URL, APIKey: "bad"}, 10); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("a wrong key: %v", err)
	}
	m, err := c.Title(ctx, conn, Film, 603)
	if err != nil || m.Title != "The Matrix" || m.Year != 1999 || m.Poster != "/m.jpg" {
		t.Errorf("film title: %+v %v", m, err)
	}
	g, err := c.Title(ctx, conn, Series, 1399)
	if err != nil || g.Title != "Game of Thrones" || g.Year != 2011 {
		t.Errorf("series title: %+v %v", g, err)
	}
	if _, err := c.Title(ctx, conn, Film, 5); !errors.Is(err, ErrUnknownTitle) {
		t.Errorf("unknown: %v", err)
	}
}
