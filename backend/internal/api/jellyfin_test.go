package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	jfmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	boxmock "github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The Jellyfin / Emby hub's tests run against both dialects of the mock; a
// dialect carries the ids and the address and key of its server.
type jfDialect struct {
	name, url, key, kind     string
	movies, series, music    string
	film, filmSeen, filmPart string // Das Boot (seen), Lola rennt (started), Good Bye, Lenin!
	dark, season2            string
	ep21                     string
}

var jfDialects = []jfDialect{
	{name: "jellyfin", url: jfmock.URL, key: jfmock.APIKey, kind: jellyfin.ServerJellyfin,
		movies: jfmock.MoviesLibrary, series: jfmock.SeriesLibrary, music: jfmock.MusicLibrary,
		filmSeen: jfmock.MovieID(1), filmPart: jfmock.MovieID(2), film: jfmock.MovieID(3),
		dark: jfmock.SeriesID, season2: jfmock.SeasonID(2), ep21: jfmock.EpisodeID(2, 1)},
	{name: "emby", url: jfmock.EmbyURL, key: jfmock.EmbyAPIKey, kind: jellyfin.ServerEmby,
		movies: jfmock.EmbyMoviesLibrary, series: jfmock.EmbySeriesLibrary, music: jfmock.EmbyMusicLibrary,
		filmSeen: jfmock.EmbyMovieID(1), filmPart: jfmock.EmbyMovieID(2), film: jfmock.EmbyMovieID(3),
		dark: jfmock.EmbySeriesID, season2: jfmock.EmbySeasonID(2), ep21: jfmock.EmbyEpisodeID(2, 1)},
}

func (d jfDialect) env(t *testing.T) *env { return d.envWith(t, boxmock.New()) }

// envWith is env with a given mock box, to read what was played on it.
func (d jfDialect) envWith(t *testing.T, box *boxmock.Client) *env {
	t.Helper()
	testEmby = d.kind == jellyfin.ServerEmby
	defer func() { testEmby = false }()
	return newEnvWith(t, box)
}

// connect sets address and key, picks the first account and syncs; the
// dialect is left to be detected.
func (d jfDialect) connect(t *testing.T, e *env) {
	t.Helper()
	resp, b := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.url":"`+d.url+`/","jellyfin.apiKey":"`+d.key+`"}}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d %s", resp.StatusCode, b)
	}
	var users struct {
		Users []struct{ ID, Name string } `json:"users"`
		Kind  string                      `json:"kind"`
	}
	e.json(t, "GET", "/api/v1/jellyfin/users", "", nil, 200, &users)
	if len(users.Users) != 2 || users.Kind != d.kind {
		t.Fatalf("the server's accounts and its detected kind: %+v", users)
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.userId":"`+users.Users[0].ID+`"}}`, nil, 200, nil)
	if resp, b := e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sync: %d %s", resp.StatusCode, b)
	}
	e.libraryRound()
}

type jfItems struct {
	Items []struct {
		ID              string `json:"id"`
		Title           string `json:"title"`
		Watched         bool   `json:"watched"`
		ViewedLeafCount int    `json:"viewedLeafCount"`
	} `json:"items"`
	Meta struct {
		Online   bool  `json:"online"`
		SyncedAt int64 `json:"syncedAt"`
	} `json:"meta"`
}

func (e *env) jfItems(t *testing.T, library string) jfItems {
	t.Helper()
	resp, b := e.do(t, "GET", "/api/v1/jellyfin/libraries/"+library+"/items", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("items of %s: %d %s", library, resp.StatusCode, b)
	}
	var out jfItems
	json.Unmarshal(b, &out)
	return out
}

func (p jfItems) watched(id string) bool {
	for _, it := range p.Items {
		if it.ID == id {
			return it.Watched
		}
	}
	return false
}

