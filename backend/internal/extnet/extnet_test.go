package extnet

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeResolver struct {
	mu      sync.Mutex
	answers map[string][][]string // host -> successive answers
	calls   map[string]int
}

func (f *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	seq, ok := f.answers[host]
	if !ok || len(seq) == 0 {
		return nil, errors.New("no such host")
	}
	i := f.calls[host]
	f.calls[host]++
	if i >= len(seq) {
		i = len(seq) - 1
	}
	var out []netip.Addr
	for _, s := range seq[i] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

func addrs(ss ...string) map[netip.Addr]bool {
	m := map[netip.Addr]bool{}
	for _, s := range ss {
		m[netip.MustParseAddr(s)] = true
	}
	return m
}

func TestClassify(t *testing.T) {
	own := addrs("192.168.1.2", "fd00::2")
	cases := []struct {
		addr     string
		internet bool
		want     Reason
	}{
		{"192.168.1.50", false, ReasonOK},
		{"10.0.0.5", false, ReasonOK},
		{"172.16.0.1", false, ReasonOK},
		{"172.32.0.1", false, ReasonPublic},
		{"fd12:3456::1", false, ReasonOK},
		{"fc00::1", false, ReasonOK},
		{"127.0.0.1", false, ReasonLoopback},
		{"127.0.0.1", true, ReasonLoopback},
		{"127.255.255.254", true, ReasonLoopback},
		{"::1", true, ReasonLoopback},
		{"0.0.0.0", true, ReasonUnspecified},
		{"0.1.2.3", true, ReasonReserved},
		{"::", true, ReasonUnspecified},
		{"169.254.169.254", true, ReasonLinkLocal},
		{"fe80::1", true, ReasonLinkLocal},
		{"224.0.0.1", true, ReasonLinkLocal},
		{"ff02::1", true, ReasonLinkLocal},
		{"ff05::1", true, ReasonMulticast},
		{"255.255.255.255", true, ReasonReserved},
		{"240.0.0.1", true, ReasonReserved},
		{"192.168.1.2", false, ReasonOwn},
		{"fd00::2", false, ReasonOwn},
		{"::ffff:192.168.1.2", false, ReasonOwn},   // mapped own
		{"::ffff:127.0.0.1", true, ReasonLoopback}, // mapped loopback
		{"::ffff:7f00:1", true, ReasonLoopback},    // same, hex form
		{"::ffff:169.254.169.254", true, ReasonLinkLocal},
		{"::ffff:192.168.1.50", false, ReasonOK},
		{"::ffff:8.8.8.8", false, ReasonPublic},
		{"::7f00:1", true, ReasonReserved},        // IPv4-compatible
		{"64:ff9b::7f00:1", true, ReasonLoopback}, // NAT64 of loopback
		{"64:ff9b::c0a8:102", true, ReasonOwn},    // NAT64 of own
		{"64:ff9b::a9fe:a9fe", true, ReasonLinkLocal},
		{"64:ff9b::c0a8:132", false, ReasonPublic}, // NAT64 even of private: not LAN
		{"2002:7f00:1::", true, ReasonLoopback},    // 6to4 of loopback
		{"2002:a9fe:a9fe::", true, ReasonLinkLocal},
		{"2001::1", true, ReasonReserved}, // Teredo
		{"8.8.8.8", false, ReasonPublic},
		{"8.8.8.8", true, ReasonOK},
		{"100.64.0.1", false, ReasonPublic}, // CGNAT is not LAN
		{"2606:4700::1111", false, ReasonPublic},
		{"2606:4700::1111", true, ReasonOK},
		{"fe80::1%eth0", true, ReasonZone},
	}
	for _, c := range cases {
		a, err := netip.ParseAddr(c.addr)
		if err != nil {
			t.Fatalf("%s: %v", c.addr, err)
		}
		if got := Classify(a, own, c.internet); got != c.want {
			t.Errorf("Classify(%s, internet=%v) = %q, want %q", c.addr, c.internet, got, c.want)
		}
	}
}

func TestAmbiguousName(t *testing.T) {
	for _, h := range []string{"2130706433", "0x7f000001", "0x7f.1", "127.1", "0177.0.0.1", "1.2.3", "017700000001", "2130706433."} {
		if !ambiguousName(h) {
			t.Errorf("%q should be ambiguous", h)
		}
	}
	for _, h := range []string{"plug.lan", "nas", "a1.example", "10.0.0.1x"} {
		if ambiguousName(h) {
			t.Errorf("%q should be a plain name", h)
		}
	}
}

// harness: a real server reached through a fake dial, a fake resolver.
type harness struct {
	g      *Guard
	res    *fakeResolver
	srv    *httptest.Server
	dialed []string
	mu     sync.Mutex
}

func newHarness(t *testing.T, h http.Handler, tlsSrv bool) *harness {
	t.Helper()
	hs := &harness{res: &fakeResolver{answers: map[string][][]string{
		"plug.lan":    {{"192.168.1.50"}},
		"other.lan":   {{"192.0.2.51"}},
		"evil.lan":    {{"127.0.0.1"}},
		"mixed.lan":   {{"192.168.1.50", "127.0.0.1"}},
		"meta.lan":    {{"169.254.169.254"}},
		"self.lan":    {{"192.168.1.2"}},
		"mapped.lan":  {{"::ffff:127.0.0.1"}},
		"rebind.lan":  {{"192.168.1.50"}, {"127.0.0.1"}},
		"pub.example": {{"8.8.8.8"}},
	}}}
	if tlsSrv {
		hs.srv = httptest.NewTLSServer(h)
	} else {
		hs.srv = httptest.NewServer(h)
	}
	t.Cleanup(hs.srv.Close)
	_, srvPort, _ := net.SplitHostPort(hs.srv.Listener.Addr().String())
	_ = srvPort
	hs.g = &Guard{
		Resolver: hs.res,
		Own:      func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("192.168.1.2")} },
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			hs.mu.Lock()
			hs.dialed = append(hs.dialed, addr)
			hs.mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, "tcp", hs.srv.Listener.Addr().String())
		},
	}
	return hs
}

