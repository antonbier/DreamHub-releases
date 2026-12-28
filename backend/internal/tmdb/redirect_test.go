package tmdb

import (
	"net/http"
	"net/url"
	"testing"
)

func TestRedirectsStayOnTheSameHostOverHTTPS(t *testing.T) {
	via := func(u string) []*http.Request {
		p, _ := url.Parse(u)
		return []*http.Request{{URL: p}}
	}
	to := func(u string) *http.Request {
		p, _ := url.Parse(u)
		return &http.Request{URL: p}
	}
	if err := sameHostRedirects(to("https://image.tmdb.org/t/p/w185/b.jpg"), via("https://image.tmdb.org/t/p/w185/a.jpg")); err != nil {
		t.Errorf("same host: %v", err)
	}
	for name, target := range map[string]string{
		"another host":      "https://evil.example/x.jpg",
		"plain http":        "http://image.tmdb.org/t/p/w185/b.jpg",
		"a look-alike host": "https://image.tmdb.org.evil.example/x.jpg",
	} {
		if err := sameHostRedirects(to(target), via("https://image.tmdb.org/t/p/w185/a.jpg")); err != http.ErrUseLastResponse {
			t.Errorf("%s must not be followed: %v", name, err)
		}
	}
	if err := sameHostRedirects(to("https://image.tmdb.org/b.jpg"), append(via("https://image.tmdb.org/a.jpg"), via("https://image.tmdb.org/a2.jpg")[0], via("https://image.tmdb.org/a3.jpg")[0])); err != http.ErrUseLastResponse {
		t.Error("a long chain stops")
	}
}
