package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/peer"
	peermock "github.com/antonbier/DreamHub/backend/internal/peer/mock"
)

// "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6) between two real
// DreamHubs over HTTP: the box an ordinary installation with a login, the
// hub the container image paired with it.
type takeoverPair struct {
	box, hub *env
	basic    func(*http.Request) // the box's administrator, signed in
	peer     func(*http.Request) // the hub's peer token on the box
	tokenID  int64
}

const takeoverPassword = "a long backup password"

func newTakeoverPair(t *testing.T) takeoverPair {
	t.Helper()
	realPeer = true
	t.Cleanup(func() { realPeer = false })
	box := newEnv(t)
	box.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"alice","auth.password":"correct horse","tmdb.apiKey":"tmdb-secret-value-1234"}}`, nil)
	basic := func(r *http.Request) { r.SetBasicAuth("alice", "correct horse") }
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	hub := newEnv(t)

	var code struct{ Code string }
	box.json(t, "POST", "/api/v1/peer/code", "", basic, 200, &code)
	hub.json(t, "POST", "/api/v1/boxes/main/pair", `{"code":"`+code.Code+`","url":"`+box.srv.URL+`"}`, nil, 200, nil)
	entry, _ := hub.app.Boxes.Get("main")
	var tokens struct{ Tokens []struct{ ID int64 } }
	box.json(t, "GET", "/api/v1/tokens", "", basic, 200, &tokens)
	return takeoverPair{box: box, hub: hub, basic: basic, tokenID: tokens.Tokens[0].ID,
		peer: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+entry.PeerToken) }}
}

type takeoverTicket struct {
	ID string `json:"id"`
}

type incoming struct {
	Request *struct {
		ID        string `json:"id"`
		Hub       string `json:"hub"`
		Address   string `json:"address"`
		Secrets   bool   `json:"secrets"`
		Encrypted bool   `json:"encrypted"`
	} `json:"request"`
}

func (p takeoverPair) start(t *testing.T, body string) string {
	t.Helper()
	var tk takeoverTicket
	p.hub.json(t, "POST", "/api/v1/system/takeover", body, nil, 200, &tk)
	if tk.ID == "" {
		t.Fatal("no request id")
	}
	return tk.ID
}

func (p takeoverPair) confirm(t *testing.T, id string) string {
	t.Helper()
	var pl struct {
		Plan struct {
			ID string `json:"id"`
		} `json:"plan"`
	}
	_, raw := p.box.do(t, "POST", "/api/v1/system/takeover/incoming/"+id+"/plan", "", p.basic)
	p.box.json(t, "POST", "/api/v1/system/takeover/incoming/"+id+"/plan", "", p.basic, 200, &pl)
	p.box.json(t, "POST", "/api/v1/plans/"+pl.Plan.ID+"/apply", "", p.basic, 200, nil)
	return string(raw)
}

func TestTakeover_ConfirmedOnTheBoxThenRestoredOnTheHub(t *testing.T) {
	p := newTakeoverPair(t)
	id := p.start(t, `{"box":"main","password":"`+takeoverPassword+`","secrets":true}`)

	// Not confirmed: nothing to fetch, the hub waits.
	restore := "/api/v1/system/takeover/" + id + "/restore"
	if resp, b := p.hub.do(t, "POST", restore, `{"password":"`+takeoverPassword+`"}`, nil); resp.StatusCode != http.StatusAccepted || !strings.Contains(string(b), `"pending"`) {
		t.Fatalf("before the confirmation: %d %s", resp.StatusCode, b)
	}
	if resp, _ := p.box.do(t, "GET", "/api/v1/peer/takeover/"+id, "", p.peer); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("the peer token alone gets nothing: %d", resp.StatusCode)
	}

	// The box shows the request to its administrators: the hub's name and
	// address, what it wants.
	var in incoming
	p.box.json(t, "GET", "/api/v1/system/takeover/incoming", "", p.basic, 200, &in)
	if in.Request == nil || in.Request.ID != id || !strings.HasPrefix(in.Request.Hub, "Hub: ") || in.Request.Address == "" || !in.Request.Secrets || !in.Request.Encrypted {
		t.Fatalf("incoming: %+v", in.Request)
	}
	_, notes := p.box.do(t, "GET", "/api/v1/notifications", "", p.basic)
	if !strings.Contains(string(notes), `"takeover.requested"`) || !strings.Contains(string(notes), in.Request.Address) {
		t.Errorf("inbox entry: %s", notes)
	}
	if strings.Contains(string(notes), takeoverPassword) {
		t.Error("the password is in the inbox")
	}

	// The peer token has an administrator's rights but may not confirm.
	if resp, b := p.box.do(t, "POST", "/api/v1/system/takeover/incoming/"+id+"/plan", "", p.peer); resp.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "takeover_confirm_profile") {
		t.Fatalf("the token confirms its own request: %d %s", resp.StatusCode, b)
	}
	if resp, _ := p.box.do(t, "DELETE", "/api/v1/system/takeover/incoming/"+id, "", p.peer); resp.StatusCode != http.StatusForbidden {
		t.Errorf("the token declines: %d", resp.StatusCode)
	}

	preview := p.confirm(t, id)
	if !strings.Contains(preview, "takeover.secret.tmdb.apiKey") || !strings.Contains(preview, "takeover.to") {
		t.Errorf("the box's preview names what leaves: %s", preview)
	}
	if strings.Contains(preview, "tmdb-secret-value-1234") || strings.Contains(preview, takeoverPassword) {
		t.Fatalf("a value in the box's preview: %s", preview)
	}

	// The hub restores the fetched file as an uploaded one.
	resp, b := p.hub.do(t, "POST", restore, `{"password":"`+takeoverPassword+`"}`, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "secret.setting.tmdb.apiKey") {
		t.Fatalf("restore preview: %d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), "tmdb-secret-value-1234") {
		t.Fatal("a value in the hub's preview")
	}
	// Fetched once: the box has forgotten it …
	if resp, _ := p.box.do(t, "GET", "/api/v1/peer/takeover/"+id, "", p.peer); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a second fetch: %d", resp.StatusCode)
	}
	// … the hub keeps it for the "replaces the other one" tick.
	var pl struct {
		Plan struct {
			ID string `json:"id"`
		} `json:"plan"`
	}
	p.hub.json(t, "POST", restore+"?replaceInstallation=true", `{"password":"`+takeoverPassword+`"}`, nil, 200, &pl)
	if resp, b := p.hub.do(t, "POST", restore, `{"password":"not the right password"}`, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "backup_password_wrong") {
		t.Errorf("a wrong password: %d %s", resp.StatusCode, b)
	}
	p.hub.json(t, "POST", "/api/v1/plans/"+pl.Plan.ID+"/apply", "", nil, 200, nil)
	v, err := p.hub.svc.Values(t.Context(), p.hub.app.User)
	if err != nil || v.String("tmdb.apiKey") != "tmdb-secret-value-1234" {
		t.Errorf("the key came over: %v", err)
	}

	// The box's change log: who confirmed, for which hub, never a value.
	_, changes := p.box.do(t, "GET", "/api/v1/changes", "", p.basic)
	if !strings.Contains(string(changes), "system.takeover") || !strings.Contains(string(changes), "tmdb.apiKey") {
		t.Errorf("change log: %s", changes)
	}
	if strings.Contains(string(changes), "tmdb-secret-value-1234") || strings.Contains(string(changes), takeoverPassword) {
		t.Fatal("a value in the change log")
	}
}

func TestTakeover_WithoutPasswordIsPlainAndWithoutSecrets(t *testing.T) {
	p := newTakeoverPair(t)
	if resp, b := p.hub.do(t, "POST", "/api/v1/system/takeover", `{"box":"main","secrets":true}`, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "backup_password_required") {
		t.Fatalf("secrets without a password: %d %s", resp.StatusCode, b)
	}
	if resp, b := p.hub.do(t, "POST", "/api/v1/system/takeover", `{"box":"main","password":"short","secrets":true}`, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "backup_password_short") {
		t.Fatalf("a short password: %d %s", resp.StatusCode, b)
	}
	id := p.start(t, `{"box":"main"}`)
	p.confirm(t, id)
	var st peer.TakeoverState
	p.box.json(t, "GET", "/api/v1/peer/takeover/"+id, "", p.peer, 200, &st)
	if strings.Contains(string(st.File), `"encrypted"`) || strings.Contains(string(st.File), `"secrets"`) || strings.Contains(string(st.File), "tmdb-secret-value-1234") {
		t.Fatalf("a plain file: %s", st.File)
	}
}

func TestTakeover_SecretsOnlyEverSealed(t *testing.T) {
	p := newTakeoverPair(t)
	id := p.start(t, `{"box":"main","password":"`+takeoverPassword+`","secrets":true}`)
	p.confirm(t, id)
	var st peer.TakeoverState
	p.box.json(t, "GET", "/api/v1/peer/takeover/"+id, "", p.peer, 200, &st)
	if !strings.Contains(string(st.File), `"encrypted"`) || strings.Contains(string(st.File), "tmdb-secret-value-1234") {
		t.Fatalf("the file with secrets is sealed: %.200s", st.File)
	}
}

func TestTakeover_DeclinedOnTheBox(t *testing.T) {
	p := newTakeoverPair(t)
	id := p.start(t, `{"box":"main"}`)
	p.box.json(t, "DELETE", "/api/v1/system/takeover/incoming/"+id, "", p.basic, 204, nil)
	if resp, b := p.hub.do(t, "POST", "/api/v1/system/takeover/"+id+"/restore", "", nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "takeover_declined") {
		t.Fatalf("declined: %d %s", resp.StatusCode, b)
	}
	// Answered: the hub has forgotten it too.
	if resp, _ := p.hub.do(t, "POST", "/api/v1/system/takeover/"+id+"/restore", "", nil); resp.StatusCode != http.StatusGone {
		t.Errorf("after the answer: %d", resp.StatusCode)
	}
}

func TestTakeover_OneAtATimeAndCancel(t *testing.T) {
	p := newTakeoverPair(t)
	first := p.start(t, `{"box":"main"}`)
	second := p.start(t, `{"box":"main"}`)
	// The second request replaced the first on the box.
	if resp, _ := p.box.do(t, "POST", "/api/v1/system/takeover/incoming/"+first+"/plan", "", p.basic); resp.StatusCode != http.StatusNotFound {
		t.Errorf("the first request: %d", resp.StatusCode)
	}
	p.hub.json(t, "DELETE", "/api/v1/system/takeover/"+second, "", nil, 204, nil)
	var in incoming
	p.box.json(t, "GET", "/api/v1/system/takeover/incoming", "", p.basic, 200, &in)
	if in.Request != nil {
		t.Errorf("cancelled on the hub, still on the box: %+v", in.Request)
	}
}

func TestTakeover_WrongAndRevokedToken(t *testing.T) {
	p := newTakeoverPair(t)
	id := p.start(t, `{"box":"main"}`)
	p.confirm(t, id)
	// Another token of the same administrator does not get the file.
	var other struct{ Token string }
	p.box.json(t, "POST", "/api/v1/tokens", `{"name":"other"}`, p.basic, 201, &other)
	if resp, _ := p.box.do(t, "GET", "/api/v1/peer/takeover/"+id, "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+other.Token) }); resp.StatusCode != http.StatusNotFound {
		t.Errorf("another token: %d", resp.StatusCode)
	}
	// A signed-in browser is not a paired hub.
	if resp, _ := p.box.do(t, "GET", "/api/v1/peer/takeover/"+id, "", p.basic); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a browser: %d", resp.StatusCode)
	}
	// Revoked: the file is out of reach, and a new request is refused.
	p.box.json(t, "DELETE", "/api/v1/tokens/"+itoa(p.tokenID), "", p.basic, 204, nil)
	if resp, _ := p.box.do(t, "GET", "/api/v1/peer/takeover/"+id, "", p.peer); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a revoked token: %d", resp.StatusCode)
	}
	if resp, b := p.hub.do(t, "POST", "/api/v1/system/takeover", `{"box":"main"}`, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "takeover_revoked") {
		t.Errorf("starting with a revoked pairing: %d %s", resp.StatusCode, b)
	}
}

// Against the mock box (mock mode): a box too old for the takeover says so,
// an unpaired one is not offered.
func TestTakeover_BoxTooOldAndNotPaired(t *testing.T) {
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	e := newEnv(t)
	if resp, b := e.do(t, "POST", "/api/v1/system/takeover", `{"box":"main"}`, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "takeover_not_paired") {
		t.Fatalf("unpaired: %d %s", resp.StatusCode, b)
	}
	e.json(t, "PATCH", "/api/v1/boxes/main", `{"url":"192.168.1.55"}`, nil, 200, nil)
	e.json(t, "POST", "/api/v1/boxes/main/pair", `{"code":"`+peermock.Code+`"}`, nil, 200, nil)
	e.peer.Info_.API = 1
	if resp, b := e.do(t, "POST", "/api/v1/system/takeover", `{"box":"main"}`, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "takeover_box_too_old") {
		t.Fatalf("too old: %d %s", resp.StatusCode, b)
	}
	// The mock box of the current level confirms on the second ask.
	e.peer.Info_.API = peer.APILevel
	var tk takeoverTicket
	e.json(t, "POST", "/api/v1/system/takeover", `{"box":"main","password":"`+takeoverPassword+`","secrets":true}`, nil, 200, &tk)
	restore := "/api/v1/system/takeover/" + tk.ID + "/restore"
	e.json(t, "POST", restore, `{"password":"`+takeoverPassword+`"}`, nil, 202, nil)
	_, b := e.do(t, "POST", restore, `{"password":"`+takeoverPassword+`"}`, nil)
	if !strings.Contains(string(b), "secret.setting.tmdb.apiKey") || !strings.Contains(string(b), "backup.kept") {
		t.Fatalf("mock takeover preview: %s", b)
	}
}
