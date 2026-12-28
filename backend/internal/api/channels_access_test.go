package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type accessEntry struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Pay    bool   `json:"pay"`
	Locked bool   `json:"locked"`
}

func (e *env) access(t *testing.T) map[string]accessEntry {
	t.Helper()
	var got struct {
		Entries []accessEntry `json:"entries"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquet?ref="+urlq(freeTV), "", nil, 200, &got)
	out := map[string]accessEntry{}
	for _, x := range got.Entries {
		out[x.Name] = x
	}
	return out
}

// The pay mark comes from the box's service database, the lock from its block
// list; a channel that is neither shows neither.
func TestChannels_EntriesCarryThePayMarkAndTheLock(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	got := e.access(t)
	if !got["RTL Television"].Pay || got["zdf_neo HD"].Pay {
		t.Fatalf("pay marks: %+v", got)
	}
	if got["RTL Television"].Locked {
		t.Fatalf("RTL is not locked: %+v", got)
	}
	var all struct {
		Channels []accessEntry `json:"channels"`
	}
	e.json(t, "GET", "/api/v1/channels/all", "", nil, 200, &all)
	pay, locked := map[string]bool{}, map[string]bool{}
	for _, c := range all.Channels {
		pay[c.Name] = c.Pay
		locked[c.Name] = c.Locked
	}
	if !pay["RTL Television"] || pay["zdf_neo HD"] || !locked["kabel eins"] {
		t.Fatalf("finder: pay %v locked %v", pay, locked)
	}
}

// A box that serves no files tells nothing: no mark is better than a wrong one.
func TestChannels_NoMarksWhenTheFilesCannotBeRead(t *testing.T) {
	m := mock.New()
	m.NoBoxFiles = true
	e := newEnvWith(t, m)
	for name, x := range e.access(t) {
		if x.Pay || x.Locked {
			t.Fatalf("%s is marked without a file to read", name)
		}
	}
	var st struct {
		PayKnown, LockKnown bool
	}
	e.json(t, "GET", "/api/v1/channels/access", "", nil, 200, &st)
	if st.PayKnown || st.LockKnown {
		t.Fatalf("status: %+v", st)
	}
}

func lockBody(lock bool, pin string, refs ...string) string {
	q := make([]string, len(refs))
	for i, r := range refs {
		q[i] = jsonStr(r)
	}
	l := "false"
	if lock {
		l = "true"
	}
	return `{"refs":[` + strings.Join(q, ",") + `],"lock":` + l + `,"pin":` + jsonStr(pin) + `}`
}

func TestChannels_LockAndUnlockAreAPlan(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	rtl, neo := mock.TVRTL.ServiceReference, mock.TVZDFNeo.ServiceReference

	// The preview says what changes and never carries the PIN.
	resp, b := e.do(t, "POST", "/api/v1/channels/lock/plan", lockBody(true, mock.MockParentalPIN, rtl, neo), nil)
	if resp.StatusCode != 200 || strings.Contains(string(b), mock.MockParentalPIN) || !strings.Contains(string(b), `"locked"`) {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	if e.access(t)["RTL Television"].Locked {
		t.Fatal("nothing may change before the plan is applied")
	}
	e.planAndApply(t, "/api/v1/channels/lock/plan", lockBody(true, mock.MockParentalPIN, rtl, neo), 200)
	got := e.access(t)
	if !got["RTL Television"].Locked || !got["zdf_neo HD"].Locked {
		t.Fatalf("after locking: %+v", got)
	}

	// Locking again changes nothing: the plugin only toggles, so the plan must not.
	if resp, b := e.do(t, "POST", "/api/v1/channels/lock/plan", lockBody(true, mock.MockParentalPIN, rtl), nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_unchanged") {
		t.Fatalf("again: %d %s", resp.StatusCode, b)
	}

	e.planAndApply(t, "/api/v1/channels/lock/plan", lockBody(false, mock.MockParentalPIN, rtl, neo), 200)
	got = e.access(t)
	if got["RTL Television"].Locked || got["zdf_neo HD"].Locked {
		t.Fatalf("after unlocking: %+v", got)
	}
}

func TestChannels_AWrongPinChangesNothing(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	_, b := e.planAndApply(t, "/api/v1/channels/lock/plan", lockBody(true, "0000", mock.TVRTL.ServiceReference), http.StatusConflict)
	if !strings.Contains(string(b), "channels_lock_pin_refused") || strings.Contains(string(b), "0000") {
		t.Fatalf("expected the PIN to be refused, without echoing it: %s", b)
	}
	if e.access(t)["RTL Television"].Locked {
		t.Fatal("RTL was locked")
	}
}

// One lock failing puts the ones done before it back.
func TestChannels_AFailingLockPutsTheEarlierOnesBack(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	m.FailLockRef = mock.TVZDFNeo.ServiceReference
	_, b := e.planAndApply(t, "/api/v1/channels/lock/plan", lockBody(true, mock.MockParentalPIN, mock.TVRTL.ServiceReference, mock.TVZDFNeo.ServiceReference), http.StatusConflict)
	if !strings.Contains(string(b), "channels_lock_undone") {
		t.Fatalf("expected the failure: %s", b)
	}
	got := e.access(t)
	if got["RTL Television"].Locked || got["zdf_neo HD"].Locked {
		t.Fatalf("a half-done lock was left: %+v", got)
	}
}

// A box with parental control not set up: the plan says so, before a PIN is tried.
func TestChannels_LockNeedsParentalControlOnTheBox(t *testing.T) {
	m := mock.New()
	m.ParentalOff = true
	e := newEnvWith(t, m)
	resp, b := e.do(t, "POST", "/api/v1/channels/lock/plan", lockBody(true, "1234", mock.TVRTL.ServiceReference), nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_parental_unset") {
		t.Fatalf("unset: %d %s", resp.StatusCode, b)
	}
	var st struct {
		ParentalConfigured bool `json:"parentalConfigured"`
	}
	e.json(t, "GET", "/api/v1/channels/access", "", nil, 200, &st)
	if st.ParentalConfigured {
		t.Fatal("the status says it is set up")
	}
}

func TestChannels_LockValidationAndRights(t *testing.T) {
	e := newEnv(t)
	for _, body := range []string{`{"refs":[],"lock":true,"pin":"1"}`, `{"refs":["1:0:19:1:1:1:1:0:0:0:"],"lock":true,"pin":""}`, `{"refs":["1:64:1:0:0:0:0:0:0:0::x"],"lock":true,"pin":"1"}`, `nope`} {
		if resp, b := e.do(t, "POST", "/api/v1/channels/lock/plan", body, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
}

// F-027: when the rollback itself fails, the answer must not claim the
// channels were put back; it names the channel that is still changed.
func TestChannels_AFailedRollbackIsNotReportedAsUndone(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	m.FailLocksAfter = 1 // the first toggle goes through, the second and the undo are refused
	_, b := e.planAndApply(t, "/api/v1/channels/lock/plan", lockBody(true, mock.MockParentalPIN, mock.TVRTL.ServiceReference, mock.TVZDFNeo.ServiceReference), http.StatusConflict)
	if strings.Contains(string(b), "channels_lock_undone") || !strings.Contains(string(b), "channels_lock_unconfirmed") || !strings.Contains(string(b), "RTL Television") {
		t.Fatalf("expected the unconfirmed failure naming the channel: %s", b)
	}
	if !e.access(t)["RTL Television"].Locked {
		t.Fatal("the fixture should leave RTL locked")
	}
}
