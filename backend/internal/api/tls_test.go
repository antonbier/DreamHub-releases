package api

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/localca"
)

func TestTLSRoutes(t *testing.T) {
	get := func(h http.HandlerFunc) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/", nil))
		return w
	}

	// HTTPS switched off.
	var off map[string]any
	w := get(handleTLS(Deps{}))
	if err := json.Unmarshal(w.Body.Bytes(), &off); err != nil || off["enabled"] != false {
		t.Fatalf("off: %s", w.Body)
	}
	if w := get(handleTLSCA(Deps{})); w.Code != http.StatusNotFound {
		t.Fatalf("CA with HTTPS off: %d", w.Code)
	}

	// On, but waiting for the clock.
	h := &localca.Holder{Port: "8766"}
	w = get(handleTLS(Deps{TLS: h}))
	var wait map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &wait)
	if wait["enabled"] != true || wait["ready"] != false || wait["port"] != "8766" {
		t.Fatalf("waiting: %s", w.Body)
	}

	// Ready.
	a, err := localca.Open(localca.Options{
		Dir: t.TempDir(), Hostname: "dm920",
		Addrs: func() []net.IP { return []net.IP{net.ParseIP("192.168.1.20")} },
		Now:   func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	h.Set(a)
	w = get(handleTLS(Deps{TLS: h}))
	var on struct {
		Ready bool `json:"ready"`
		CA    struct {
			Fingerprint string `json:"fingerprint"`
		} `json:"ca"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &on); err != nil || !on.Ready || on.CA.Fingerprint == "" {
		t.Fatalf("ready: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), "PRIVATE") {
		t.Fatal("a key in the answer")
	}

	w = get(handleTLSCA(Deps{TLS: h}))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "DreamHub-CA.crt") {
		t.Fatalf("CA: %d %v", w.Code, w.Header())
	}
	b, _ := pem.Decode(w.Body.Bytes())
	if b == nil || b.Type != "CERTIFICATE" {
		t.Fatal("not a certificate")
	}
	ca, err := x509.ParseCertificate(b.Bytes)
	if err != nil || !ca.IsCA {
		t.Fatalf("not a CA: %v", err)
	}
	if strings.Contains(w.Body.String(), "PRIVATE KEY") {
		t.Fatal("the CA download carries a key")
	}
}
