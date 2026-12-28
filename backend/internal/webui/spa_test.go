package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// A small fake build, independent of whether `npm run build` has actually
// run — real fixtures live in internal/webui/dist (see embed.go).
func fakeDist() fstest.MapFS {
	return fstest.MapFS{
		"index.html":            {Data: []byte("<html>shell</html>")},
		"assets/app-abc123.js":  {Data: []byte("console.log('app')")},
		"assets/app-abc123.css": {Data: []byte("body{}")},
		"sw.js":                 {Data: []byte("self.addEventListener('fetch', () => {})")},
		"manifest.webmanifest":  {Data: []byte(`{"name":"DreamHub"}`)},
	}
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestHandler_ServesIndexAtRoot(t *testing.T) {
	rec := get(t, HandlerFS(fakeDist()), "/")
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>shell</html>" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestHandler_ServesRealAsset(t *testing.T) {
	rec := get(t, HandlerFS(fakeDist()), "/assets/app-abc123.js")
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log('app')" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestHandler_FallsBackToIndexForClientRoutes(t *testing.T) {
	for _, p := range []string{"/timers", "/media", "/settings", "/discovery"} {
		rec := get(t, HandlerFS(fakeDist()), p)
		if rec.Code != http.StatusOK || rec.Body.String() != "<html>shell</html>" {
			t.Fatalf("%s: got %d %q, want the SPA shell (vue-router client routes must resolve server-side)", p, rec.Code, rec.Body.String())
		}
	}
}

func TestHandler_MissingAssetIs404NotFallback(t *testing.T) {
	// A broken/stale asset reference must 404, not silently return the SPA
	// shell with a 200 — see Handler's doc comment.
	rec := get(t, HandlerFS(fakeDist()), "/assets/does-not-exist.js")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", rec.Code)
	}
}

// The installable app: the service worker and the shell are revalidated on
// every load (or an installed app keeps an old build), the manifest gets its
// own MIME type (absent from Go's table and from the box).
func TestHandler_InstallableAppHeaders(t *testing.T) {
	h := HandlerFS(fakeDist())
	for _, p := range []string{"/", "/timers", "/sw.js"} {
		if got := get(t, h, p).Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control %q, want no-cache", p, got)
		}
	}
	// A hashed file name is one content for good: kept without asking (report B04).
	for _, p := range []string{"/assets/app-abc123.js", "/assets/app-abc123.css"} {
		if got := get(t, h, p).Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control %q, want immutable", p, got)
		}
	}
	// ...but a missing file must not be kept, and nothing outside assets/ is immutable.
	if got := get(t, h, "/assets/gone-abc123.js").Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("a 404 under assets/ was marked %q", got)
	}
	if got := get(t, h, "/manifest.webmanifest").Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("manifest was marked %q", got)
	}
	rec := get(t, h, "/manifest.webmanifest")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestHandler_RefusesBeingFramed(t *testing.T) {
	rec := get(t, HandlerFS(fakeDist()), "/")
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("headers: %v", rec.Header())
	}
}

// Every file of a frontend build must be in the binary — Go's embed leaves
// out names starting with "_" or "." unless told otherwise (a blank page on
// the box once, 2026-10-25).
func TestDist_EmbedsEveryFileOfTheBuild(t *testing.T) {
	err := filepath.WalkDir("dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(filepath.ToSlash(p), "dist/")
		if _, err := fs.Stat(FS(), rel); err != nil {
			t.Errorf("%s is on disk but not embedded", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
