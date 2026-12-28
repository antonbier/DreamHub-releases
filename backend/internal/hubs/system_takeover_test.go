package hubs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/peer"
)

// A takeover request is good for peer.TakeoverLife, confirmed or not, and
// the confirmed file is handed out once (docs/archive/PLAN_TAKEOVER.md, T6).
func TestTakeover_ExpiresAndIsFetchedOnce(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	h := &System{Now: func() time.Time { return now }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/peer/takeover/{id}", h.takeoverFetch)
	fetch := func(id string, token int64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/v1/peer/takeover/"+id, nil)
		r = r.WithContext(httpx.WithTokenID(httpx.WithTokenKind(r.Context(), "api"), token))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	put := func(state string) {
		h.takeover.in = &takeoverIn{id: "a", tokenID: 7, state: state, created: now, expires: now.Add(peer.TakeoverLife), file: []byte(`{"version":1}`), password: "x"}
	}

	put(takeoverStatePending)
	if w := fetch("a", 7); w.Code != http.StatusAccepted {
		t.Fatalf("pending: %d", w.Code)
	}
	now = now.Add(peer.TakeoverLife)
	if w := fetch("a", 7); w.Code != http.StatusNotFound {
		t.Fatalf("expired while pending: %d", w.Code)
	}
	if h.takeover.in != nil {
		t.Fatal("an expired request (and its password) is forgotten")
	}

	put(takeoverStateReady)
	if w := fetch("a", 8); w.Code != http.StatusNotFound {
		t.Fatalf("another token: %d", w.Code)
	}
	if w := fetch("a", 7); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ready"`) {
		t.Fatalf("ready: %d %s", w.Code, w.Body)
	}
	if w := fetch("a", 7); w.Code != http.StatusNotFound {
		t.Fatalf("second fetch: %d", w.Code)
	}

	put(takeoverStateReady)
	now = now.Add(peer.TakeoverLife + time.Second)
	if w := fetch("a", 7); w.Code != http.StatusNotFound {
		t.Fatalf("expired after the confirmation: %d", w.Code)
	}
}

// The password crosses the LAN only sealed to the box's one-time key.
func TestTakeover_PasswordSealing(t *testing.T) {
	k, err := peer.NewTakeoverKey()
	if err != nil {
		t.Fatal(err)
	}
	sp, err := peer.SealPassword(k.PublicKey().Bytes(), "a long backup password")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sp.Ciphertext), "backup password") {
		t.Fatal("the password is readable")
	}
	if pw, err := peer.OpenPassword(k, sp); err != nil || pw != "a long backup password" {
		t.Fatalf("open: %q %v", pw, err)
	}
	other, _ := peer.NewTakeoverKey()
	if _, err := peer.OpenPassword(other, sp); err == nil {
		t.Fatal("another key opens it")
	}
	sp.Ciphertext[0] ^= 1
	if _, err := peer.OpenPassword(k, sp); err == nil {
		t.Fatal("a changed ciphertext opens")
	}
}
