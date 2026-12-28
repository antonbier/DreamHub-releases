package api_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
	wcmock "github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type tvBoxesList struct {
	V     int
	Items []struct {
		ID, Name, Hint string
		Online         bool
		Tuners, Busy   int
		Rec            []string
		Wake           bool
	}
}

type tvBoxLive struct {
	V      int
	Box    bool
	Hint   string
	Tuners int
	Rec    []string
	Items  []struct{ Ref, Name, URL, On string }
	Next   string
}

type tvBoxRecs struct {
	V     int
	Box   bool
	Items []struct {
		Ref, Title, Service, URL string
		Start, Length, Size      int64
	}
	Next string
}

// The other boxes: nothing without a second box (and no menu entry), then the
// living-room mock box with its tuners, its channels and its recordings, each
// reached by an address without a login, and a box that is off says so.
func TestTV_OtherBoxes(t *testing.T) {
	e := newEnv(t)
	var pages tvPagesAnswer
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &pages)
	for _, p := range pages.Pages {
		if p.ID == "boxes" {
			t.Fatalf("the menu lists other boxes with no other box: %+v", pages.Pages)
		}
	}
	var none tvBoxesList
	e.json(t, "GET", "/api/v1/tv/boxes", "", nil, 200, &none)
	if none.V != 1 || len(none.Items) != 0 {
		t.Fatalf("no other box: %+v", none)
	}
	var er struct{ Error struct{ Code string } }
	e.json(t, "GET", "/api/v1/tv/boxes/living/live", "", nil, 404, &er)
	if er.Error.Code != "tv_box_unknown" {
		t.Errorf("code %q", er.Error.Code)
	}

	e.app.Boxes.Add(store.Box{ID: "living", Name: "Wohnzimmer", URL: "http://user:secret@192.168.1.77:8080"},
		boxes.Clients{WC: wcmock.NewSecond(), Series: mock.New()}, false)

	pages = tvPagesAnswer{}
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &pages)
	if len(pages.Pages) != 6 || pages.Pages[4].ID != "boxes" || pages.Pages[4].Source != "/api/v1/tv/boxes" || pages.Pages[4].Block != "listdetail" {
		t.Fatalf("menu with another box: %+v", pages.Pages)
	}

	var l tvBoxesList
	e.json(t, "GET", "/api/v1/tv/boxes", "", nil, 200, &l)
	if len(l.Items) != 1 || l.Items[0].ID != "living" || l.Items[0].Name != "Wohnzimmer" || !l.Items[0].Online ||
		l.Items[0].Hint != "watching" || l.Items[0].Tuners != 1 || l.Items[0].Busy != 1 || l.Items[0].Rec == nil {
		t.Fatalf("boxes: %+v", l)
	}

	var live tvBoxLive
	e.json(t, "GET", "/api/v1/tv/boxes/living/live", "", nil, 200, &live)
	if !live.Box || live.Hint != "watching" || len(live.Items) == 0 || live.Rec == nil {
		t.Fatalf("live: %+v", live)
	}
	shown := 0
	for _, it := range live.Items {
		if it.On == "live" {
			shown++
		}
		if it.Ref == "" || it.Name == "" || !strings.HasPrefix(it.URL, "http://192.168.1.77:8001/"+it.Ref) || strings.Contains(it.URL, "secret") {
			t.Errorf("live item: %+v", it)
		}
	}

	if shown != 1 {
		t.Errorf("exactly the channel on screen is marked live: %+v", live.Items)
	}

	var recs tvBoxRecs
	e.json(t, "GET", "/api/v1/tv/boxes/living/recordings", "", nil, 200, &recs)
	if !recs.Box || len(recs.Items) != 2 || recs.Items[0].Start < recs.Items[1].Start {
		t.Fatalf("recordings (newest first): %+v", recs)
	}
	r := recs.Items[0]
	if r.Title == "" || r.Length != 30*60 && r.Length != 43*60+20 || r.Size == 0 ||
		!strings.HasPrefix(r.URL, "http://192.168.1.77:8080/file?file=") || strings.Contains(r.URL, "secret") {
		t.Errorf("recording: %+v", r)
	}

	// The box's own bouquets, one channel's day and its timers (read only).
	var bq struct {
		Box   bool                         `json:"box"`
		Items []struct{ Ref, Name string } `json:"items"`
	}
	e.json(t, "GET", "/api/v1/tv/boxes/living/bouquets", "", nil, 200, &bq)
	if !bq.Box || len(bq.Items) == 0 || bq.Items[0].Ref == "" {
		t.Fatalf("bouquets: %+v", bq)
	}
	var epg struct {
		Box   bool `json:"box"`
		Items []struct {
			Title      string
			Start, End int64
		} `json:"items"`
	}
	e.json(t, "GET", "/api/v1/tv/boxes/living/epg?sref="+url.QueryEscape(live.Items[0].Ref)+"&day=0&bouquet="+url.QueryEscape(bq.Items[0].Ref), "", nil, 200, &epg)
	if !epg.Box {
		t.Fatalf("epg: %+v", epg)
	}
	for i := 1; i < len(epg.Items); i++ {
		if epg.Items[i].Start < epg.Items[i-1].Start || epg.Items[i].End <= epg.Items[i].Start {
			t.Errorf("epg in time order: %+v", epg.Items)
		}
	}
	e.json(t, "GET", "/api/v1/tv/boxes/living/epg?day=0", "", nil, 400, nil)        // a channel is needed
	e.json(t, "GET", "/api/v1/tv/boxes/living/epg?sref=x&day=9", "", nil, 400, nil) // a week at most
	var tm struct {
		Box   bool `json:"box"`
		Items []struct {
			Title string
			Start int64
		} `json:"items"`
	}
	e.json(t, "GET", "/api/v1/tv/boxes/living/timers", "", nil, 200, &tm)
	if !tm.Box {
		t.Fatalf("timers: %+v", tm)
	}

	// The box goes off: listed as offline, the pages are empty, not an error.
	e.app.Boxes.SetOnline("living", false)
	l = tvBoxesList{}
	e.json(t, "GET", "/api/v1/tv/boxes", "", nil, 200, &l)
	if len(l.Items) != 1 || l.Items[0].Online || l.Items[0].Hint != "unknown" {
		t.Errorf("offline box: %+v", l)
	}
	live = tvBoxLive{}
	e.json(t, "GET", "/api/v1/tv/boxes/living/live", "", nil, 200, &live)
	if live.Box || len(live.Items) != 0 || live.Hint != "unknown" {
		t.Errorf("offline live: %+v", live)
	}
	recs = tvBoxRecs{}
	e.json(t, "GET", "/api/v1/tv/boxes/living/recordings", "", nil, 200, &recs)
	if recs.Box || len(recs.Items) != 0 {
		t.Errorf("offline recordings: %+v", recs)
	}
}

