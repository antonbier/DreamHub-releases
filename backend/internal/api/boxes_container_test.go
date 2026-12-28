package api_test

import (
	"net/http"
	"strings"
	"testing"

	peermock "github.com/antonbier/DreamHub/backend/internal/peer/mock"
)

// In the container image the first box is reached by address like any other:
// the setup assistant shows and sets its address, and it is not "full".
func TestBoxes_ContainerFirstBoxAddressIsSetInTheAssistant(t *testing.T) {
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	e := newEnv(t)

	var l boxList
	e.json(t, "GET", "/api/v1/boxes", "", nil, 200, &l)
	if len(l.Boxes) != 1 || l.Boxes[0].Full {
		t.Fatalf("the first box is not the machine DreamHub runs on: %+v", l.Boxes)
	}
	e.json(t, "PATCH", "/api/v1/boxes/main", `{"url":"192.168.1.55","username":"root","password":"pw"}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/boxes", "", nil, 200, &l)
	if l.Boxes[0].URL != "http://192.168.1.55" || !l.Boxes[0].HasPassword {
		t.Errorf("address and login are kept: %+v", l.Boxes[0])
	}
	// A box that does not answer is refused, the saved address stays.
	if resp, _ := e.do(t, "PATCH", "/api/v1/boxes/main", `{"url":"dead.lan"}`, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an unreachable address is refused: %d", resp.StatusCode)
	}
	// Still the machine's admin: the container's own routes keep working.
	e.json(t, "GET", "/api/v1/admin/self-update", "", nil, 200, nil)
}

func TestBoxes_FirstBoxAddressStaysInTheConfigurationOutsideTheContainer(t *testing.T) {
	e := newEnv(t)
	var l boxList
	e.json(t, "GET", "/api/v1/boxes", "", nil, 200, &l)
	if !l.Boxes[0].Full || l.Boxes[0].URL != "" {
		t.Fatalf("%+v", l.Boxes[0])
	}
}

// The container's first box can be paired with the DreamHub running on that
// box (docs/archive/PLAN_TAKEOVER.md, T5): two real DreamHubs over HTTP, the box an
// ordinary installation, the hub the container image. The entry stays the
// container's own machine for its admin routes.
func TestBoxes_ContainerPairsItsFirstBox(t *testing.T) {
	realPeer = true
	t.Cleanup(func() { realPeer = false })
	target := newEnv(t)
	// The box has a login, as one on a LAN would.
	target.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"alice","auth.password":"correct horse"}}`, nil)
	basic := func(r *http.Request) { r.SetBasicAuth("alice", "correct horse") }
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	hub := newEnv(t)

	var code struct{ Code string }
	target.json(t, "POST", "/api/v1/peer/code", "", basic, 200, &code)
	// No address saved yet and none given: nothing to derive the DreamHub's from.
	if resp, b := hub.do(t, "POST", "/api/v1/boxes/main/pair", `{"code":"`+code.Code+`"}`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("pairing without any address: %d %s", resp.StatusCode, b)
	}
	hub.json(t, "POST", "/api/v1/boxes/main/pair", `{"code":"`+code.Code+`","url":"`+target.srv.URL+`"}`, nil, 200, nil)

	var l firstBoxPairing
	hub.json(t, "GET", "/api/v1/boxes", "", nil, 200, &l)
	if !l.Boxes[0].Paired || l.Boxes[0].PeerURL != target.srv.URL || l.Boxes[0].Full {
		t.Fatalf("the first box after pairing: %+v", l.Boxes[0])
	}
	if bv := hub.boxView(t, "main", nil); bv.Peer == nil || bv.Peer.State != "ok" || bv.Peer.Compat != "ok" {
		t.Fatalf("the box's DreamHub answers: %+v", bv.Peer)
	}
	// The pairing left a "Hub: …" token on the box.
	var tokens struct {
		Tokens []struct {
			ID   int64
			Name string
		}
	}
	target.json(t, "GET", "/api/v1/tokens", "", basic, 200, &tokens)
	if len(tokens.Tokens) != 1 || !strings.HasPrefix(tokens.Tokens[0].Name, "Hub: ") {
		t.Fatalf("tokens on the box: %+v", tokens)
	}
	// Still the container's own machine for its admin routes.
	hub.json(t, "GET", "/api/v1/admin/self-update", "", nil, 200, nil)

	// The pairing survives a restart: it is on the box's row.
	if b, ok := hub.app.Boxes.Get("main"); !ok || !b.Local || b.PeerToken == "" {
		t.Fatalf("registry entry: local=%v paired=%v", b.Local, b.PeerToken != "")
	}
	rows, err := hub.store.Boxes(t.Context())
	if err != nil || rows[0].PeerURL != target.srv.URL || rows[0].PeerToken == "" {
		t.Fatalf("saved row: %v %+v", err, rows)
	}

	// Revoked on the box: said so; unpairing works.
	target.json(t, "DELETE", "/api/v1/tokens/"+itoa(tokens.Tokens[0].ID), "", basic, 204, nil)
	if bv := hub.boxView(t, "main", nil); bv.Peer == nil || bv.Peer.State != "revoked" {
		t.Errorf("a revoked token: %+v", bv.Peer)
	}
	hub.json(t, "DELETE", "/api/v1/boxes/main/pair", "", nil, 200, nil)
	if bv := hub.boxView(t, "main", nil); bv.Paired || bv.Peer != nil {
		t.Errorf("after unpairing: %+v", bv)
	}
	if b, _ := hub.app.Boxes.Get("main"); !b.Local {
		t.Error("unpairing keeps the entry local")
	}
}

// Without an address of its own the DreamHub's is the box's WebControl host
// on DreamHub's port.
func TestBoxes_ContainerFirstBoxPeerAddressFromWebControl(t *testing.T) {
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	e := newEnv(t)
	e.json(t, "PATCH", "/api/v1/boxes/main", `{"url":"192.168.1.55"}`, nil, 200, nil)
	e.json(t, "POST", "/api/v1/boxes/main/pair", `{"code":"`+peermock.Code+`"}`, nil, 200, nil)
	var l firstBoxPairing
	e.json(t, "GET", "/api/v1/boxes", "", nil, 200, &l)
	if !l.Boxes[0].Paired || l.Boxes[0].PeerURL != "http://192.168.1.55:8765" {
		t.Fatalf("%+v", l.Boxes[0])
	}
}

type firstBoxPairing struct {
	Boxes []struct {
		Paired, Full bool
		PeerURL      string `json:"peerUrl"`
	} `json:"boxes"`
}
