package localca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"testing"
	"time"
)

// Takeover T3 (docs/archive/PLAN_TAKEOVER.md): another installation's CA replaces
// this one's, and the leaf is made anew for this installation's own names.

func TestReplaceTakesAnotherInstallationsCA(t *testing.T) {
	box := open(t, t.TempDir(), base, ips("192.168.1.20"))
	dir := t.TempDir()
	container, err := Open(Options{Dir: dir, Hostname: "unraid", Addrs: ips("192.168.1.30"), Now: clock(base)})
	if err != nil {
		t.Fatal(err)
	}
	crt, key, err := box.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := container.Replace(crt, key); err != nil {
		t.Fatal(err)
	}
	if container.Info().Fingerprint != box.Info().Fingerprint || Fingerprint(crt) != box.Info().Fingerprint {
		t.Fatal("the CA was not taken over")
	}
	// A device that trusts the box's CA trusts the container's leaf.
	if err := verify(t, box, "unraid.local", base); err == nil {
		t.Fatal("the box's own leaf must not cover the container's name")
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(box.CAPEM())
	leaf, _ := container.GetCertificate(nil)
	for _, h := range []string{"unraid.local", "192.168.1.30"} {
		if _, err := leaf.Leaf.Verify(x509.VerifyOptions{DNSName: h, Roots: pool, CurrentTime: base, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
	// It stays after a restart.
	again, err := Open(Options{Dir: dir, Hostname: "unraid", Addrs: ips("192.168.1.30"), Now: clock(base)})
	if err != nil || again.Info().Fingerprint != box.Info().Fingerprint {
		t.Fatalf("after a restart: %v", err)
	}
}

func selfSignedCA(t *testing.T, constrain bool, notAfter time.Time) ([]byte, []byte) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: randomSerial(), Subject: pkix.Name{CommonName: "Not ours"},
		NotBefore: base.Add(-time.Hour), NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	if constrain {
		tmpl.PermittedDNSDomainsCritical = true
		tmpl.PermittedDNSDomains = []string{"local", "example.com"}
		tmpl.PermittedIPRanges = permittedRanges
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalECPrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
}

func TestReplaceRefusesWhatIsNotOurs(t *testing.T) {
	a := open(t, t.TempDir(), base, ips("192.168.1.20"))
	before := a.Info().Fingerprint
	other := open(t, t.TempDir(), base, ips("192.168.1.21"))
	otherCrt, _, _ := other.Export()
	_, ownKey, _ := a.Export()
	unconstrainedCrt, unconstrainedKey := selfSignedCA(t, false, base.Add(5*365*24*time.Hour))
	wideCrt, wideKey := selfSignedCA(t, true, base.Add(5*365*24*time.Hour))
	oldCrt, oldKey := selfSignedCA(t, false, base.Add(24*time.Hour))
	cases := []struct {
		name     string
		crt, key []byte
	}{
		{"garbage", []byte("x"), []byte("y")},
		{"a key that is not the certificate's", otherCrt, ownKey},
		{"no name constraints", unconstrainedCrt, unconstrainedKey},
		{"a public domain in the constraints", wideCrt, wideKey},
		{"about to run out", oldCrt, oldKey},
	}
	for _, c := range cases {
		if err := a.Replace(c.crt, c.key); !errors.Is(err, ErrNotOurCA) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if a.Info().Fingerprint != before {
		t.Fatal("a refused CA changed the authority")
	}
}
