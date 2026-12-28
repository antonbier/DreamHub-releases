package hubs

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// E1: the TV's music page said "nothing here" although music libraries were
// chosen. These tests read through the real HTTP clients (the mocks have no
// music) against fake servers, with the choice the settings store.
const (
	jfMusicLib = "cccccccccccccccccccccccccccccc99"
	jfFilmLib  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1"
	jfUser     = "11111111111111111111111111111111"
)

func plexMusicServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/identity":
			io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"abc","version":"1.43"}}`)
		case "/":
			io.WriteString(w, `{"MediaContainer":{"friendlyName":"Unraid","version":"1.43"}}`)
		case "/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie","title":"Filme"},{"key":"3","type":"artist","title":"Musik"}]}}`)
		case "/library/sections/1/all":
			io.WriteString(w, `{"MediaContainer":{"size":0,"Metadata":[]}}`)
		case "/library/sections/3/albums":
			io.WriteString(w, `{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[{"ratingKey":"301","type":"album","title":"Abbey Road","parentTitle":"The Beatles","year":1969,"leafCount":17}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func jellyfinMusicServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/System/Info/Public":
			io.WriteString(w, `{"ServerName":"Jf","Id":"srv1","Version":"10.10.0","ProductName":"Jellyfin Server"}`)
		case r.URL.Path == "/System/Info":
			io.WriteString(w, `{"ServerName":"Jf","Id":"srv1","Version":"10.10.0"}`)
		case r.URL.Path == "/UserViews":
			io.WriteString(w, `{"Items":[{"Id":"`+jfFilmLib+`","Name":"Filme","CollectionType":"movies"},{"Id":"`+jfMusicLib+`","Name":"Musik","CollectionType":"music"}]}`)
		case r.URL.Path == "/Items" && r.URL.Query().Get("parentId") == jfMusicLib:
			io.WriteString(w, `{"Items":[{"Id":"dddddddddddddddddddddddddddddd01","Name":"Abbey Road","Type":"MusicAlbum","AlbumArtist":"The Beatles","ProductionYear":1969,"ChildCount":17}],"TotalRecordCount":1}`)
		case r.URL.Path == "/Items":
			io.WriteString(w, `{"Items":[],"TotalRecordCount":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLibraryTVMusicThroughTheRealClients(t *testing.T) {
	type tc struct {
		name   string
		driver library.Driver
		cfg    func(url string, libs map[string]bool) instances.Config
		server func(*testing.T) *httptest.Server
		libs   []map[string]bool
	}
	cases := []tc{
		{"plex", plexdriver.New(plex.NewHTTPClient("test")),
			func(u string, l map[string]bool) instances.Config {
				return instances.Config{Slot: "plex", Kind: "plex", Addresses: []string{u}, Secret: "tok", Libraries: l}
			}, plexMusicServer,
			[]map[string]bool{nil, {"1": true, "3": true}, {"3": true}, {"1": true}}},
		{"jellyfin", jellyfindriver.New(jellyfin.NewHTTPClient("test"), "jellyfin"),
			func(u string, l map[string]bool) instances.Config {
				return instances.Config{Slot: "jellyfin", Kind: "jellyfin", Addresses: []string{u}, Secret: "key", UserID: jfUser, Libraries: l}
			}, jellyfinMusicServer,
			[]map[string]bool{nil, {jfFilmLib: true, jfMusicLib: true}, {jfMusicLib: true}, {jfFilmLib: true}}},
	}
	for _, c := range cases {
		for i, libs := range c.libs {
			t.Run(c.name, func(t *testing.T) {
				srv := c.server(t)
				e := newLibEnv(t, []library.Driver{c.driver}, c.cfg(srv.URL, libs))
				e.hub.Refresh(context.Background())
				var p struct {
					Items []tvAlbum `json:"items"`
					Off   []string  `json:"off"`
				}
				e.get(t, "/api/v1/library/tv/music", 200, &p)
				if len(p.Items) != 1 || p.Items[0].T != "Abbey Road" || len(p.Off) != 0 {
					t.Fatalf("choice #%d %v: albums %+v off %v", i, libs, p.Items, p.Off)
				}
			})
		}
	}
}
