package api_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The reference page is static and needs no profile; the description it
// loads stays behind the session.
func TestAPIDocs_PageAndScriptsAreServed(t *testing.T) {
	e := newEnv(t)
	for path, want := range map[string]string{
		"/api":                "text/html",
		"/api/":               "text/html",
		"/api/docs/init.js":   "javascript",
		"/api/docs/scalar.js": "javascript",
	} {
		resp, b := e.do(t, "GET", path, "", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		if !strings.Contains(resp.Header.Get("Content-Type"), want) {
			t.Errorf("%s: content type %q", path, resp.Header.Get("Content-Type"))
		}
		if len(b) < 100 {
			t.Errorf("%s: body too small", path)
		}
	}
}

// PRINCIPLES: no external request at runtime. The page and our own starter
// may not name any other address.
func TestAPIDocs_NoExternalAddresses(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/api", "/api/docs/init.js"} {
		_, b := e.do(t, "GET", path, "", nil)
		if strings.Contains(string(b), "https://") || strings.Contains(string(b), "//cdn") {
			t.Errorf("%s names an external address", path)
		}
	}
}

func TestAPIDocs_TheDescriptionStillNeedsASession(t *testing.T) {
	e := newEnv(t)
	admin, _, _ := e.household(t)
	resp, b := e.do(t, "GET", "/api/v1/openapi.json", "", nil)
	if resp.StatusCode != 401 || !strings.Contains(string(b), "profile_required") {
		t.Errorf("without a session: %d %.80s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "GET", "/api/v1/openapi.json", "", withProfile(admin))
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"openapi"`) {
		t.Errorf("with a session: %d %.80s", resp.StatusCode, b)
	}
}

// A box with a password: the page and its scripts ask for it like everything else (the browser prompts on the page).
func TestAPIDocs_BehindTheDoor(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"alice","auth.password":"correct horse"}}`, nil)
	for _, path := range []string{"/api/", "/api/docs/init.js", "/api/docs/scalar.js"} {
		resp, _ := e.do(t, "GET", path, "", nil)
		if resp.StatusCode != 401 || resp.Header.Get("WWW-Authenticate") == "" {
			t.Errorf("%s without the password: %d, challenge %q", path, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
		resp, _ = e.do(t, "GET", path, "", func(r *http.Request) { r.SetBasicAuth("alice", "correct horse") })
		if resp.StatusCode != 200 {
			t.Errorf("%s with the password: %d", path, resp.StatusCode)
		}
	}
}

// With the web UI mounted (as on the box) /api must reach the reference, not
// the UI's catch-all (which showed its 404 page there).
func TestAPIDocs_ReachedBesideTheWebUI(t *testing.T) {
	testWebUI = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("WEBUI-CATCH-ALL"))
	})
	t.Cleanup(func() { testWebUI = nil })
	e := newEnv(t)
	for _, path := range []string{"/api", "/api/", "/api/docs/init.js", "/api/docs/scalar.js"} {
		resp, b := e.do(t, "GET", path, "", nil)
		if resp.StatusCode != 200 || strings.Contains(string(b), "WEBUI-CATCH-ALL") {
			t.Errorf("GET %s: want the reference, got %d %.40s", path, resp.StatusCode, b)
		}
	}
}

// The page may use its own origin only: the policy is on the page and on both scripts.
func TestAPIDocs_ContentSecurityPolicyAllowsOnlyItsOwnOrigin(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/api", "/api/docs/init.js", "/api/docs/scalar.js"} {
		resp, _ := e.do(t, "GET", path, "", nil)
		csp := resp.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if strings.Contains(csp, "http") || strings.Contains(csp, "*") {
			t.Errorf("%s: CSP names another origin: %q", path, csp)
		}
	}
}

// The library is held compressed: a client that accepts gzip gets it as it is, one that does not gets the script; both are the same bytes.
func TestAPIDocs_ScriptIsServedCompressedOrPlain(t *testing.T) {
	e := newEnv(t)
	get := func(ae string) (*http.Response, []byte) {
		return e.do(t, "GET", "/api/docs/scalar.js", "", func(r *http.Request) { r.Header.Set("Accept-Encoding", ae) })
	}
	resp, gz := get("gzip")
	if resp.Header.Get("Content-Encoding") != "gzip" || len(gz) > 3_000_000 || !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
		t.Fatalf("gzip client: encoding %q, vary %q, %d bytes", resp.Header.Get("Content-Encoding"), resp.Header.Get("Vary"), len(gz))
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	unpacked, _ := io.ReadAll(zr)
	resp, plain := get("identity")
	if resp.Header.Get("Content-Encoding") != "" || len(plain) < 1_000_000 || !bytes.Equal(plain, unpacked) {
		t.Errorf("plain client: encoding %q, %d bytes, same as unpacked: %v", resp.Header.Get("Content-Encoding"), len(plain), bytes.Equal(plain, unpacked))
	}
	for ae, wantGzip := range map[string]bool{
		"gzip;q=0, identity": false, "GZIP": true, "br, gzip;q=0.5": true, "*": true, "*;q=0": false,
		"deflate": false, "gzip;q=0, *": false, "x-gzip-not": false,
	} {
		resp, _ := get(ae)
		if got := resp.Header.Get("Content-Encoding") == "gzip"; got != wantGzip {
			t.Errorf("Accept-Encoding %q: gzip=%v, want %v", ae, got, wantGzip)
		}
	}
}
