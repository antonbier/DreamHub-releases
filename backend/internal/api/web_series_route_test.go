package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// /series/ is a stream address of the Xtream account (/series/<user>/<pass>/<id>.<ext>) and also the
// web UI's own address (/series, /series/<id>). Reloading the series page showed a JSON 404 on the
// box (found 2026-11-10 by the smoke test); the UI's pages must reach the UI, the stream address
// must still reach the stream handler.
func TestSeriesPages_ReachTheWebUI_StreamAddressStaysXtream(t *testing.T) {
	testWebUI = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html>"))
	})
	t.Cleanup(func() { testWebUI = nil })
	e := newEnv(t)

	for _, path := range []string{"/series", "/series/", "/series/12"} {
		resp, b := e.do(t, "GET", path, "", nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "<!doctype html>") {
			t.Errorf("GET %s: want the web UI, got %d %.80s", path, resp.StatusCode, b)
		}
	}
	// A stream address with a wrong login is the door's own 404, not the UI.
	resp, b := e.do(t, "GET", "/series/1/AAAAAAAAAAAAAAAAAAAAAA/5.ts", "", nil)
	if strings.Contains(string(b), "<!doctype html>") || resp.StatusCode != http.StatusNotFound {
		t.Errorf("stream address: want the Xtream handler's 404, got %d %.80s", resp.StatusCode, b)
	}
}
