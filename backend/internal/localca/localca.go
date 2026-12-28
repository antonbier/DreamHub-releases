// Package localca is the box's own certificate authority, for the HTTPS
// port (docs/PLAN_LIVE_TV.md, L5). A browser gives WebCodecs, the service
// worker (installing the app) and notifications only to a secure page, and
// no public authority issues certificates for a LAN address; so the box
// makes its own CA, a person trusts it once per device, and the box signs a
// leaf for the addresses it has.
//
// The CA is name-constrained: it can only vouch for private and loopback
// addresses and for names under .local, .lan, .home.arpa and .fritz.box. A
// copy of its key taken from the box therefore cannot be used to
// impersonate a site on the internet to a device that trusts it.
package localca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	caValidity   = 10 * 365 * 24 * time.Hour
	leafValidity = 800 * 24 * time.Hour // Apple accepts at most 825 days
	// renewBefore: a leaf with less time left is made anew.
	renewBefore = 60 * 24 * time.Hour
	// backdate covers clocks that differ by a little between box and device.
	backdate = 24 * time.Hour
	// recheck: how often the box's addresses are looked at between requests.
	recheck = 30 * time.Second
)

// earliest is a date no correct clock is before: a box that has just started
// may still show 1970 before it has the time from the network, and a
// certificate made then would be "not yet valid" for every device.
var earliest = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// ErrClockNotSet: the box's clock is not set yet; try again later.
var ErrClockNotSet = errors.New("the clock is not set yet")

// Permitted names and addresses: the CA's name constraints.
var (
	permittedDomains = []string{"local", "lan", "home.arpa", "fritz.box"}
	permittedRanges  = mustCIDRs("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
		"127.0.0.0/8", "fc00::/7", "fe80::/10", "::1/128")
)

