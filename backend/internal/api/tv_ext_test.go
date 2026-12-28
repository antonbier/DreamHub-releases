package api_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/extnet"
)

const tvCalendarManifest = `{"manifest":1,"id":"family-cal","name":"Family calendar","hosts":["plug.lan"],
 "sources":[{"id":"cal","format":"ics","http":{"url":"http://plug.lan/family.ics"},"every":600}],
 "tv":{"title":{"en":"Calendar","de":"Kalender"},"icon":"calendar","block":"month","source":"cal","start":true}}`

type tvExtAnswer struct {
	V      int
	ID     string
	Block  string
	Title  string
	Titles map[string]string
	OK     bool
	Code   string
	Now    int64
	Events []struct {
		Start, End int64
		AllDay     bool
		Title      string
	}
}

// A declarative extension with a `tv` object adds a page to the TV's menu
// (only for a plugin that knows its block), the page's route reads the ICS
// feed, and pausing the extension takes the page away again.
func TestTV_ExtensionPage(t *testing.T) {
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	feed := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nDTSTART:" + soon.Format("20060102T150405Z") +
		"\r\nDTEND:" + soon.Add(time.Hour).Format("20060102T150405Z") + "\r\nSUMMARY:Football\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nDTSTART;VALUE=DATE:" + soon.Add(72*time.Hour).Format("20060102") + "\r\nSUMMARY:Birthday\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		w.Write([]byte(feed))
	}))
	addr := srv.Listener.Addr().String()
	testExtGuard = &extnet.Guard{
		Resolver: fakeResolver{"plug.lan": "192.168.1.40"},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		RatePerMinute: 1000,
	}
	t.Cleanup(func() { srv.Close(); testExtGuard = nil })
	e := newEnv(t)

	var er struct{ Error struct{ Code string } }
	e.json(t, "GET", "/api/v1/tv/ext/family-cal", "", nil, 404, &er)
	if er.Error.Code != "tv_page_unknown" {
		t.Fatalf("no extension: %+v", er)
	}

	var create planOut
	e.json(t, "POST", "/api/v1/declarative-extensions/plan", manifestBody(tvCalendarManifest), nil, 200, &create)
	e.json(t, "POST", "/api/v1/plans/"+create.Plan.ID+"/apply", "", nil, 200, nil)

	var pages tvPagesAnswer
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &pages)
	for _, p := range pages.Pages {
		if p.ID == "ext-family-cal" {
			t.Fatalf("a plugin without the month block was offered it: %+v", p)
		}
	}
	withMonth := tvHandshake + ",month"
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withMonth), 200, &pages)
	n := len(pages.Pages)
	if n < 2 || pages.Pages[n-2].ID != "ext-family-cal" || pages.Pages[n-1].ID != "settings" {
		t.Fatalf("the extension's page goes before the settings: %+v", pages.Pages)
	}
	if p := pages.Pages[n-2]; p.Block != "month" || p.Title != "Calendar" || p.Icon != "calendar" || p.Source != "/api/v1/tv/ext/family-cal" ||
		len(p.Needs.Blocks) != 2 || p.Needs.Blocks[0] != "month" {
		t.Fatalf("page: %+v", p)
	}

	var a tvExtAnswer
	e.json(t, "GET", "/api/v1/tv/ext/family-cal", "", nil, 200, &a)
	if a.V != 1 || !a.OK || a.Block != "month" || a.Titles["de"] != "Kalender" || len(a.Events) != 2 || a.Now == 0 {
		t.Fatalf("answer: %+v", a)
	}
	if ev := a.Events[0]; ev.Title != "Football" || ev.Start != soon.Unix() || ev.End != soon.Add(time.Hour).Unix() || ev.AllDay {
		t.Errorf("first event: %+v", ev)
	}
	if ev := a.Events[1]; ev.Title != "Birthday" || !ev.AllDay {
		t.Errorf("second event: %+v", ev)
	}

	// It is an app (the route above has read the feed): its line is the next event, and it has a start tile.
	var ap tvAppPages
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withMonth), 200, &ap)
	if p := ap.Pages[ap.find("ext-family-cal")]; p.App == nil || !p.App.Start || p.App.Status.Code != "next" || p.App.Status.Text != "Football" || p.App.Status.At != soon.Unix() {
		t.Fatalf("the calendar's tile: %+v", p.App)
	}
	var home struct {
		Tiles []struct {
			ID, Kind string
			Status   struct {
				Code, Text string
				At         int64
			}
		}
	}
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &home)
	found := false
	for _, tl := range home.Tiles {
		if tl.ID == "app-family-cal" && tl.Kind == "app" && tl.Status.Code == "next" && tl.Status.Text == "Football" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no start tile for the calendar: %+v", home.Tiles)
	}

	// Paused: no page, no route.
	var off struct{ Plan struct{ ID string } }
	e.json(t, "POST", "/api/v1/declarative-extensions/family-cal/enabled/plan", `{"enabled":false}`, nil, 200, &off)
	e.json(t, "POST", "/api/v1/plans/"+off.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(withMonth), 200, &pages)
	for _, p := range pages.Pages {
		if strings.HasPrefix(p.ID, "ext-") {
			t.Fatalf("a paused extension still has its page: %+v", p)
		}
	}
	e.json(t, "GET", "/api/v1/tv/ext/family-cal", "", nil, 404, &er)
}
