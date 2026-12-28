package httpx

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, path, accept, ctype, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	h := Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		_, _ = io.WriteString(w, body)
	}))
	req := httptest.NewRequest("GET", path, nil)
	if accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestGzip_CompressesBigJSONForAClientThatAcceptsIt(t *testing.T) {
	body := `{"x":"` + strings.Repeat("channel ", 2000) + `"}`
	rec := serve(t, "/api/v1/channels/all", "gzip, br", "application/json", body, nil)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("not compressed: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if string(got) != body {
		t.Fatal("the compressed body differs")
	}
	if rec.Body.Len() >= len(body)/4 {
		t.Fatalf("barely smaller: %d of %d", rec.Body.Len(), len(body))
	}
}

func TestGzip_LeavesEverythingElseAlone(t *testing.T) {
	big := strings.Repeat("x", 5000)
	for name, c := range map[string]struct {
		path, accept, ctype string
		hdr                 map[string]string
	}{
		"client does not accept": {"/api/v1/a", "", "application/json", nil},
		"not json":               {"/api/v1/a", "gzip", "text/event-stream", nil},
		"a picture":              {"/api/v1/a", "gzip", "image/png", nil},
		"outside the api":        {"/assets/a.js", "gzip", "application/json", nil},
		"a ranged read":          {"/api/v1/a", "gzip", "application/json", map[string]string{"Range": "bytes=0-9"}},
	} {
		rec := serve(t, c.path, c.accept, c.ctype, big, c.hdr)
		if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != big {
			t.Errorf("%s: touched (%q, %d bytes)", name, rec.Header().Get("Content-Encoding"), rec.Body.Len())
		}
	}
}

func TestGzip_ASmallAnswerGoesOutAsItIs(t *testing.T) {
	rec := serve(t, "/api/v1/a", "gzip", "application/json", `{"ok":true}`, nil)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("small answer changed: %v %q", rec.Header(), rec.Body.String())
	}
}
