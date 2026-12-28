package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"

	boxmock "github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The parity test of L1 (docs/LIBRARY_INVENTORY.md part 6): the old routes
// (/plex, /jellyfin — still on the old hubs, see finding L1h-1) are the
// reference; the new library routes must show the same thing on the same
// mock data, for each driver. Writes and streams (items 3 and 4) have their
// own tests in library_write_test.go; this file adds the cross-checks
// between the two ways in.

// row is what both ways must agree on for one item.
type parityRow struct {
	Title   string
	Watched bool
	Viewed  int
}

type parityCase struct {
	libWriteCase
	// old routes
	oldBase     string // /api/v1/plex
	oldContinue string
	oldID       string // JSON key of the item id in the old answers
	films       string // library id of the films
	unreadable  func(e *env, on bool)
	filmPoster  func(w string) string // old picture query for the part film, width w
	badPictures []string              // old picture queries that must be refused
}

func parityCases() []parityCase {
	wc := libWriteCases()
	cases := []parityCase{{
		libWriteCase: wc[0], oldBase: "/api/v1/plex", oldContinue: "/api/v1/plex/ondeck", oldID: "ratingKey", films: "1",
		unreadable:  func(e *env, on bool) { e.plex.Unreadable = on },
		filmPoster:  func(w string) string { return "path=/library/metadata/102/thumb/1&w=" + w },
		badPictures: []string{"path=/:/prefs&w=240", "path=/library/metadata/102/thumb/1&w=241"},
	}}
	for i, d := range jfDialects {
		d := d
		cases = append(cases, parityCase{
			libWriteCase: wc[i+1], oldBase: "/api/v1/jellyfin", oldContinue: "/api/v1/jellyfin/continue", oldID: "id", films: d.movies,
			unreadable:  func(e *env, on bool) { e.jellyfin.Unreadable = on },
			filmPoster:  func(w string) string { return "id=" + d.filmPart + "&w=" + w },
			badPictures: []string{"id=../../System/Info&w=240", "id=" + d.filmPart + "&w=241", "id=&w=240"},
		})
	}
	return cases
}

// oldList reads a library through the old route: item id → row.
func (c parityCase) oldList(t *testing.T, e *env, library string) (map[string]parityRow, bool) {
	t.Helper()
	var out struct {
		Items []map[string]any `json:"items"`
		Meta  struct {
			Online bool `json:"online"`
		} `json:"meta"`
	}
	e.json(t, "GET", c.oldBase+"/libraries/"+library+"/items", "", nil, 200, &out)
	rows := map[string]parityRow{}
	for _, it := range out.Items {
		id, _ := it[c.oldID].(string)
		w, _ := it["watched"].(bool)
		v, _ := it["viewedLeafCount"].(float64)
		rows[id] = parityRow{Title: it["title"].(string), Watched: w, Viewed: int(v)}
	}
	return rows, out.Meta.Online
}

// newList reads the same section through the new route.
func (c parityCase) newList(t *testing.T, e *env, instance, section string) map[string]parityRow {
	t.Helper()
	var out struct {
		Items []struct {
			Ref     string `json:"ref"`
			Title   string `json:"title"`
			Watched bool   `json:"watched"`
			Viewed  int    `json:"viewedLeafCount"`
			Section string `json:"section"`
		} `json:"items"`
	}
	e.json(t, "GET", "/api/v1/library/items?instance="+instance+"&limit=200", "", nil, 200, &out)
	rows := map[string]parityRow{}
	for _, it := range out.Items {
		if it.Section == section {
			rows[it.Ref] = parityRow{Title: it.Title, Watched: it.Watched, Viewed: it.Viewed}
		}
	}
	return rows
}

func sameRows(t *testing.T, what string, old, new map[string]parityRow) {
	t.Helper()
	if len(old) == 0 {
		t.Fatalf("%s: the reference is empty", what)
	}
	if len(old) != len(new) {
		t.Errorf("%s: %d items in the old route, %d in the new one", what, len(old), len(new))
	}
	for id, o := range old {
		if n, ok := new[id]; !ok || n != o {
			t.Errorf("%s: %s is %+v in the old route, %+v in the new one", what, id, o, n)
		}
	}
}

func titlesOf(t *testing.T, b []byte, key string) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	raw := m[key]
	if raw == nil { // old item answers nest the children under the item
		var it struct {
			Children []struct{ Title string } `json:"children"`
		}
		json.Unmarshal(b, &it)
		var out []string
		for _, c := range it.Children {
			out = append(out, c.Title)
		}
		sort.Strings(out)
		return out
	}
	var list []struct{ Title string }
	json.Unmarshal(raw, &list)
	var out []string
	for _, c := range list {
		out = append(out, c.Title)
	}
	sort.Strings(out)
	return out
}

