package api_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/extnet"
)

const tvListManifest = `{"manifest":1,"id":"todo","name":"To do","hosts":["nas.lan"],
 "sources":[{"id":"items","http":{"url":"http://nas.lan/todo"},"every":300,"rows":{"items":"$.results","title":"$.title","line":"$.status"}}],
 "tv":{"title":{"en":"To do"},"block":"list","source":"items","start":true}}`

const tvValuesManifest = `{"manifest":1,"id":"meter","name":"Meter","hosts":["nas.lan"],
 "sources":[{"id":"power","http":{"url":"http://nas.lan/power"},"every":30,"pick":{"watts":"$.apower"}}],
 "tv":{"title":{"en":"Power"},"block":"values","source":"power","measures":[{"label":"Now","source":"power.watts","unit":"W"}]}}`

// The list and values blocks: an extension's page answers the rows of its
// source, or its figures, and is offered only to a plugin that knows the block.
func TestTV_ExtensionListAndValuesPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/power" {
			_, _ = w.Write([]byte(`{"apower": 41.5}`))
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"title":"Milk","status":"open"},{"title":"Eggs","status":"done"}]}`))
	}))
	addr := srv.Listener.Addr().String()
	testExtGuard = &extnet.Guard{
		Resolver: fakeResolver{"nas.lan": "192.168.1.41"},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		RatePerMinute: 1000,
	}
	t.Cleanup(func() { srv.Close(); testExtGuard = nil })
	e := newEnv(t)
	for _, m := range []string{tvListManifest, tvValuesManifest} {
		var create planOut
		e.json(t, "POST", "/api/v1/declarative-extensions/plan", manifestBody(m), nil, 200, &create)
		e.json(t, "POST", "/api/v1/plans/"+create.Plan.ID+"/apply", "", nil, 200, nil)
	}

	var ap tvAppPages
	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake), 200, &ap)
	if ap.find("ext-todo") >= 0 || ap.find("ext-meter") >= 0 {
		t.Fatalf("a plugin without the blocks was offered the pages: %+v", ap.Pages)
	}

	var list struct {
		Block string
		OK    bool
		Rows  []struct{ Title, Line string }
	}
	e.json(t, "GET", "/api/v1/tv/ext/todo", "", nil, 200, &list)
	if list.Block != "list" || !list.OK || len(list.Rows) != 2 || list.Rows[0].Title != "Milk" || list.Rows[1].Line != "done" {
		t.Fatalf("list: %+v", list)
	}
	var vals struct {
		Block    string
		OK       bool
		Measures []struct{ Label, Value string }
	}
	e.json(t, "GET", "/api/v1/tv/ext/meter", "", nil, 200, &vals)
	if vals.Block != "values" || !vals.OK || len(vals.Measures) != 1 || vals.Measures[0].Value != "41.5 W" {
		t.Fatalf("values: %+v", vals)
	}

	e.json(t, "GET", "/api/v1/tv/pages", "", withTV(tvHandshake+",list,values"), 200, &ap)
	if p := ap.Pages[ap.find("ext-todo")]; p.App == nil || p.App.Status.Text != "Milk" {
		t.Errorf("the list's tile line is its first row: %+v", p.App)
	}
	if p := ap.Pages[ap.find("ext-meter")]; p.App == nil || p.App.Status.Text != "Now 41.5 W" {
		t.Errorf("the values' tile line is its first figure: %+v", p.App)
	}
}
