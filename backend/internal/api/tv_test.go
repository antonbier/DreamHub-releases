package api_test

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const tvHandshake = "v=1; blocks=tiles,grid,listdetail,detail,filterbar,dialog,settings,states"

func withTV(h string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("X-DreamHub-TV", h) }
}

func both(fs ...func(*http.Request)) func(*http.Request) {
	return func(r *http.Request) {
		for _, f := range fs {
			f(r)
		}
	}
}

type tvPagesAnswer struct {
	V      int    `json:"v"`
	Update bool   `json:"update"`
	Older  string `json:"older"`
	Pages  []struct {
		ID, Title, Icon, Block, Source string
		Needs                          struct {
			V      int
			Blocks []string
		}
		Rights []string
	}
}

func TestTV_PagesAndTheHandshake(t *testing.T) {
	e := newEnv(t)
	var a tvPagesAnswer
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &a)
	if a.V != 1 || a.Update || len(a.Pages) != 5 || a.Pages[0].ID != "home" || a.Pages[1].ID != "tonight" || a.Pages[2].ID != "mediathek" || a.Pages[3].ID != "recordings" || a.Pages[4].ID != "settings" {
		t.Fatalf("pages: %+v", a)
	}
	if p := a.Pages[2]; p.Block != "grid" || !strings.HasPrefix(p.Source, "/api/v1/library/tv/rows/") || p.Title == "" || p.Icon == "" || p.Needs.V != 1 {
		t.Errorf("mediathek: %+v", p)
	}

	// No header: a plain code. An unreadable one: another.
	resp, b := e.do(t, "GET", "/api/v1/tv/pages", "", nil)
	if resp.StatusCode != 400 || !strings.Contains(string(b), "tv_handshake_missing") {
		t.Errorf("no header: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "GET", "/api/v1/tv/pages", "", withTV("grid"))
	if resp.StatusCode != 400 || !strings.Contains(string(b), "tv_handshake_invalid") {
		t.Errorf("bad header: %d %s", resp.StatusCode, b)
	}

	// A newer plugin: no pages, the backend is the old side.
	a = tvPagesAnswer{}
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV("v=2; blocks=grid,settings"), 200, &a)
	if !a.Update || a.Older != "backend" || len(a.Pages) != 0 {
		t.Errorf("v=2: %+v", a)
	}
	// An unknown block hides the page that needs it.
	a = tvPagesAnswer{}
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV("v=1; blocks=settings"), 200, &a)
	if len(a.Pages) != 1 || a.Pages[0].ID != "settings" {
		t.Errorf("without grid: %+v", a)
	}
}