func ok200(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("hello")) }

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err == nil {
		return ""
	}
	return "other:" + err.Error()
}

func TestDo_HostAndAddressTable(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	all := []string{"plug.lan", "other.lan", "evil.lan", "mixed.lan", "meta.lan", "self.lan", "mapped.lan", "rebind.lan", "pub.example",
		"127.0.0.1", "::1", "169.254.169.254", "192.168.1.2", "::ffff:127.0.0.1", "::ffff:7f00:1", "192.168.1.60",
		"2130706433", "0x7f000001", "127.1", "0177.0.0.1", "localhost", "fe80::1%eth0"}
	cases := []struct {
		name string
		url  string
		pol  Policy
		want string
	}{
		{"ok name", "http://plug.lan/x", Policy{Hosts: all}, ""},
		{"ok literal", "http://192.168.1.60:8080/x", Policy{Hosts: all}, ""},
		{"not listed", "http://plug.lan/x", Policy{Hosts: []string{"other.lan"}}, CodeHostNotAllow},
		{"name to loopback", "http://evil.lan/", Policy{Hosts: all}, CodeAddress},
		{"mixed answer", "http://mixed.lan/", Policy{Hosts: all}, CodeAddress},
		{"metadata name", "http://meta.lan/", Policy{Hosts: all}, CodeAddress},
		{"own via name", "http://self.lan/", Policy{Hosts: all}, CodeAddress},
		{"mapped via name", "http://mapped.lan/", Policy{Hosts: all}, CodeAddress},
		{"loopback literal", "http://127.0.0.1:80/", Policy{Hosts: all}, CodeAddress},
		{"loopback literal + internet", "http://127.0.0.1/", Policy{Hosts: all, Internet: true}, CodeAddress},
		{"v6 loopback", "http://[::1]/", Policy{Hosts: all}, CodeAddress},
		{"link-local", "http://169.254.169.254/latest/meta-data", Policy{Hosts: all, Internet: true}, CodeAddress},
		{"own literal", "http://192.168.1.2/", Policy{Hosts: all}, CodeAddress},
		{"mapped literal", "http://[::ffff:127.0.0.1]/", Policy{Hosts: all}, CodeAddress},
		{"mapped hex", "http://[::ffff:7f00:1]/", Policy{Hosts: all}, CodeAddress},
		{"zone", "http://[fe80::1%25eth0]/", Policy{Hosts: all}, CodeAddress},
		{"decimal", "http://2130706433/", Policy{Hosts: all}, CodeAddress},
		{"hex", "http://0x7f000001/", Policy{Hosts: all}, CodeAddress},
		{"short", "http://127.1/", Policy{Hosts: all}, CodeAddress},
		{"octal", "http://0177.0.0.1/", Policy{Hosts: all}, CodeAddress},
		{"localhost", "http://localhost/", Policy{Hosts: all}, CodeUnreachable}, // not in the fake resolver
		{"trailing dot listed", "http://plug.lan./x", Policy{Hosts: []string{"plug.lan"}}, ""},
		{"upper case", "http://PLUG.lan/x", Policy{Hosts: []string{"plug.lan"}}, ""},
		{"public without internet", "https://pub.example/", Policy{Hosts: all}, CodeAddress},
		{"public http with internet", "http://pub.example/", Policy{Hosts: all, Internet: true}, CodeAddress},
		{"userinfo trick", "http://plug.lan@evil.lan/", Policy{Hosts: []string{"plug.lan"}}, CodeBadRequest},
		{"userinfo plain", "http://u:p@plug.lan/", Policy{Hosts: all}, CodeBadRequest},
		{"backslash trick", `http://evil.lan\@plug.lan/`, Policy{Hosts: []string{"plug.lan"}}, CodeBadRequest + "|" + CodeHostNotAllow},
		{"scheme file", "file:///etc/passwd", Policy{Hosts: all}, CodeBadRequest},
		{"scheme gopher", "gopher://plug.lan/", Policy{Hosts: all}, CodeBadRequest},
		{"no host", "http:///x", Policy{Hosts: all}, CodeBadRequest},
		{"bad port", "http://plug.lan:99999/", Policy{Hosts: all}, CodeBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(hs.dialed)
			_, err := hs.g.Do(context.Background(), "x"+c.name, c.pol, Request{Method: "GET", URL: c.url})
			got := code(err)
			if !strings.Contains("|"+c.want+"|", "|"+got+"|") && !(c.want == "" && got == "") {
				t.Fatalf("code = %q (%v), want %q", got, err, c.want)
			}
			if c.want != "" && len(hs.dialed) != before {
				t.Fatalf("a refused request still connected: %v", hs.dialed[before:])
			}
		})
	}
}

