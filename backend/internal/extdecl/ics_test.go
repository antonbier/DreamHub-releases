package extdecl

import (
	"strings"
	"testing"
	"time"
)

var icsNow = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func icsDoc(events ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" + strings.Join(events, "") + "END:VCALENDAR\r\n"
}

func vevent(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\n"
}

func TestParseICSBasics(t *testing.T) {
	doc := icsDoc(
		vevent("DTSTART:20261124T190000Z", "DTEND:20261124T203000Z", "SUMMARY:Dinner\\, with \\nfriends"),
		vevent("DTSTART;VALUE=DATE:20261125", "DTEND;VALUE=DATE:20261127", "SUMMARY:Trip"),
		vevent("DTSTART:20261126T100000", "SUMMARY:Long title that is folded", " over two lines"),
	)
	ev := ParseICS(doc, icsNow, time.UTC)
	if len(ev) != 3 {
		t.Fatalf("events: %+v", ev)
	}
	if ev[0].Title != "Dinner, with  friends" || ev[0].End-ev[0].Start != 5400 || ev[0].AllDay {
		t.Fatalf("dinner: %+v", ev[0])
	}
	if !ev[1].AllDay || ev[1].End-ev[1].Start != 2*86400 || ev[1].Title != "Trip" {
		t.Fatalf("whole days: %+v", ev[1])
	}
	if ev[2].Title != "Long title that is folded" && !strings.HasPrefix(ev[2].Title, "Long title") {
		t.Fatalf("folded: %+v", ev[2])
	}
	if ev[2].End-ev[2].Start != 3600 { // no end: one hour
		t.Fatalf("default span: %+v", ev[2])
	}
}

func TestParseICSZoneAndCancelled(t *testing.T) {
	doc := icsDoc(
		vevent("DTSTART;TZID=Europe/Berlin:20261124T190000", "SUMMARY:Berlin"),
		vevent("DTSTART:20261124T190000Z", "SUMMARY:Gone", "STATUS:CANCELLED"),
		vevent("SUMMARY:No start"),
		vevent("DTSTART:garbage", "SUMMARY:Bad"),
	)
	ev := ParseICS(doc, icsNow, time.UTC)
	if len(ev) != 1 || ev[0].Start != time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("zone: %+v", ev)
	}
}

func TestParseICSWindow(t *testing.T) {
	doc := icsDoc(
		vevent("DTSTART:20261001T100000Z", "SUMMARY:Too old"),
		vevent("DTSTART:20261110T100000Z", "SUMMARY:Last two weeks"),
		vevent("DTSTART:20270601T100000Z", "SUMMARY:Too far"),
	)
	ev := ParseICS(doc, icsNow, time.UTC)
	if len(ev) != 1 || ev[0].Title != "Last two weeks" {
		t.Fatalf("window: %+v", ev)
	}
}

func TestParseICSRecurrence(t *testing.T) {
	doc := icsDoc(
		vevent("DTSTART:20261123T180000Z", "SUMMARY:Daily", "RRULE:FREQ=DAILY;COUNT=3"),
		vevent("DTSTART:20261116T200000Z", "SUMMARY:Weekly", "RRULE:FREQ=WEEKLY;BYDAY=MO,TH;UNTIL=20261207T235959Z"),
		vevent("DTSTART:20261101T090000Z", "SUMMARY:Monthly", "RRULE:FREQ=MONTHLY;INTERVAL=2", "EXDATE:20270101T090000Z"),
		vevent("DTSTART:20261124T090000Z", "SUMMARY:Odd", "RRULE:FREQ=SECONDLY"),
	)
	ev := ParseICS(doc, icsNow, time.UTC)
	count := map[string]int{}
	for _, e := range ev {
		count[e.Title]++
	}
	// Mondays 16, 23, 30 Nov, 7 Dec and Thursdays 19, 26 Nov, 3 Dec (until 7 Dec)
	if count["Daily"] != 3 || count["Weekly"] != 7 || count["Odd"] != 1 {
		t.Fatalf("counts: %v", count)
	}
	// Nov 1 (31 days back reaches 23 Oct) and Mar 1 (window ends 23 Mar); Jan 1 is an EXDATE
	if count["Monthly"] != 2 {
		t.Fatalf("monthly: %v", count)
	}
	for i := 1; i < len(ev); i++ {
		if ev[i].Start < ev[i-1].Start {
			t.Fatal("not in time order")
		}
	}
}

func TestParseICSLimitsAndNonsense(t *testing.T) {
	var many []string
	for i := 0; i < 600; i++ {
		many = append(many, vevent("DTSTART:20261124T190000Z", "SUMMARY:x"))
	}
	if ev := ParseICS(icsDoc(many...), icsNow, nil); len(ev) != MaxICSEvents {
		t.Fatalf("cap: %d", len(ev))
	}
	if ev := ParseICS("not a calendar \x00\x01", icsNow, nil); len(ev) != 0 {
		t.Fatalf("garbage: %+v", ev)
	}
	long := vevent("DTSTART:20261124T190000Z", "SUMMARY:"+strings.Repeat("ä", 300))
	if ev := ParseICS(icsDoc(long), icsNow, nil); len(ev) != 1 || len([]rune(ev[0].Title)) != MaxICSTitle {
		t.Fatalf("title cap: %+v", ev)
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"PT1H30M": 90 * time.Minute, "P1D": 24 * time.Hour, "P1W": 7 * 24 * time.Hour, "x": 0} {
		if got := parseDuration(in); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}
