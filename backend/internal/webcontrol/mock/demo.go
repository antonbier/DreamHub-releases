package mock

import (
	"fmt"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Demo data for the website's screenshots and loops (DREAMHUB_MOCK_DEMO=1,
// cmd/dreamhub): a shelf of recordings in series folders and a full day of
// guide on the mock's three channels. Every title is invented — no real
// programme, no real recording. It is added on top of the
// reference fixtures, which the tests depend on, and only on request.

type demoRec struct {
	dir, title, desc, channel, ref string
	day                            int // days before the fixture day
	h, m                           int
	size                           int64
}

var demoRecs = []demoRec{
	{"", "The Island of Lighthouses", "Documentary about the coastguards of the North Sea.", "Seagull HD", "1:0:19:283D:3FB:1:C00000:0:0:0:", 2, 20, 15, 4200000000},
	{"", "Vesper Chimes", "TV film, 2026", "Seagull HD", "1:0:19:283D:3FB:1:C00000:0:0:0:", 5, 20, 15, 3900000000},
	{"", "By Train Through the Alps", "A journey from Zurich to Trieste.", "Lantern HD", "1:0:19:2B7A:3F3:1:C00000:0:0:0:", 9, 18, 30, 2800000000},
	{"", "The Big Baking Duel", "Season finale", "Northlight TV", "1:0:19:2EE3:441:1:C00000:0:0:0:", 3, 20, 15, 5100000000},
	{"", "Pepper Street", "TV film, 2025", "Northlight TV", "1:0:19:2EE3:441:1:C00000:0:0:0:", 11, 20, 15, 3300000000},
	{"", "The Frozen Lantern", "A fairy-tale film for the whole family.", "Kids Island", "1:0:19:2F1C:441:1:C00000:0:0:0:", 8, 17, 30, 2100000000},
	{"Coast Inspector/", "Coast Inspector: Fog over the Harbour", "Episode 1", "Seagull HD", "1:0:19:283D:3FB:1:C00000:0:0:0:", 14, 20, 15, 2900000000},
	{"Coast Inspector/", "Coast Inspector: The False Captain", "Episode 2", "Seagull HD", "1:0:19:283D:3FB:1:C00000:0:0:0:", 7, 20, 15, 2900000000},
	{"Coast Inspector/", "Coast Inspector: Low Tide", "Episode 3", "Seagull HD", "1:0:19:283D:3FB:1:C00000:0:0:0:", 1, 20, 15, 2900000000},
	{"Fjord Diaries/", "Fjord Diaries: Sea Eagles", "Episode 4", "Lantern HD", "1:0:19:2B7A:3F3:1:C00000:0:0:0:", 12, 19, 45, 1500000000},
	{"Fjord Diaries/", "Fjord Diaries: Seals", "Episode 5", "Lantern HD", "1:0:19:2B7A:3F3:1:C00000:0:0:0:", 6, 19, 45, 1500000000},
}

// AddDemoData puts the demo recordings on the mock disk and the demo guide
// into the mock's schedule. Call it once, before the server starts.
func (c *Client) AddDemoData() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.demoSizes = map[string]int64{}
	c.demoTuners = true
	c.demoClean = true
	// The demo evening is 19:50: the running programmes, the next timers and the guide's time line agree.
	if c.Now == nil {
		c.Now = func() time.Time { return time.Unix(at(19, 50), 0) }
	}
	// The two fixture timers get the invented channels and titles too.
	for i := range c.timers {
		c.timers[i].ServiceName = demoChannel(c.timers[i].ServiceName)
		c.timers[i].Name = demoTitle(c.timers[i].Name)
	}
	// The demo shows only the invented shelf, not the fixtures' recordings.
	for _, p := range c.FS.Paths() {
		_ = c.FS.Remove(p)
	}
	for _, r := range demoRecs {
		t := time.Date(Evening.Year(), Evening.Month(), Evening.Day(), r.h, r.m, 0, 0, Evening.Location()).AddDate(0, 0, -r.day)
		base := fmt.Sprintf("%s%s%s - %s - %s", Root, r.dir, t.Format("20060102 1504"), r.channel, r.title)
		c.FS.Put(base+".ts", string(make([]byte, 1)))
		c.FS.Put(base+".ts.meta", fmt.Sprintf("%s\n%s\n%s\n%d\n", r.ref, r.title, r.desc, t.Unix()))
		c.demoSizes[base+".ts"] = r.size
	}
	c.demoEPG = demoSchedule()
}