func TestDo_ConnectsToVettedLiteral(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	resp, err := hs.g.Do(context.Background(), "e", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "GET", URL: "http://plug.lan:8080/x"})
	if err != nil || string(resp.Body) != "hello" || resp.Status != 200 {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	if len(hs.dialed) != 1 || hs.dialed[0] != "192.168.1.50:8080" {
		t.Fatalf("dialed %v: must be the vetted literal address, not the name", hs.dialed)
	}
}

func TestDo_RebindingSecondAnswer(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	p := Policy{Hosts: []string{"rebind.lan"}}
	if _, err := hs.g.Do(context.Background(), "e", p, Request{Method: "GET", URL: "http://rebind.lan/"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := hs.g.Do(context.Background(), "e", p, Request{Method: "GET", URL: "http://rebind.lan/"})
	if code(err) != CodeAddress {
		t.Fatalf("second lookup answers loopback; got %v", err)
	}
	if len(hs.dialed) != 1 {
		t.Fatalf("dialed %v", hs.dialed)
	}
}

func TestDo_OwnAddressesReadPerConnect(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	var extra atomic.Bool
	hs.g.Own = func() []netip.Addr {
		if extra.Load() {
			return []netip.Addr{netip.MustParseAddr("192.168.1.50")}
		}
		return nil
	}
	p := Policy{Hosts: []string{"plug.lan"}}
	if _, err := hs.g.Do(context.Background(), "e", p, Request{Method: "GET", URL: "http://plug.lan/"}); err != nil {
		t.Fatal(err)
	}
	extra.Store(true) // the box got a new address (DHCP) equal to the target
	if _, err := hs.g.Do(context.Background(), "e", p, Request{Method: "GET", URL: "http://plug.lan/"}); code(err) != CodeAddress {
		t.Fatalf("got %v", err)
	}
}

func TestDo_Redirects(t *testing.T) {
	var hs *harness
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://plug.lan/final", 302) })
	mux.HandleFunc("/rel", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/final", 302) })
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("final")) })
	mux.HandleFunc("/other", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://other.lan/final", 302) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", 302) })
	mux.HandleFunc("/two", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/one", 302) })
	mux.HandleFunc("/one", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/final", 302) })
	mux.HandleFunc("/three", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/two", 302) })
	mux.HandleFunc("/port", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://plug.lan:9999/final", 302) })
	mux.HandleFunc("/lit", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://127.0.0.1/final", 302) })
	mux.HandleFunc("/meta", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://169.254.169.254/x", 302) })
	mux.HandleFunc("/https", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "https://plug.lan/final", 302) })
	hs = newHarness(t, mux, false)
	p := Policy{Hosts: []string{"plug.lan", "other.lan"}}
	cases := []struct{ path, want string }{
		{"/ok", ""}, {"/rel", ""}, {"/two", ""},
		{"/three", CodeRedirect}, {"/loop", CodeRedirect},
		{"/other", CodeRedirect}, // even a listed other host: not the same host
		{"/port", CodeRedirect}, {"/lit", CodeRedirect}, {"/meta", CodeRedirect}, {"/https", CodeRedirect},
	}
	for _, c := range cases {
		_, err := hs.g.Do(context.Background(), "e"+c.path, p, Request{Method: "GET", URL: "http://plug.lan" + c.path})
		if code(err) != c.want {
			t.Errorf("%s: got %v, want %q", c.path, err, c.want)
		}
	}
	for _, d := range hs.dialed {
		if strings.HasPrefix(d, "127.") || strings.HasPrefix(d, "169.254.") || strings.HasPrefix(d, "192.0.2.51") {
			t.Errorf("connected to a redirect target: %s", d)
		}
	}
}

func TestDo_Caps(t *testing.T) {
	t.Run("response at the cap is fine, one byte more is not", func(t *testing.T) {
		hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := 64 << 10
			if r.URL.Path == "/big" {
				n++
			}
			_, _ = w.Write([]byte(strings.Repeat("a", n)))
		}), false)
		p := Policy{Hosts: []string{"plug.lan"}}
		resp, err := hs.g.Do(context.Background(), "a", p, Request{Method: "GET", URL: "http://plug.lan/edge"})
		if err != nil || len(resp.Body) != 64<<10 {
			t.Fatalf("edge: %v", err)
		}
		if _, err := hs.g.Do(context.Background(), "a", p, Request{Method: "GET", URL: "http://plug.lan/big"}); code(err) != CodeTooLarge {
			t.Fatalf("big: %v", err)
		}
	})
	t.Run("endless body", func(t *testing.T) {
		hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			chunk := []byte(strings.Repeat("a", 4096))
			for i := 0; i < 1000; i++ {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}), false)
		_, err := hs.g.Do(context.Background(), "a", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "GET", URL: "http://plug.lan/"})
		if code(err) != CodeTooLarge {
			t.Fatalf("%v", err)
		}
	})
	t.Run("request body", func(t *testing.T) {
		hs := newHarness(t, http.HandlerFunc(ok200), false)
		_, err := hs.g.Do(context.Background(), "a", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "POST", URL: "http://plug.lan/", Body: make([]byte, 64<<10+1)})
		if code(err) != CodeTooLarge {
			t.Fatalf("%v", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }), false)
		defer close(release)
		hs.g.Timeout = 100 * time.Millisecond
		start := time.Now()
		_, err := hs.g.Do(context.Background(), "a", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "GET", URL: "http://plug.lan/"})
		if code(err) != CodeTimeout || time.Since(start) > 2*time.Second {
			t.Fatalf("%v after %v", err, time.Since(start))
		}
	})
	t.Run("slow body counts to the same timeout", func(t *testing.T) {
		release := make(chan struct{})
		hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("x"))
			w.(http.Flusher).Flush()
			<-release
		}), false)
		defer close(release)
		hs.g.Timeout = 150 * time.Millisecond
		_, err := hs.g.Do(context.Background(), "a", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "GET", URL: "http://plug.lan/"})
		if code(err) != CodeTimeout {
			t.Fatalf("%v", err)
		}
	})
}

