package hubs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func (e *libEnv) planAndApply(t *testing.T, body map[string]any, want int) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(e.srv.URL+"/api/v1/library/links/plan", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readAll(resp)
	if resp.StatusCode != want {
		t.Fatalf("plan %v: %d %s", body["op"], resp.StatusCode, data)
	}
	if want != 200 {
		return
	}
	var pl struct {
		Plan plan.Plan `json:"plan"`
	}
	if json.Unmarshal(data, &pl) != nil || pl.Plan.ID == "" {
		t.Fatalf("plan: %s", data)
	}
	// The preview changes nothing; the apply does (the caller checks both).
	e.pending = pl.Plan.ID
}

// A correction goes through a preview, changes only the list, and the list
// and the sources route see it. The mocks share no title, so the first film
// of each server is joined by hand and taken apart again.
func TestLibraryLinkCorrectionThroughTheRoutes(t *testing.T) {
	cs := libCases()
	e := newLibEnv(t, []library.Driver{cs[0].driver, cs[1].driver}, cs[0].cfg, cs[1].cfg)
	e.hub.Plans = plan.NewService(e.st, time.Now)
	e.hub.Refresh(context.Background())
	list := func() []index.Row {
		var out struct {
			Items []index.Row `json:"items"`
		}
		e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &out)
		return out.Items
	}
	sourcesOf := func(r index.Row) (n int, corrected bool) {
		var src struct {
			Sources   []index.Row `json:"sources"`
			Corrected bool        `json:"corrected"`
		}
		e.get(t, "/api/v1/library/instances/"+r.Instance+"/items/"+r.Ref+"/sources", 200, &src)
		return len(src.Sources), src.Corrected
	}
	rows := list()
	var a, b *index.Row
	for i := range rows {
		switch {
		case a == nil:
			a = &rows[i]
		case b == nil && rows[i].Instance != a.Instance:
			b = &rows[i]
		}
	}
	if a == nil || b == nil {
		t.Fatalf("no film on two servers in %d rows", len(rows))
	}
	n := len(rows)
	apply := func() {
		t.Helper()
		if _, err := e.hub.Plans.Apply(context.Background(), store.User{}, e.pending); err != nil {
			t.Fatal(err)
		}
	}

	e.planAndApply(t, map[string]any{"op": "link", "instance": a.Instance, "ref": a.Ref, "target": map[string]any{"instance": b.Instance, "ref": b.Ref}}, 200)
	if got, _ := sourcesOf(*a); got != 1 {
		t.Fatalf("a preview must not change anything: %d sources", got)
	}
	apply()
	if got, c := sourcesOf(*a); got != 2 || !c {
		t.Fatalf("after link: %d sources, corrected %v", got, c)
	}
	if got := len(list()); got != n-1 {
		t.Fatalf("one entry fewer: %d -> %d", n, got)
	}

	e.planAndApply(t, map[string]any{"op": "split", "instance": b.Instance, "ref": b.Ref}, 200)
	apply()
	if got, _ := sourcesOf(*a); got != 1 {
		t.Fatalf("after split: %d", got)
	}
	if got := len(list()); got != n {
		t.Fatalf("back to %d entries, got %d", n, got)
	}

	// Wrong requests are a 400, not a crash.
	e.planAndApply(t, map[string]any{"op": "link", "instance": a.Instance, "ref": a.Ref}, 400)
	e.planAndApply(t, map[string]any{"op": "nonsense", "instance": a.Instance, "ref": a.Ref}, 400)
}