func mustCIDRs(list ...string) []*net.IPNet {
	var out []*net.IPNet
	for _, c := range list {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}

// PermittedIP: the CA may vouch for this address.
func PermittedIP(ip net.IP) bool {
	for _, n := range permittedRanges {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// PermittedName: the CA may vouch for this name.
func PermittedName(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for _, d := range permittedDomains {
		if strings.HasSuffix(name, "."+d) && len(name) > len(d)+1 {
			return true
		}
	}
	return false
}

// Unvouchable returns the entries of a list of names and addresses (the
// extra names of Options) the CA may not vouch for, so a caller can say that
// they were left out of the certificate.
func Unvouchable(list []string) []string {
	var out []string
	for _, n := range list {
		n = strings.TrimSpace(n)
		if ip := net.ParseIP(strings.Trim(n, "[]")); ip != nil {
			if !PermittedIP(ip) {
				out = append(out, n)
			}
		} else if !PermittedName(n) {
			out = append(out, n)
		}
	}
	return out
}

// Authority holds the CA and the current leaf certificate.
type Authority struct {
	dir      string
	now      func() time.Time
	hostname string
	extra    []string
	addrs    func() []net.IP

	mu      sync.Mutex
	ca      *x509.Certificate
	caKey   *ecdsa.PrivateKey
	caPEM   []byte
	leaf    *tls.Certificate
	leafIPs []string // the sorted SAN set of the current leaf
	leafDNS []string
	checked time.Time
}

// Options configure Open.
type Options struct {
	// Dir is where the CA and the leaf are kept (created, 0700).
	Dir string
	// Hostname is the box's host name; "<hostname>.local" goes into the leaf.
	Hostname string
	// ExtraNames are further names or addresses the box is opened under (a
	// router's name for it, the address of a container's host); those the CA
	// may not vouch for are left out (see Unvouchable).
	ExtraNames []string
	// Addrs lists the box's own addresses; nil means the interfaces'.
	Addrs func() []net.IP
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Open reads the CA from Dir or makes it, and makes the leaf certificate.
// ErrClockNotSet comes back while the clock is before the build date.
func Open(o Options) (*Authority, error) {
	a := &Authority{dir: o.Dir, now: o.Now, hostname: o.Hostname, extra: o.ExtraNames, addrs: o.Addrs}
	if a.now == nil {
		a.now = time.Now
	}
	if a.addrs == nil {
		a.addrs = interfaceIPs
	}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return nil, err
	}
	if a.now().Before(earliest) {
		return nil, ErrClockNotSet
	}
	if err := a.loadOrMakeCA(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ensureLeafLocked(nil); err != nil {
		return nil, err
	}
	return a, nil
}

// interfaceIPs are the addresses of the box's interfaces.
func interfaceIPs() []net.IP {
	var out []net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok {
			out = append(out, n.IP)
		}
	}
	return out
}

func (a *Authority) path(name string) string { return filepath.Join(a.dir, name) }

func (a *Authority) loadOrMakeCA() error {
	crtPEM, err1 := os.ReadFile(a.path("ca.crt"))
	keyPEM, err2 := os.ReadFile(a.path("ca.key"))
	if err1 == nil && err2 == nil {
		if ca, key, err := parsePair(crtPEM, keyPEM); err == nil && a.now().Before(ca.NotAfter.Add(-renewBefore)) {
			a.ca, a.caKey, a.caPEM = ca, key, crtPEM
			return nil
		}
		// Unreadable or about to run out: a new one (devices must trust it again).
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	now := a.now()
	tmpl := &x509.Certificate{
		SerialNumber:                randomSerial(),
		Subject:                     pkix.Name{CommonName: "DreamHub local CA", Organization: []string{"DreamHub"}},
		NotBefore:                   now.Add(-backdate),
		NotAfter:                    now.Add(caValidity),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLen:                  0,
		MaxPathLenZero:              true,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage:                 []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         permittedDomains,
		PermittedIPRanges:           permittedRanges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	crt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(a.path("ca.key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(a.path("ca.crt"), crt, 0o644); err != nil {
		return err
	}
	// The old leaf was signed by the old CA.
	_ = os.Remove(a.path("leaf.crt"))
	_ = os.Remove(a.path("leaf.key"))
	a.ca, a.caKey, a.caPEM = ca, key, crt
	return nil
}

func parsePair(crtPEM, keyPEM []byte) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cb, _ := pem.Decode(crtPEM)
	kb, _ := pem.Decode(keyPEM)
	if cb == nil || kb == nil {
		return nil, nil, errors.New("not PEM")
	}
	c, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	k, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	return c, k, nil
}

func randomSerial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return n.Add(n, big.NewInt(1))
}

// sans is what the leaf must cover now: the box's addresses the CA may
// vouch for, loopback, "<hostname>.local" and the extra names.
func (a *Authority) sans(extraIP net.IP) (ips []net.IP, dns []string) {
	seen := map[string]bool{}
	add := func(ip net.IP) {
		if ip == nil || !PermittedIP(ip) || seen[ip.String()] {
			return
		}
		seen[ip.String()] = true
		ips = append(ips, ip)
	}
	add(net.ParseIP("127.0.0.1"))
	add(net.ParseIP("::1"))
	for _, ip := range a.addrs() {
		add(ip)
	}
	add(extraIP)
	names := map[string]bool{}
	addName := func(n string) {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n != "" && PermittedName(n) && !names[n] {
			names[n] = true
			dns = append(dns, n)
		}
	}
	if h := strings.ToLower(strings.TrimSuffix(a.hostname, ".local")); h != "" && !strings.Contains(h, ".") {
		addName(h + ".local")
	}
	for _, n := range a.extra {
		// An address in the list (a container in bridge mode cannot see its
		// host's address) goes into the certificate like a found one.
		if ip := net.ParseIP(strings.Trim(strings.TrimSpace(n), "[]")); ip != nil {
			add(ip)
			continue
		}
		addName(n)
	}
	sort.Strings(dns)
	sort.Slice(ips, func(i, j int) bool { return ips[i].String() < ips[j].String() })
	return ips, dns
}

func keyOf(ips []net.IP, dns []string) ([]string, []string) {
	s := make([]string, len(ips))
	for i, ip := range ips {
		s[i] = ip.String()
	}
	return s, dns
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ensureLeafLocked makes the leaf anew when there is none, it is about to
// run out or the addresses differ. extraIP is an address a client just
// connected to (it may be new since the last look).
func (a *Authority) ensureLeafLocked(extraIP net.IP) error {
	now := a.now()
	a.checked = now
	ips, dns := a.sans(extraIP)
	ipKey, dnsKey := keyOf(ips, dns)
	if a.leaf == nil {
		if c, err := tls.LoadX509KeyPair(a.path("leaf.crt"), a.path("leaf.key")); err == nil && len(c.Certificate) > 0 {
			if x, err := x509.ParseCertificate(c.Certificate[0]); err == nil {
				c.Leaf = x
				a.leaf = &c
				a.leafIPs, a.leafDNS = ipsOf(x), x.DNSNames
			}
		}
	}
	if a.leaf != nil && a.leaf.Leaf != nil && now.Before(a.leaf.Leaf.NotAfter.Add(-renewBefore)) &&
		sameSet(a.leafIPs, ipKey) && sameSet(a.leafDNS, dnsKey) {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	notAfter := now.Add(leafValidity)
	if notAfter.After(a.ca.NotAfter) {
		notAfter = a.ca.NotAfter
	}
	cn := "DreamHub"
	if len(dns) > 0 {
		cn = dns[0]
	}
	tmpl := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"DreamHub"}},
		NotBefore:             now.Add(-backdate),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dns,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.ca, &key.PublicKey, a.caKey)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	crtPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(a.path("leaf.key"), keyPEM, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(a.path("leaf.crt"), crtPEM, 0o644); err != nil {
		return err
	}
	x, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	a.leaf = &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: x}
	a.leafIPs, a.leafDNS = ipKey, dnsKey
	return nil
}

func ipsOf(x *x509.Certificate) []string {
	out := make([]string, len(x.IPAddresses))
	for i, ip := range x.IPAddresses {
		out[i] = ip.String()
	}
	sort.Strings(out)
	return out
}

// GetCertificate is tls.Config.GetCertificate. The addresses are looked at
// every half minute, and at once when a client connects to one the leaf does
// not cover (an address that came with a new lease).
func (a *Authority) GetCertificate(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var local net.IP
	if hi != nil && hi.Conn != nil {
		if t, ok := hi.Conn.LocalAddr().(*net.TCPAddr); ok {
			local = t.IP
		}
	}
	covered := local == nil
	if !covered {
		for _, s := range a.leafIPs {
			if s == local.String() {
				covered = true
			}
		}
		if !covered && !PermittedIP(local) {
			covered = true // not one the CA can vouch for; nothing to gain by trying
		}
	}
	if !covered || a.now().Sub(a.checked) > recheck {
		if a.now().Before(earliest) {
			return a.leaf, nil
		}
		if err := a.ensureLeafLocked(local); err != nil {
			if a.leaf != nil {
				return a.leaf, nil
			}
			return nil, err
		}
	}
	return a.leaf, nil
}

// TLSConfig is the server's TLS configuration.
func (a *Authority) TLSConfig() *tls.Config {
	return &tls.Config{GetCertificate: a.GetCertificate, MinVersion: tls.VersionTLS12}
}

// Info is what a person needs to check and install the CA.
type Info struct {
	// Fingerprint is the CA's SHA-256, as "AB:CD:…".
	Fingerprint string    `json:"fingerprint"`
	NotAfter    time.Time `json:"notAfter"`
	Addresses   []string  `json:"addresses"`
	Names       []string  `json:"names"`
	// LeafNotAfter is when the certificate of the box itself runs out; it is renewed on its own.
	LeafNotAfter time.Time `json:"leafNotAfter"`
}

// Info describes the CA and the current leaf.
func (a *Authority) Info() Info {
	a.mu.Lock()
	defer a.mu.Unlock()
	in := Info{Fingerprint: Fingerprint(a.caPEM), NotAfter: a.ca.NotAfter,
		Addresses: append([]string{}, a.leafIPs...), Names: append([]string{}, a.leafDNS...)}
	if a.leaf != nil && a.leaf.Leaf != nil {
		in.LeafNotAfter = a.leaf.Leaf.NotAfter
	}
	return in
}

// CAPEM is the CA certificate, to be downloaded and trusted.
func (a *Authority) CAPEM() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]byte{}, a.caPEM...)
}

