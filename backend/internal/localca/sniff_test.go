package localca

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sniffServer serves a handler that says whether the request came in over
// TLS, on a SniffListener with the given holder.
func sniffServer(t *testing.T, holder *Holder) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			io.WriteString(w, "tls")
			return
		}
		io.WriteString(w, "plain")
	}), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(SniffListener(ln, holder))
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

func get(t *testing.T, c *http.Client, url string) string {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestPlainPortAnswersHTTPAndHTTPS(t *testing.T) {
	a := open(t, t.TempDir(), time.Now(), ips("127.0.0.1"))
	h := &Holder{Port: "8766"}
	h.Set(a)
	addr := sniffServer(t, h)

	if got := get(t, http.DefaultClient, "http://"+addr+"/"); got != "plain" {
		t.Fatalf("http: %q", got)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(a.CAPEM())
	tc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	if got := get(t, tc, "https://"+addr+"/"); got != "tls" {
		t.Fatalf("https: %q", got)
	}
}

func TestASilentClientDoesNotHoldUpOthers(t *testing.T) {
	addr := sniffServer(t, &Holder{})
	silent, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	done := make(chan string, 1)
	go func() { done <- get(t, http.DefaultClient, "http://"+addr+"/") }()
	select {
	case got := <-done:
		if got != "plain" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a silent connection blocked the next one")
	}
}

func TestTLSIsClosedWhileThereIsNoAuthority(t *testing.T) {
	addr := sniffServer(t, &Holder{})
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	_, err := c.Get("https://" + addr + "/")
	if err == nil || strings.Contains(err.Error(), "Timeout") {
		t.Fatalf("want a closed connection, got %v", err)
	}
	if got := get(t, http.DefaultClient, "http://"+addr+"/"); got != "plain" {
		t.Fatalf("http after: %q", got)
	}
}

func TestNoHolderLeavesTheListenerAlone(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if SniffListener(ln, nil) != ln {
		t.Fatal("wrapped without a holder")
	}
}