func TestDo_RateLimit(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	now := time.Unix(1000, 0)
	hs.g.Now = func() time.Time { return now }
	p := Policy{Hosts: []string{"plug.lan"}}
	do := func(id string) error {
		_, err := hs.g.Do(context.Background(), id, p, Request{Method: "GET", URL: "http://plug.lan/"})
		return err
	}
	for i := 0; i < 20; i++ {
		if err := do("a"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	err := do("a")
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeRateLimited || e.RetryAfter <= 0 || e.RetryAfter > time.Minute {
		t.Fatalf("21st: %v", err)
	}
	if err := do("b"); err != nil {
		t.Fatalf("another extension must not share the limit: %v", err)
	}
	now = now.Add(61 * time.Second)
	if err := do("a"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
	// Refused-by-policy requests (no connection) must not eat the budget...
	// ...but failed connections do count, so a broken host cannot be hammered.
	hs.g.RatePerMinute = 2
	for i := 0; i < 2; i++ {
		_, _ = hs.g.Do(context.Background(), "c", Policy{Hosts: []string{"evil.lan"}}, Request{Method: "GET", URL: "http://evil.lan/"})
	}
	if err := do("c"); code(err) != CodeRateLimited {
		t.Fatalf("failed attempts count: %v", err)
	}
}

func TestDo_Concurrency(t *testing.T) {
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
	}), false)
	hs.g.Timeout = 5 * time.Second
	hs.g.RatePerMinute = 100
	p := Policy{Hosts: []string{"plug.lan"}}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = hs.g.Do(context.Background(), "e"+string(rune('a'+i)), p, Request{Method: "GET", URL: "http://plug.lan/"})
		}(i)
	}
	for i := 0; i < 4; i++ {
		<-started
	}
	_, err := hs.g.Do(context.Background(), "z", p, Request{Method: "GET", URL: "http://plug.lan/"})
	if code(err) != CodeBusy {
		t.Fatalf("5th in flight: %v", err)
	}
	close(release)
	wg.Wait()
	if _, err := hs.g.Do(context.Background(), "z", p, Request{Method: "GET", URL: "http://plug.lan/"}); err != nil {
		t.Fatalf("after release: %v", err)
	}
}

