package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	smock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// RC100 step 6: a missing season is asked for from the series detail: the
// state of each season, a preview for that one season, nothing asked before
// the apply, a season that is there or requested refused.
func TestLibraryTVRequestAMissingSeason(t *testing.T) {
	ctx := context.Background()
	tc := libCases()[0]
	e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
	e.hub.Now = func() time.Time { return time.Now() }
	e.hub.Refresh(ctx)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	user, _ := e.st.EnsureDefaultUser(ctx)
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
	sm := smock.New()
	e.hub.Seerr = sm
	call := func(h http.HandlerFunc, method, path, body, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
		if key != "" {
			r.SetPathValue("key", key)
		}
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	var rows struct {
		Items []struct {
			K string `json:"k"`
			T string `json:"t"`
		} `json:"items"`
	}
	e.get(t, "/api/v1/library/tv/rows/series", 200, &rows)
	key := ""
	for _, it := range rows.Items {
		if it.T == tc.series {
			key = it.K
		}
	}
	if key == "" {
		t.Fatalf("no series %q in %+v", tc.series, rows)
	}
	inst, ref, _ := splitKey(key)
	if _, err := e.st.DB().ExecContext(ctx, `UPDATE library_item SET ids='tmdb:1399' WHERE instance_id=? AND item_id=?`, inst, ref); err != nil {
		t.Fatal(err)
	}
	type state struct {
		Can bool `json:"can"`
		Se  []struct {
			N int    `json:"n"`
			S string `json:"s"`
		} `json:"se"`
	}
	get := func() state {
		var s state
		rec := call(e.hub.tvRequestState, "GET", "/x", "", key)
		if rec.Code != 200 {
			t.Fatalf("state: %d %s", rec.Code, rec.Body)
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}

	// Not set up: nothing to offer.
	if s := get(); s.Can || len(s.Se) != 0 {
		t.Fatalf("not set up: %+v", s)
	}
	set := func(k, v string) {
		b, _ := json.Marshal(v)
		if err := svc.Update(ctx, user, map[string]json.RawMessage{k: b}); err != nil {
			t.Fatal(err)
		}
	}
	set(connector.KeyJellyseerrURL, "http://seerr.lan:5055")
	set(connector.KeyJellyseerrAPIKey, "key")
	sm.Set("series", 1399, jellyseerr.Partial)
	sm.SeasonStates = map[int]jellyseerr.State{1: jellyseerr.Available, 2: jellyseerr.Pending}
	s := get()
	if !s.Can || len(s.Se) != 3 || s.Se[0].S != "available" || s.Se[1].S != "pending" || s.Se[2].S != "none" {
		t.Fatalf("states: %+v", s)
	}

	// A season that is there or requested is refused; the free one is previewed, not asked.
	for _, n := range []string{"1", "2"} {
		if rec := call(e.hub.tvRequestPlan, "POST", "/x", `{"key":"`+key+`","season":`+n+`}`, ""); rec.Code != 409 {
			t.Fatalf("season %s: %d %s", n, rec.Code, rec.Body)
		}
	}
	if rec := call(e.hub.tvRequestPlan, "POST", "/x", `{"key":"`+key+`","season":0}`, ""); rec.Code != 400 {
		t.Fatalf("season 0: %d", rec.Code)
	}
	if rec := call(e.hub.tvRequestPlan, "POST", "/x", `{"key":"`+key+`","season":9}`, ""); rec.Code != 400 {
		t.Fatalf("unknown season: %d", rec.Code)
	}
	rec := call(e.hub.tvRequestPlan, "POST", "/x", `{"key":"`+key+`","season":3}`, "")
	if rec.Code != 200 {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token string   `json:"token"`
		Lines []string `json:"lines"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Token == "" || len(out.Lines) == 0 || len(sm.Requests) != 0 {
		t.Fatalf("preview: %+v asked=%v", out, sm.Requests)
	}
	if _, err := e.hub.Plans.Apply(ctx, user, out.Token); err != nil {
		t.Fatal(err)
	}
	if len(sm.SeasonsAsked) != 1 || sm.SeasonsAsked[0] != 3 {
		t.Fatalf("asked for: %v", sm.SeasonsAsked)
	}
	if s := get(); s.Se[2].S != "pending" {
		t.Fatalf("after: %+v", s)
	}

	// A manager that does not answer: nothing to offer, no error.
	sm.Down = true
	if s := get(); s.Can {
		t.Fatalf("down: %+v", s)
	}
}
