package hubs

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The session route answers only the machine itself: any other remote
// address gets 403, before anything is read or any token made.
func TestTVSession_OnlyOnLoopback(t *testing.T) {
	h := &TVHub{} // nothing is read before the address check
	for _, addr := range []string{"192.168.1.20:5555", "10.0.0.2:1", "[2001:db8::1]:80", "172.17.0.2:4000", "garbage", ""} {
		r := httptest.NewRequest("POST", "/api/v1/tv/session", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.Session(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%q: %d, want 403", addr, w.Code)
		}
	}
}

func TestLoopbackAddresses(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:1": true, "[::1]:80": true, "127.1.2.3:9": true, "192.168.1.5:1": false} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = addr
		if got := fromLoopback(r); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}
