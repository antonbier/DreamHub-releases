package webcontrol

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// D7: no /web/movielist leaves DreamHub without a well-formed dirname (absolute, with a trailing slash): WebControl
// prints a getMovieSubdirs traceback for a missing or unstatable one.
func TestMovieListAlwaysSendsAWellFormedDirname(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/web/getlocations":
			w.Write([]byte(`<e2locations><e2location>/media/hdd/movie</e2location></e2locations>`))
		case "/web/movielist":
			r.ParseForm()
			mu.Lock()
			seen = append(seen, r.Form.Get("dirname"))
			mu.Unlock()
			w.Write([]byte(`<e2movielist></e2movielist>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewHTTPClient(srv.URL)
	if _, err := c.MovieList(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !strings.HasPrefix(seen[0], "/") || !strings.HasSuffix(seen[0], "/") {
		t.Fatalf("dirnames sent: %q", seen)
	}
}

// movieBox is a box whose getcurrlocation, getlocations and movielist answers a test chooses; it records the
// dirname of every movielist request, "<none>" for a bare one.
func movieBox(t *testing.T, cur, locs func(w http.ResponseWriter), seen *[]string) *HTTPClient {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/web/getcurrlocation":
			cur(w)
		case "/web/getlocations":
			locs(w)
		case "/web/movielist":
			r.ParseForm()
			d := "<none>"
			if r.Form.Has("dirname") {
				d = r.Form.Get("dirname")
			}
			mu.Lock()
			*seen = append(*seen, d)
			mu.Unlock()
			w.Write([]byte(`<e2movielist></e2movielist>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return NewHTTPClient(srv.URL)
}

func xmlLocs(paths ...string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		s := "<e2locations>"
		for _, p := range paths {
			s += "<e2location>" + p + "</e2location>"
		}
		w.Write([]byte(s + "</e2locations>"))
	}
}

func fail500(w http.ResponseWriter) { http.Error(w, "boom", http.StatusInternalServerError) }

// D12: the default folder (getcurrlocation) wins over the first getlocations entry.
func TestMovieListNamesTheDefaultFolder(t *testing.T) {
	var seen []string
	c := movieBox(t, xmlLocs("/media/hdd/movie/"), xmlLocs("/usb/", "/media/hdd/movie/"), &seen)
	if _, err := c.MovieList(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "/media/hdd/movie/" {
		t.Fatalf("dirnames sent: %q", seen)
	}
}

// D12: without a getcurrlocation answer the first getlocations entry is used.
func TestMovieListFallsBackToFirstLocation(t *testing.T) {
	var seen []string
	c := movieBox(t, fail500, xmlLocs("/usb"), &seen)
	if _, err := c.MovieList(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "/usb/" {
		t.Fatalf("dirnames sent: %q", seen)
	}
}

// D12: when neither answers, no bare movielist is sent: an error without a known folder, the last good folder otherwise.
func TestMovieListNeverSendsBareRequest(t *testing.T) {
	for name, empty := range map[string]func(w http.ResponseWriter){
		"empty": xmlLocs(),
		"500":   fail500,
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			c := movieBox(t, empty, empty, &seen)
			if _, err := c.MovieList(context.Background()); err == nil {
				t.Fatal("want an error when no folder is known")
			}
			if len(seen) != 0 {
				t.Fatalf("movielist was requested: %q", seen)
			}
		})
	}
	t.Run("last folder", func(t *testing.T) {
		var seen []string
		down := false
		var mu sync.Mutex
		cur := func(w http.ResponseWriter) {
			mu.Lock()
			d := down
			mu.Unlock()
			if d {
				fail500(w)
				return
			}
			xmlLocs("/media/hdd/movie/")(w)
		}
		locs := func(w http.ResponseWriter) {
			mu.Lock()
			d := down
			mu.Unlock()
			if d {
				fail500(w)
				return
			}
			xmlLocs("/media/hdd/movie/")(w)
		}
		c := movieBox(t, cur, locs, &seen)
		if _, err := c.MovieList(context.Background()); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		down = true
		mu.Unlock()
		if _, err := c.MovieList(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(seen) != 2 || seen[1] != "/media/hdd/movie/" {
			t.Fatalf("dirnames sent: %q", seen)
		}
	})
}
