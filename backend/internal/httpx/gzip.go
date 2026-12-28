package httpx

import (
	"bufio"
	"compress/gzip"
	"errors"
	"net"
	"net/http"
	"strings"
)

// gzipMinBytes: below this a JSON answer is not worth compressing.
const gzipMinBytes = 1024

// Gzip compresses the JSON answers of GET requests under /api/ for a client
// that accepts it — the channel list alone is 650 KB of JSON, and on a phone
// over Wi-Fi that is the wait. Only application/json is touched: the event
// stream, pictures, video and a ranged read pass through unchanged.
func Gzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/") ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			r.Header.Get("Range") != "" || r.Header.Get("Upgrade") != "" {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipWriter{ResponseWriter: w}
		defer g.finish()
		next.ServeHTTP(g, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	zw      *gzip.Writer
	decided bool
	status  int
	pending []byte // the start of the body, until it is big enough to be worth it
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) WriteHeader(code int) {
	if g.status == 0 {
		g.status = code
	}
	// The decision waits for the body; headers other than the status stay
	// open until then so Content-Encoding can still be added.
	if code < 200 || code == http.StatusSwitchingProtocols {
		g.decided = true
		g.ResponseWriter.WriteHeader(code)
	}
}

func (g *gzipWriter) eligible() bool {
	h := g.Header()
	return strings.HasPrefix(h.Get("Content-Type"), "application/json") &&
		h.Get("Content-Encoding") == "" && h.Get("Content-Range") == "" &&
		g.status != http.StatusNoContent && g.status != http.StatusNotModified
}

// start sends the header, compressed or not, once the body's size is known.
func (g *gzipWriter) start(compress bool) {
	g.decided = true
	if g.status == 0 {
		g.status = http.StatusOK
	}
	if compress {
		h := g.Header()
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		h.Del("Content-Length")
		g.zw = gzip.NewWriter(g.ResponseWriter)
	}
	g.ResponseWriter.WriteHeader(g.status)
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.decided {
		if g.zw != nil {
			return g.zw.Write(p)
		}
		return g.ResponseWriter.Write(p)
	}
	if !g.eligible() {
		g.start(false)
		return g.ResponseWriter.Write(p)
	}
	g.pending = append(g.pending, p...)
	if len(g.pending) < gzipMinBytes {
		return len(p), nil
	}
	g.start(true)
	_, err := g.zw.Write(g.pending)
	g.pending = nil
	return len(p), err
}

// finish ends the answer: a short body goes out as it is.
func (g *gzipWriter) finish() {
	if !g.decided {
		g.start(false)
		if len(g.pending) > 0 {
			_, _ = g.ResponseWriter.Write(g.pending)
		}
		return
	}
	if g.zw != nil {
		_ = g.zw.Close()
	}
}

func (g *gzipWriter) Flush() {
	if !g.decided {
		g.start(g.eligible() && len(g.pending) >= gzipMinBytes)
		if g.zw != nil {
			_, _ = g.zw.Write(g.pending)
		} else if len(g.pending) > 0 {
			_, _ = g.ResponseWriter.Write(g.pending)
		}
		g.pending = nil
	}
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := g.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("httpx: underlying ResponseWriter doesn't support Hijack")
	}
	return hj.Hijack()
}
