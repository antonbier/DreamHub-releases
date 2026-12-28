package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	jfmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	plexmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	boxmock "github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The parity checklist of L1 (docs/LIBRARY_INVENTORY.md part 6, items 3 and
// 4): writes and streams through the library routes, for each driver. A case
// carries the ids of its mock server.
type libWriteCase struct {
	name string
	// env builds the environment with the box and connects the server.
	env func(t *testing.T, box *boxmock.Client) *env
	// offline switches the server off.
	offline func(e *env)
	// ids: a film that was seen, one stopped half way, one not seen, the
	// series, a season, an episode of it.
	seen, part, fresh, show, season, episode string
	// the text of the change log for a film marked watched.
	logLine string
	// body of the stream of the seen film.
	media string
	// secret that must never reach the box.
	secret string
	// episodes of a series that are not watched yet in the season (3).
	seasonEpisodes int
}

func libWriteCases() []libWriteCase {
	cases := []libWriteCase{{
		name: "plex",
		env: func(t *testing.T, box *boxmock.Client) *env {
			e := newEnvWith(t, box)
			connectPlex(t, e)
			return e
		},
		offline: func(e *env) { e.plex.Offline = true },
		seen:    "101", part: "102", fresh: "103", show: "201", season: "212", episode: "2121",
		logLine: "Lola rennt", media: "mock media /library/parts/101/1/file.mkv", secret: plexmock.Token, seasonEpisodes: 3,
	}}
	for _, d := range jfDialects {
		d := d
		cases = append(cases, libWriteCase{
			name: d.name,
			env: func(t *testing.T, box *boxmock.Client) *env {
				e := d.envWith(t, box)
				d.connect(t, e)
				return e
			},
			offline: func(e *env) { e.jellyfin.Offline = true },
			seen:    d.filmSeen, part: d.filmPart, fresh: d.film, show: d.dark, season: d.season2, episode: d.ep21,
			logLine: "Lola rennt", media: "mock media " + d.filmSeen, secret: d.key, seasonEpisodes: 3,
		})
	}
	return cases
}

// libInstance is the id of the one connected server.
func (e *env) libInstance(t *testing.T) string {
	t.Helper()
	var list struct {
		Instances []struct {
			ID string `json:"id"`
		} `json:"instances"`
	}
	e.json(t, "GET", "/api/v1/library/instances", "", nil, 200, &list)
	if len(list.Instances) != 1 || list.Instances[0].ID == "" {
		t.Fatalf("instances: %+v", list.Instances)
	}
	return list.Instances[0].ID
}

func (e *env) libListWatched(t *testing.T, instance, ref string) bool {
	t.Helper()
	var page struct {
		Items []struct {
			Ref     string `json:"ref"`
			Watched bool   `json:"watched"`
		} `json:"items"`
	}
	e.json(t, "GET", "/api/v1/library/items?instance="+instance+"&limit=200", "", nil, 200, &page)
	for _, it := range page.Items {
		if it.Ref == ref {
			return it.Watched
		}
	}
	t.Fatalf("%s is not in the list", ref)
	return false
}

