package mcp

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func postFrom(s *Server, addr, secret, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	r.RemoteAddr = addr
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

const ping = `{"jsonrpc":"2.0","id":1,"method":"ping"}`

// Bad tokens from one address are cut off after a few tries, with no database
// work; other addresses and a time-out are unaffected.
func TestFailedTokensAreThrottled(t *testing.T) {
	s, secret := testServer(t)
	now := time.Now()
	s.gate.now = func() time.Time { return now }

	for i := 0; i < maxFailures; i++ {
		if w := postFrom(s, "10.0.0.5:1000", "dh_wrong", ping); w.Code != 401 {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	// Blocked now — even with the right token, and without touching the store.
	w := postFrom(s, "10.0.0.5:2000", secret, ping)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("blocked address: %d", w.Code)
	}
	// Another address is not affected.
	if w := postFrom(s, "10.0.0.6:1000", secret, ping); w.Code != 200 {
		t.Errorf("other address: %d", w.Code)
	}
	// The block ends.
	now = now.Add(blockFor + time.Second)
	if w := postFrom(s, "10.0.0.5:3000", secret, ping); w.Code != 200 {
		t.Errorf("after the block: %d", w.Code)
	}
}

// A good token clears earlier failures, so a typo does not add up for ever.
func TestGoodTokenClearsFailures(t *testing.T) {
	s, secret := testServer(t)
	for round := 0; round < 3; round++ {
		for i := 0; i < maxFailures-1; i++ {
			postFrom(s, "10.0.0.5:1", "dh_wrong", ping)
		}
		if w := postFrom(s, "10.0.0.5:1", secret, ping); w.Code != 200 {
			t.Fatalf("round %d: %d", round, w.Code)
		}
	}
}

// Many addresses cannot grow the table without bound.
func TestFailTableIsBounded(t *testing.T) {
	g := newFailGate()
	for i := 0; i < 5*maxTracked; i++ {
		g.fail(fmt.Sprintf("192.0.%d.%d", i/250, i%250))
	}
	if len(g.state) > maxTracked {
		t.Errorf("table grew to %d", len(g.state))
	}
}

// A tool name from the client is echoed back only briefly.
func TestUnknownToolNameIsCut(t *testing.T) {
	s, secret := testServer(t)
	long := strings.Repeat("x", 5000)
	w := postFrom(s, "10.0.0.5:1", secret, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+long+`"}}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), strings.Repeat("x", 100)) {
		t.Errorf("long name echoed: %d len %d", w.Code, w.Body.Len())
	}
}
