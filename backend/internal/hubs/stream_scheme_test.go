package hubs

import (
	"net/http/httptest"
	"testing"
)

// Behind a reverse proxy the player reached DreamHub over https even though
// the proxy talks plain http to the container; the host stays the request's.
func TestRequestScheme_ForwardedProto(t *testing.T) {
	for _, c := range []struct{ header, want string }{
		{"", "http"}, {"http", "http"}, {"https", "https"}, {"HTTPS, http", "https"}, {"gopher", "http"},
	} {
		r := httptest.NewRequest("GET", "http://dreamhub.example.org/feeds/k/", nil)
		if c.header != "" {
			r.Header.Set("X-Forwarded-Proto", c.header)
		}
		rb := reqBaseOf(r)
		if rb.Scheme != c.want || rb.Host != "dreamhub.example.org" {
			t.Errorf("%q: %+v", c.header, rb)
		}
	}
}