func TestLibraryParity_ReadsPicturesBehaviour(t *testing.T) {
	for _, c := range parityCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			in := e.libInstance(t)
			e.waitIndexed(t, in)

			// 1. Reads: the same films with the same seen marks, the same
			// series with the same count of seen episodes.
			oldFilms, online := c.oldList(t, e, c.films)
			if !online {
				t.Error("the old route says offline")
			}
			sameRows(t, "films", oldFilms, c.newList(t, e, in, c.films))
			var libs struct {
				Libraries []struct{ ID, Kind string } `json:"libraries"`
			}
			e.json(t, "GET", "/api/v1/library/instances/"+in+"/libraries", "", nil, 200, &libs)
			var seriesLib string
			for _, l := range libs.Libraries {
				if l.ID != c.films {
					seriesLib = l.ID
				}
			}
			oldSeries, _ := c.oldList(t, e, seriesLib)
			sameRows(t, "series", oldSeries, c.newList(t, e, in, seriesLib))

			// A series lists the same seasons, a season the same episodes.
			_, ob := e.do(t, "GET", c.oldBase+"/items/"+c.show, "", nil)
			_, nb := e.do(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.show+"/children", "", nil)
			if o, n := titlesOf(t, ob, "-"), titlesOf(t, nb, "items"); len(o) == 0 || strings.Join(o, "|") != strings.Join(n, "|") {
				t.Errorf("seasons: old %v, new %v", o, n)
			}
			_, ob = e.do(t, "GET", c.oldBase+"/items/"+c.season, "", nil)
			_, nb = e.do(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.season+"/children", "", nil)
			if o, n := titlesOf(t, ob, "-"), titlesOf(t, nb, "items"); len(o) == 0 || strings.Join(o, "|") != strings.Join(n, "|") {
				t.Errorf("episodes: old %v, new %v", o, n)
			}
			// Continue watching: a started film and the next episode.
			_, ob = e.do(t, "GET", c.oldContinue, "", nil)
			_, nb = e.do(t, "GET", "/api/v1/library/continue", "", nil)
			o, n := titlesOf(t, ob, "items"), titlesOf(t, nb, "items")
			if len(o) == 0 || strings.Join(o, "|") != strings.Join(n, "|") {
				t.Errorf("continue: old %v, new %v", o, n)
			}

			// 2. Pictures: both serve a poster, both refuse other paths and
			// widths.
			if resp, _ := e.do(t, "GET", c.oldBase+"/image?"+c.filmPoster("240"), "", nil); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("old poster: %d", resp.StatusCode)
			}
			q := url.Values{"k": {in + ":" + c.part}, "w": {"240"}}
			if resp, _ := e.do(t, "GET", "/api/v1/library/image?"+q.Encode(), "", nil); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("new poster: %d", resp.StatusCode)
			}
			for _, bad := range c.badPictures {
				if resp, _ := e.do(t, "GET", c.oldBase+"/image?"+bad, "", nil); resp.StatusCode != http.StatusNotFound {
					t.Errorf("old picture %q: %d", bad, resp.StatusCode)
				}
			}
			q.Set("w", "241")
			if resp, _ := e.do(t, "GET", "/api/v1/library/image?"+q.Encode(), "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("new picture with a width that is not offered: %d", resp.StatusCode)
			}
			q = url.Values{"instance": {in}, "ref": {"../../System/Info"}, "kind": {"poster"}, "w": {"240"}}
			if resp, _ := e.do(t, "GET", "/api/v1/library/image?"+q.Encode(), "", nil); resp.StatusCode == 200 {
				t.Error("new picture route served a path outside the item's pictures")
			}
			q = url.Values{"k": {in + ":nope"}, "w": {"240"}}
			if resp, _ := e.do(t, "GET", "/api/v1/library/image?"+q.Encode(), "", nil); resp.StatusCode != http.StatusNotFound {
				t.Errorf("new picture of an item that is not indexed: %d", resp.StatusCode)
			}

			// 6. Behaviour: an unreadable answer is not offline.
			c.unreadable(e, true)
			if resp, _ := e.do(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.part, "", nil); resp.StatusCode == 200 {
				t.Error("an unreadable answer must be an error in the new route (old: 502)")
			}
			c.unreadable(e, false)
			var st struct {
				Online bool `json:"online"`
			}
			e.json(t, "GET", "/api/v1/library/instances/"+in+"/status", "", nil, 200, &st)
			if !st.Online {
				t.Error("an unreadable answer took the server offline")
			}

			// Open one item online so that its detail is stored.
			e.json(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.part, "", nil, 200, nil)

			// 1 (offline). Both keep serving the last known list, marked
			// offline, and both refuse the write with a conflict.
			c.offline(e)
			oldOff, onOld := c.oldList(t, e, c.films)
			sameRows(t, "films while off", oldOff, c.newList(t, e, in, c.films))
			if onOld {
				t.Error("the old route does not mark the answer offline")
			}
			var page struct {
				Meta any `json:"meta"`
			}
			// An item that was opened while the server was there stays
			// readable (finding L1i-1: an item never opened is not).
			e.json(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.part, "", nil, 200, &page)
			if m, _ := page.Meta.(map[string]any); m == nil || m["online"] != false {
				t.Errorf("the new item route does not mark the answer offline: %v", page.Meta)
			}
			ro, bo := e.do(t, "POST", c.oldBase+"/items/"+c.fresh+"/watched", `{"watched":true}`, nil)
			rn, bn := e.do(t, "POST", "/api/v1/library/instances/"+in+"/items/"+c.fresh+"/watched", `{"watched":true}`, nil)
			if ro.StatusCode != http.StatusConflict || rn.StatusCode != http.StatusConflict {
				t.Errorf("writing while off: old %d %s, new %d %s", ro.StatusCode, bo, rn.StatusCode, bn)
			}
		})
	}
}