func TestDo_MethodsAndHeaders(t *testing.T) {
	var gotAuth, gotX, gotHost string
	hs := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotX, gotHost = r.Header.Get("Authorization"), r.Header.Get("X-Token"), r.Host
		_, _ = w.Write([]byte(r.Method))
	}), false)
	p := Policy{Hosts: []string{"plug.lan"}}
	for _, m := range []string{"GET", "POST", "PUT"} {
		resp, err := hs.g.Do(context.Background(), "m", p, Request{Method: m, URL: "http://plug.lan/", Header: map[string]string{"Authorization": "Bearer s3cret", "X-Token": "t"}})
		if err != nil || string(resp.Body) != m {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if gotAuth != "Bearer s3cret" || gotX != "t" || gotHost != "plug.lan" {
		t.Fatalf("headers %q %q host %q", gotAuth, gotX, gotHost)
	}
	for _, m := range []string{"DELETE", "PATCH", "CONNECT", "TRACE", "get", ""} {
		if _, err := hs.g.Do(context.Background(), "m", p, Request{Method: m, URL: "http://plug.lan/"}); code(err) != CodeBadRequest {
			t.Errorf("method %q: %v", m, err)
		}
	}
	for _, h := range []string{"Host", "Cookie", "X-Forwarded-For", "Transfer-Encoding", "Content-Length", "Connection", "Proxy-Authorization"} {
		if _, err := hs.g.Do(context.Background(), "m", p, Request{Method: "GET", URL: "http://plug.lan/", Header: map[string]string{h: "evil.lan"}}); code(err) != CodeBadRequest {
			t.Errorf("header %q: %v", h, err)
		}
	}
	if _, err := hs.g.Do(context.Background(), "m", p, Request{Method: "GET", URL: "http://plug.lan/", Header: map[string]string{"X-A": "v\r\nHost: evil"}}); code(err) != CodeBadRequest {
		t.Errorf("CRLF: %v", err)
	}
}

func TestDo_ErrorsDoNotLeakSecrets(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	for _, u := range []string{"http://evil.lan/x?key=SECRET123", "http://nope.lan/x?key=SECRET123"} {
		hs.res.answers["nope.lan"] = nil
		_, err := hs.g.Do(context.Background(), "l", Policy{Hosts: []string{"evil.lan", "nope.lan"}}, Request{Method: "GET", URL: u, Header: map[string]string{"Authorization": "SECRET123"}})
		if err == nil || strings.Contains(err.Error(), "SECRET123") {
			t.Fatalf("%v", err)
		}
	}
}

func TestDo_HTTPSVerification(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), true)
	p := Policy{Hosts: []string{"plug.lan"}}
	_, err := hs.g.Do(context.Background(), "t", p, Request{Method: "GET", URL: "https://plug.lan/"})
	if code(err) != CodeUnreachable {
		t.Fatalf("self-signed must fail by default: %v", err)
	}
	p.SelfSigned = true
	resp, err := hs.g.Do(context.Background(), "t", p, Request{Method: "GET", URL: "https://plug.lan/"})
	if err != nil || string(resp.Body) != "hello" {
		t.Fatalf("accepted self-signed: %v", err)
	}
	_ = tls.VersionTLS12
}

