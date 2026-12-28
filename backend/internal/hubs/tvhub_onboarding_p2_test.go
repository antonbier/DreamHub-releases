package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

// P2 (docs/PLAN_TV_HOME_SHORTCUTS.md): the wizard's phone step and the TV's chosen profile, and the server switch.

func (f *onbFixture) secondProfile(t *testing.T, name string) profile.Profile {
	t.Helper()
	role := store.Role("user")
	adminPin := "1234" // with more than one profile the admin has a PIN
	if _, err := profile.NewService(f.st, nil).Update(context.Background(), f.admin, f.admin.ID, profile.Input{Pin: &adminPin}); err != nil {
		t.Fatal(err)
	}
	p, err := profile.NewService(f.st, nil).Create(context.Background(), f.admin, profile.Input{Name: &name, Role: &role})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func stepIDs(t *testing.T, f *onbFixture) []string {
	t.Helper()
	var a tv.OnboardingAnswer
	w := f.call(f.th.onboarding, "GET", "/api/v1/tv/onboarding?reopen=1", "", lo)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil {
		t.Fatalf("onboarding: %d %s", w.Code, w.Body.String())
	}
	var ids []string
	for _, s := range a.Steps {
		ids = append(ids, s.ID)
	}
	return ids
}

// The phone step is only worth anything once the summary is applied: until then the TV's saved profile is not the one the
// person chose, and a pairing would bind the old one (or none at all on a box with several profiles).
func TestTVOnboarding_PhoneStepComesAfterTheSummary(t *testing.T) {
	f := newOnbFixture(t)
	ids := stepIDs(t, f)
	pos := map[string]int{}
	for i, id := range ids {
		pos[id] = i
	}
	if _, ok := pos["phone"]; !ok || pos["phone"] < pos["summary"] {
		t.Fatalf("the phone step must follow the summary: %v", ids)
	}
}

func (f *onbFixture) pairSession(t *testing.T) (confirm *http.Response, token string, profileID float64) {
	t.Helper()
	code, attempt := f.newCode(t)
	claim := f.call(f.th.PairClaim, "POST", "/api/v1/tv/pair/claim", `{"code":"`+code+`","name":"Pixel"}`, "192.168.1.30:4000")
	var c struct{ ID, Secret string }
	if claim.Code != 200 || json.Unmarshal(claim.Body.Bytes(), &c) != nil {
		t.Fatalf("claim: %d %s", claim.Code, claim.Body.String())
	}
	w := f.call(f.th.pairConfirm, "POST", "/api/v1/tv/pair/"+c.ID+"/confirm", `{"attempt":"`+attempt+`"}`, lo)
	confirm = w.Result()
	if w.Code != 200 {
		return confirm, "", 0
	}
	s := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+c.ID+"/session", `{"secret":"`+c.Secret+`"}`, "192.168.1.30:4000")
	var m map[string]any
	_ = json.Unmarshal(s.Body.Bytes(), &m)
	token, _ = m["token"].(string)
	if p, ok := m["profile"].(map[string]any); ok {
		profileID, _ = p["id"].(float64)
	}
	return confirm, token, profileID
}

// The order of the wizard (summary applied, then the phone) gives the phone the profile the person chose.
func TestTVOnboarding_PairingAfterTheSummaryBindsTheChosenProfile(t *testing.T) {
	f := newOnbFixture(t)
	other := f.secondProfile(t, "Papa")
	// Two profiles and none chosen for the TV yet: the phone cannot be paired before the summary is applied.
	if c, _, _ := f.pairSession(t); c.StatusCode != 409 {
		t.Fatalf("with several profiles and none saved a confirmation must be refused, got %d", c.StatusCode)
	}
	body, _ := json.Marshal(map[string]any{"profile": other.ID})
	pl := planOf(t, f.call(f.th.onboardingPlan, "POST", "/x", string(body), lo))
	if _, err := f.th.Plans.Apply(context.Background(), f.admin, pl.ID); err != nil {
		t.Fatal(err)
	}
	c, token, pid := f.pairSession(t)
	if c.StatusCode != 200 || token == "" || int64(pid) != other.ID {
		t.Fatalf("after the summary the phone gets the chosen profile %d: %d %q %v", other.ID, c.StatusCode, token, pid)
	}
}