// Watched on all (L3f): one preview names every server of a merged title; an
// offline server and one the profile may not use are skipped and said so;
// the preview changes nothing; the apply marks the rest.
func TestLibraryWatchedOnAllNamesAndSkips(t *testing.T) {
	ctx := context.Background()
	var pm *pmock.Client
	run := func(t *testing.T, offline bool, deny string) (*libEnv, []plan.Change, int) {
		t.Helper()
		pm = pmock.New()
		e := newLibEnv(t, []library.Driver{plexdriver.New(pm), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
		e.hub.Plans = plan.NewService(e.st, time.Now)
		e.hub.MayUse = func(_ store.User, kind string) bool { return kind != deny }
		e.hub.Refresh(ctx)
		var list struct {
			Items []index.Row `json:"items"`
		}
		e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &list)
		var a, b *index.Row
		for k := range list.Items {
			if list.Items[k].Watched {
				continue // the change is "mark as watched"
			}
			switch {
			case a == nil:
				a = &list.Items[k]
			case b == nil && list.Items[k].Instance != a.Instance:
				b = &list.Items[k]
			}
		}
		if a == nil || b == nil {
			t.Fatal("no unwatched film on two servers")
		}
		lc, err := e.hub.Index.PlanLink(ctx, "link", index.Ref{Instance: a.Instance, Ref: a.Ref}, &index.Ref{Instance: b.Instance, Ref: b.Ref})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.hub.Index.ApplyLink(ctx, lc); err != nil {
			t.Fatal(err)
		}
		if offline {
			e.hub.Instances.Note("jellyfin", library.ErrUnreachable)
		}
		resp, err := http.Post(e.srv.URL+"/api/v1/library/instances/"+a.Instance+"/items/"+a.Ref+"/watched/all", "application/json", bytes.NewReader([]byte(`{"watched":true}`)))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := readAll(resp)
		if resp.StatusCode != 200 {
			t.Logf("answer %s", data)
			return e, nil, resp.StatusCode
		}
		var pl struct {
			Plan plan.Plan `json:"plan"`
		}
		if err := json.Unmarshal(data, &pl); err != nil {
			t.Fatal(err)
		}
		e.pending = pl.Plan.ID
		return e, pl.Plan.Changes, 200
	}
	count := func(cs []plan.Change, typ string) (n int) {
		for _, c := range cs {
			if c.Type == typ {
				n++
			}
		}
		return
	}
	t.Run("both servers answer", func(t *testing.T) {
		e, changes, code := run(t, false, "")
		if code != 200 || count(changes, "library.watched") != 2 || count(changes, "library.watched.skipped") != 0 {
			t.Fatalf("%d, changes %d", code, len(changes))
		}
		if len(pm.Watched) != 0 {
			t.Fatal("the preview wrote")
		}
		if _, err := e.hub.Plans.Apply(ctx, store.User{}, e.pending); err != nil {
			t.Fatal(err)
		}
		if len(pm.Watched) == 0 {
			t.Error("the apply did not mark the first server")
		}
	})
	t.Run("one offline", func(t *testing.T) {
		_, changes, code := run(t, true, "")
		if code != 200 || count(changes, "library.watched") != 1 || count(changes, "library.watched.skipped") != 1 {
			t.Fatalf("%d, skipped %d", code, count(changes, "library.watched.skipped"))
		}
		for _, c := range changes {
			if c.Type == "library.watched.skipped" && fieldOf(c.Before, "reason") != skipOffline {
				t.Errorf("reason %v", c.Before)
			}
		}
	})
	t.Run("one without the right", func(t *testing.T) {
		_, changes, code := run(t, false, "jellyfin")
		if code != 200 || count(changes, "library.watched") != 1 || count(changes, "library.watched.skipped") != 1 {
			t.Fatalf("%d, changes %v", code, changes)
		}
		for _, c := range changes {
			if c.Type == "library.watched.skipped" && fieldOf(c.Before, "reason") != skipNoRight {
				t.Errorf("reason %v", c.Before)
			}
		}
	})
	t.Run("nothing to write", func(t *testing.T) {
		if _, _, code := run(t, true, "plex"); code != 409 {
			t.Errorf("every server left out: %d, want 409", code)
		}
	})
}

func fieldOf(v any, k string) string {
	m, _ := v.(map[string]any)
	s, _ := m[k].(string)
	return s
}

// One *Continue*: the same film on two servers is one entry, the newest
// copy, with the other server's position beside it; unmerged titles stay.
func TestLibraryContinueIsOneEntryPerTitle(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{plexdriver.New(pmock.New()), jellyfindriver.New(jmock.New(), "jellyfin")}, plexCfg(), jellyfinCfg())
	e.hub.Refresh(ctx)
	var list struct {
		Items []index.Row `json:"items"`
	}
	e.get(t, "/api/v1/library/items?limit=200&tab=films", 200, &list)
	var a, b, c *index.Row
	for k := range list.Items {
		r := &list.Items[k]
		switch {
		case a == nil:
			a = r
		case b == nil && r.Instance != a.Instance:
			b = r
		case c == nil && r != a && r != b:
			c = r
		}
	}
	if a == nil || b == nil || c == nil {
		t.Fatal("too few films")
	}
	lc, err := e.hub.Index.PlanLink(ctx, "link", index.Ref{Instance: a.Instance, Ref: a.Ref}, &index.Ref{Instance: b.Instance, Ref: b.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.hub.Index.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	mk := func(r *index.Row, offset, at int64) libItemView {
		return libItemView{Instance: r.Instance, Item: library.Item{Ref: r.Ref, Type: "movie", ViewOffset: offset, LastViewedAt: at}}
	}
	got := e.hub.mergeContinue(ctx, []libItemView{mk(b, 600000, 300), mk(c, 1000, 200), mk(a, 90000, 100)})
	if len(got) != 2 {
		t.Fatalf("one entry per title: %d entries", len(got))
	}
	if got[0].Instance != b.Instance || len(got[0].Also) != 1 || got[0].Also[0].Instance != a.Instance || got[0].Also[0].ViewOffset != 90000 {
		t.Errorf("the newest copy stays, the other position is kept: %+v", got[0])
	}
	if len(got[1].Also) != 0 {
		t.Errorf("an unmerged title has no other copy: %+v", got[1])
	}
}