// String names the authority in a log line.
func (a *Authority) String() string { return fmt.Sprintf("local CA in %s", a.dir) }

// Holder is where the running authority is found: the HTTPS listener may
// have to wait for the clock, so the API asks the holder whether there is
// one yet. A nil Holder means HTTPS is switched off.
type Holder struct {
	// Port is the HTTPS port ("8766").
	Port string
	mu   sync.RWMutex
	a    *Authority
}

// Set stores the authority once it exists.
func (h *Holder) Set(a *Authority) {
	h.mu.Lock()
	h.a = a
	h.mu.Unlock()
}

// Get returns the authority, nil while there is none.
func (h *Holder) Get() *Authority {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.a
}

// ErrNotOurCA: a CA handed to Replace is unreadable, its key does not belong
// to it, it runs out soon, or it is not constrained to the names and
// addresses this package's own CA is (a CA without them would vouch for any
// site on the internet).
var ErrNotOurCA = errors.New("not a usable DreamHub CA")

// Export returns the CA's certificate and key as PEM, for a backup sealed
// with a password that the person asked to carry the CA
// (docs/archive/PLAN_TAKEOVER.md, T3). Never send the key anywhere else.
func (a *Authority) Export() (crtPEM, keyPEM []byte, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	keyDER, err := x509.MarshalECPrivateKey(a.caKey)
	if err != nil {
		return nil, nil, err
	}
	return append([]byte{}, a.caPEM...), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

// Fingerprint is the SHA-256 of a CA certificate in PEM, as Info shows it;
// "" when it is not one.
func Fingerprint(crtPEM []byte) string {
	b, _ := pem.Decode(crtPEM)
	if b == nil {
		return ""
	}
	sum := sha256.Sum256(b.Bytes)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	parts := make([]string, 0, 32)
	for i := 0; i+2 <= len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// Check reports whether crtPEM and keyPEM are a CA Replace would take.
func (a *Authority) Check(crtPEM, keyPEM []byte) error {
	_, _, err := a.checkPair(crtPEM, keyPEM)
	return err
}

func (a *Authority) checkPair(crtPEM, keyPEM []byte) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	ca, key, err := parsePair(crtPEM, keyPEM)
	if err != nil {
		return nil, nil, ErrNotOurCA
	}
	if !ca.IsCA || !key.PublicKey.Equal(ca.PublicKey) || !a.now().Before(ca.NotAfter.Add(-renewBefore)) {
		return nil, nil, ErrNotOurCA
	}
	if !ca.PermittedDNSDomainsCritical || len(ca.PermittedDNSDomains) == 0 || len(ca.PermittedIPRanges) == 0 {
		return nil, nil, ErrNotOurCA
	}
	for _, d := range ca.PermittedDNSDomains {
		ok := false
		for _, p := range permittedDomains {
			ok = ok || strings.EqualFold(d, p)
		}
		if !ok {
			return nil, nil, ErrNotOurCA
		}
	}
	for _, r := range ca.PermittedIPRanges {
		rOnes, rBits := r.Mask.Size()
		ok := false
		for _, p := range permittedRanges {
			pOnes, pBits := p.Mask.Size()
			ok = ok || (rBits == pBits && rOnes >= pOnes && p.Contains(r.IP))
		}
		if !ok {
			return nil, nil, ErrNotOurCA
		}
	}
	return ca, key, nil
}

// Replace makes crtPEM/keyPEM (another installation's CA, from a sealed
// backup) this one's: it writes them to the CA directory and makes a new leaf
// for this installation's own names at once, without a restart.
func (a *Authority) Replace(crtPEM, keyPEM []byte) error {
	ca, key, err := a.checkPair(crtPEM, keyPEM)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	crt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw})
	if err := os.WriteFile(a.path("ca.key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(a.path("ca.crt"), crt, 0o644); err != nil {
		return err
	}
	_ = os.Remove(a.path("leaf.crt"))
	_ = os.Remove(a.path("leaf.key"))
	a.ca, a.caKey, a.caPEM = ca, key, crt
	a.leaf, a.leafIPs, a.leafDNS = nil, nil, nil
	return a.ensureLeafLocked(nil)
}
