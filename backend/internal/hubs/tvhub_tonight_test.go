package hubs

import (
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestTonightWindow(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := func(d, h, m int) time.Time { return time.Date(2026, 9, d, h, m, 0, 0, berlin) }
	cases := []struct {
		name     string
		now      time.Time
		from, to time.Time
	}{
		{"morning: from 18:00", at(23, 9, 0), at(23, 18, 0), at(24, 2, 0)},
		{"evening: from now", at(23, 20, 7), at(23, 20, 7), at(24, 2, 0)},
		{"after midnight is still tonight", at(24, 0, 30), at(24, 0, 30), at(24, 2, 0)},
		{"02:30 is already the next day", at(24, 2, 30), at(24, 18, 0), at(25, 2, 0)},
	}
	for _, c := range cases {
		f, to := tonightWindow(c.now, berlin)
		if f != c.from.Unix() || to != c.to.Unix() {
			t.Errorf("%s: got %v..%v, want %v..%v", c.name, time.Unix(f, 0).In(berlin), time.Unix(to, 0).In(berlin), c.from, c.to)
		}
	}
}

func TestPickTonight(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := func(h, m int) int64 { return time.Date(2026, 9, 23, h, m, 0, 0, berlin).Unix() }
	ev := func(id int64, ref, svc, title string, h, m, mins int) webcontrol.EPGEvent {
		return webcontrol.EPGEvent{ID: id, ServiceReference: ref, ServiceName: svc, Title: title, Start: at(h, m), Duration: int64(mins * 60)}
	}
	events := []webcontrol.EPGEvent{
		ev(1, "A", "Das Erste", "Tagesschau", 20, 0, 15),
		ev(2, "A", "Das Erste", "Tatort", 20, 15, 90), // followed, planned
		ev(3, "B", "ZDF", "Krimi am Montag", 20, 15, 90),
		ev(4, "B", "ZDF", "Spätfilm", 22, 0, 90),      // late group: its own pick for B
		ev(5, "C", "RTL", "Tatort", 23, 0, 90),        // followed, not planned
		ev(6, "C", "RTL", "Nachrichten", 19, 0, 30),   // ended at 19:30
		ev(7, "D", "ARD alpha", "Alt", 18, 0, 30),     // ended
		ev(8, "A", "Das Erste", "Tatort", 20, 15, 90), // duplicate
	}
	timers := []webcontrol.Timer{{ServiceReference: "A", Begin: at(20, 10), End: at(21, 50)}}
	got := pickTonight(events, timers, []string{"Tatort"}, berlin, at(19, 30))

	var titles []string
	for _, b := range got {
		titles = append(titles, b.Title+"/"+b.Kind)
	}
	want := []string{"Tagesschau/planned", "Tatort/planned", "Krimi am Montag/prime", "Spätfilm/prime", "Tatort/followed"}
	if len(titles) != 5 || titles[3] != want[3] || titles[4] != want[4] || titles[1] != want[1] || titles[2] != want[2] {
		t.Fatalf("got %v", titles)
	}
	if !got[1].Planned || got[1].Series != "Tatort" || got[4].Planned || got[4].Series != "Tatort" || got[0].End != at(20, 15) {
		t.Errorf("flags: %+v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Start < got[i-1].Start {
			t.Errorf("not in time order: %v", titles)
		}
	}
	if none := pickTonight(nil, nil, nil, berlin, 0); none == nil || len(none) != 0 {
		t.Errorf("empty must be a list, not null: %v", none)
	}
}

func TestPickTonightIsBounded(t *testing.T) {
	var events []webcontrol.EPGEvent
	base := time.Date(2026, 9, 23, 20, 0, 0, 0, time.UTC).Unix()
	for i := 0; i < 200; i++ {
		events = append(events, webcontrol.EPGEvent{ID: int64(i), ServiceReference: string(rune('a' + i%26)), ServiceName: "c", Title: "x" + string(rune('a'+i%26)), Start: base + int64(i)*60, Duration: 3600})
	}
	if got := pickTonight(events, nil, nil, time.UTC, base-1); len(got) > tvTonightPrime {
		t.Errorf("%d prime picks, want at most %d", len(got), tvTonightPrime)
	}
	if got := pickTonight(events, nil, []string{"x"}, time.UTC, base-1); len(got) > tvTonightMax {
		t.Errorf("%d broadcasts, want at most %d", len(got), tvTonightMax)
	}
}

// Every group has results when the guide has them: on now, before 20:15, from 20:15, later.
func TestPickTonightFillsEveryGroup(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := func(h, m int) int64 { return time.Date(2026, 9, 23, h, m, 0, 0, berlin).Unix() }
	ev := func(id int64, ref string, title string, h, m int) webcontrol.EPGEvent {
		return webcontrol.EPGEvent{ID: id, ServiceReference: ref, ServiceName: ref, Title: title, Start: at(h, m), Duration: 3600}
	}
	events := []webcontrol.EPGEvent{ev(1, "A", "Now", 19, 0), ev(2, "B", "Early", 20, 0), ev(3, "C", "Prime", 20, 15), ev(4, "D", "Late", 22, 30)}
	got := pickTonight(events, nil, nil, berlin, at(19, 30))
	want := []int{groupNow, groupEarly, groupPrime, groupLate}
	if len(got) != 4 {
		t.Fatalf("got %+v", got)
	}
	for i, b := range got {
		if g := tonightGroup(b.Start, at(19, 30), berlin); g != want[i] {
			t.Errorf("%s: group %d, want %d", b.Title, g, want[i])
		}
	}
}