// The observer's report is served (found on the box in S2.4: it sat under the library
// hub's prefix and answered a plain 404): an unknown ticket is a JSON not_found, a bad
// body a 400, and the route is declared.
func TestTV_ProgressIsRoutedAndDeclared(t *testing.T) {
	e := newEnv(t)
	resp, b := e.do(t, "POST", "/api/v1/tv/progress", `{"t":"nope","ms":1,"state":"progress"}`, nil)
	if resp.StatusCode != 404 || !strings.Contains(string(b), `"not_found"`) {
		t.Errorf("unknown ticket: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/tv/progress", `{`, nil); resp.StatusCode != 400 {
		t.Errorf("bad body: %d", resp.StatusCode)
	}
	for _, r := range e.routes {
		if r.Pattern == "POST /api/v1/tv/progress" && !r.Declared {
			t.Error("tv/progress must declare its right")
		}
	}
}

func TestTV_SettingsAreTheRegistryAndStatusIsFacts(t *testing.T) {
	e := newEnv(t)
	var s struct {
		V        int
		Sections []struct {
			ID    string
			Items []struct{ Key, Type string }
		}
		Values map[string]any
	}
	e.json(t, "GET", "/api/v1/tv/settings", "", nil, 200, &s)
	n := 0
	for _, sec := range s.Sections {
		n += len(sec.Items)
	}
	if s.V != 1 || n != 8 || len(s.Values) != 8 || s.Values["tv.autoSignIn"] != true || s.Values["tv.forYouAI"] != false || s.Values["tv.nextEpisodeWait"] != float64(10) {
		t.Fatalf("settings: %+v", s)
	}
	// Changed through the usual settings route; the TV's schema follows.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.nextEpisodeWait":20,"tv.forYouAI":true}}`, nil, 200, nil)
	s.Values = nil
	e.json(t, "GET", "/api/v1/tv/settings", "", nil, 200, &s)
	if s.Values["tv.nextEpisodeWait"] != float64(20) || s.Values["tv.forYouAI"] != true {
		t.Errorf("values after PATCH: %v", s.Values)
	}
	// Limits of the registry hold.
	resp, _ := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tv.nextEpisodeWait":1}}`, nil)
	if resp.StatusCode == 200 {
		t.Error("tv.nextEpisodeWait below its minimum was accepted")
	}

	var st struct {
		V         int
		Box       bool
		NextTimer *struct{ Begin, End int64 }
		Sources   []any
	}
	e.json(t, "GET", "/api/v1/tv/status", "", nil, 200, &st)
	if st.V != 1 || !st.Box || st.Sources == nil {
		t.Errorf("status: %+v", st)
	}
}

type tvSessionAnswer struct {
	V       int
	Pin     bool
	Token   string
	Profile struct {
		ID   int64
		Name string
		Role string
	}
	ExpiresIn        int64
	PinRememberHours int64
}

func TestTV_SessionSignsTheTVInAsItsProfile(t *testing.T) {
	var logs bytes.Buffer
	testLog = &logs
	t.Cleanup(func() { testLog = nil })
	e := newEnv(t)

	// One profile without a PIN and no choice: that profile.
	var s tvSessionAnswer
	e.json(t, "POST", "/api/v1/tv/session", "", nil, 200, &s)
	if s.V != 1 || s.Pin || len(s.Token) < 32 || s.ExpiresIn <= 0 || s.Profile.Role != "admin" {
		t.Fatalf("session: %+v", s)
	}
	// The token works as the profile's session on the TV's pages.
	var a tvPagesAnswer
	e.json(t, "GET", "/api/v1/tv/pages", "", both(withTV(tvHandshake), withProfile(s.Token)), 200, &a)
	if len(a.Pages) != 5 {
		t.Errorf("pages with the token: %+v", a)
	}

	// A household with PINs: no choice yet.
	admin, _, benID := e.household(t)
	resp, b := e.do(t, "POST", "/api/v1/tv/session", "", nil)
	if resp.StatusCode != 409 || !strings.Contains(string(b), "tv_profile_unset") {
		t.Fatalf("no TV profile chosen: %d %s", resp.StatusCode, b)
	}
	// Ben (no PIN) is the TV's profile: a token, with a viewer's rights.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.profile":`+itoa(benID)+`,"tv.pinRemember":6}}`, withProfile(admin), 200, nil)
	s = tvSessionAnswer{}
	e.json(t, "POST", "/api/v1/tv/session", "", nil, 200, &s)
	if s.Pin || s.Token == "" || s.Profile.ID != benID || s.Profile.Role == "admin" || s.PinRememberHours != 6 {
		t.Fatalf("Ben: %+v", s)
	}
	var who whoami
	e.json(t, "GET", "/api/v1/whoami", "", withProfile(s.Token), 200, &who)
	if who.Role == "admin" {
		t.Errorf("the TV's token must carry Ben's rights: %+v", who)
	}

	// The admin has a PIN: automatic sign-in gives a token, without it the PIN is asked.
	var me whoami
	e.json(t, "GET", "/api/v1/whoami", "", withProfile(admin), 200, &me)
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.profile":`+itoa(me.ID)+`}}`, withProfile(admin), 200, nil)
	s = tvSessionAnswer{}
	e.json(t, "POST", "/api/v1/tv/session", "", nil, 200, &s)
	if s.Pin || s.Token == "" {
		t.Fatalf("automatic sign-in: %+v", s)
	}
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.autoSignIn":false}}`, withProfile(admin), 200, nil)
	s = tvSessionAnswer{}
	e.json(t, "POST", "/api/v1/tv/session", "", nil, 200, &s)
	if !s.Pin || s.Token != "" {
		t.Fatalf("a PIN is asked: %+v", s)
	}
	resp, b = e.do(t, "POST", "/api/v1/tv/session", `{"pin":"9999"}`, nil)
	if resp.StatusCode != 403 || !strings.Contains(string(b), "pin_wrong") {
		t.Errorf("wrong PIN: %d %s", resp.StatusCode, b)
	}
	s = tvSessionAnswer{}
	e.json(t, "POST", "/api/v1/tv/session", `{"pin":"1234"}`, nil, 200, &s)
	if s.Pin || s.Token == "" || s.Profile.ID != me.ID {
		t.Errorf("right PIN: %+v", s)
	}

	// A profile that was deleted since.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.profile":9999}}`, withProfile(admin), 200, nil)
	resp, b = e.do(t, "POST", "/api/v1/tv/session", "", nil)
	if resp.StatusCode != 409 || !strings.Contains(string(b), "tv_profile_missing") {
		t.Errorf("missing profile: %d %s", resp.StatusCode, b)
	}

	// Nothing is logged with a token.
	for _, tok := range []string{s.Token, admin} {
		if tok != "" && strings.Contains(logs.String(), tok) {
			t.Errorf("a session token reached the log")
		}
	}
}

func TestTV_SessionRefusesAProxy(t *testing.T) {
	e := newEnv(t)
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host"} {
		h := h
		resp, b := e.do(t, "POST", "/api/v1/tv/session", "", func(r *http.Request) { r.Header.Set(h, "192.168.1.9") })
		if resp.StatusCode != 403 || !strings.Contains(string(b), "tv_loopback_only") {
			t.Errorf("%s: %d %s", h, resp.StatusCode, b)
		}
	}
}