// A box that is off can be switched on from the TV only when DreamHub holds a
// Wake-on-LAN address for it (plan RC100 step 3): the list says so, the route
// sends the packet; a box without an address gets no offer and a refusal.
func TestTV_WakeABoxThatIsOff(t *testing.T) {
	e := newEnv(t)
	var sent []string
	e.app.BoxManager.SendWOL = func(mac string) error { sent = append(sent, mac); return nil }
	e.app.Boxes.Add(store.Box{ID: "living", Name: "Wohnzimmer", URL: "http://192.168.1.77:8080", WakeMethod: "wol", WakeMAC: "aa:bb:cc:dd:ee:ff"},
		boxes.Clients{WC: wcmock.NewSecond(), Series: mock.New()}, false)
	e.app.Boxes.Add(store.Box{ID: "attic", Name: "Dachboden", URL: "http://192.168.1.78:8080"},
		boxes.Clients{WC: wcmock.NewSecond(), Series: mock.New()}, false)

	var l tvBoxesList
	e.json(t, "GET", "/api/v1/tv/boxes", "", nil, 200, &l)
	for _, it := range l.Items {
		if it.Wake {
			t.Errorf("%s offers to be switched on while it answers: %+v", it.ID, it)
		}
	}
	e.app.Boxes.SetOnline("living", false)
	e.app.Boxes.SetOnline("attic", false)
	l = tvBoxesList{}
	e.json(t, "GET", "/api/v1/tv/boxes", "", nil, 200, &l)
	for _, it := range l.Items {
		if it.Wake != (it.ID == "living") {
			t.Errorf("%s: wake %v (only the box with an address may offer it)", it.ID, it.Wake)
		}
	}
	e.json(t, "POST", "/api/v1/tv/boxes/living/wake", "{}", nil, 200, nil)
	if len(sent) != 1 || sent[0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("packets: %v", sent)
	}
	var er struct{ Error struct{ Code string } }
	e.json(t, "POST", "/api/v1/tv/boxes/attic/wake", "{}", nil, 409, &er)
	if er.Error.Code != "tv_box_no_wake" || len(sent) != 1 {
		t.Errorf("a box without an address: %q, packets %v", er.Error.Code, sent)
	}
}