// The switch (P2): the wizard and the pairing are off on the server, nothing else changes.
func TestTVOnboarding_SwitchOff(t *testing.T) {
	on := newOnbFixture(t)
	off := newOnbFixture(t)
	off.th.NoWizard = true

	if ids := stepIDs(t, on); len(ids) == 0 {
		t.Fatal("on by default: steps expected")
	}
	for _, q := range []string{"", "?reopen=1"} {
		var a tv.OnboardingAnswer
		w := off.call(off.th.onboarding, "GET", "/api/v1/tv/onboarding"+q, "", lo)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Due || len(a.Steps) != 0 || a.Enabled {
			t.Errorf("switched off, query %q: %d %s", q, w.Code, w.Body.String())
		}
	}
	var a tv.OnboardingAnswer
	_ = json.Unmarshal(on.call(on.th.onboarding, "GET", "/api/v1/tv/onboarding", "", lo).Body.Bytes(), &a)
	if !a.Enabled {
		t.Error("on: enabled must be true so the plugin shows the settings entry")
	}

	routes := []struct {
		name string
		h    http.HandlerFunc
		path string
		body string
		from string
	}{
		{"plan", off.th.onboardingPlan, "/api/v1/tv/onboarding/plan", `{"preset":"series"}`, lo},
		{"dismiss", off.th.onboardingDismiss, "/api/v1/tv/onboarding/dismiss", `{"mode":"never"}`, lo},
		{"new", off.th.pairNew, "/api/v1/tv/pair", "", lo},
		{"waiting", off.th.pairWaiting, "/api/v1/tv/pair/waiting?attempt=x", "", lo},
		{"cancel", off.th.pairCancel, "/api/v1/tv/pair/cancel", `{"attempt":"x"}`, lo},
		{"confirm", off.th.pairConfirm, "/api/v1/tv/pair/abc/confirm", `{"attempt":"x"}`, lo},
		{"deny", off.th.pairDeny, "/api/v1/tv/pair/abc/deny", `{"attempt":"x"}`, lo},
		{"claim", off.th.PairClaim, "/api/v1/tv/pair/claim", `{"code":"ABCD-EFGH"}`, "192.168.1.30:4000"},
		{"session", off.th.PairSession, "/api/v1/tv/pair/abc/session", `{"secret":"x"}`, "192.168.1.30:4000"},
	}
	for _, rt := range routes {
		w := off.call(rt.h, "POST", rt.path, rt.body, rt.from)
		if w.Code != 404 {
			t.Errorf("%s switched off: %d %s", rt.name, w.Code, w.Body.String())
		}
		if strings.HasPrefix(rt.path, "/api/v1/tv/pair") && !strings.Contains(w.Body.String(), CodeTVPairOff) {
			t.Errorf("%s: the phone's page needs the code %s: %s", rt.name, CodeTVPairOff, w.Body.String())
		}
	}
	// From the LAN too: a switched-off route is not there, whoever asks (not a 403 for a non-loopback caller).
	for _, rt := range routes[2:7] {
		if w := off.call(rt.h, "POST", rt.path, rt.body, "192.168.1.30:4000"); w.Code != 404 {
			t.Errorf("%s switched off, from the LAN: %d %s", rt.name, w.Code, w.Body.String())
		}
	}
	if off.value(t, "").Bool(tv.KeyOnboarded) {
		t.Error("a switched-off route wrote something")
	}
	// On, the same routes answer (the other position of the switch).
	if w := on.call(on.th.pairNew, "POST", "/api/v1/tv/pair", "", lo); w.Code != 200 {
		t.Errorf("pairing on: %d %s", w.Code, w.Body.String())
	}
	if w := on.call(on.th.onboardingDismiss, "POST", "/x", `{"mode":"later"}`, lo); w.Code != 200 || strings.Contains(w.Body.String(), "error") {
		t.Errorf("dismiss on: %d", w.Code)
	}
}

