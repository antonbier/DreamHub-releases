package api_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// stopped makes the box's player leave a recording at sec seconds (the
// resume entry of its cut list; the mock's placeholder is not one).
func stopped(t *testing.T, m *mock.Client, path string, sec uint64) {
	t.Helper()
	cuts := adscan.EncodeCuts([]adscan.Cut{{PTS: sec * 90000, Type: adscan.CutLast}})
	if err := m.FS.WriteFile(path+".cuts", cuts); err != nil {
		t.Fatal(err)
	}
	// a recording of an hour, as its access points say: without a known length
	// nothing is offered (worthOffering)
	if err := m.FS.WriteFile(path+".ap", syntheticAPFrom(3600, 73480)); err != nil {
		t.Fatal(err)
	}
}

type continueAnswer struct {
	Available bool `json:"available"`
	Items     []struct {
		Path   string `json:"path"`
		Title  string `json:"title"`
		Resume int    `json:"resume"`
	} `json:"items"`
}

func TestContinueWatching_ListsWhatWasLeftHalfway(t *testing.T) {
	m := mock.New()
	stopped(t, m, bauer, 1800)
	e := newEnvWith(t, m)

	var c continueAnswer
	e.json(t, "GET", "/api/v1/media/continue", "", nil, 200, &c)
	if !c.Available || len(c.Items) != 1 || c.Items[0].Path != bauer || c.Items[0].Resume != 1800 || c.Items[0].Title == "" {
		t.Fatalf("continue: %+v", c)
	}

	// the folder list carries it too
	_, b := e.do(t, "GET", "/api/v1/media/movies?dir="+url.QueryEscape(mock.Root), "", nil)
	if !strings.Contains(string(b), `"resume":1800`) {
		t.Errorf("the list does not say where it stopped: %s", b)
	}
}

func TestContinueWatching_LeavesOutJustOpenedAndFinished(t *testing.T) {
	m := mock.New()
	stopped(t, m, bauer, 20) // opened and closed
	e := newEnvWith(t, m)
	var c continueAnswer
	e.json(t, "GET", "/api/v1/media/continue", "", nil, 200, &c)
	if len(c.Items) != 0 {
		t.Errorf("a few seconds in is not watching: %+v", c.Items)
	}

	m2 := mock.New()
	stopped(t, m2, bauer, 3500) // a recording of 3600 s: the last stretch
	_, b := newEnvWith(t, m2).do(t, "GET", "/api/v1/media/movies?dir="+url.QueryEscape(mock.Root), "", nil)
	if strings.Contains(string(b), `"resume"`) {
		t.Errorf("a finished recording is offered again: %s", b)
	}
	// Watched into the credits (92 % of an hour) is seen, too, and so is "two minutes left"
	for _, sec := range []uint64{3300, 3500} {
		m3 := mock.New()
		stopped(t, m3, bauer, sec)
		var c3 continueAnswer
		newEnvWith(t, m3).json(t, "GET", "/api/v1/media/continue", "", nil, 200, &c3)
		if len(c3.Items) != 0 {
			t.Errorf("stopped at %d of 3600 s is offered: %+v", sec, c3.Items)
		}
	}
	var c2 continueAnswer
	newEnvWith(t, m2).json(t, "GET", "/api/v1/media/continue", "", nil, 200, &c2)
	if len(c2.Items) != 0 {
		t.Errorf("continue offers a finished recording: %+v", c2.Items)
	}
}

func TestContinueWatching_PlaysOnTheTvFromThere(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	body := `{"path":"` + bauer + `","title":"Inselherz","startSec":1800.5}`
	e.json(t, "POST", "/api/v1/media/play", body, nil, 200, nil)
	if m.LastPlayStartMs != 1800500 || !strings.HasSuffix(m.Playing, "International.ts") {
		t.Errorf("play: %d %q", m.LastPlayStartMs, m.Playing)
	}
	for name, bad := range map[string]string{
		"outside the folders": `{"path":"/etc/passwd.ts"}`,
		"not a recording":     `{"path":"` + mock.Root + `Mias Mantel.mkv"}`,
		"missing":             `{"path":"` + mock.Root + `nope.ts"}`,
		"negative":            `{"path":"` + bauer + `","startSec":-5}`,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/media/play", bad, nil); resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
}

type recentAnswer struct {
	Available bool `json:"available"`
	Total     int  `json:"total"`
	Items     []struct {
		Path   string `json:"path"`
		Title  string `json:"title"`
		Time   int64  `json:"time"`
		Resume int    `json:"resume"`
	} `json:"items"`
}

func TestRecentRecordings_OneListNewestFirstWithoutFolders(t *testing.T) {
	m := mock.New()
	stopped(t, m, bauer, 1800)
	e := newEnvWith(t, m)
	var r recentAnswer
	e.json(t, "GET", "/api/v1/media/recent", "", nil, 200, &r)
	if !r.Available || r.Total != 2 || len(r.Items) != 2 {
		t.Fatalf("recent: %+v", r)
	}
	// the Tatort lies in a subfolder but is in the same flat list, newest first
	if r.Items[0].Time <= r.Items[1].Time || !strings.Contains(r.Items[0].Title, "Tatort") {
		t.Errorf("order: %+v", r.Items)
	}
	if r.Items[1].Resume != 1800 {
		t.Errorf("where it stopped is missing: %+v", r.Items[1])
	}
	e.json(t, "GET", "/api/v1/media/recent?q=inselherz", "", nil, 200, &r)
	if r.Total != 1 || !strings.Contains(r.Items[0].Title, "Inselherz") {
		t.Errorf("search: %+v", r)
	}
	e.json(t, "GET", "/api/v1/media/recent?limit=1&offset=1", "", nil, 200, &r)
	if r.Total != 2 || len(r.Items) != 1 || !strings.Contains(r.Items[0].Title, "Inselherz") {
		t.Errorf("paging: %+v", r)
	}
}

func TestContinueWatching_NothingIsOfferedWithoutAKnownLength(t *testing.T) {
	m := mock.New()
	stopped(t, m, bauer, 1800)
	if err := m.FS.WriteFile(bauer+".ap", []byte("not an access point list")); err != nil { // length unknown
		t.Fatal(err)
	}
	e := newEnvWith(t, m)
	var c continueAnswer
	e.json(t, "GET", "/api/v1/media/continue", "", nil, 200, &c)
	if len(c.Items) != 0 {
		t.Errorf("a recording of unknown length was offered: %+v", c.Items)
	}
}
