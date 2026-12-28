package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type reqListAnswer struct {
	Configured bool         `json:"configured"`
	Available  bool         `json:"available"`
	Stale      bool         `json:"stale"`
	Page       int          `json:"page"`
	TotalPages int          `json:"totalPages"`
	Total      int          `json:"total"`
	Items      []RequestRow `json:"items"`
}

type notePub struct{ got []string }

func (p *notePub) Publish(_ context.Context, key string, params any) (store.Notification, error) {
	b, _ := json.Marshal(params)
	p.got = append(p.got, key+" "+string(b))
	return store.Notification{}, nil
}

// reqEnv is a library hub with a request manager mock that is set up.
func reqEnv(t *testing.T, configured bool) (*libEnv, *smock.Client) {
	t.Helper()
	ctx := context.Background()
	e := newLibEnv(t, nil)
	user, err := e.st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	for _, s := range (connector.Jellyseerr{}).Settings() {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, e.st, reg)
	if err != nil {
		t.Fatal(err)
	}
	e.hub.Settings, e.hub.SettingsUser = svc, user
	e.hub.Store = e.st
	e.hub.Plans = plan.NewService(e.st, time.Now)
	sm := smock.New()
	e.hub.Seerr = sm
	if configured {
		for k, v := range map[string]string{connector.KeyJellyseerrURL: "http://seerr.lan:5055", connector.KeyJellyseerrAPIKey: "key"} {
			b, _ := json.Marshal(v)
			if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return e, sm
}

func TestRequestState(t *testing.T) {
	for _, c := range []struct {
		r    jellyseerr.Request
		want string
	}{
		{jellyseerr.Request{Status: jellyseerr.ReqWaiting, Media: jellyseerr.Pending}, ReqStateWaiting},
		{jellyseerr.Request{Status: jellyseerr.ReqDeclined}, ReqStateDeclined},
		{jellyseerr.Request{Status: jellyseerr.ReqFailed}, ReqStateFailed},
		{jellyseerr.Request{Status: jellyseerr.ReqApproved, Media: jellyseerr.Processing}, ReqStateProcessing},
		{jellyseerr.Request{Status: jellyseerr.ReqApproved, Media: jellyseerr.Pending}, ReqStateProcessing},
		{jellyseerr.Request{Status: jellyseerr.ReqApproved, Media: jellyseerr.Partial}, ReqStatePartial},
		{jellyseerr.Request{Status: jellyseerr.ReqApproved, Media: jellyseerr.Available}, ReqStateAvailable},
		{jellyseerr.Request{Status: jellyseerr.ReqApproved, Media: jellyseerr.None}, ReqStateApproved},
	} {
		if got := requestState(c.r); got != c.want {
			t.Errorf("%+v: %s, want %s", c.r, got, c.want)
		}
	}
}

// The list: hidden without a manager; one row per request with its state and
// a name; the filter keeps what DreamHub asked for; the last answer is kept
// when the manager is down; titles are looked up with a cap.
func TestRequestList(t *testing.T) {
	ctx := context.Background()
	e, sm := reqEnv(t, false)
	var a reqListAnswer
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if a.Configured || len(a.Items) != 0 {
		t.Fatalf("not set up: %+v", a)
	}

	e, sm = reqEnv(t, true)
	sm.List = []jellyseerr.Request{
		{ID: 3, Kind: "film", TMDB: 603, Status: jellyseerr.ReqApproved, Media: jellyseerr.Available, At: 300},
		{ID: 2, Kind: "series", TMDB: 1399, Status: jellyseerr.ReqDeclined, Reason: "no", At: 200},
		{ID: 1, Kind: "film", TMDB: 11, Status: jellyseerr.ReqWaiting, Media: jellyseerr.Pending, At: 100},
	}
	sm.Titles = map[string]jellyseerr.TitleInfo{
		"film:603":    {Title: "The Matrix", Year: 1999, Poster: "/m.jpg"},
		"series:1399": {Title: "Game of Thrones", Year: 2011, Poster: "../evil"},
	}
	if err := e.st.RequestLogAdd(ctx, "film", 11, 1, 50); err != nil {
		t.Fatal(err)
	}
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if !a.Configured || !a.Available || a.Stale || len(a.Items) != 3 || a.Total != 3 {
		t.Fatalf("answer: %+v", a)
	}
	m, g, w := a.Items[0], a.Items[1], a.Items[2]
	if m.Title != "The Matrix" || m.State != ReqStateAvailable || m.Poster != "/m.jpg" || m.Key == "" || m.Via {
		t.Errorf("film: %+v", m)
	}
	if g.State != ReqStateDeclined || g.Reason != "no" || g.Poster != "" {
		t.Errorf("declined (an odd picture path is dropped): %+v", g)
	}
	if w.Title != "" || w.State != ReqStateWaiting || !w.Via {
		t.Errorf("unknown title, asked through DreamHub: %+v", w)
	}

	e.get(t, "/api/v1/library/requests/list?filter=dreamhub", 200, &a)
	if len(a.Items) != 1 || a.Items[0].TMDB != 11 || a.Total != 1 {
		t.Fatalf("filter: %+v", a)
	}

	// Down: the last list, marked stale, no new lookups.
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	e.hub.reqMu.Lock()
	e.hub.reqListCache.at = e.hub.reqListCache.at.Add(-2 * requestListTTL)
	e.hub.reqMu.Unlock()
	sm.Down = true
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if a.Available || !a.Stale || len(a.Items) != 3 {
		t.Fatalf("down: %+v", a)
	}
	// Down and nothing kept: nothing, not an error.
	e2, sm2 := reqEnv(t, true)
	sm2.Down = true
	e2.get(t, "/api/v1/library/requests/list", 200, &a)
	if !a.Configured || a.Available || len(a.Items) != 0 {
		t.Fatalf("down, nothing kept: %+v", a)
	}
}

func TestRequestListLookupCapAndPaging(t *testing.T) {
	e, sm := reqEnv(t, true)
	sm.Titles = map[string]jellyseerr.TitleInfo{}
	for i := 1; i <= 30; i++ {
		id := int64(1000 + i)
		sm.List = append(sm.List, jellyseerr.Request{ID: int64(i), Kind: "film", TMDB: id, Status: jellyseerr.ReqApproved, Media: jellyseerr.Processing, At: int64(100 - i)})
		sm.Titles[fmt.Sprintf("film:%d", id)] = jellyseerr.TitleInfo{Title: fmt.Sprintf("Film %d", i)}
	}
	var a reqListAnswer
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if len(a.Items) != requestPage || a.TotalPages != 2 || a.Total != 30 {
		t.Fatalf("page 1: %d rows, %d pages, %d total", len(a.Items), a.TotalPages, a.Total)
	}
	if sm.TitleCalls != requestTitleCap {
		t.Fatalf("lookups per answer are capped: %d", sm.TitleCalls)
	}
	named := 0
	for _, r := range a.Items {
		if r.Title != "" {
			named++
		}
	}
	if named != requestTitleCap {
		t.Fatalf("named rows: %d", named)
	}
	// The next read names the next few; what is known is not asked again.
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if sm.TitleCalls != 20 {
		t.Fatalf("second read lookups: %d", sm.TitleCalls)
	}
	e.get(t, "/api/v1/library/requests/list?page=2", 200, &a)
	if a.Page != 2 || len(a.Items) != 10 {
		t.Fatalf("page 2: %+v", a.Page)
	}
	e.get(t, "/api/v1/library/requests/list?page=99", 200, &a)
	if a.Page != 2 {
		t.Fatalf("a page past the end is the last: %d", a.Page)
	}
}

// The watch: the first read records and sends nothing; later it gives one
// note per request that arrived or was declined, once; a title without a name
// waits for the next read.
func TestRequestWatch(t *testing.T) {
	ctx := context.Background()
	e, sm := reqEnv(t, true)
	sm.Titles = map[string]jellyseerr.TitleInfo{"film:603": {Title: "The Matrix"}, "series:1399": {Title: "Game of Thrones"}}
	sm.List = []jellyseerr.Request{
		{ID: 1, Kind: "film", TMDB: 603, Status: jellyseerr.ReqApproved, Media: jellyseerr.Processing},
		{ID: 2, Kind: "series", TMDB: 1399, Status: jellyseerr.ReqApproved, Media: jellyseerr.Available}, // already there at the first read
	}
	pub := &notePub{}
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 0 {
		t.Fatalf("the first read sends nothing: %v", pub.got)
	}
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 0 {
		t.Fatalf("nothing changed: %v", pub.got)
	}
	sm.List[0].Media = jellyseerr.Available
	sm.List = append(sm.List, jellyseerr.Request{ID: 3, Kind: "film", TMDB: 77, Status: jellyseerr.ReqDeclined})
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 1 || pub.got[0] != `library.requestAvailable {"kind":"film","title":"The Matrix","tmdb":603}` {
		t.Fatalf("arrived: %v", pub.got)
	}
	// Request 3 has no name yet: no note, and it is tried again.
	sm.Titles["film:77"] = jellyseerr.TitleInfo{Title: "Declined One"}
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 2 || pub.got[1] != `library.requestDeclined {"kind":"film","title":"Declined One","tmdb":77}` {
		t.Fatalf("declined: %v", pub.got)
	}
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 2 {
		t.Fatalf("one note each: %v", pub.got)
	}
	// Down: nothing, and the record stays.
	sm.Down = true
	e.hub.requestWatchStep(ctx, pub, nil)
	if len(pub.got) != 2 {
		t.Fatalf("down: %v", pub.got)
	}
}

// A request made in DreamHub is noted (X-D6) and the cached list is dropped.
func TestRequestLogged(t *testing.T) {
	ctx := context.Background()
	e, sm := reqEnv(t, true)
	user, _ := e.st.EnsureDefaultUser(ctx)
	p, err := e.hub.buildRequest(ctx, user, libRequestBody{Kind: "film", TMDB: 603, Title: "The Matrix"})
	if err != nil {
		t.Fatal(err)
	}
	e.hub.reqMu.Lock()
	e.hub.reqListCache = reqListCached{rows: []jellyseerr.Request{}, at: time.Now()}
	e.hub.reqMu.Unlock()
	if _, err := e.hub.Plans.Apply(ctx, user, p.ID); err != nil {
		t.Fatal(err)
	}
	keys, err := e.st.RequestLogKeys(ctx)
	if err != nil || !keys["film:603"] || len(sm.Requests) != 1 {
		t.Fatalf("log: %v %v", keys, err)
	}
	if e.hub.reqListCache.rows != nil {
		t.Fatal("the cached list was kept")
	}
}

// An arrived request links to the library entry that has the title.
func TestRequestListLinksToTheLibrary(t *testing.T) {
	e, sm := reqEnv(t, true)
	sm.Titles = map[string]jellyseerr.TitleInfo{"film:603": {Title: "The Matrix", Year: 1999}, "film:604": {Title: "Other", Year: 2000}}
	sm.List = []jellyseerr.Request{
		{ID: 1, Kind: "film", TMDB: 603, Status: jellyseerr.ReqApproved, Media: jellyseerr.Available},
		{ID: 2, Kind: "film", TMDB: 604, Status: jellyseerr.ReqApproved, Media: jellyseerr.Processing},
	}
	key := watchKey("film", "The Matrix", 1999, []string{"tmdb:603"})
	if _, err := e.st.DB().Exec(`INSERT INTO library_item (instance_id, item_id, section_id, kind, title, norm_title, sort_title, year, ids, title_key)
		VALUES ('srv-1', 'm1', 's', 'film', 'The Matrix', 'the matrix', 'matrix', 1999, 'tmdb:603', ?)`, key); err != nil {
		t.Fatal(err)
	}
	var a reqListAnswer
	e.get(t, "/api/v1/library/requests/list", 200, &a)
	if a.Items[0].InLib == nil || a.Items[0].InLib.Instance != "srv-1" || a.Items[0].InLib.Ref != "m1" {
		t.Fatalf("an arrived title leads to its entry: %+v", a.Items[0])
	}
	if a.Items[1].InLib != nil {
		t.Fatalf("a title still on its way has no link: %+v", a.Items[1])
	}
}
