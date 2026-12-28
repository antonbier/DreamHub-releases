package plexdriver

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// A Plex server with a film library (1), a series library (2) and two music
// libraries (3, 4), read through the real client (E1: the TV said "nothing
// here" although music libraries were chosen).
func musicServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections":
			io.WriteString(w, `{"MediaContainer":{"size":4,"Directory":[
 {"key":"1","type":"movie","title":"Filme"},{"key":"2","type":"show","title":"Serien"},
 {"key":"3","type":"artist","title":"Musik"},{"key":"4","type":"artist","title":"Hoerspiele"}]}}`)
		case "/library/sections/3/albums":
			io.WriteString(w, `{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[{"ratingKey":"301","type":"album","title":"Abbey Road","parentTitle":"The Beatles","year":1969,"leafCount":17,"thumb":"/library/metadata/301/thumb/1"}]}}`)
		case "/library/sections/4/albums":
			io.WriteString(w, `{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[{"ratingKey":"401","type":"album","title":"Folge 1","parentTitle":"Die drei","leafCount":1}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAlbumsOfChosenLibraries(t *testing.T) {
	srv := musicServer(t)
	d := New(plex.NewHTTPClient("test"))
	for name, tc := range map[string]struct {
		chosen map[string]bool
		want   []string
	}{
		"no choice reads every music library": {nil, []string{"Abbey Road", "Folge 1"}},
		"a chosen music library alone":        {map[string]bool{"4": true}, []string{"Folge 1"}},
		"films and one music library chosen":  {map[string]bool{"1": true, "2": true, "3": true}, []string{"Abbey Road"}},
		"only films and series chosen":        {map[string]bool{"1": true, "2": true}, []string{"Abbey Road", "Folge 1"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := library.Conn{URL: srv.URL, Secret: "tok", Libraries: tc.chosen}
			var got []string
			cursor := ""
			for range 5 {
				albums, next, err := d.Albums(context.Background(), c, cursor, 40)
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range albums {
					got = append(got, a.Title)
				}
				if next == "" {
					break
				}
				cursor = next
			}
			if len(got) != len(tc.want) {
				t.Fatalf("albums %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("albums %v, want %v", got, tc.want)
				}
			}
		})
	}
}