// Q2 / F6 (owner's decision 2026-12-23): the TV's yes is the consent. The phone is asked for a PIN only when the TV's profile has one and
// `tv.autoSignIn` (on by default) is off; the guides, What's new, the CHANGELOG and the contract say exactly this.
func TestTVPair_PinIsAskedOnlyForAProfileWithOneWhileAutoSignInIsOff(t *testing.T) {
	f := newOnbFixture(t)
	noPin := f.profileWithPin(t, "Papa", "") // also gives the admin a PIN
	pair := func(profileID int64, auto bool, pin string) map[string]any {
		t.Helper()
		f.set(t, tv.KeyProfile, profileID)
		f.set(t, tv.KeyAutoSignIn, auto)
		code, att := f.newCode(t)
		id, secret := f.claim(t, code, "192.168.1.30:4000")
		if c := f.answer(f.th.pairConfirm, id, att); c != 200 {
			t.Fatalf("confirm: %d", c)
		}
		body := `{"secret":"` + secret + `"}`
		if pin != "" {
			body = `{"secret":"` + secret + `","pin":"` + pin + `"}`
		}
		w := f.call(f.th.PairSession, "POST", "/api/v1/tv/pair/"+id+"/session", body, "192.168.1.30:4000")
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if m := pair(f.admin.ID, true, ""); m["token"] == nil || m["pin"] != false {
		t.Fatalf("a profile with a PIN, signed in automatically: the TV's yes is enough, got %v", m)
	}
	if m := pair(noPin.ID, false, ""); m["token"] == nil || m["pin"] != false {
		t.Fatalf("a profile without a PIN never asks for one: %v", m)
	}
	if m := pair(f.admin.ID, false, ""); m["token"] != nil || m["pin"] != true {
		t.Fatalf("a profile with a PIN and no automatic sign-in asks for it: %v", m)
	}
	if m := pair(f.admin.ID, false, "1234"); m["token"] == nil || m["pin"] != false {
		t.Fatalf("the right PIN signs the phone in: %v", m)
	}
}

// The texts that tell a person when the phone is asked for a PIN all say the same (Q2 / F6).
func TestTVPair_TheTextsSayWhenAPinIsAsked(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{"../../../docs/USER_GUIDE.md", "choosing *Allow* on the TV signs the phone in immediately"},
		{"../../../docs/User_Guide_de.md", "In der Regel genügt *Erlauben* am Fernseher"},
		{"../../../CHANGELOG.md", "the TV's *Allow* is enough, no PIN is asked on the phone, unless"},
		{"../../../docs/TV_CONTRACT.md", "The TV's yes is the only consent"},
		{"../../../frontend/src/locales/en.json", "You only need to enter a PIN on your phone if the profile has one and Sign in automatically is off"},
		{"../../../frontend/src/locales/de.json", "Nur wenn das Profil eine PIN hat und „Automatisch anmelden“ ausgeschaltet ist, musst du die PIN am Handy eingeben"},
		{"../../../frontend/src/locales/it.json", "Devi inserire il PIN sul telefono solo se il profilo ne ha uno e «Accedi automaticamente» è disattivato"},
	} {
		b, err := os.ReadFile(c.file)
		if os.IsNotExist(err) {
			t.Log(c.file + " is not in this tree (the public export leaves out the maintainer's documents)")
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), c.want) {
			t.Errorf("%s does not say: %s", c.file, c.want)
		}
	}
}

// G1 (rc3 box walk): the plugin once answered request "None". An id that is not a waiting request is a clean 404 on both
// answers, with a live attempt, and it neither confirms anything nor ends the attempt's code.
func TestTVPair_AnAnswerForAnIdThatIsNoRequestIsRefusedCleanly(t *testing.T) {
	f := newOnbFixture(t)
	code, _ := f.newCode(t)
	for _, id := range []string{"None", "null", "undefined", "0", "%20", "..%2f", strings.Repeat("a", 300)} {
		for _, c := range []struct {
			name string
			h    http.HandlerFunc
		}{{"confirm", f.th.pairConfirm}, {"deny", f.th.pairDeny}} {
			w := f.call(c.h, "POST", "/api/v1/tv/pair/"+id+"/"+c.name, `{"attempt":"`+f.attempt+`"}`, lo)
			if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), CodeTVPairNotFound) {
				t.Errorf("%s %q: %d %s", c.name, id, w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "token") {
				t.Errorf("%s %q: a session in the answer", c.name, id)
			}
		}
	}
	// the code is still good: a phone that sends it is waiting for the TV's answer
	if w := f.call(f.th.PairClaim, "POST", "/x", `{"code":"`+code+`"}`, "192.168.1.30:4000"); w.Code != http.StatusOK {
		t.Errorf("the code after the refused answers: %d %s", w.Code, w.Body.String())
	}
}