func TestJellyfin_NotConfigured(t *testing.T) {
	e := newEnv(t)
	_, b := e.do(t, "GET", "/api/v1/jellyfin/status", "", nil)
	if !strings.Contains(string(b), `"configured":false`) || !strings.Contains(string(b), `"needsUser":false`) {
		t.Errorf("fresh install: %s", b)
	}
	resp, b := e.do(t, "GET", "/api/v1/jellyfin/libraries", "", nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_not_configured" {
		t.Errorf("libraries without a server: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "GET", "/api/v1/jellyfin/users", "", nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_not_configured" {
		t.Errorf("accounts without address and key: %d %s", resp.StatusCode, b)
	}
}

func TestJellyfin_ConnectAndBrowse(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			e := d.env(t)
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.url":"`+d.url+`/","jellyfin.apiKey":"`+d.key+`"}}`, nil)
			_, b := e.do(t, "GET", "/api/v1/jellyfin/status", "", nil)
			if !strings.Contains(string(b), `"needsUser":true`) || !strings.Contains(string(b), `"kind":"`+d.kind+`"`) || !strings.Contains(string(b), `"online":true`) {
				t.Errorf("address and key, no account yet: %s", b)
			}
			d.connect(t, e)

			_, b = e.do(t, "GET", "/api/v1/settings", "", nil)
			var sv struct {
				Sections []struct {
					ID     string `json:"id"`
					Fields []struct {
						Key   string `json:"key"`
						Value any    `json:"value"`
					} `json:"fields"`
				} `json:"sections"`
			}
			json.Unmarshal(b, &sv)
			got := map[string]any{}
			for _, sec := range sv.Sections {
				if sec.ID == "jellyfin" {
					for _, f := range sec.Fields {
						got[f.Key] = f.Value
					}
				}
			}
			if strings.Contains(string(b), d.key) || got["jellyfin.url"] != d.url+"/" || got["jellyfin.kind"] != d.kind {
				t.Errorf("settings: the address as typed, the detected kind stored, never the whole key: %v", got)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/status", "", nil)
			if !strings.Contains(string(b), `"url":"`+d.url+`"`) || !strings.Contains(string(b), `"canPlay":true`) {
				t.Errorf("status: the address without a trailing slash: %s", b)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/libraries", "", nil)
			if !strings.Contains(string(b), `"title":"Filme"`) || !strings.Contains(string(b), `"title":"Serien"`) || strings.Contains(string(b), "Musik") {
				t.Errorf("films and series libraries only: %s", b)
			}
			films := e.jfItems(t, d.movies)
			if len(films.Items) != 6 || !films.watched(d.filmSeen) || films.watched(d.filmPart) || !films.Meta.Online || films.Meta.SyncedAt == 0 {
				t.Errorf("films: %+v", films)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/items/"+d.dark, "", nil)
			if !strings.Contains(string(b), `"children":[{`) || !strings.Contains(string(b), `"title":"Staffel 2"`) {
				t.Errorf("a series lists its seasons: %s", b)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/items/"+d.season2, "", nil)
			if !strings.Contains(string(b), `"title":"Folge 3"`) {
				t.Errorf("a season lists its episodes: %s", b)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/continue", "", nil)
			if !strings.Contains(string(b), `"title":"Lola rennt"`) || !strings.Contains(string(b), `"title":"Folge 1"`) {
				t.Errorf("continue watching: a started film and the next episode: %s", b)
			}
			resp, _ := e.do(t, "GET", "/api/v1/jellyfin/image?id="+d.film+"&w=240", "", nil)
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("poster: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
			}
			resp, _ = e.do(t, "GET", "/api/v1/jellyfin/image?id="+d.film+"&kind=backdrop&w=720", "", nil)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("backdrop: %d", resp.StatusCode)
			}
			for _, bad := range []string{"id=../../System/Info&w=240", "id=" + d.film + "&w=241", "id=" + d.film + "&kind=Thumb&w=240", "id=&w=240"} {
				if resp, _ := e.do(t, "GET", "/api/v1/jellyfin/image?"+bad, "", nil); resp.StatusCode != http.StatusNotFound {
					t.Errorf("only an item's own pictures pass the proxy (%s), got %d", bad, resp.StatusCode)
				}
			}
			if resp, b := e.do(t, "GET", "/api/v1/jellyfin/items/not..an..id", "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("an id that cannot be one: %d %s", resp.StatusCode, b)
			}
		})
	}
}

func TestJellyfin_SettingsAreChecked(t *testing.T) {
	e := newEnv(t)
	for name, body := range map[string]string{
		"address":  `{"values":{"jellyfin.url":"ftp://nope"}}`,
		"account":  `{"values":{"jellyfin.userId":"../../etc"}}`,
		"kind":     `{"values":{"jellyfin.kind":"plex"}}`,
		"apikey":   `{"values":{"jellyfin.apiKey":5}}`,
		"playonbx": `{"values":{"jellyfin.playOnBox":"yes"}}`,
	} {
		if resp, b := e.do(t, "PATCH", "/api/v1/settings", body, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.kind":"emby"}}`, nil, 200, nil)
}

func TestJellyfin_WrongKeyIsUnauthorizedNotOffline(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.url":"`+d.url+`","jellyfin.apiKey":"not-the-key","jellyfin.userId":"`+jfmock.UserID+`"}}`, nil)
	resp, b := e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadGateway || code != "jellyfin_unauthorized" || strings.Contains(string(b), "not-the-key") {
		t.Fatalf("sync with a wrong key: %d %s", resp.StatusCode, b)
	}
	_, b = e.do(t, "GET", "/api/v1/jellyfin/status", "", nil)
	if !strings.Contains(string(b), `"error":"unauthorized"`) || strings.Contains(string(b), "not-the-key") {
		t.Errorf("status: %s", b)
	}
}

func TestJellyfin_WatchedOneDirectlyASeasonByPreview(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			e := d.env(t)
			d.connect(t, e)

			resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.filmPart+"/watched", `{"watched":true}`, nil)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"watched":true`) {
				t.Fatalf("marking a film: %d %s", resp.StatusCode, b)
			}
			if !e.jfItems(t, d.movies).watched(d.filmPart) {
				t.Error("the library list must show the film as watched right away")
			}
			_, b = e.do(t, "GET", "/api/v1/changes?limit=1", "", nil)
			if !strings.Contains(string(b), "Marked as watched on the Jellyfin / Emby server: Lola rennt") {
				t.Errorf("change log: %s", b)
			}

			// A season only through preview and confirm.
			resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.season2+"/watched", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadRequest || code != "jellyfin_needs_preview" {
				t.Fatalf("a season directly: %d %s", resp.StatusCode, b)
			}
			before := len(e.jellyfin.Watched)
			p, status, b := e.plan(t, "/api/v1/jellyfin/items/"+d.season2+"/watched/plan", `{"watched":true}`)
			if status != http.StatusOK || len(p.Plan.Changes) != 3 || !strings.Contains(string(b), "Dark S02E01 · Folge 1") {
				t.Fatalf("season preview: %d %s", status, b)
			}
			if len(e.jellyfin.Watched) != before {
				t.Fatalf("a preview changes nothing, got %v", e.jellyfin.Watched)
			}
			if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
				t.Fatalf("apply: %d %s", resp.StatusCode, b)
			}
			series := e.jfItems(t, d.series)
			if len(series.Items) != 1 || !series.Items[0].Watched || series.Items[0].ViewedLeafCount != 6 {
				t.Errorf("the series must count every episode as seen now: %+v", series)
			}
			// Everything is marked now: nothing left to preview.
			resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.dark+"/watched/plan", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_nothing_to_change" {
				t.Errorf("nothing to change: %d %s", resp.StatusCode, b)
			}
		})
	}
}

// Choosing the account starts nothing in the background here, but a Sync now
// that overlaps a running sync must wait for it, not answer with an empty
// cache.
func TestJellyfin_SyncNowWaitsForTheRunningSync(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	gate := make(chan struct{})
	e.jellyfin.ItemsGate = gate
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.url":"`+d.url+`","jellyfin.apiKey":"`+d.key+`","jellyfin.userId":"`+jfmock.UserID+`"}}`, nil)
	first := make(chan int, 1)
	go func() {
		resp, _ := e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil)
		first <- resp.StatusCode
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, b := e.do(t, "GET", "/api/v1/jellyfin/status", "", nil)
		if strings.Contains(string(b), `"syncing":true`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the first sync never started: %s", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	second := make(chan int, 1)
	go func() {
		resp, _ := e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil)
		second <- resp.StatusCode
	}()
	select {
	case code := <-second:
		t.Fatalf("Sync now answered %d while the first sync was still running", code)
	case <-time.After(200 * time.Millisecond):
	}
	close(gate)
	for _, ch := range []chan int{first, second} {
		select {
		case code := <-ch:
			if code != http.StatusOK {
				t.Fatalf("sync: %d", code)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("a sync never answered")
		}
	}
	// The server was only asked for each library's items once.
	e.jellyfin.Offline = true
	if films := e.jfItems(t, d.movies); len(films.Items) != 6 {
		t.Errorf("the cache must be full once Sync now answered: %d items", len(films.Items))
	}
}

func TestJellyfin_OfflineServesTheCache(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			e := d.env(t)
			d.connect(t, e)
			e.do(t, "GET", "/api/v1/jellyfin/items/"+d.dark, "", nil) // read once: cached
			e.jellyfin.Offline = true

			films := e.jfItems(t, d.movies)
			if len(films.Items) != 6 || films.Meta.Online || films.Meta.SyncedAt == 0 {
				t.Errorf("offline: the cached library, marked offline: %+v", films.Meta)
			}
			_, b := e.do(t, "GET", "/api/v1/jellyfin/items/"+d.dark, "", nil)
			if !strings.Contains(string(b), `"online":false`) || !strings.Contains(string(b), `"title":"Staffel 2"`) {
				t.Errorf("an item read before is served from the cache while off: %s", b)
			}
			resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.film+"/watched", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_offline" {
				t.Errorf("marking while offline: %d %s", resp.StatusCode, b)
			}
			resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.dark+"/watched/plan", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_offline" {
				t.Errorf("planning while offline: %d %s", resp.StatusCode, b)
			}
			if resp, _ = e.do(t, "GET", "/api/v1/jellyfin/image?id="+d.film+"&w=240", "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("an uncached picture while offline: %d", resp.StatusCode)
			}
			_, b = e.do(t, "GET", "/api/v1/jellyfin/continue", "", nil)
			if !strings.Contains(string(b), `"title":"Lola rennt"`) {
				t.Errorf("continue watching from the cache: %s", b)
			}
		})
	}
}