// demoSchedule is the rest of the day around the evening epgSchedule fills,
// on the same three channels, with invented titles.
func demoSchedule() []webcontrol.EPGEvent {
	chans := []webcontrol.Service{
		{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", ServiceName: "Northlight TV"},
		{ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:", ServiceName: "Lantern HD"},
		{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", ServiceName: "Seagull HD"},
		demoChan4, demoChan5,
	}
	titles := [][]string{
		{"Sunrise Hour", "Home Together", "House and Garden", "Pan and Pot", "Noon Notes", "The Afternoon Quiz", "Town, Country, River"},
		{"Fairy Tale Hour", "Dr. Brandt, Vet", "Mountain Rescue Team", "Inspector Lindqvist", "Travel World", "Fjord Diaries", "Quiz of the Week"},
		{"Dawn Report", "Roses by the Sea", "The Weather Map", "North Sea Mystery", "Midday Round", "Coast Inspector", "Home and Farm"},
		{"Kids' Island", "Cartoon Hour", "The Cloud Riders", "Woodland Quest", "Lamp-Maker Tales", "Goodnight Story"},
		{"Mountain Breakfast", "Alpine Tales", "Lodge Tales", "Alpine Panorama", "Trail Days", "Summit Seekers", "Sunset Glow"},
	}
	var out []webcontrol.EPGEvent
	id := int64(200)
	for i, ch := range chans {
		h, m := 6, 0
		if i >= 3 { // the two extra channels fill the evening, where the fixtures are thin
			h, m = 17, 30
		}
		for _, t := range titles[i] {
			dur := 60 + ((i+len(t))%3)*15 // 60, 75 or 90 minutes
			out = append(out, webcontrol.EPGEvent{ID: id, Start: at(h, m), Duration: int64(dur) * 60, Title: t,
				Description: "An invented programme for the preview.", ServiceReference: ch.ServiceReference, ServiceName: ch.ServiceName})
			id++
			m += dur
			h += m / 60
			m %= 60
			if h >= 18 && i < 3 {
				break
			}
			if h >= 23 {
				break
			}
		}
	}
	// The first channel (the fixtures' 20:15 film) has nothing before it: a magazine fills the evening up to it.
	out = append(out, webcontrol.EPGEvent{ID: id, Start: at(19, 5), Duration: 70 * 60, Title: "Harbour Evening", Description: "An invented programme for the preview.",
		ServiceReference: chans[2].ServiceReference, ServiceName: chans[2].ServiceName})
	return out
}

// The demo's channels beyond the three of the fixtures, with invented names.
var (
	demoChan4 = webcontrol.Service{ServiceReference: "1:0:19:2F1C:441:1:C00000:0:0:0:", ServiceName: "Kids Island"}
	demoChan5 = webcontrol.Service{ServiceReference: "1:0:19:3001:441:1:C00000:0:0:0:", ServiceName: "Alps HD"}
)

// demoChannel and demoTitle give the fixtures' channels and programmes the
// invented names the demo shows (only in the demo, see AddDemoData).
func demoChannel(name string) string {
	switch name {
	case "RTL Television":
		return "Northlight TV"
	case "Das Erste HD":
		return "Seagull HD"
	case "zdf_neo HD":
		return "Lantern HD"
	case "ZDF HD":
		return "Anchor HD"
	case "arte HD":
		return "Palette HD"
	case "kabel eins":
		return "Seven Waves"
	}
	return name
}

var demoTitles = map[string]string{
	"Explosiv – Das Magazin":               "Daily Digest",
	"RTL Aktuell":                          "Evening News",
	"Undercover Boss":                      "The Boss Behind the Scenes",
	"Inselherz International":              "Island Hearts International",
	"stern TV":                             "Evening Talk",
	"Notruf Hafenkante":                    "Rescue at the Pier",
	"heute-show":                           "The Week With a Wink",
	"The Rookie":                           "New on the Force",
	"The Rookie: Feds":                     "Harbour Watch",
	"Bones":                                "Lab Work",
	"Tatort: Borowski und der gute Mensch": "Coast Inspector: The Good Person",
	"Tatort-Reiniger Spezial":              "Coast Extra",
}

func demoTitle(t string) string {
	if n, ok := demoTitles[t]; ok {
		return n
	}
	return t
}
