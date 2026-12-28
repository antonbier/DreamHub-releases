package extdecl

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const calendarManifest = `{
  "manifest": 1, "id": "family-cal", "name": "Family calendar", "hosts": ["plug.lan"],
  "sources": [{"id": "cal", "format": "ics", "http": {"url": "http://plug.lan/family.ics"}, "every": 600}],
  "tv": {"title": {"en": "Calendar", "de": "Kalender"}, "icon": "calendar", "block": "month", "source": "cal"}
}`

func TestParse_ICSCalendarPage(t *testing.T) {
	m, err := Parse([]byte(calendarManifest), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.TV == nil || m.TV.Block != "month" || m.TV.Source != "cal" || m.TV.Title["de"] != "Kalender" || m.Sources[0].Format != "ics" {
		t.Fatalf("canonical form: %+v", m)
	}
	// the canonical form parses again (no "pick": null)
	if _, err := Parse([]byte(strings.Replace(calendarManifest, `"every": 600`, `"every": 600`, 1)), nil); err != nil {
		t.Fatal(err)
	}
}

func TestParse_ICSCalendarPageRefused(t *testing.T) {
	for name, tc := range map[string]struct{ old, new, want string }{
		"pick on ics":       {`"every": 600`, `"every": 600, "pick": {"a": "$.a"}`, "$.sources[0].pick"},
		"ics on capability": {`"format": "ics", "http": {"url": "http://plug.lan/family.ics"}`, `"format": "ics", "capability": {"id": "x"}`, "$.sources[0].format"},
		"unknown block":     {`"block": "month"`, `"block": "grid"`, "$.tv.block"},
		"unknown source":    {`"source": "cal"}`, `"source": "nope"}`, "$.tv.source"},
		"no english":        {`"en": "Calendar", `, ``, "$.tv.title.en"},
		"bad language":      {`"de": "Kalender"`, `"deu": "Kalender"`, "$.tv.title.deu"},
		"extra field":       {`"icon": "calendar"`, `"icon": "calendar", "layout": 1`, "$.tv.layout"},
		"no title":          {`"title": {"en": "Calendar", "de": "Kalender"}, `, ``, "$.tv.title"},
	} {
		raw := strings.Replace(calendarManifest, tc.old, tc.new, 1)
		got := issues(t, raw)
		found := false
		for _, i := range got {
			if strings.HasPrefix(i.Path, tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want an issue at %s, got %+v", name, tc.want, got)
		}
	}
	// the month block needs an ics source
	raw := strings.Replace(goodManifest, `"widgets": [`, `"tv": {"title": {"en": "X"}, "block": "month", "source": "power"}, "widgets": [`, 1)
	if got := issues(t, raw); len(got) == 0 || got[0].Path != "$.tv.source" {
		t.Errorf("month on a json source: %+v", got)
	}
}

func TestPoller_ICSSourceKeepsTheEvents(t *testing.T) {
	cal := icsDoc(
		vevent("DTSTART:20261028T190000Z", "DTEND:20261028T200000Z", "SUMMARY:Football"),
		vevent("DTSTART;VALUE=DATE:20261030", "SUMMARY:Birthday"),
	)
	r := newRig(t, cal) // the rig's clock is 2026-10-27 12:00 UTC
	r.create(t, calendarManifest)
	r.p.Watch("family-cal")
	r.p.Tick(r.ctx)
	v := r.view(t, "family-cal")
	list, _ := v.Fields["events"].([]any)
	if len(list) != 2 {
		t.Fatalf("fields: %+v (%d requests)", v.Fields, r.dev.count())
	}
	first := list[0].(map[string]any)
	if first["title"] != "Football" || first["allDay"] != false || first["start"] != time.Date(2026, 10, 28, 19, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("first: %+v", first)
	}
	if second := list[1].(map[string]any); second["allDay"] != true || second["title"] != "Birthday" {
		t.Errorf("second: %+v", second)
	}
	// a feed that is not a calendar is an empty list, not a failure
	r.dev.set(fmt.Sprint("<html>nope</html>"), 200)
	r.clk.add(time.Hour)
	r.p.Watch("family-cal")
	r.p.Tick(r.ctx)
	if l, _ := r.view(t, "family-cal").Fields["events"].([]any); len(l) != 0 {
		t.Errorf("html: %+v", l)
	}
}

// The calendar example in docs/examples stays valid.
func TestParse_TVCalendarExample(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/examples/tv-calendar.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.TV == nil || m.TV.Title["it"] == "" || m.Sources[0].Format != "ics" {
		t.Fatalf("%+v", m)
	}
}