func TestDo_IgnoresEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	if _, err := hs.g.Do(context.Background(), "p", Policy{Hosts: []string{"plug.lan"}}, Request{Method: "GET", URL: "http://plug.lan/"}); err != nil {
		t.Fatal(err)
	}
	if len(hs.dialed) != 1 || hs.dialed[0] != "192.168.1.50:80" {
		t.Fatalf("dialed %v", hs.dialed)
	}
}

func TestDo_PublicHTTPSWithInternet(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), true)
	p := Policy{Hosts: []string{"pub.example"}, Internet: true, SelfSigned: true}
	if _, err := hs.g.Do(context.Background(), "i", p, Request{Method: "GET", URL: "https://pub.example/"}); err != nil {
		t.Fatal(err)
	}
}

// X10: the rate table is keyed by whatever id the caller gives (a probe of an
// assistant-written manifest brings its own), so it must not grow without
// bound: keys whose window has passed are forgotten.
func TestDo_RateTableForgetsIdleKeys(t *testing.T) {
	hs := newHarness(t, http.HandlerFunc(ok200), false)
	now := time.Unix(1000, 0)
	hs.g.Now = func() time.Time { return now }
	p := Policy{Hosts: []string{"plug.lan"}}
	for i := 0; i < 600; i++ {
		id := "probe-" + strconv.Itoa(i)
		if _, err := hs.g.Do(context.Background(), id, p, Request{Method: "GET", URL: "http://plug.lan/"}); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		now = now.Add(time.Second) // 600 s in all: most windows are long over
	}
	hs.g.mu.Lock()
	n := len(hs.g.hits)
	hs.g.mu.Unlock()
	if n > 100 {
		t.Fatalf("the rate table kept %d keys of idle callers", n)
	}
}