// A picture fetched once stays: the proxy serves it from DreamHub's disk
// cache while the server is off.
func TestJellyfin_PicturesStayWhileOffline(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	d.connect(t, e)
	if resp, _ := e.do(t, "GET", "/api/v1/jellyfin/image?id="+d.film+"&w=240", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("poster: %d", resp.StatusCode)
	}
	e.jellyfin.Offline = true
	if resp, _ := e.do(t, "GET", "/api/v1/jellyfin/image?id="+d.film+"&w=240", "", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("a cached poster while offline: %d", resp.StatusCode)
	}
}

func TestJellyfin_ChooseLibraries(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	d.connect(t, e)
	resp, b := e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":["`+d.movies+`"]}`, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"title":"Serien","kind":"tvshows","count":1,"selected":false`) {
		t.Fatalf("only films: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":["../x"]}`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a library id that cannot be one: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":[]}`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("at least one library: %d", resp.StatusCode)
	}
	e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":["`+d.movies+`","`+d.series+`"]}`, nil)
	e.libraryRound()
	_, b = e.do(t, "GET", "/api/v1/settings", "", nil)
	if !strings.Contains(string(b), `"key":"jellyfin.libraries"`) || strings.Contains(string(b), `"value":"`+d.movies+`,`+d.series+`"`) {
		t.Errorf("every library chosen is stored as empty (new ones show up too): %s", b)
	}
}