// 3. The two ways in see each other's writes: a film marked through the old
// route shows in the new list and the other way round (the index follows a
// change at the server at its next round).
func TestLibraryParity_WritesSeeEachOther(t *testing.T) {
	for _, c := range parityCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			in := e.libInstance(t)
			e.waitIndexed(t, in)

			if resp, b := e.do(t, "POST", c.oldBase+"/items/"+c.fresh+"/watched", `{"watched":true}`, nil); resp.StatusCode != 200 {
				t.Fatalf("old mark: %d %s", resp.StatusCode, b)
			}
			e.libraryRound()
			if resp, b := e.do(t, "GET", "/api/v1/library/instances/"+in+"/items/"+c.fresh, "", nil); resp.StatusCode != 200 || !strings.Contains(string(b), c.fresh) {
				t.Fatalf("new item: %d %s", resp.StatusCode, b)
			}
			if resp, b := e.do(t, "POST", "/api/v1/library/instances/"+in+"/items/"+c.fresh+"/watched", `{"watched":false}`, nil); resp.StatusCode != 200 {
				t.Fatalf("new undo: %d %s", resp.StatusCode, b)
			}
			e.do(t, "POST", c.oldBase+"/sync", "", nil)
			old, _ := c.oldList(t, e, c.films)
			if old[c.fresh].Watched {
				t.Error("an undo through the new route must show in the old list")
			}
			if c.newList(t, e, in, c.films)[c.fresh].Watched {
				t.Error("an undo through the new route must show in the new list")
			}
		})
	}
}

// 8. Rights: a request with no login gets no write from either way in, and a
// key never shows in any answer of the new routes.
func TestLibraryParity_RightsAndSecrets(t *testing.T) {
	for _, c := range parityCases() {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t, boxmock.New())
			in := e.libInstance(t)
			e.waitIndexed(t, in)
			for _, p := range []string{"/api/v1/library/instances", "/api/v1/library/instances/" + in + "/status", "/api/v1/library/instances/" + in + "/libraries",
				"/api/v1/library/items", "/api/v1/library/continue", "/api/v1/library/search?q=lola", "/api/v1/library/tv/home", "/api/v1/library/instances/" + in + "/items/" + c.part} {
				if _, b := e.do(t, "GET", p, "", nil); strings.Contains(string(b), c.secret) {
					t.Errorf("the key is in the answer of %s", p)
				}
			}
			e.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"admin","auth.password":"secret-password"}}`, nil)
			for _, p := range []string{c.oldBase + "/items/" + c.fresh + "/watched", "/api/v1/library/instances/" + in + "/items/" + c.fresh + "/watched"} {
				res, err := http.Post(e.srv.URL+p, "application/json", strings.NewReader(`{"watched":true}`))
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode == http.StatusOK {
					t.Errorf("%s without a login: %d", p, res.StatusCode)
				}
			}
		})
	}
}