func TestLibraryWrites_WatchedOneDirectlyASeasonByPreview(t *testing.T) {
	for _, c := range libWriteCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			in := e.libInstance(t)
			base := "/api/v1/library/instances/" + in + "/items/"
			// The index knows the list from the first sweep.
			if resp, b := e.do(t, "GET", "/api/v1/library/instances", "", nil); resp.StatusCode != 200 {
				t.Fatalf("%d %s", resp.StatusCode, b)
			}
			e.waitIndexed(t, in)

			resp, b := e.do(t, "POST", base+c.part+"/watched", `{"watched":true}`, nil)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"watched":true`) {
				t.Fatalf("marking a film: %d %s", resp.StatusCode, b)
			}
			if !e.libListWatched(t, in, c.part) {
				t.Error("the library list must show the film as watched right away")
			}
			_, b = e.do(t, "GET", "/api/v1/changes?limit=1", "", nil)
			if !strings.Contains(string(b), "Marked as watched on ") || !strings.Contains(string(b), c.logLine) {
				t.Errorf("change log: %s", b)
			}
			// Undone by the inverse call.
			if resp, b = e.do(t, "POST", base+c.part+"/watched", `{"watched":false}`, nil); resp.StatusCode != http.StatusOK || strings.Contains(string(b), `"watched":true`) {
				t.Fatalf("undo: %d %s", resp.StatusCode, b)
			}
			if e.libListWatched(t, in, c.part) {
				t.Error("the undo must reach the list")
			}

			// A season only through preview and confirm.
			resp, b = e.do(t, "POST", base+c.season+"/watched", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadRequest || code != "library_needs_preview" {
				t.Fatalf("a season directly: %d %s", resp.StatusCode, b)
			}
			p, status, b := e.plan(t, base+c.season+"/watched/plan", `{"watched":true}`)
			if status != http.StatusOK || len(p.Plan.Changes) != c.seasonEpisodes || !strings.Contains(string(b), "Dark S02E01 · Folge 1") {
				t.Fatalf("season preview: %d %s", status, b)
			}
			if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
				t.Fatalf("apply: %d %s", resp.StatusCode, b)
			}
			var kids struct {
				Items []struct {
					Watched bool `json:"watched"`
				} `json:"items"`
			}
			e.json(t, "GET", base+c.season+"/children", "", nil, 200, &kids)
			for _, k := range kids.Items {
				if !k.Watched {
					t.Errorf("every episode of the season is seen now: %+v", kids.Items)
				}
			}
			if !e.libListWatched(t, in, c.show) {
				t.Error("the series must count as seen in the list now")
			}
			// Everything is marked now: nothing left to preview.
			resp, b = e.do(t, "POST", base+c.show+"/watched/plan", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_nothing_to_change" {
				t.Errorf("nothing to change: %d %s", resp.StatusCode, b)
			}
			// An item that is not there.
			if resp, _ = e.do(t, "POST", base+"nope/watched", `{"watched":true}`, nil); resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusBadGateway {
				t.Errorf("an unknown item: %d", resp.StatusCode)
			}
			// A server that does not answer: nothing changes, nothing is queued.
			c.offline(e)
			resp, b = e.do(t, "POST", base+c.fresh+"/watched", `{"watched":true}`, nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_offline" {
				t.Errorf("marking while offline: %d %s", resp.StatusCode, b)
			}
		})
	}
}

// libraryRound is one round of the library hub's background job: it learns
// the servers, then sweeps what changed (the settings' choice of libraries
// included). Tests of the old routes' consumers use it where the job would
// have run by itself.
func (e *env) libraryRound() { e.app.Library.Refresh(context.Background()) }

// waitIndexed has the hub sweep the servers once (its background job waits
// minutes before the first round).
func (e *env) waitIndexed(t *testing.T, instance string) {
	t.Helper()
	e.app.Library.Refresh(context.Background())
	var page struct {
		Items []struct{} `json:"items"`
	}
	e.json(t, "GET", "/api/v1/library/items?instance="+instance+"&limit=1", "", nil, 200, &page)
	if len(page.Items) == 0 {
		t.Fatal("the library was not indexed")
	}
}

func TestLibraryWrites_ARoleWithoutTheRightCannotUseIt(t *testing.T) {
	c := libWriteCases()[0]
	e := c.env(t, boxmock.New())
	in := e.libInstance(t)
	_, viewer, _ := e.household(t)
	base := "/api/v1/library/instances/" + in + "/items/"
	// The default viewer may use the hubs: marking works for it, as before.
	if resp, b := e.do(t, "POST", base+c.fresh+"/watched", `{"watched":true}`, withProfile(viewer)); resp.StatusCode != http.StatusOK {
		t.Errorf("a viewer marks a film: %d %s", resp.StatusCode, b)
	}
	// Every write route asks for the right of the server's kind: a request
	// with no profile at all (the door closed) gets nothing.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"admin","auth.password":"secret-password"}}`, nil)
	for _, p := range []string{base + c.fresh + "/watched", base + c.fresh + "/play", "/api/v1/library/instances/" + in + "/scan"} {
		res, err := http.Post(e.srv.URL+p, "application/json", strings.NewReader(`{"watched":true}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Errorf("%s without a login: %d", p, res.StatusCode)
		}
	}
}

// libStreamPath is the stream path inside the service reference the box was
// told to play.
func libStreamPath(t *testing.T, ref, title string) string {
	t.Helper()
	const prefix = "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a8080/api/v1/library/stream/"
	if !strings.HasPrefix(ref, prefix) || !strings.HasSuffix(ref, "/file.mkv:"+title) {
		t.Fatalf("the box plays DreamHub's stream URL: %q", ref)
	}
	return "/api/v1/library/stream/" + strings.TrimSuffix(strings.TrimPrefix(ref, prefix), ":"+title)
}

func TestLibraryWrites_PlayOnTheBoxWithResumeAndVersions(t *testing.T) {
	for _, c := range libWriteCases() {
		t.Run(c.name, func(t *testing.T) {
			box := boxmock.New()
			e := c.env(t, box)
			base := "/api/v1/library/instances/" + e.libInstance(t) + "/items/"

			resp, b := e.do(t, "POST", base+c.seen+"/play", "", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			if !box.MoviePlayer || box.LastPlayStartMs != 0 {
				t.Errorf("a finished film opens the movie player without resume: %v %d", box.MoviePlayer, box.LastPlayStartMs)
			}
			if strings.Contains(box.LastZapped, c.secret) {
				t.Errorf("the key must not reach the box: %q", box.LastZapped)
			}
			streamPath := libStreamPath(t, box.LastZapped, "Das Boot")

			// A film stopped half way resumes there.
			if resp, b = e.do(t, "POST", base+c.part+"/play", "", nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			if box.LastPlayStartMs != 1_800_000 {
				t.Errorf("resume at the server's position: got %d", box.LastPlayStartMs)
			}

			// Only a film or an episode plays; a version or part that isn't
			// there is refused, not a panic.
			for _, x := range []struct{ id, body string }{{c.show, ""}, {c.season, ""}, {c.fresh, `{"media":1}`}, {c.fresh, `{"media":-1}`}, {c.fresh, `{"media":0,"part":5}`}} {
				resp, b = e.do(t, "POST", base+x.id+"/play", x.body, nil)
				if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_no_file" {
					t.Errorf("play %s %s: %d %s", x.id, x.body, resp.StatusCode, b)
				}
			}
			if resp, b = e.do(t, "POST", base+c.episode+"/play", "", nil); resp.StatusCode != http.StatusOK || !strings.Contains(box.LastZapped, "Dark S02E01") {
				t.Errorf("an episode plays: %d %s %q", resp.StatusCode, b, box.LastZapped)
			}

			// The box's player has no DreamHub login: the stream is public,
			// from the machine itself, with a ticket.
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"admin","auth.password":"secret-password"}}`, nil)
			res, err := http.Get(e.srv.URL + streamPath)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != http.StatusOK || string(body) != c.media {
				t.Errorf("stream: %d %q", res.StatusCode, body)
			}
			if res, _ = http.Get(e.srv.URL + "/api/v1/library/stream/nope/file.mkv"); res.StatusCode != http.StatusNotFound {
				t.Errorf("an unknown ticket: %d", res.StatusCode)
			}
			res.Body.Close()
		})
	}
}

