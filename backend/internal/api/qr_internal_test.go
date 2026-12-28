package api

import (
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

// stubNet answers the two network questions of lanIP for one test.
func stubNet(t *testing.T, route string, routeErr error, ifaces ...string) {
	t.Helper()
	oldRoute, oldIfaces := routeSource, interfaceAddrs
	t.Cleanup(func() { routeSource, interfaceAddrs = oldRoute, oldIfaces })
	routeSource = func() (net.IP, error) {
		if routeErr != nil {
			return nil, routeErr
		}
		return net.ParseIP(route), nil
	}
	interfaceAddrs = func() ([]net.Addr, error) {
		var out []net.Addr
		for _, c := range ifaces {
			ip, n, _ := net.ParseCIDR(c)
			n.IP = ip
			out = append(out, n)
		}
		return out, nil
	}
}

func TestReachableHost(t *testing.T) {
	stubNet(t, "192.168.10.8", nil)
	for _, host := range []string{"192.168.1.55:8765", "dm920:8765", "dreambox.local"} {
		if got := reachableHost(host); got != host {
			t.Errorf("reachableHost(%q) = %q, want unchanged", host, got)
		}
	}
	for _, host := range []string{"127.0.0.1:8765", "localhost:8765", "[::1]:8765"} {
		if got := reachableHost(host); got != "192.168.10.8:8765" {
			t.Errorf("reachableHost(%q) = %q, want the LAN address with the same port", host, got)
		}
	}
	if got := reachableHost("127.0.0.1"); got != "192.168.10.8" {
		t.Errorf("no port: %q", got)
	}
}

func TestReachableHost_NeverGivesTheLoopbackBack(t *testing.T) {
	errNoRoute := errors.New("network is unreachable")
	cases := []struct {
		name   string
		route  string
		err    error
		ifaces []string
		want   string
	}{
		{"route error, no interface", "", errNoRoute, nil, ""},
		{"route is loopback", "127.0.0.1", nil, nil, ""},
		{"route is unspecified", "0.0.0.0", nil, nil, ""},
		{"route is link-local", "169.254.3.4", nil, nil, ""},
		{"no default route, one private interface", "", errNoRoute, []string{"127.0.0.1/8", "192.168.10.8/24", "fe80::1/64"}, "192.168.10.8:8765"},
		{"no default route, same address twice", "", errNoRoute, []string{"192.168.10.8/24", "192.168.10.8/24"}, "192.168.10.8:8765"},
		{"no default route, LAN and Wi-Fi: ambiguous", "", errNoRoute, []string{"192.168.10.8/24", "192.168.20.5/24"}, ""},
		{"no default route, only a public address", "", errNoRoute, []string{"8.8.4.4/24"}, ""},
		{"route wins over interfaces", "192.168.10.8", nil, []string{"192.168.20.5/24", "10.0.0.2/8"}, "192.168.10.8:8765"},
		{"a tunnel source is a route like any", "10.77.0.2", nil, nil, "10.77.0.2:8765"},
	}
	for _, c := range cases {
		stubNet(t, c.route, c.err, c.ifaces...)
		for _, host := range []string{"127.0.0.1:8765", "[::1]:8765"} {
			if got := reachableHost(host); got != c.want {
				t.Errorf("%s, %s: got %q, want %q", c.name, host, got, c.want)
			}
		}
	}
}

func TestOriginURL_NeverLoopback(t *testing.T) {
	stubNet(t, "192.168.10.8", nil)
	r := httptest.NewRequest("GET", "/api/v1/qr.png", nil)
	r.Host = "127.0.0.1:8765"
	if got := originURL(r); got != "http://192.168.10.8:8765" {
		t.Fatalf("a loopback request names the LAN address: %s", got)
	}
	stubNet(t, "", errors.New("unreachable"))
	if got := originURL(r); got != "" {
		t.Fatalf("no LAN address: no address, never the loopback: %q", got)
	}
	r.Host = "dm920:8765"
	if got := originURL(r); got != "http://dm920:8765" {
		t.Fatalf("a host name is kept: %s", got)
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Host = "box.example.org"
	if got := originURL(r); got != "https://box.example.org" {
		t.Fatalf("behind a proxy: %s", got)
	}
}

func TestHandleQR_NoAddressIsAnErrorNotAPictureOfTheLoopback(t *testing.T) {
	stubNet(t, "", errors.New("unreachable"))
	h := handleQR(Deps{})
	get := func(host, q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/qr.png"+q, nil)
		r.Host = host
		h(w, r)
		return w
	}
	if w := get("127.0.0.1:8765", ""); w.Code != 503 || w.Header().Get("Content-Type") == "image/png" {
		t.Fatalf("loopback, no route: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("127.0.0.1:8765", "?text=https://box.example.org/dh/?a=1%26b=2%23home"); w.Code != 200 {
		t.Fatalf("an explicit address needs no route: %d", w.Code)
	}
	if w := get("dm920:8765", ""); w.Code != 200 {
		t.Fatalf("a named host: %d", w.Code)
	}
}

func TestHealth_AddressIsEmptyWithoutALANAddress(t *testing.T) {
	stubNet(t, "", errors.New("unreachable"))
	if got := LANHostPort(":8765"); got != "" {
		t.Fatalf("LANHostPort: %q", got)
	}
	stubNet(t, "192.168.10.8", nil)
	if got := LANHostPort(":8765"); got != "192.168.10.8:8765" {
		t.Fatalf("LANHostPort: %q", got)
	}
}

func TestHandleQR_TextAndSize(t *testing.T) {
	h := handleQR(Deps{})
	get := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/qr.png"+q, nil)
		r.Host = "dm920:8765"
		h(w, r)
		return w
	}
	if w := get(""); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("plain: %d", w.Code)
	}
	small, big := get("").Body.Len(), get("?size=512").Body.Len()
	if big <= small {
		t.Fatalf("size=512 gave %d bytes, the default %d", big, small)
	}
	if w := get("?text=https://dreamhub.example.org&size=400"); w.Code != 200 {
		t.Fatalf("own address: %d", w.Code)
	}
	if w := get("?text=HTTPS://Box.example.org/dh"); w.Code != 200 {
		t.Fatalf("upper-case scheme: %d", w.Code)
	}
	for _, bad := range []string{"?text=javascript:alert(1)", "?text=" + strings.Repeat("a", 201), "?text=https://", "?text=http://localhost:8765", "?text=http://[::1]:8765", "?text=http://127.0.0.1", "?text=http://0.0.0.0", "?text=http://box:99999", "?text=http://127.1:8765", "?text=http://192.168.1.999:8765", "?text=http://2130706433", "?text=http://box:", "?text=https://u:p@box.example.org", "?size=64", "?size=abc", "?size=5000"} {
		if w := get(bad); w.Code != 400 {
			t.Errorf("%s: %d, want 400", bad, w.Code)
		}
	}
}

// M-06: the pairing picture is asked for with the attempt, never the code; the code goes into the fragment on the server.
func TestHandleQR_PairingPictureUsesTheAttemptNotTheCode(t *testing.T) {
	var asked string
	h := handleQR(Deps{PairCode: func(a string) (string, bool) {
		asked = a
		return "ABCD2345", a == "att1"
	}})
	get := func(q, remote string, hdr ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/qr.png"+q, nil)
		r.Host = "dm920:8765"
		r.RemoteAddr = remote
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		h(w, r)
		return w
	}
	if w := get("?pair=att1&size=256", "127.0.0.1:4000"); w.Code != 200 || asked != "att1" {
		t.Fatalf("the plugin on the box: %d %q", w.Code, asked)
	}
	if w := get("?pair=nope", "127.0.0.1:4000"); w.Code != 404 {
		t.Errorf("unknown attempt: %d", w.Code)
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"a phone":       get("?pair=att1", "192.168.1.30:4000"),
		"through proxy": get("?pair=att1", "127.0.0.1:4000", "X-Forwarded-For", "192.168.1.30"),
	} {
		if w.Code != 403 {
			t.Errorf("%s: %d, want 403", name, w.Code)
		}
	}
	// the old way, the code in the query, is gone
	if w := get("?path=%2Fpair%23code%3DABCD2345", "127.0.0.1:4000"); w.Code != 200 || strings.Contains(w.Header().Get("Content-Type"), "json") {
		t.Errorf("an unknown parameter is ignored, and carries nothing into the picture: %d", w.Code)
	}
	// no hook wired: the pairing picture is not available
	h = handleQR(Deps{})
	if w := get("?pair=att1", "127.0.0.1:4000"); w.Code != 403 {
		t.Errorf("without a pairing manager: %d", w.Code)
	}
}

func TestPairAddress(t *testing.T) {
	for in, want := range map[string]string{
		"http://dm920:8765":      "http://dm920:8765/pair#code=ABCD2345",
		"https://box.example/dh": "https://box.example/dh/pair#code=ABCD2345",
		"https://box.example/":   "https://box.example/pair#code=ABCD2345",
	} {
		if got := pairAddress(in, "ABCD2345"); got != want || strings.Contains(strings.SplitN(got, "#", 2)[0], "ABCD") {
			t.Errorf("%s: %s", in, got)
		}
	}
}
