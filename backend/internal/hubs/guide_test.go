package hubs

import (
	"context"
	"net/url"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestGroupByChannel(t *testing.T) {
	events := []webcontrol.EPGEvent{
		{Title: "RTL Aktuell", ServiceReference: "rtl", ServiceName: "RTL Television"},
		{Title: "Inselherz", ServiceReference: "rtl", ServiceName: "RTL Television"},
		{Title: "heute-show", ServiceReference: "zdfneo", ServiceName: "zdf_neo HD"},
		{Title: "The Rookie", ServiceReference: "zdfneo", ServiceName: "zdf_neo HD"},
		{Title: "Undercover Boss", ServiceReference: "rtl", ServiceName: "RTL Television"},
	}
	got := (&Guide{}).groupByChannel(context.Background(), events)
	if len(got) != 2 {
		t.Fatalf("expected 2 channels, got %d: %+v", len(got), got)
	}
	if got[0].ServiceReference != "rtl" || len(got[0].Events) != 3 {
		t.Errorf("channel 0 (order must be preserved, all 3 RTL events kept): %+v", got[0])
	}
	if got[0].Events[0].Title != "RTL Aktuell" || got[0].Events[2].Title != "Undercover Boss" {
		t.Errorf("channel 0 events must keep their given order: %+v", got[0].Events)
	}
	if got[1].ServiceReference != "zdfneo" || len(got[1].Events) != 2 {
		t.Errorf("channel 1: %+v", got[1])
	}
}

func TestTimerSource(t *testing.T) {
	for tags, want := range map[string]string{"SerienRecorder": SourceSerienRecorder, "AutoTimer Krimi": SourceAutoTimer, "": "", "Krimi": ""} {
		if got := timerSource(tags); got != want {
			t.Errorf("timerSource(%q) = %q, want %q", tags, got, want)
		}
	}
}

func TestEventPathNamesTheProgramme(t *testing.T) {
	p := EventPath(webcontrol.EPGEvent{ID: 7, Start: 100, Duration: 60, Title: "Tatort: Wehrlos", ServiceReference: "1:0:19:2B66:3F3:1:C00000:0:0:0:", ServiceName: "BR Süd HD", Description: "Krimi"})
	u, err := url.Parse(p)
	if err != nil || u.Path != "/guide" {
		t.Fatalf("%q: %v", p, err)
	}
	q := u.Query()
	if q.Get("at") != "100" || q.Get("ref") != "1:0:19:2B66:3F3:1:C00000:0:0:0:" || q.Get("title") != "Tatort: Wehrlos" || q.Get("ch") != "BR Süd HD" || q.Get("dur") != "60" || q.Get("id") != "7" || q.Get("desc") != "Krimi" {
		t.Fatalf("query %v", q)
	}
}