// N3: the TV changes only its sofa settings, in two steps; the inbox lists a few
// events as codes, once per profile, and the web's bell is left alone.
func TestTV_PatchSettingsAndInbox(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	// Preview first: nothing is saved without confirm.
	var pv struct {
		Applied bool
		Changes []struct {
			Key      string
			From, To any
		}
	}
	e.json(t, "PATCH", "/api/v1/tv/settings", `{"values":{"tv.nextEpisodeWait":20,"tv.nextEpisode":false}}`, nil, 200, &pv)
	if pv.Applied || len(pv.Changes) != 2 || pv.Changes[1].Key != "tv.nextEpisodeWait" || pv.Changes[1].From != float64(10) || pv.Changes[1].To != float64(20) {
		t.Fatalf("preview: %+v", pv)
	}
	var s struct{ Values map[string]any }
	e.json(t, "GET", "/api/v1/tv/settings", "", nil, 200, &s)
	if s.Values["tv.nextEpisodeWait"] != float64(10) || s.Values["tv.nextEpisode"] != true {
		t.Fatalf("a preview changed something: %v", s.Values)
	}
	e.json(t, "PATCH", "/api/v1/tv/settings", `{"values":{"tv.nextEpisodeWait":20,"tv.nextEpisode":false},"confirm":true}`, nil, 200, &pv)
	e.json(t, "GET", "/api/v1/tv/settings", "", nil, 200, &s)
	if !pv.Applied || s.Values["tv.nextEpisodeWait"] != float64(20) || s.Values["tv.nextEpisode"] != false {
		t.Fatalf("confirm: %+v %v", pv, s.Values)
	}
	// Nothing to change: not applied.
	e.json(t, "PATCH", "/api/v1/tv/settings", `{"values":{"tv.nextEpisodeWait":20},"confirm":true}`, nil, 200, &pv)
	if pv.Applied || len(pv.Changes) != 0 {
		t.Errorf("no change: %+v", pv)
	}
	// Not from the sofa: who the TV is, the PIN, or any other setting; a bad value; a bad body.
	for _, body := range []string{`{"values":{"tv.profile":2},"confirm":true}`, `{"values":{"tv.autoSignIn":false},"confirm":true}`, `{"values":{"tv.pinRemember":5}}`, `{"values":{"language":"de"}}`} {
		if resp, b := e.do(t, "PATCH", "/api/v1/tv/settings", body, nil); resp.StatusCode != 403 || !strings.Contains(string(b), "tv_setting_not_allowed") {
			t.Errorf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
	if resp, _ := e.do(t, "PATCH", "/api/v1/tv/settings", `{"values":{"tv.nextEpisodeWait":1},"confirm":true}`, nil); resp.StatusCode != 400 {
		t.Errorf("below the minimum: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "PATCH", "/api/v1/tv/settings", `{}`, nil); resp.StatusCode != 400 {
		t.Errorf("empty: %d", resp.StatusCode)
	}

	// The inbox: three events the TV may show (a path in a param is dropped), one it may not.
	pub := func(key string, p map[string]any) int64 {
		n, err := e.events.Publish(ctx, key, p)
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	var inbox struct {
		V     int
		Notes []struct {
			ID   int64
			Code string
			At   int64
			P    map[string]any
		}
	}
	e.json(t, "GET", "/api/v1/tv/inbox", "", nil, 200, &inbox)
	if inbox.V != 1 || len(inbox.Notes) != 0 {
		t.Fatalf("empty inbox: %+v", inbox)
	}
	a := pub("recording.finished", map[string]any{"name": "Tatort", "service": "Das Erste HD", "path": "/media/hdd/movie/x.ts"})
	pub("service.failed", map[string]any{"name": "nginx"})
	b := pub("timer.conflict", map[string]any{"name": "Film", "begin": 1700000000})
	e.json(t, "GET", "/api/v1/tv/inbox", "", nil, 200, &inbox)
	if len(inbox.Notes) != 2 || inbox.Notes[0].ID != b || inbox.Notes[0].Code != "tv.note.timer.conflict" || inbox.Notes[1].ID != a ||
		inbox.Notes[1].P["name"] != "Tatort" || inbox.Notes[1].P["path"] != nil {
		t.Fatalf("inbox: %+v", inbox)
	}
	// Seen once: gone from the TV's list, still unread in the web's bell.
	var before, after struct{ Unread int }
	e.json(t, "GET", "/api/v1/notifications", "", nil, 200, &before)
	e.json(t, "POST", "/api/v1/tv/inbox/seen", `{"ids":[`+strconv.FormatInt(a, 10)+`]}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/tv/inbox", "", nil, 200, &inbox)
	if len(inbox.Notes) != 1 || inbox.Notes[0].ID != b {
		t.Errorf("after seen: %+v", inbox)
	}
	e.json(t, "GET", "/api/v1/notifications", "", nil, 200, &after)
	if after.Unread != before.Unread {
		t.Errorf("the web's bell changed: %d -> %d", before.Unread, after.Unread)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/tv/inbox/seen", `{"ids":[]}`, nil); resp.StatusCode != 400 {
		t.Errorf("no ids: %d", resp.StatusCode)
	}
	for _, r := range e.routes {
		if strings.Contains(r.Pattern, "/api/v1/tv/") && !strings.HasPrefix(r.Pattern, "GET ") && !strings.Contains(r.Pattern, "/tv/session") && !r.Declared {
			t.Errorf("%s must declare its right", r.Pattern)
		}
	}
}

type tvHomeAnswer struct {
	V    int
	Rows []struct {
		ID       string
		Items    []any
		Link     string
		Sentence *struct {
			Text, Title, Service string
			Start                int64
		}
	}
	Status struct {
		V       int
		Box     bool
		Sources []any
	}
}

// The start page: four rows in a fixed order, the status line's facts, and the
// evening sentence only when tv.forYouAI is on and a saved pick has a reason.
func TestTV_HomeIsOnePageOfRowsAndFacts(t *testing.T) {
	e := newEnv(t)
	var h tvHomeAnswer
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	var ids []string
	for _, r := range h.Rows {
		ids = append(ids, r.ID)
		if r.Items == nil {
			t.Errorf("row %s: items must be a list, never null", r.ID)
		}
		if r.Sentence != nil {
			t.Errorf("row %s: a sentence with tv.forYouAI off", r.ID)
		}
	}
	if h.V != 1 || strings.Join(ids, ",") != "continue,tonight,new,evening" || h.Rows[1].Link != "tonight" || h.Status.V != 1 || !h.Status.Box || h.Status.Sources == nil {
		t.Fatalf("home: %+v", h)
	}

	// Saved picks exist but the setting is off: still no sentence, and no AI call.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.openai.apiKey":"sk-test-1234"}}`, nil)
	bRef := `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet`
	e.do(t, "POST", "/api/v1/discovery/recommendations", `{"bouquet":`+strconv.Quote(bRef)+`}`, nil)
	var used struct{ UsedToday int }
	e.json(t, "GET", "/api/v1/discovery/status", "", nil, 200, &used)
	h = tvHomeAnswer{}
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	if h.Rows[3].Sentence != nil {
		t.Fatalf("sentence while tv.forYouAI is off: %+v", h.Rows[3])
	}

	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tv.forYouAI":true}}`, nil, 200, nil)
	var after struct{ UsedToday int }
	h = tvHomeAnswer{}
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	s := h.Rows[3].Sentence
	if s == nil || s.Text == "" || s.Title == "" || s.Start == 0 {
		t.Fatalf("evening sentence with tv.forYouAI on: %+v", h.Rows[3])
	}
	for _, r := range h.Rows[:3] {
		if r.Sentence != nil {
			t.Errorf("row %s carries a sentence", r.ID)
		}
	}
	e.json(t, "GET", "/api/v1/discovery/status", "", nil, 200, &after)
	if after.UsedToday != used.UsedToday {
		t.Errorf("the start page spent AI tokens: %d -> %d", used.UsedToday, after.UsedToday)
	}
}

type tvTonightItem struct {
	Ref, Title, Service, Kind, Series string
	Start, End                        int64
	Planned                           bool
}

// *Heute Abend*: the evening of the first bouquet, planned broadcasts and
// followed series marked, prime time besides, in time order and bounded; the
// start page's row carries the first few.
func TestTV_TonightFromTheGuide(t *testing.T) {
	e := newEnv(t)
	var a struct {
		V        int
		From, To int64
		Box      bool
		Items    []tvTonightItem
	}
	e.json(t, "GET", "/api/v1/tv/tonight", "", nil, 200, &a)
	if a.V != 1 || !a.Box || a.To <= a.From || len(a.Items) == 0 || len(a.Items) > 40 {
		t.Fatalf("tonight: %+v", a)
	}
	planned, prime := 0, 0
	for i, b := range a.Items {
		if b.Title == "" || b.Service == "" || b.End <= b.Start || b.End <= a.From {
			t.Errorf("item %d: %+v", i, b)
		}
		if i > 0 && b.Start < a.Items[i-1].Start {
			t.Errorf("not in time order at %d", i)
		}
		if b.Planned != (b.Kind == "planned") {
			t.Errorf("item %d: planned=%v kind=%s", i, b.Planned, b.Kind)
		}
		switch b.Kind {
		case "planned":
			planned++
		case "prime":
			prime++
		case "followed":
			if b.Series == "" {
				t.Errorf("followed without a series: %+v", b)
			}
		default:
			t.Errorf("kind %q", b.Kind)
		}
	}
	if planned == 0 || prime == 0 {
		t.Errorf("planned %d, prime %d: %+v", planned, prime, a.Items)
	}

	var h struct {
		Rows []struct {
			ID         string
			Broadcasts []tvTonightItem
		}
	}
	e.json(t, "GET", "/api/v1/tv/home", "", nil, 200, &h)
	if r := h.Rows[1]; r.ID != "tonight" || len(r.Broadcasts) == 0 || len(r.Broadcasts) > 5 {
		t.Errorf("home tonight row: %+v", r)
	}
	for i, r := range h.Rows {
		if i != 1 && r.Broadcasts != nil {
			t.Errorf("row %s carries broadcasts", r.ID)
		}
	}
}

type tvHookOut struct {
	V        int
	Kind     string
	Title    string
	Seen     bool
	Recorded int
	Planned  bool
	Repeats  []struct {
		Ref, Service string
		Start, End   int64
	}
	Codes []string
	Box   bool
}

// The hook of the EPG and recording-list menus: a planned broadcast says
// planned, a recording is named by the box, a bad request gets a plain code,
// and a repeat is never the broadcast itself.
func TestTV_HookAnswersForBroadcastAndRecording(t *testing.T) {
	e := newEnv(t)
	var a struct{ Items []tvTonightItem }
	e.json(t, "GET", "/api/v1/tv/tonight", "", nil, 200, &a)
	var planned *tvTonightItem
	for i := range a.Items {
		if a.Items[i].Planned {
			planned = &a.Items[i]
			break
		}
	}
	if planned == nil {
		t.Fatalf("the mock evening has no planned broadcast: %+v", a.Items)
	}
	q := url.Values{"ref": {planned.Ref}, "begin": {strconv.FormatInt(planned.Start, 10)}, "title": {planned.Title}}
	var h tvHookOut
	e.json(t, "GET", "/api/v1/tv/hook?"+q.Encode(), "", nil, 200, &h)
	if h.V != 1 || h.Kind != "broadcast" || h.Title != planned.Title || !h.Planned || !h.Box || h.Repeats == nil || h.Codes == nil {
		t.Fatalf("broadcast: %+v", h)
	}
	if len(h.Codes) == 0 || h.Codes[0] != "planned" && h.Codes[0] != "seen" && h.Codes[0] != "recorded" {
		t.Errorf("codes: %v", h.Codes)
	}
	for _, r := range h.Repeats {
		if r.Ref == planned.Ref && r.Start == planned.Start {
			t.Errorf("the broadcast is its own repeat: %+v", r)
		}
	}

	rec := `1:0:0:0:0:0:0:0:0:0:/media/hdd/movie/20260608 2048 - RTL Television - Inselherz International.ts`
	var r tvHookOut
	e.json(t, "GET", "/api/v1/tv/hook?"+url.Values{"ref": {rec}}.Encode(), "", nil, 200, &r)
	if r.Kind != "recording" || r.Title != "Inselherz International" || r.Planned || r.Recorded != 0 {
		t.Errorf("recording: %+v", r)
	}

	for _, bad := range []string{"", "ref=" + url.QueryEscape(planned.Ref), "ref=" + url.QueryEscape(planned.Ref) + "&begin=1", "ref=" + url.QueryEscape(planned.Ref) + "&begin=x&title=a"} {
		var er struct{ Error struct{ Code string } }
		e.json(t, "GET", "/api/v1/tv/hook?"+bad, "", nil, 400, &er)
		if er.Error.Code != "tv_hook_ref" && er.Error.Code != "tv_hook_title" {
			t.Errorf("%q: code %q", bad, er.Error.Code)
		}
	}
}