func TestJellyfin_AnUnreadableAnswerIsNotOffline(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	d.connect(t, e)
	e.jellyfin.Unreadable = true
	resp, b := e.do(t, "GET", "/api/v1/jellyfin/items/"+d.filmPart, "", nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadGateway || code != "jellyfin_bad_answer" {
		t.Fatalf("an unreadable answer: %d %s", resp.StatusCode, b)
	}
	e.jellyfin.Unreadable = false
	resp, b = e.do(t, "GET", "/api/v1/jellyfin/items/"+d.film, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"online":true`) {
		t.Errorf("after an unreadable answer: %d %s", resp.StatusCode, b)
	}
}

// Another server behind the same address starts the cache over: the old
// one's library must not show under the new one's name.
func TestJellyfin_AnotherServerStartsTheCacheOver(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	d.connect(t, e)
	if err := e.store.PutJellyfinCache(context.Background(), "machine", `"some-other-server"`, 1); err != nil {
		t.Fatal(err)
	}
	if err := e.store.PutJellyfinCache(context.Background(), "items:stale", `[{"id":"x"}]`, 1); err != nil {
		t.Fatal(err)
	}
	e.json(t, "POST", "/api/v1/jellyfin/sync", "", nil, 200, nil)
	if _, _, ok, _ := e.store.JellyfinCache(context.Background(), "items:stale"); ok {
		t.Error("the old server's cache must be gone after a sync that finds another server")
	}
	if films := e.jfItems(t, d.movies); len(films.Items) != 6 {
		t.Errorf("the new server's library: %d items", len(films.Items))
	}
}

// The API key is a secret: never in an answer of the hub, the settings, the
// change log or the log, but part of the sealed backup like Plex's token.
func TestJellyfin_TheKeyNeverLeaks(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			log := &syncBuffer{}
			testLog = log
			e := d.env(t)
			testLog = nil
			d.connect(t, e)

			var all strings.Builder
			for _, req := range [][2]string{
				{"GET", "/api/v1/jellyfin/status"}, {"GET", "/api/v1/jellyfin/users"}, {"GET", "/api/v1/jellyfin/libraries"},
				{"GET", "/api/v1/jellyfin/libraries/" + d.movies + "/items"}, {"GET", "/api/v1/jellyfin/items/" + d.dark},
				{"GET", "/api/v1/jellyfin/continue"}, {"GET", "/api/v1/settings"}, {"GET", "/api/v1/connectors"},
				{"GET", "/api/v1/changes?limit=50"}, {"GET", "/api/v1/status"},
			} {
				_, b := e.do(t, req[0], req[1], "", nil)
				all.Write(b)
			}
			// Failures print what went wrong: a wrong key, an unreadable answer, a server that is off.
			e.do(t, "POST", "/api/v1/jellyfin/items/"+d.film+"/watched", `{"watched":true}`, nil)
			e.jellyfin.Unreadable = true
			_, b := e.do(t, "GET", "/api/v1/jellyfin/items/"+d.filmPart, "", nil)
			all.Write(b)
			e.jellyfin.Unreadable = false
			e.jellyfin.Offline = true
			_, b = e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil)
			all.Write(b)
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.apiKey":"changed-`+d.key+`"}}`, nil)
			_, b = e.do(t, "POST", "/api/v1/jellyfin/sync", "", nil)
			all.Write(b)

			if strings.Contains(all.String(), d.key) {
				t.Errorf("the API key is in an answer")
			}
			if !strings.Contains(log.String(), "jellyfin answer not usable") {
				t.Errorf("the log check is only worth something when the hub logged the failure:\n%s", log.String())
			}
			if strings.Contains(log.String(), d.key) {
				t.Errorf("the API key is in the log:\n%s", log.String())
			}
			secrets, _, err := e.svc.Secrets(context.Background())
			if err != nil || !strings.HasPrefix(secrets["jellyfin.apiKey"], "changed-") {
				t.Errorf("the key is a global secret and goes into a sealed backup: %v %v", err, secrets)
			}
		})
	}
}

