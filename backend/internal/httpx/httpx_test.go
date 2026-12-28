package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHostAllowed(t *testing.T) {
	allow := []string{"dreamhub.home.arpa"}
	for host, want := range map[string]bool{
		"192.168.1.55":            true,
		"192.168.1.55:8080":       true,
		"[fdb2:f390::1]:8080":     true,
		"localhost:8080":          true,
		"dreambox.local":          true,
		"dm920:8765":              true, // single-label LAN name
		"DreamBox.Local.":         true,
		"dreamhub.home.arpa:8080": true,
		"evil.example.com":        false,
		"192.168.1.55.nip.io":     false, // classic rebinding-style name
		"":                        false,
	} {
		if got := HostAllowed(host, allow); got != want {
			t.Errorf("HostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestRequestLoggingQuietsExtensionReRegistration(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	status := http.StatusOK
	h := RequestIDAndLogging(logger, time.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	do := func(method, path string) {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
	}
	do("POST", "/api/v1/extensions/register")
	if buf.Len() != 0 {
		t.Fatalf("successful re-registration logged at INFO: %s", buf.String())
	}
	do("GET", "/api/v1/status")
	if !strings.Contains(buf.String(), "/api/v1/status") {
		t.Fatalf("normal request not logged: %q", buf.String())
	}
	buf.Reset()
	status = http.StatusBadRequest
	do("POST", "/api/v1/extensions/register")
	if buf.Len() == 0 {
		t.Fatal("a failed registration must still be logged")
	}
}

func TestRequestLoggingQuietsMissingPicon(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	h := RequestIDAndLogging(logger, time.Now, http.NotFoundHandler())
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/guide/picon?ref=x", nil))
	if buf.Len() != 0 {
		t.Fatalf("missing picon logged at INFO: %s", buf.String())
	}
}

// The key of a feed is the credential in its URL: no log line may hold it,
// also not the line of a refused request (which carries more attributes).
func TestRequestLoggingRedactsTheFeedKey(t *testing.T) {
	const key = "SECRETKEYSECRETKEY1234" // the shape of a real key: 22 characters of base64url
	for _, tc := range []struct {
		path   string
		status int
		want   string
	}{
		{"/feeds/" + key + "/playlist.m3u", http.StatusOK, "/feeds/•••/playlist.m3u"},
		{"/feeds/" + key + "/epg.xml.gz", http.StatusServiceUnavailable, "/feeds/•••/epg.xml.gz"},
		{"/feeds/" + key + "/picon/x.png", http.StatusNotFound, "/feeds/•••/picon/x.png"},
		{"/feeds/" + key + "/stream/main_1~3a~0.ts", http.StatusFound, "/feeds/•••/stream/main_1~3a~0.ts"},
		{"/feeds/" + key, http.StatusNotFound, "/feeds/•••"},
		{"/feeds/" + key + "/", http.StatusNotFound, "/feeds/•••"},
		// Xtream (X2): the key is the password, in the path of a stream ...
		{"/live/7/" + key + "/123.ts", http.StatusFound, "/live/•••/•••/123.ts"},
		{"/movie/7/" + key + "/9.mkv", http.StatusNotFound, "/movie/•••/•••/9.mkv"},
		{"/series/7/" + key + "/9.mkv", http.StatusNotFound, "/series/•••/•••/9.mkv"},
		{"/timeshift/7/" + key + "/60/x/1.ts", http.StatusNotFound, "/timeshift/•••/•••/60/x/1.ts"},
		{"/live/7/" + key, http.StatusNotFound, "/live/•••/•••"},
		// ... in a path shape DreamHub does not serve ...
		{"/7/" + key + "/123", http.StatusNotFound, "/7/•••/123"},
		{"/x/" + key + "/y", http.StatusOK, "/x/•••/y"},
		// ... and in the query, which is never logged.
		{"/player_api.php", http.StatusOK, "/player_api.php"},
		{"/xmltv.php", http.StatusNotFound, "/xmltv.php"},
	} {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		h := RequestIDAndLogging(logger, time.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
		}))
		req := httptest.NewRequest("GET", tc.path+"?username=7&password="+key, nil)
		req.Header.Set("Referer", "http://box/feeds/"+key+"/playlist.m3u")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if strings.Contains(buf.String(), key) {
			t.Errorf("%s: the log holds the key: %s", tc.path, buf.String())
		}
		if !strings.Contains(buf.String(), tc.want) {
			t.Errorf("%s: want %q in the log, got %s", tc.path, tc.want, buf.String())
		}
	}
}
