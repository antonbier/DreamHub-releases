package hubs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A playlist added in the Providers tab is searched like a Netcast source:
// the result names the provider, opens the Channels screen at "p:<id>", and
// carries neither the address nor the login. Adult channels stay out for a
// profile without the permission, and a removed provider is gone at once.
func TestSearchStoredProviders(t *testing.T) {
	h, _ := providerHub(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("#EXTM3U\n#EXTINF:-1 group-title=\"News\",Alpha News\nhttp://s.example/a.ts\n#EXTINF:-1 group-title=\"XXX Adult\",Alpha Night\nhttp://s.example/b.ts\n"))
	}))
	defer srv.Close()
	login := strings.Replace(srv.URL, "http://", "http://user:s3cret@", 1) + "/l.m3u?token=abc"
	rec := callProviders(h, h.addIPTVProvider, "POST", "/x", `{"kind":"playlist","name":"Mine","url":"`+login+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	n := &Netcast{Channels: h}
	ctx := context.Background()

	out, err := n.Search(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Title != "Alpha News" || out[0].Subtitle != "Mine" {
		t.Fatalf("got %+v", out)
	}
	if !strings.Contains(out[0].Path, "source=p%3A") {
		t.Errorf("path %q", out[0].Path)
	}
	for _, r := range out {
		if strings.Contains(r.Path+r.Title+r.Subtitle, "s3cret") || strings.Contains(r.Path+r.Subtitle, "abc") {
			t.Fatalf("search leaks the login: %+v", r)
		}
	}

	h.Store.DeleteIPTVProvider(ctx, 1)
	if out, _ := n.Search(ctx, "alpha"); len(out) != 0 {
		t.Errorf("removed provider still searched: %+v", out)
	}
}
