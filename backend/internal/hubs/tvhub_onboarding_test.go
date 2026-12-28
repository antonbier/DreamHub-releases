package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/tvpair"
)

type onbFixture struct {
	th    *TVHub
	st    *store.Store
	svc   *settings.Service
	admin store.User
	now   time.Time
	// attempt is the one of the latest code the fixture asked for.
	attempt string
}

func newOnbFixture(t *testing.T) *onbFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	if err := reg.Register(tv.SettingsSection()); err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	f := &onbFixture{st: st, svc: svc, admin: user, now: time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)}
	nowf := func() time.Time { return f.now }
	f.th = &TVHub{Settings: svc, SettingsUser: user, Profiles: profile.NewService(st, nowf), Store: st,
		Plans: plan.NewService(st, nowf), Pair: tvpair.New(nowf), Now: nowf}
	return f
}

func (f *onbFixture) call(h http.HandlerFunc, method, path, body, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = remote
	if rest, ok := strings.CutPrefix(path, "/api/v1/tv/pair/"); ok {
		r.SetPathValue("id", strings.SplitN(rest, "/", 2)[0])
	}
	r = r.WithContext(httpx.WithUser(r.Context(), f.admin))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (f *onbFixture) set(t *testing.T, k string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := f.svc.Update(context.Background(), f.admin, map[string]json.RawMessage{k: b}); err != nil {
		t.Fatal(err)
	}
}

func (f *onbFixture) value(t *testing.T, k string) settings.Values {
	t.Helper()
	v, err := f.svc.Values(context.Background(), f.admin)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const lo = "127.0.0.1:5000"

func TestTVOnboarding_FreshIsDueAndOldIsNot(t *testing.T) {
	f := newOnbFixture(t)
	var a tv.OnboardingAnswer
	w := f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding", "", lo)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || !a.Due || a.Onboarded {
		t.Fatalf("fresh: %d %s", w.Code, w.Body.String())
	}
	ids := ""
	for _, s := range a.Steps {
		ids += s.ID + ","
	}
	if ids != "welcome,profile,preset,summary,phone," { // P2: the phone is paired after the summary is applied
		t.Errorf("steps %s", ids)
	}
	for _, s := range a.Steps { // only blocks the plugin has
		if s.Block != "settings" && s.Block != "dialog" && s.Block != "tiles" {
			t.Errorf("step %s uses block %s", s.ID, s.Block)
		}
	}
	f.set(t, tv.KeyOnboarded, true)
	f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding", "", lo).Body.Reset()
	w = f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding", "", lo)
	a = tv.OnboardingAnswer{}
	_ = json.Unmarshal(w.Body.Bytes(), &a)
	if a.Due || !a.Onboarded {
		t.Errorf("onboarded must not be due: %+v", a)
	}
	w = f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding?reopen=1", "", lo)
	_ = json.Unmarshal(w.Body.Bytes(), &a)
	if !a.Due {
		t.Errorf("reopen must be due")
	}
}

func TestTVOnboarding_LaterAndNever(t *testing.T) {
	f := newOnbFixture(t)
	due := func() bool {
		var a tv.OnboardingAnswer
		_ = json.Unmarshal(f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding", "", lo).Body.Bytes(), &a)
		return a.Due
	}
	if w := f.call(f.th.onboardingDismiss, "POST", "/x", `{"mode":"sometime"}`, lo); w.Code != 400 {
		t.Fatalf("bad mode: %d", w.Code)
	}
	if w := f.call(f.th.onboardingDismiss, "POST", "/x", `{"mode":"later"}`, lo); w.Code != 200 {
		t.Fatalf("later: %d", w.Code)
	}
	if due() || f.value(t, "").Bool(tv.KeyOnboarded) {
		t.Fatal("after *later* the wizard waits and the TV is not onboarded")
	}
	f.now = f.now.Add((tv.LaterHours + 1) * time.Hour)
	if !due() {
		t.Fatal("a day later it is due again")
	}
	f.call(f.th.onboardingDismiss, "POST", "/x", `{"mode":"never"}`, lo)
	f.now = f.now.Add(1000 * time.Hour)
	if due() || !f.value(t, "").Bool(tv.KeyOnboarded) {
		t.Fatal("*never* is for good")
	}
}

func planOf(t *testing.T, w *httptest.ResponseRecorder) plan.Plan {
	t.Helper()
	var a struct{ Plan *plan.Plan }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Plan == nil {
		t.Fatalf("no plan: %d %s", w.Code, w.Body.String())
	}
	return *a.Plan
}

func TestTVOnboarding_NothingIsWrittenBeforeApply(t *testing.T) {
	f := newOnbFixture(t)
	pl := planOf(t, f.call(f.th.onboardingPlan, "POST", "/x", `{"largeText":true,"preset":"series"}`, lo))
	v := f.value(t, "")
	if v.Bool(tv.KeyLargeText) || v.Bool(tv.KeyOnboarded) || v.String(tv.KeyMediathekHidden) != "" || v.String(tv.KeyHomeTiles) != "" {
		t.Fatal("the plan changed a setting")
	}
	keys := ""
	for _, c := range pl.Changes {
		keys += c.After.(map[string]any)["key"].(string) + " "
	}
	for _, k := range []string{tv.KeyLargeText, tv.KeyHomeTiles, tv.KeyMediathekHidden, tv.KeyOnboarded} {
		if !strings.Contains(keys, k) {
			t.Errorf("the preview misses %s: %s", k, keys)
		}
	}
	if _, err := f.th.Plans.Apply(context.Background(), f.admin, pl.ID); err != nil {
		t.Fatal(err)
	}
	v = f.value(t, "")
	if !v.Bool(tv.KeyLargeText) || !v.Bool(tv.KeyOnboarded) || v.String(tv.KeyMediathekHidden) != "films" || !strings.HasPrefix(v.String(tv.KeyHomeTiles), "mediathek:series,") {
		t.Fatalf("applied values: %v", v)
	}
	if _, err := f.th.Plans.Apply(context.Background(), f.admin, pl.ID); err == nil {
		t.Fatal("a plan is single use")
	}
}

func TestTVOnboarding_StalePlanIsRefused(t *testing.T) {
	f := newOnbFixture(t)
	pl := planOf(t, f.call(f.th.onboardingPlan, "POST", "/x", `{"largeText":true}`, lo))
	f.set(t, tv.KeyLargeText, true) // changed meanwhile (in the web)
	if _, err := f.th.Plans.Apply(context.Background(), f.admin, pl.ID); err != plan.ErrStale {
		t.Fatalf("want stale, got %v", err)
	}
}

func TestTVOnboarding_BadInput(t *testing.T) {
	f := newOnbFixture(t)
	for _, body := range []string{`{"preset":"nope"}`, `{"profile":-1}`, `{"profile":999}`, `not json`} {
		if w := f.call(f.th.onboardingPlan, "POST", "/x", body, lo); w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
}

func TestTVOnboarding_ProfileWithAPinNeedsThePin(t *testing.T) {
	f := newOnbFixture(t)
	ctx := context.Background()
	name, pin, role := "Papa", "4711", store.Role("user")
	ps := profile.NewService(f.st, nil)
	adminPin := "1234"
	if _, err := ps.Update(ctx, f.admin, f.admin.ID, profile.Input{Pin: &adminPin}); err != nil {
		t.Fatal(err)
	}
	p, err := ps.Create(ctx, f.admin, profile.Input{Name: &name, Pin: &pin, Role: &role})
	if err != nil {
		t.Fatal(err)
	}
	body := func(pin string) string {
		b, _ := json.Marshal(map[string]any{"profile": p.ID, "pin": pin})
		return string(b)
	}
	if w := f.call(f.th.onboardingPlan, "POST", "/x", body(""), lo); w.Code != 403 || !strings.Contains(w.Body.String(), "pin_required") {
		t.Fatalf("no pin: %d %s", w.Code, w.Body.String())
	}
	if w := f.call(f.th.onboardingPlan, "POST", "/x", body("0000"), lo); w.Code != 403 || !strings.Contains(w.Body.String(), "pin_wrong") {
		t.Fatalf("wrong pin: %d %s", w.Code, w.Body.String())
	}
	pl := planOf(t, f.call(f.th.onboardingPlan, "POST", "/x", body("4711"), lo))
	if f.value(t, "").Int(tv.KeyProfile) != 0 {
		t.Fatal("written before apply")
	}
	if _, err := f.th.Plans.Apply(ctx, f.admin, pl.ID); err != nil {
		t.Fatal(err)
	}
	if f.value(t, "").Int(tv.KeyProfile) != p.ID {
		t.Fatal("profile not applied")
	}
}

func TestTVOnboarding_NoChangeNoPlan(t *testing.T) {
	f := newOnbFixture(t)
	f.set(t, tv.KeyOnboarded, true)
	w := f.call(f.th.onboardingPlan, "POST", "/x", `{"largeText":false}`, lo)
	var a struct{ Plan *plan.Plan }
	_ = json.Unmarshal(w.Body.Bytes(), &a)
	if w.Code != 200 || a.Plan != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// --- pairing -----------------------------------------------------------

func (f *onbFixture) newCode(t *testing.T) (display, attempt string) {
	t.Helper()
	w := f.call(f.th.pairNew, "POST", "/api/v1/tv/pair", "", lo)
	var a struct {
		Code, Attempt, Path string
		ExpiresIn           int64
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.ExpiresIn <= 0 {
		t.Fatalf("code: %d %s", w.Code, w.Body.String())
	}
	if a.Path != "" || a.Attempt == "" {
		t.Fatalf("the answer carries the attempt and no path with the code: %s", w.Body.String())
	}
	f.attempt = a.Attempt
	return a.Code, a.Attempt
}

func TestTVPair_FullRoundTrip(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	claim := f.call(f.th.PairClaim, "POST", "/api/v1/tv/pair/claim", `{"code":"`+strings.ToLower(code)+`","name":"Pixel"}`, "192.168.1.30:4000")
	var c struct{ ID, Secret string }
	if claim.Code != 200 || json.Unmarshal(claim.Body.Bytes(), &c) != nil || c.ID == "" {
		t.Fatalf("claim: %d %s", claim.Code, claim.Body.String())
	}
	poll := func() map[string]any {
		w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000")
		if w.Code != 200 {
			t.Fatalf("poll: %d %s", w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if m := poll(); m["state"] != "pending" || m["token"] != nil {
		t.Fatalf("before the TV answered: %v", m)
	}
	var waiting struct{ Requests []struct{ ID, Name string } }
	_ = json.Unmarshal(f.call(f.th.pairWaiting, "GET", "/api/v1/tv/pair/waiting?attempt="+f.attempt, "", lo).Body.Bytes(), &waiting)
	if len(waiting.Requests) != 1 || waiting.Requests[0].ID != c.ID || waiting.Requests[0].Name != "Pixel" {
		t.Fatalf("waiting: %+v", waiting)
	}
	if w := f.call(f.th.pairConfirm, "POST", "/api/v1/tv/pair/"+c.ID+"/confirm", `{"attempt":"`+f.attempt+`"}`, lo); w.Code != 200 {
		t.Fatalf("confirm: %d %s", w.Code, w.Body.String())
	}
	m := poll()
	tok, _ := m["token"].(string)
	if m["state"] != "confirmed" || tok == "" {
		t.Fatalf("after the confirmation: %v", m)
	}
	if w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000"); w.Code != 404 {
		t.Errorf("one session per confirmation, second poll: %d", w.Code)
	}
}

func TestTVPair_NoSessionWithoutTheTV(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	claim := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000")
	var c struct{ ID, Secret string }
	_ = json.Unmarshal(claim.Body.Bytes(), &c)
	w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000")
	if strings.Contains(w.Body.String(), "token") {
		t.Fatal("a session without the TV's yes")
	}
	// a wrong secret is not told apart from an unknown request
	if w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"x"}`, "192.168.1.30:4000"); w.Code != 404 {
		t.Errorf("wrong secret: %d", w.Code)
	}
	f.call(f.th.pairDeny, "POST", "/api/v1/tv/pair/"+c.ID+"/deny", `{"attempt":"`+f.attempt+`"}`, lo)
	w = f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000")
	if !strings.Contains(w.Body.String(), `"denied"`) || strings.Contains(w.Body.String(), "token") {
		t.Fatalf("denied: %s", w.Body.String())
	}
	f.now = f.now.Add(time.Hour)
	if w := f.call(f.th.pairConfirm, "POST", "/api/v1/tv/pair/"+c.ID+"/confirm", `{"attempt":"`+f.attempt+`"}`, lo); w.Code != 404 && w.Code != 409 {
		t.Errorf("late confirm: %d", w.Code)
	}
}

func TestTVPair_WrongReusedAndExpiredCodes(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"AAAA-AAAA"}`, "192.168.1.30:4000"); w.Code != 403 || strings.Contains(w.Body.String(), code) {
		t.Fatalf("wrong: %d %s", w.Code, w.Body.String())
	}
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != 200 {
		t.Fatalf("right: %d", w.Code)
	}
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != 403 {
		t.Fatalf("reuse: %d", w.Code)
	}
	code, _ = f.newCode(t)
	f.now = f.now.Add(tvpair.CodeTTL)
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != 403 {
		t.Fatalf("expired: %d", w.Code)
	}
}

func TestTVPair_GuessingLocksTheClaim(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	last := 0
	for i := 0; i < tvpair.MaxWrongCodes; i++ {
		last = f.call(f.th.PairClaim, "POST", "/x", `{"code":"AAAA-AAAA"}`, "192.168.1.30:4000").Code
	}
	if last != 429 {
		t.Fatalf("lock: %d", last)
	}
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != 429 {
		t.Fatalf("the right code while locked: %d", w.Code)
	}
}

func TestTVPair_TVRoutesAreLoopbackOnly(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	for name, h := range map[string]http.HandlerFunc{"new": f.th.pairNew, "waiting": f.th.pairWaiting, "confirm": f.th.pairConfirm, "deny": f.th.pairDeny} {
		for _, remote := range []string{"192.168.1.30:4000", "10.0.0.2:1"} {
			if w := f.call(h, "POST", "/api/v1/tv/pair/abc/confirm", "", remote); w.Code != http.StatusForbidden {
				t.Errorf("%s from %s: %d", name, remote, w.Code)
			}
		}
	}
	// a request through a reverse proxy on the box is not the box's own plugin
	r := httptest.NewRequest("POST", "/api/v1/tv/pair", nil)
	r.RemoteAddr = lo
	r.Header.Set("X-Forwarded-For", "192.168.1.30")
	w := httptest.NewRecorder()
	f.th.pairNew(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("through a proxy: %d", w.Code)
	}
	_ = code
}

func TestTVPair_CodeIsNeverLogged(t *testing.T) {
	f := newOnbFixture(t)
	var sb strings.Builder
	f.th.Logger = nil
	code, _ := f.newCode(t)
	f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000")
	changes, _ := f.st.Changes(context.Background(), 50)
	for _, c := range changes {
		if strings.Contains(c.Summary, strings.ReplaceAll(code, "-", "")) || strings.Contains(string(c.Detail), strings.ReplaceAll(code, "-", "")) {
			t.Fatal("the code is in the change log")
		}
	}
	_ = sb
}

// M-03: two phones polling at once with the same confirmed request get one session, not two.
func TestTVPair_ConfirmationGivesOneSessionUnderRace(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	claim := f.call(f.th.PairClaim, "POST", "/api/v1/tv/pair/claim", `{"code":"`+code+`","name":"Pixel"}`, "192.168.1.30:4000")
	var c struct{ ID, Secret string }
	_ = json.Unmarshal(claim.Body.Bytes(), &c)
	if w := f.call(f.th.pairConfirm, "POST", "/api/v1/tv/pair/"+c.ID+"/confirm", `{"attempt":"`+f.attempt+`"}`, lo); w.Code != 200 {
		t.Fatalf("confirm: %d", w.Code)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	tokens := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000")
			var m map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &m)
			if tok, _ := m["token"].(string); tok != "" {
				mu.Lock()
				tokens++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if tokens != 1 {
		t.Fatalf("%d sessions for one confirmation", tokens)
	}
}

// --- review findings R1 -------------------------------------------------

func (f *onbFixture) claim(t *testing.T, code, remote string) (id, secret string) {
	t.Helper()
	w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`","name":"Pixel"}`, remote)
	var c struct{ ID, Secret string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
		t.Fatalf("claim: %d %s", w.Code, w.Body.String())
	}
	return c.ID, c.Secret
}

func (f *onbFixture) poll(id, secret string) map[string]any {
	w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+id+"/session", `{"secret":"`+secret+`"}`, "192.168.1.30:4000")
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return m
}

func (f *onbFixture) answer(h http.HandlerFunc, id, attempt string) int {
	return f.call(h, "POST", "/api/v1/tv/pair/"+id+"/confirm", `{"attempt":"`+attempt+`"}`, lo).Code
}

func (f *onbFixture) profileWithPin(t *testing.T, name, pin string) profile.Profile {
	t.Helper()
	ctx := context.Background()
	role := store.Role("user")
	ps := profile.NewService(f.st, nil)
	if !f.admin.HasPin() {
		adminPin := "1234"
		if _, err := ps.Update(ctx, f.admin, f.admin.ID, profile.Input{Pin: &adminPin}); err != nil {
			t.Fatal(err)
		}
	}
	in := profile.Input{Name: &name, Role: &role}
	if pin != "" {
		in.Pin = &pin
	}
	p, err := ps.Create(ctx, f.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// M-04: a new dialog (a new attempt) neither sees nor answers a request that came in on the old one.
func TestTVPair_AttemptsAreSeparate(t *testing.T) {
	f := newOnbFixture(t)
	code, old := f.newCode(t)
	id, secret := f.claim(t, code, "192.168.1.30:4000")
	_, fresh := f.newCode(t)
	var waiting struct{ Requests []struct{ ID string } }
	_ = json.Unmarshal(f.call(f.th.pairWaiting, "GET", "/api/v1/tv/pair/waiting?attempt="+fresh, "", lo).Body.Bytes(), &waiting)
	if len(waiting.Requests) != 0 {
		t.Fatalf("the new dialog sees the old request: %+v", waiting)
	}
	if c := f.answer(f.th.pairConfirm, id, fresh); c != 404 && c != 409 {
		t.Fatalf("the new dialog confirmed the old request: %d", c)
	}
	if c := f.answer(f.th.pairConfirm, id, ""); c == 200 {
		t.Fatal("a confirmation without an attempt")
	}
	if c := f.answer(f.th.pairConfirm, id, old); c == 200 {
		t.Fatal("the old attempt confirmed after it was replaced")
	}
	if m := f.poll(id, secret); m["state"] != "expired" || m["token"] != nil {
		t.Fatalf("the phone of the replaced dialog: %v", m)
	}
}

func TestTVPair_CancelDropsTheCodeAndItsRequests(t *testing.T) {
	f := newOnbFixture(t)
	code, att := f.newCode(t)
	f.claim(t, code, "192.168.1.30:4000")
	code2, att2 := f.newCode(t)
	id2, _ := f.claim(t, code2, "192.168.1.31:4000")
	if w := f.call(f.th.pairCancel, "POST", "/x", `{"attempt":"`+att2+`"}`, lo); w.Code != 200 {
		t.Fatalf("cancel: %d", w.Code)
	}
	if c := f.answer(f.th.pairConfirm, id2, att2); c == 200 {
		t.Fatal("confirmed after the dialog was closed")
	}
	if w := f.call(f.th.pairCancel, "POST", "/x", `{"attempt":"`+att+`"}`, "192.168.1.30:4000"); w.Code != 403 {
		t.Fatalf("cancel is the TV's: %d", w.Code)
	}
	if w := f.call(f.th.pairCancel, "POST", "/x", `{}`, lo); w.Code != 400 {
		t.Fatalf("cancel without an attempt: %d", w.Code)
	}
}

// M-05: the yes is for one profile and one PIN policy; a change before the phone picks it up voids it.
func TestTVPair_ConfirmationIsBoundToTheProfile(t *testing.T) {
	f := newOnbFixture(t)
	other := f.profileWithPin(t, "Papa", "")
	f.set(t, tv.KeyProfile, f.admin.ID)
	f.set(t, tv.KeyAutoSignIn, true)

	code, att := f.newCode(t)
	id, secret := f.claim(t, code, "192.168.1.30:4000")
	if c := f.answer(f.th.pairConfirm, id, att); c != 200 {
		t.Fatalf("confirm: %d", c)
	}
	f.set(t, tv.KeyProfile, other.ID) // somebody switched the TV to another profile in the meantime
	if m := f.poll(id, secret); m["token"] != nil || m["state"] != "expired" {
		t.Fatalf("a session of a profile nobody confirmed: %v", m)
	}

	f.set(t, tv.KeyProfile, other.ID)
	code, att = f.newCode(t)
	id, secret = f.claim(t, code, "192.168.1.30:4000")
	if c := f.answer(f.th.pairConfirm, id, att); c != 200 {
		t.Fatalf("confirm: %d", c)
	}
	pin := "9999"
	if _, err := profile.NewService(f.st, nil).Update(context.Background(), f.admin, other.ID, profile.Input{Pin: &pin}); err != nil {
		t.Fatal(err)
	}
	if m := f.poll(id, secret); m["token"] != nil || m["state"] != "expired" {
		t.Fatalf("a profile that got a PIN after the yes signed in without it: %v", m)
	}
}

// M-07: a phone guessing wrong codes is locked, the code on the TV's screen still works for another phone.
func TestTVPair_OnePhoneGuessingDoesNotKillTheShownCode(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	for i := 0; i < tvpair.MaxWrongCodes; i++ {
		f.call(f.th.PairClaim, "POST", "/x", `{"code":"AAAA-AAAA"}`, "192.168.1.66:4000")
	}
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.66:4001"); w.Code != 429 {
		t.Fatalf("the guesser: %d", w.Code)
	}
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != 200 {
		t.Fatalf("the phone of the household: %d %s", w.Code, w.Body.String())
	}
}

// M-09: a PIN set or changed between the preview and the apply makes the plan stale.
func TestTVOnboarding_PlanGoesStaleWhenThePinChanges(t *testing.T) {
	f := newOnbFixture(t)
	p := f.profileWithPin(t, "Papa", "4711")
	b, _ := json.Marshal(map[string]any{"profile": p.ID, "pin": "4711"})
	pl := planOf(t, f.call(f.th.onboardingPlan, "POST", "/x", string(b), lo))
	newPin := "5555"
	if _, err := profile.NewService(f.st, nil).Update(context.Background(), f.admin, p.ID, profile.Input{Pin: &newPin}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.th.Plans.Apply(context.Background(), f.admin, pl.ID); err == nil {
		t.Fatal("the plan applied after the PIN it was checked with changed")
	}
	if f.value(t, "").Int(tv.KeyProfile) == p.ID {
		t.Fatal("the profile was written")
	}
}

// M-10: profile 0 ("the only profile") is refused when there are several.
func TestTVOnboarding_ProfileZeroNeedsASingleProfile(t *testing.T) {
	f := newOnbFixture(t)
	f.set(t, tv.KeyProfile, f.admin.ID)
	if w := f.call(f.th.onboardingPlan, "POST", "/x", `{"profile":0}`, lo); w.Code != 200 {
		t.Fatalf("one profile: %d %s", w.Code, w.Body.String())
	}
	f.profileWithPin(t, "Papa", "")
	if w := f.call(f.th.onboardingPlan, "POST", "/x", `{"profile":0}`, lo); w.Code != 400 {
		t.Fatalf("several profiles: %d %s", w.Code, w.Body.String())
	}
}

// M-12: the waiting answer says whether the code of the attempt is still good, so the TV can say it ran out.
func TestTVPair_WaitingSaysWhenTheCodeRanOut(t *testing.T) {
	f := newOnbFixture(t)
	code, att := f.newCode(t)
	open := func() bool {
		var a struct {
			Open     bool
			Requests []any
		}
		_ = json.Unmarshal(f.call(f.th.pairWaiting, "GET", "/api/v1/tv/pair/waiting?attempt="+att, "", lo).Body.Bytes(), &a)
		return a.Open
	}
	if !open() {
		t.Fatal("a fresh code is open")
	}
	f.claim(t, code, "192.168.1.30:4000") // used up, but a phone waits: the dialog closes with it, it is not "run out"
	if !open() {
		t.Fatal("a claimed code with a waiting phone is not run out")
	}
	_, att = f.newCode(t)
	f.now = f.now.Add(tvpair.CodeTTL)
	if open() {
		t.Fatal("an expired code is open")
	}
}