func TestJellyfin_ARoleWithoutTheRightCannotUseIt(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	d.connect(t, e)
	_, viewer, _ := e.household(t)
	// A viewer may use the hub (like Plex) but changes no settings of it.
	if resp, b := e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":["`+d.movies+`"]}`, withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a viewer chooses libraries: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "GET", "/api/v1/jellyfin/users", "", withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a viewer lists the server's accounts: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.film+"/watched", `{"watched":true}`, withProfile(viewer)); resp.StatusCode != http.StatusOK {
		t.Errorf("a viewer marks a film: %d %s", resp.StatusCode, b)
	}
}

// jfStreamPath is the stream path inside the service reference the box was
// told to play.
func jfStreamPath(t *testing.T, ref, title string) string {
	t.Helper()
	const prefix = "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a8080/api/v1/jellyfin/stream/"
	if !strings.HasPrefix(ref, prefix) || !strings.HasSuffix(ref, "/file.mkv:"+title) {
		t.Fatalf("the box plays DreamHub's stream URL: %q", ref)
	}
	return "/api/v1/jellyfin/stream/" + strings.TrimSuffix(strings.TrimPrefix(ref, prefix), ":"+title)
}

func TestJellyfin_PlayOnTheBox(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			box := boxmock.New()
			e := d.envWith(t, box)
			d.connect(t, e)

			resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.filmSeen+"/play", "", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			if !box.MoviePlayer || box.LastPlayStartMs != 0 {
				t.Errorf("a finished film opens the movie player without resume: %v %d", box.MoviePlayer, box.LastPlayStartMs)
			}
			if strings.Contains(box.LastZapped, d.key) {
				t.Errorf("the key must not reach the box: %q", box.LastZapped)
			}
			streamPath := jfStreamPath(t, box.LastZapped, "Das Boot")

			// A film that was stopped half way resumes there.
			if resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.filmPart+"/play", "", nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			if box.LastPlayStartMs != 1_800_000 {
				t.Errorf("resume at the server's position: got %d", box.LastPlayStartMs)
			}

			// Only a film or an episode plays; a version that isn't there is refused.
			for _, c := range []struct{ id, body string }{{d.dark, ""}, {d.season2, ""}, {d.film, `{"media":1}`}, {d.film, `{"media":-1}`}} {
				resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+c.id+"/play", c.body, nil)
				if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_no_file" {
					t.Errorf("play %s %s: %d %s", c.id, c.body, resp.StatusCode, b)
				}
			}
			if resp, _ = e.do(t, "POST", "/api/v1/jellyfin/items/not..an..id/play", "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("an id from the outside: %d", resp.StatusCode)
			}
			if resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.ep21+"/play", "", nil); resp.StatusCode != http.StatusOK || !strings.Contains(box.LastZapped, "Dark S02E01") {
				t.Errorf("an episode plays: %d %s %q", resp.StatusCode, b, box.LastZapped)
			}

			// The box's player has no DreamHub login: the stream is public.
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"admin","auth.password":"secret-password"}}`, nil)
			res, err := http.Get(e.srv.URL + streamPath)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != http.StatusOK || string(body) != "mock media "+d.filmSeen {
				t.Errorf("stream: %d %q", res.StatusCode, body)
			}
			if res, _ = http.Get(e.srv.URL + "/api/v1/jellyfin/stream/nope/file.mkv"); res.StatusCode != http.StatusNotFound {
				t.Errorf("an unknown ticket: %d", res.StatusCode)
			}
			res.Body.Close()
		})
	}
}

func TestJellyfin_PlayNeedsTheBoxAndTheServer(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			e := d.env(t)
			d.connect(t, e)
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.playOnBox":false}}`, nil)
			resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.film+"/play", "", nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_play_unavailable" {
				t.Errorf("switched off: %d %s", resp.StatusCode, b)
			}
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"jellyfin.playOnBox":true}}`, nil)
			e.jellyfin.Offline = true
			resp, b = e.do(t, "POST", "/api/v1/jellyfin/items/"+d.film+"/play", "", nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "jellyfin_offline" {
				t.Errorf("playing while offline: %d %s", resp.StatusCode, b)
			}
		})
	}
}

func TestJellyfin_StreamReportsProgressToTheServer(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			box := boxmock.New()
			e := d.envWith(t, box)
			d.connect(t, e)
			if resp, b := e.do(t, "POST", "/api/v1/jellyfin/items/"+d.filmSeen+"/play", "", nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			streamPath := jfStreamPath(t, box.LastZapped, "Das Boot")

			req, _ := http.NewRequest("GET", e.srv.URL+streamPath, nil)
			req.Header.Set("Range", "bytes=2100000000-") // half way through the 4.2 GB fixture file
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()

			deadline := time.Now().Add(2 * time.Second)
			var calls []jfmock.ReportCall
			for {
				calls = e.jellyfin.ReportSnapshot()
				if len(calls) != 0 || !time.Now().Before(deadline) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if len(calls) != 1 || calls[0].State != jellyfin.StateStart || calls[0].Event.ItemID != d.filmSeen {
				t.Fatalf("the first request reports the start: %+v", calls)
			}
			// 149 minutes, half way: about 74.5 minutes.
			if got := calls[0].Event.PositionMs; got < 4_400_000 || got > 4_550_000 {
				t.Errorf("position from the byte offset: %d ms", got)
			}
			if calls[0].Event.PlaySessionID == "" || calls[0].Event.MediaSourceID == "" {
				t.Errorf("a play session and the media source go along: %+v", calls[0].Event)
			}
			// Within the throttle the next request reports nothing.
			if res, err = http.Get(e.srv.URL + streamPath); err == nil {
				res.Body.Close()
			}
			time.Sleep(100 * time.Millisecond)
			if n := len(e.jellyfin.ReportSnapshot()); n != 1 {
				t.Errorf("reports are throttled: %d", n)
			}
		})
	}
}

// The places that know the library: search, the guide's "already in the
// library" flag and rows for the start page, each from the cache.
func TestJellyfin_SearchFlagAndTileSources(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			testEmby = d.kind == jellyfin.ServerEmby
			e := newEnvWith(t, boxWithEPGTitle{Client: boxmock.New(), title: "Das Boot"})
			testEmby = false
			d.connect(t, e)

			_, b := e.do(t, "GET", "/api/v1/search?q=boot", "", nil)
			if !strings.Contains(string(b), `/library/film/jellyfin-mock-server/`+d.filmSeen+`"`) {
				t.Errorf("search finds the film: %s", b)
			}
			_, b = e.do(t, "GET", "/api/v1/guide/grid?bouquet=x&start=0&end=999999999999", "", nil)
			if !strings.Contains(string(b), `"inPlex":true`) {
				t.Errorf("a broadcast with a film's title is flagged: %s", b)
			}

			_, b = e.do(t, "GET", "/api/v1/dashboard/sources", "", nil)
			if !strings.Contains(string(b), `"id":"jellyfin.library.`+d.movies+`"`) || strings.Contains(string(b), d.music) {
				t.Fatalf("shown libraries are the tile sources: %s", b)
			}
			var all, unwatched struct {
				Items []struct {
					Image, Path string
					Unwatched   bool
				} `json:"items"`
				Total int `json:"total"`
			}
			src := `"source":"jellyfin.library.` + d.movies + `"`
			e.json(t, "POST", "/api/v1/dashboard/view", `{`+src+`,"query":{"limit":20}}`, nil, 200, &all)
			e.json(t, "POST", "/api/v1/dashboard/view", `{`+src+`,"query":{"unwatched":true,"limit":20}}`, nil, 200, &unwatched)
			if all.Total != 6 || !strings.HasPrefix(all.Items[0].Path, "/library/film/") || all.Items[0].Image == "" {
				t.Fatalf("library view: %+v", all)
			}
			if unwatched.Total == 0 || unwatched.Total >= all.Total {
				t.Fatalf("unwatched filter: %d of %d", unwatched.Total, all.Total)
			}

			// A library that is not chosen is neither searched nor flagged.
			e.do(t, "PUT", "/api/v1/jellyfin/libraries", `{"selected":["`+d.series+`"]}`, nil)
			e.libraryRound()
			_, b = e.do(t, "GET", "/api/v1/search?q=boot", "", nil)
			if strings.Contains(string(b), "/library/film/") {
				t.Errorf("a library not shown isn't searched: %s", b)
			}
			_, b = e.do(t, "GET", "/api/v1/guide/grid?bouquet=x&start=0&end=999999999999", "", nil)
			if strings.Contains(string(b), `"inPlex"`) {
				t.Errorf("no flag from a library not shown: %s", b)
			}
		})
	}
}