func TestLibraryWrites_PlayNeedsTheBoxAndTheServer(t *testing.T) {
	for _, c := range libWriteCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			base := "/api/v1/library/instances/" + e.libInstance(t) + "/items/"
			key := "plex.playOnBox"
			if c.name != "plex" {
				key = "jellyfin.playOnBox"
			}
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+key+`":false}}`, nil)
			resp, b := e.do(t, "POST", base+c.fresh+"/play", "", nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_play_unavailable" {
				t.Errorf("switched off: %d %s", resp.StatusCode, b)
			}
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+key+`":true}}`, nil)
			c.offline(e)
			resp, b = e.do(t, "POST", base+c.fresh+"/play", "", nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_offline" {
				t.Errorf("playing while offline: %d %s", resp.StatusCode, b)
			}
		})
	}
}

func TestLibraryWrites_StreamReportsProgressToTheServer(t *testing.T) {
	for _, c := range libWriteCases() {
		t.Run(c.name, func(t *testing.T) {
			box := boxmock.New()
			e := c.env(t, box)
			base := "/api/v1/library/instances/" + e.libInstance(t) + "/items/"
			if resp, b := e.do(t, "POST", base+c.seen+"/play", "", nil); resp.StatusCode != http.StatusOK {
				t.Fatalf("play: %d %s", resp.StatusCode, b)
			}
			streamPath := libStreamPath(t, box.LastZapped, "Das Boot")
			req, _ := http.NewRequest("GET", e.srv.URL+streamPath, nil)
			req.Header.Set("Range", "bytes=2100000000-") // half way through the 4.2 GB fixture file
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()

			var pos int64
			var state, item string
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if c.name == "plex" {
					if calls := e.plex.TimelineSnapshot(); len(calls) > 0 {
						pos, state, item = calls[0].TimeMs, calls[0].State, calls[0].RatingKey
						if calls[0].DurationMs != 149*60000 {
							t.Errorf("duration: %+v", calls[0])
						}
						break
					}
				} else if calls := e.jellyfin.ReportSnapshot(); len(calls) > 0 {
					pos, state, item = calls[0].Event.PositionMs, string(calls[0].State), calls[0].Event.ItemID
					if calls[0].State != jellyfin.StateStart || calls[0].Event.PlaySessionID == "" || calls[0].Event.MediaSourceID == "" {
						t.Errorf("the first request reports the start with a session and a source: %+v", calls[0])
					}
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if item != c.seen {
				t.Fatalf("one report for the item, got %q (%s)", item, state)
			}
			// 149 minutes, half way: about 74.5 minutes.
			if pos < 70*60000 || pos > 76*60000 {
				t.Errorf("position from the byte offset: %d ms", pos)
			}
			// Within the throttle the next request reports nothing more.
			if res, err = http.Get(e.srv.URL + streamPath); err == nil {
				res.Body.Close()
			}
			time.Sleep(100 * time.Millisecond)
			n := len(e.jellyfin.ReportSnapshot())
			if c.name == "plex" {
				n = len(e.plex.TimelineSnapshot())
			}
			if n != 1 {
				t.Errorf("reports are throttled: %d", n)
			}
		})
	}
}

func TestLibraryWrites_ScanPerInstance(t *testing.T) {
	for _, c := range libWriteCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			in := e.libInstance(t)
			resp, b := e.do(t, "POST", "/api/v1/library/instances/"+in+"/scan", "", nil)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), in) {
				t.Fatalf("scan: %d %s", resp.StatusCode, b)
			}
			if resp, _ = e.do(t, "POST", "/api/v1/library/instances/nope/scan", "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("an unknown server: %d", resp.StatusCode)
			}
			c.offline(e)
			resp, b = e.do(t, "POST", "/api/v1/library/instances/"+in+"/scan", "", nil)
			if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_offline" {
				t.Errorf("scanning while offline: %d %s", resp.StatusCode, b)
			}
		})
	}
}

var _ = jfmock.URL
