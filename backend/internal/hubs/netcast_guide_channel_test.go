package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

const (
	guideTestURL1 = "https://guide.example/one.xml?key=secret"
	guideTestURL2 = "https://guide.example/two.xml"
)

// guideEnv puts two guide files into the hub's cache, as if Netcast had
// them set up and they were loaded, so nothing is fetched.
func guideEnv(t *testing.T, e *libraryEnv) (srcOne, srcTwo guideSrc) {
	t.Helper()
	now := time.Now()
	day := func(h int, title string, ch string) string {
		st := now.Add(time.Duration(h) * time.Hour).UTC()
		return fmt.Sprintf(`<programme start="%s +0000" stop="%s +0000" channel="%s"><title>%s</title></programme>`,
			st.Format("20060102150405"), st.Add(time.Hour).Format("20060102150405"), ch, title)
	}
	load := func(x string) *iptv.Schedule {
		s, err := iptv.ParseSchedule(strings.NewReader("<tv>"+x+"</tv>"), now.Add(-24*time.Hour), now.Add(8*24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	one := load(`<channel id="news"><display-name>Nachrichten</display-name></channel>` +
		day(-1, "Early", "news") + day(0, "Auto Now", "news") + day(30, "Tomorrow", "news"))
	two := load(`<channel id="alt.de"><display-name>Alt Nachrichten</display-name></channel>` +
		day(0, "Alt Now", "alt.de") + day(1, "Alt Next", "alt.de"))
	srcOne = guideSrc{URL: guideTestURL1, Name: "Rytec One"}
	srcTwo = guideSrc{URL: guideTestURL2, Name: "Rytec Two"}
	st := &e.h.guide
	st.sources = map[string]*guideSource{
		srcOne.URL: {sched: one, at: now},
		srcTwo.URL: {sched: two, at: now},
	}
	st.load = make(chan struct{}, 1)
	st.urls = map[string]urlCache{box.Key(context.Background()): {list: []guideSrc{srcOne, srcTwo}, at: now.Add(time.Hour)}}
	return
}

func TestGuideChannelMatchByHand(t *testing.T) {
	e := newLibraryEnv(t)
	_, two := guideEnv(t, e)
	token, chans, _ := e.open(t, e.admin)
	id := -1
	for _, c := range chans {
		if c.Name == "Nachrichten" {
			id = c.ID
		}
	}
	if id < 0 {
		t.Fatal("channel not found")
	}
	body := func(extra string) string { return fmt.Sprintf(`{"token":%q,"id":%d%s}`, token, id, extra) }
	type chanOut struct {
		Programmes   []GuideProgramme
		Source       *GuideSourceView
		Manual       bool
		GuideChannel string
		CanMatch     bool
	}
	get := func() chanOut {
		rec := e.call(e.admin, e.h.guideChannel, "POST", "/x", body(""), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("channel: %d %s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "guide.example") {
			t.Fatalf("a guide address left the server: %s", rec.Body)
		}
		var o chanOut
		json.Unmarshal(rec.Body.Bytes(), &o)
		return o
	}

	o := get()
	if o.Source == nil || o.Source.Name != "Rytec One" || o.Manual || len(o.Programmes) != 3 || !o.CanMatch || o.GuideChannel != "news" {
		t.Fatalf("auto: %+v", o)
	}
	if o.Programmes[0].Title != "Early" || o.Programmes[2].Title != "Tomorrow" {
		t.Fatalf("order: %+v", o.Programmes)
	}

	// search shows the running programme of each candidate
	rec := e.call(e.admin, e.h.guideSearch, "POST", "/x", body(`,"query":"alt nachr"`), "")
	var found struct{ Candidates []GuideCandidate }
	json.Unmarshal(rec.Body.Bytes(), &found)
	if len(found.Candidates) != 1 || found.Candidates[0].Channel != "alt.de" || found.Candidates[0].Now == nil || found.Candidates[0].Now.Title != "Alt Now" {
		t.Fatalf("search: %s", rec.Body)
	}
	if found.Candidates[0].Source != two.ID() || strings.Contains(rec.Body.String(), "guide.example") {
		t.Fatalf("source handle: %s", rec.Body)
	}

	// refused: unknown guide, unknown channel, a viewer-less profile cannot reach it by perm
	if r := e.call(e.admin, e.h.guideMatch, "POST", "/x", body(`,"source":"gnope","channel":"alt.de"`), ""); r.Code != http.StatusBadRequest {
		t.Fatalf("unknown source: %d", r.Code)
	}
	if r := e.call(e.admin, e.h.guideMatch, "POST", "/x", body(`,"source":"`+two.ID()+`","channel":"made.up"`), ""); r.Code != http.StatusBadRequest {
		t.Fatalf("unknown channel: %d", r.Code)
	}
	if got := e.h.Perms()["POST /api/v1/netcast/guide/match"]; got != perm.ChannelsManage {
		t.Fatalf("match needs %q, has %q", perm.ChannelsManage, got)
	}

	if r := e.call(e.admin, e.h.guideMatch, "POST", "/x", body(`,"source":"`+two.ID()+`","channel":"alt.de"`), ""); r.Code != http.StatusNoContent {
		t.Fatalf("match: %d %s", r.Code, r.Body)
	}
	o = get()
	if !o.Manual || o.Source.Name != "Rytec Two" || len(o.Programmes) != 2 || o.Programmes[0].Title != "Alt Now" {
		t.Fatalf("manual: %+v", o)
	}
	// the list's now/next uses it too
	rec = e.call(e.admin, e.h.guideHandler, "POST", "/x", fmt.Sprintf(`{"token":%q,"ids":[%d]}`, token, id), "")
	var nn struct{ Programmes map[string]GuideNowNext }
	json.Unmarshal(rec.Body.Bytes(), &nn)
	if g := nn.Programmes[fmt.Sprint(id)]; g.Now == nil || g.Now.Title != "Alt Now" {
		t.Fatalf("now/next: %s", rec.Body)
	}

	// a match by the second file is per box: another box still sees the auto one
	other, _ := e.st.IPTVGuideMatches(box.With(context.Background(), "bedroom"))
	if len(other) != 0 {
		t.Fatalf("match leaked to another box: %+v", other)
	}

	// forgetting returns to the automatic match
	if r := e.call(e.admin, e.h.guideMatch, "POST", "/x", body(`,"source":"","channel":""`), ""); r.Code != http.StatusNoContent {
		t.Fatalf("clear: %d", r.Code)
	}
	if o = get(); o.Manual || o.Source.Name != "Rytec One" {
		t.Fatalf("cleared: %+v", o)
	}
}

func TestGuideChannelRefusesAdultAndGoneLists(t *testing.T) {
	e := newLibraryEnv(t)
	guideEnv(t, e)
	token, _, _ := e.open(t, e.viewer)
	// the viewer may not see adult channels: not even their guide
	var adult int = -1
	s, _ := e.h.Channels.iptvSession(token, e.viewer)
	for i := range s.pl.Entries {
		if iptv.IsAdultChannel(s.pl.Entries[i].Group, s.pl.Entries[i].Name) {
			adult = i
		}
	}
	if adult < 0 {
		t.Fatal("no adult entry in the test list")
	}
	if r := e.call(e.viewer, e.h.guideChannel, "POST", "/x", fmt.Sprintf(`{"token":%q,"id":%d}`, token, adult), ""); r.Code != http.StatusBadRequest {
		t.Fatalf("adult: %d", r.Code)
	}
	if r := e.call(e.viewer, e.h.guideSearch, "POST", "/x", fmt.Sprintf(`{"token":%q,"id":%d,"query":"x"}`, token, adult), ""); r.Code != http.StatusBadRequest {
		t.Fatalf("adult search: %d", r.Code)
	}
	if r := e.call(e.viewer, e.h.guideChannel, "POST", "/x", `{"token":"gone","id":0}`, ""); r.Code != http.StatusNotFound {
		t.Fatalf("gone: %d", r.Code)
	}
	// somebody else's list is not reachable with the token
	if r := e.call(e.admin, e.h.guideChannel, "POST", "/x", fmt.Sprintf(`{"token":%q,"id":0}`, token), ""); r.Code != http.StatusNotFound {
		t.Fatalf("other profile's token: %d", r.Code)
	}
}

func TestGuideRefreshMakesFilesStaleOncePerMinute(t *testing.T) {
	e := newLibraryEnv(t)
	one, _ := guideEnv(t, e)
	st := &e.h.guide
	// loaded just now: left alone
	e.h.refreshGuide([]guideSrc{one})
	if st.sources[one.URL].at.IsZero() {
		t.Fatal("a file loaded a moment ago must not be reloaded")
	}
	st.sources[one.URL].at = time.Now().Add(-time.Hour)
	e.h.refreshGuide([]guideSrc{one})
	if !st.sources[one.URL].at.IsZero() {
		t.Fatal("an older file is made stale")
	}
}
