package hubs

import (
	"context"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"testing"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestProgrammeOf(t *testing.T) {
	const now = 1_000_000
	ev := func(id int64, title, ref string, start, dur int64) webcontrol.EPGEvent {
		return webcontrol.EPGEvent{ID: id, Title: title, ServiceReference: ref, ServiceName: ref, Start: start, Duration: dur}
	}
	events := []webcontrol.EPGEvent{
		ev(1, "Bones: The Man in the Fallout Shelter", "1:A", now+7200, 3000), // later one, listed first
		ev(2, "Bones", "1:A", now+3600, 3000),
		ev(3, "Bones", "1:A", now-7200, 3000),         // already over
		ev(4, "Bones-Reiniger", "1:A", now+100, 3000), // another title
		ev(5, "Bones", "1:B", now+3600, 0),            // no duration
		ev(6, "Bones", "1:B", now+3600, 3000),
	}
	timers := []webcontrol.Timer{
		{ServiceReference: "1:A", Begin: now + 3500, End: now + 6700},                  // covers 2 (margins)
		{ServiceReference: "1:B", Begin: now + 3500, End: now + 6700, Disabled: true},  // does not count
		{ServiceReference: "1:A", Begin: now + 7000, End: now + 10400, JustPlay: true}, // zap, records nothing
	}
	got := programmeOf("Bones", events, timers, now)
	if len(got) != 3 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	// Time order, then channel; ids carried unchanged.
	if got[0].EventID != 2 || got[1].EventID != 6 || got[2].EventID != 1 {
		t.Fatalf("order: %+v", got)
	}
	if got[0].Timer != "planned" || got[1].Timer != "" || got[2].Timer != "" {
		t.Fatalf("timer state: %+v", got)
	}
	if got[0].End != got[0].Begin+3000 {
		t.Fatalf("end: %+v", got[0])
	}
	// Bounded.
	var many []webcontrol.EPGEvent
	for i := int64(0); i < 100; i++ {
		many = append(many, ev(i+10, "Bones", "1:A", now+1000+i*4000, 3000))
	}
	if n := len(programmeOf("Bones", many, nil, now)); n != programmeMax {
		t.Fatalf("not bounded: %d", n)
	}
}

// fakeBox answers the two calls the route makes.
type fakeBox struct {
	webcontrol.Client
	events []webcontrol.EPGEvent
	timers []webcontrol.Timer
	err    error
	asked  []string
}

func (f *fakeBox) EPGSearch(_ context.Context, q string) ([]webcontrol.EPGEvent, error) {
	f.asked = append(f.asked, q)
	return f.events, f.err
}
func (f *fakeBox) TimerList(context.Context) ([]webcontrol.Timer, error) { return f.timers, nil }

// The route lists coming broadcasts of a series and changes nothing; a box
// that does not answer is a normal state, not an error; a film has no
// programme here.
func TestLibraryProgrammeRoute(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{jellyfindriver.New(jmock.New(), "jellyfin")}, jellyfinCfg())
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=series", 200, &list)
	if len(list.Items) == 0 {
		t.Fatal("no series")
	}
	s := list.Items[0]
	path := "/api/v1/library/instances/" + s.Instance + "/items/" + s.Ref + "/programme"
	type answer struct {
		Available bool             `json:"available"`
		Events    []ProgrammeEvent `json:"events"`
	}
	var a answer

	// No box client: available is false, the page still loads.
	e.get(t, path, 200, &a)
	if a.Available || len(a.Events) != 0 {
		t.Fatalf("without a box: %+v", a)
	}

	now := e.hub.now().Unix()
	fb := &fakeBox{events: []webcontrol.EPGEvent{
		{ID: 7, Title: s.Title, ServiceReference: "1:A", ServiceName: "A", Start: now + 3600, Duration: 1800},
		{ID: 8, Title: s.Title + "reiniger", ServiceReference: "1:A", Start: now + 7200, Duration: 1800},
	}}
	e.hub.WC = fb
	e.get(t, path, 200, &a)
	if !a.Available || len(a.Events) != 1 || a.Events[0].EventID != 7 || a.Events[0].End != now+3600+1800 {
		t.Fatalf("with a box: %+v", a)
	}
	if len(fb.asked) != 1 || fb.asked[0] != s.Title {
		t.Fatalf("asked %v", fb.asked)
	}

	// The box fails: still 200, nothing listed.
	fb.err = errors.New("box in standby")
	e.get(t, path, 200, &a)
	if a.Available || len(a.Events) != 0 {
		t.Fatalf("failing box: %+v", a)
	}
	e.get(t, "/api/v1/library/instances/"+s.Instance+"/items/nope/programme", 404, nil)
}

// The guide text of a broadcast often starts with the episode's title: the
// series' episode list gives it its season and number.
func TestProgrammeBroadcastsAreNumberedFromTheGuide(t *testing.T) {
	eps := []naming.EpisodeInfo{
		{Season: 19, Number: 5, Name: "Der König des Mondes", Overview: "Ein Fall."},
		{Season: 1, Number: 1, Name: "Doppelt"},
		{Season: 2, Number: 1, Name: "Doppelt"},
	}
	ev := []ProgrammeEvent{
		{Description: "Der König des Mondes. Benson ermittelt."},
		{Description: "Doppelt"},
		{Description: "Unbekannt"},
		{Description: "Folge 7", Season: 3, Episode: 7},
	}
	numberFromGuide(ev, eps)
	if ev[0].Season != 19 || ev[0].Episode != 5 || ev[0].Overview != "Ein Fall." {
		t.Errorf("by title: %+v", ev[0])
	}
	if ev[1].Season != 0 || ev[2].Season != 0 {
		t.Errorf("an ambiguous or unknown title is not guessed: %+v %+v", ev[1], ev[2])
	}
	if ev[3].Season != 3 || ev[3].Episode != 7 {
		t.Errorf("a numbered one is left alone: %+v", ev[3])
	}
}
