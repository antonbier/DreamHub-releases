package localca

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clock(t time.Time) func() time.Time { return func() time.Time { return t } }

var base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func ips(list ...string) func() []net.IP {
	return func() []net.IP {
		var out []net.IP
		for _, s := range list {
			out = append(out, net.ParseIP(s))
		}
		return out
	}
}

func open(t *testing.T, dir string, now time.Time, addrs func() []net.IP, extra ...string) *Authority {
	t.Helper()
	a, err := Open(Options{Dir: dir, Hostname: "dm920", ExtraNames: extra, Addrs: addrs, Now: clock(now)})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// verify checks the current leaf against the CA the way a device would.
func verify(t *testing.T, a *Authority, host string, at time.Time) error {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(a.CAPEM()) {
		t.Fatal("CA does not parse")
	}
	c, err := a.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: pool, CurrentTime: at, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err
}

func TestLeafCoversTheBoxesAddressesAndNames(t *testing.T) {
	a := open(t, t.TempDir(), base, ips("192.168.1.20", "fe80::1", "8.8.8.8", "2001:db8::5"), "dreambox.fritz.box", "evil.example.com")
	for _, h := range []string{"192.168.1.20", "127.0.0.1", "dm920.local", "dreambox.fritz.box"} {
		if err := verify(t, a, h, base); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
	// Public addresses and names are left out: the CA may not vouch for them.
	in := a.Info()
	for _, s := range in.Addresses {
		if s == "8.8.8.8" || s == "2001:db8::5" {
			t.Errorf("public address %s in the certificate", s)
		}
	}
	for _, n := range in.Names {
		if n == "evil.example.com" {
			t.Errorf("foreign name in the certificate")
		}
	}
}

func TestCAIsConstrained(t *testing.T) {
	// A leaf the CA's key signs for a public name must not verify: a stolen
	// key is worth nothing against sites on the internet.
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	a.mu.Lock()
	a.extra = []string{"www.example.com"}
	orig := permittedDomains
	permittedDomains = append(append([]string{}, orig...), "example.com") // the template would accept it...
	a.leaf = nil
	err := a.ensureLeafLocked(nil)
	permittedDomains = orig
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// ...but the CA's own constraints, fixed when it was made, do not.
	if err := verify(t, a, "www.example.com", base); err == nil {
		t.Fatal("a certificate for a public name verified")
	}
}

func TestSameCAAndLeafAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	a := open(t, dir, base, ips("192.168.1.20"))
	b := open(t, dir, base.Add(time.Hour), ips("192.168.1.20"))
	if a.Info().Fingerprint != b.Info().Fingerprint {
		t.Fatal("the CA changed on restart")
	}
	ca, _ := a.GetCertificate(nil)
	cb, _ := b.GetCertificate(nil)
	if string(ca.Certificate[0]) != string(cb.Certificate[0]) {
		t.Fatal("the leaf changed on restart")
	}
}

func TestNewLeafWhenTheAddressesChange(t *testing.T) {
	dir := t.TempDir()
	cur := []string{"192.168.1.20"}
	now := base
	a, err := Open(Options{Dir: dir, Hostname: "dm920", Addrs: func() []net.IP { return ips(cur...)() }, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	fp := a.Info().Fingerprint
	cur = []string{"192.168.1.77"}
	now = base.Add(time.Minute)
	if err := verify(t, a, "192.168.1.77", now); err != nil {
		t.Fatalf("new address not covered: %v", err)
	}
	if a.Info().Fingerprint != fp {
		t.Fatal("the CA changed with the address")
	}
}

func TestClientConnectingToANewAddressGetsACoveringLeaf(t *testing.T) {
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	srv, cli := net.Pipe()
	defer srv.Close()
	defer cli.Close()
	// A connection whose local address is not in the leaf yet: fake it.
	hi := &tls.ClientHelloInfo{Conn: fakeConn{Conn: srv, local: &net.TCPAddr{IP: net.ParseIP("192.168.1.99"), Port: 8766}}}
	c, err := a.GetCertificate(hi)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ip := range c.Leaf.IPAddresses {
		if ip.String() == "192.168.1.99" {
			found = true
		}
	}
	if !found {
		t.Fatal("the new address is not in the leaf")
	}
}

type fakeConn struct {
	net.Conn
	local net.Addr
}

func (f fakeConn) LocalAddr() net.Addr { return f.local }

func TestRenewalBeforeItRunsOut(t *testing.T) {
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	first, _ := a.GetCertificate(nil)
	a.now = clock(base.Add(leafValidity - 10*24*time.Hour))
	second, _ := a.GetCertificate(nil)
	if string(first.Certificate[0]) == string(second.Certificate[0]) {
		t.Fatal("the leaf was not renewed")
	}
	if err := verify(t, a, "192.168.1.20", a.now()); err != nil {
		t.Fatal(err)
	}
}

func TestWillNotMakeCertificatesWhileTheClockIsWrong(t *testing.T) {
	_, err := Open(Options{Dir: t.TempDir(), Addrs: ips("192.168.1.20"), Now: clock(time.Unix(0, 0))})
	if !errors.Is(err, ErrClockNotSet) {
		t.Fatalf("got %v", err)
	}
}

func TestStartsRightAwayEvenWithClockSkew(t *testing.T) {
	// A device whose clock is a few hours behind still accepts the leaf.
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	if err := verify(t, a, "192.168.1.20", base.Add(-6*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestKeyFilesArePrivate(t *testing.T) {
	dir := t.TempDir()
	open(t, dir, base, ips("192.168.1.20"))
	for _, f := range []string{"ca.key", "leaf.key"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
}

func TestInfoFingerprint(t *testing.T) {
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	if got := a.Info().Fingerprint; len(got) != 32*3-1 {
		t.Fatalf("fingerprint %q", got)
	}
}

func TestServesHTTPSToAClientThatTrustsTheCA(t *testing.T) {
	a := open(t, t.TempDir(), time.Now(), ips("192.168.1.20"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }), TLSConfig: a.TLSConfig()}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(a.CAPEM())
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 5 * time.Second}
	resp, err := c.Get("https://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatalf("trusting client: %v", err)
	}
	resp.Body.Close()

	// Without the CA, the certificate is refused: the box is not trusted by default.
	plain := &http.Client{Timeout: 5 * time.Second}
	if _, err := plain.Get("https://" + ln.Addr().String() + "/"); err == nil {
		t.Fatal("an untrusting client accepted the certificate")
	}
}

// A container in bridge mode cannot see its host's address: it is named in
// the list, and goes into the certificate like a found one. Public entries
// are left out and reported.
func TestExtraAddressesAndWhatIsLeftOut(t *testing.T) {
	list := []string{"192.168.1.5", "[fd00::5]", "tower.lan", "8.8.8.8", "tower", "www.example.com"}
	a := open(t, t.TempDir(), base, ips("172.17.0.2"), list...)
	for _, h := range []string{"192.168.1.5", "fd00::5", "tower.lan"} {
		if err := verify(t, a, h, base); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
	if got := Unvouchable(list); strings.Join(got, ",") != "8.8.8.8,tower,www.example.com" {
		t.Errorf("Unvouchable = %v", got)
	}
}
