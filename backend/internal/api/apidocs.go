package api

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/auth"
)

// apiDocs is the interactive reference of /api/v1 (Scalar, MIT, bundled: no
// request leaves the browser for another host). The page and its two scripts
// are static and carry nothing private; the description itself stays behind
// the profile session, like every route. The library is held gzip-compressed
// (scalar.js.gz, the file dist/browser/standalone.js of @scalar/api-reference
// 1.89.0 unchanged); licence in apidocs/SCALAR_LICENSE and public/THIRD_PARTY.md.
//
//go:embed apidocs/index.html apidocs/init.js apidocs/scalar.js.gz apidocs/SCALAR_LICENSE
var apiDocs embed.FS

// apiDocsCSP lets the page use its own origin only: scripts, requests, images and
// fonts from nowhere else. Styles may be inline (the library sets them from
// script), nothing may be framed or submitted elsewhere.
const apiDocsCSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'"

func apiDocHeaders(w http.ResponseWriter, contentType, cache string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", cache)
	h.Set("Content-Security-Policy", apiDocsCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
}

func serveAPIDoc(name, contentType, cache string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := apiDocs.ReadFile("apidocs/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		apiDocHeaders(w, contentType, cache)
		w.Write(b)
	}
}

// serveAPIDocGzip serves a file held compressed: as it is to a client that
// accepts gzip (all of them), unpacked to the rest.
func serveAPIDocGzip(name, contentType, cache string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := apiDocs.ReadFile("apidocs/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		apiDocHeaders(w, contentType, cache)
		w.Header().Add("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Get("Accept-Encoding")) {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(b)
			return
		}
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		defer zr.Close()
		io.Copy(w, zr)
	}
}

// registerAPIDocs puts the page behind the door (the optional password of the
// box): the browser asks for it on the page itself and sends it along with the
// request for the description, which the page then makes. The profile session
// is added by the page's script, as the web UI does.
func registerAPIDocs(mux *http.ServeMux, d Deps) {
	door := func(h http.HandlerFunc) http.Handler { return auth.Middleware(d.Verifier, h) }
	mux.Handle("GET /api/{$}", door(serveAPIDoc("index.html", "text/html; charset=utf-8", "no-cache")))
	mux.Handle("GET /api/docs/init.js", door(serveAPIDoc("init.js", "text/javascript; charset=utf-8", "no-cache")))
	mux.Handle("GET /api/docs/scalar.js", door(serveAPIDocGzip("scalar.js.gz", "text/javascript; charset=utf-8", "public, max-age=86400")))
}

// acceptsGzip reads Accept-Encoding by its tokens and weights: "gzip;q=0"
// refuses it, "*" allows it unless gzip is named otherwise.
func acceptsGzip(header string) bool {
	star, seen, ok := false, false, false
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		allowed := true
		for _, f := range fields[1:] {
			f = strings.ToLower(strings.TrimSpace(f))
			if v, found := strings.CutPrefix(f, "q="); found {
				if q, err := strconv.ParseFloat(v, 64); err == nil && q <= 0 {
					allowed = false
				}
			}
		}
		switch name {
		case "gzip", "x-gzip":
			seen, ok = true, allowed
		case "*":
			star = allowed
		}
	}
	if seen {
		return ok
	}
	return star
}
