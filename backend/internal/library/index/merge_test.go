package index

import (
	"context"
	"errors"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

func twoServers(t *testing.T) *Index {
	t.Helper()
	x, _ := newIndex(t)
	ctx := context.Background()
	a := &fake{films: []library.Item{
		{Ref: "a1", Type: "movie", Title: "Alien", Year: 1979, IDs: []string{"tmdb:348", "imdb:tt0078748"}},
		{Ref: "a2", Type: "movie", Title: "Brazil", Year: 1985, IDs: []string{"tmdb:68"}},
		{Ref: "a3", Type: "movie", Title: "Carrie", Year: 2013}, // no id
		{Ref: "a4", Type: "show", Title: "Dark", Year: 2017, IDs: []string{"tvdb:334824"}},
	}}
	b := &fake{films: []library.Item{
		{Ref: "b1", Type: "movie", Title: "Alien (1979)", Year: 1979, IDs: []string{"tmdb:348"}, ViewOffset: 5},
		{Ref: "b3", Type: "movie", Title: "Carrie", Year: 2013}, // same title, year, no id: never merged
		{Ref: "b4", Type: "show", Title: "Dark", Year: 2017, IDs: []string{"tvdb:334824"}},
		{Ref: "b5", Type: "movie", Title: "Dark", Year: 2017, IDs: []string{"tmdb:334824"}}, // same number, other namespace and kind
	}}
	if err := x.Sweep(ctx, Instance{ID: "plex-a", Driver: a}); err != nil {
		t.Fatal(err)
	}
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: b}); err != nil {
		t.Fatal(err)
	}
	return x
}

func titleList(p Page) []string {
	var out []string
	for _, r := range p.Items {
		out = append(out, r.Title+"/"+r.Instance)
	}
	return out
}

func TestMergedListShowsOneRowPerTitleWithItsSources(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	p, err := x.List(ctx, Query{Merge: true})
	if err != nil {
		t.Fatal(err)
	}
	// 8 rows on the servers; Alien and Dark are on both: 6 entries.
	if p.Total != 6 || len(p.Items) != 6 {
		t.Fatalf("total %d, items %v", p.Total, titleList(p))
	}
	for _, r := range p.Items {
		switch r.Title {
		case "Alien", "Dark":
			if r.Kind == "film" && r.Title == "Dark" {
				continue
			}
			if len(r.Sources) != 2 {
				t.Errorf("%s: sources %+v", r.Title, r.Sources)
			}
		case "Carrie":
			if len(r.Sources) != 1 {
				t.Errorf("Carrie must stay two entries without an id: %+v", r.Sources)
			}
		}
	}
	// The two Carries are two entries: no id, no merge.
	n := 0
	for _, r := range p.Items {
		if r.Title == "Carrie" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("Carrie entries: %d", n)
	}
	// Unmerged and one-server lists are as before.
	if all, _ := x.List(ctx, Query{}); all.Total != 8 {
		t.Fatalf("unmerged total %d", all.Total)
	}
	if one, _ := x.List(ctx, Query{Merge: true, Instance: "jf-b"}); one.Total != 4 || len(one.Items[0].Sources) != 0 {
		t.Fatalf("one server %d %+v", one.Total, one.Items)
	}
}

func TestMergedListPagesAndFiltersWithoutDuplicatesOrGaps(t *testing.T) {
	x := twoServers(t)
	for _, sort := range []string{"title", "added", "year", "rating"} {
		got := walk(t, x, Query{Merge: true, Sort: sort, Limit: 2})
		if len(got) != 6 {
			t.Fatalf("%s: %d rows", sort, len(got))
		}
	}
	// A filter that only the second server's copy passes still shows the title.
	p, _ := x.List(context.Background(), Query{Merge: true, Watched: "started"})
	if len(p.Items) != 1 || p.Items[0].Title != "Alien (1979)" || len(p.Items[0].Sources) != 2 {
		t.Fatalf("%v %+v", titleList(p), p.Items)
	}
	if p.Total != 1 {
		t.Fatal(p.Total)
	}
	// Search is merged too.
	if rows, _ := x.Search(context.Background(), "alien", 10, nil); len(rows) != 1 {
		t.Fatalf("search: %d", len(rows))
	}
}

func TestManualLinkSplitAndResetSurviveResyncAndRemoval(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	a1, b3 := Ref{"plex-a", "a3"}, Ref{"jf-b", "b3"}

	// The two Carries are linked by hand: one entry.
	lc, err := x.PlanLink(ctx, OpLink, a1, &b3)
	if err != nil || len(lc.Moves) != 2 {
		t.Fatalf("%+v %v", lc, err)
	}
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if p, _ := x.List(ctx, Query{Merge: true}); p.Total != 5 {
		t.Fatalf("after link %d", p.Total)
	}
	// A resync (the title changes on the server) and a removed and added back
	// server keep it.
	b := &fake{films: []library.Item{{Ref: "b3", Type: "movie", Title: "Carrie (renamed)", Year: 2013}}}
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: b}); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a3", nil); len(m) != 2 {
		t.Fatalf("after resync: %d", len(m))
	}
	if err := x.Remove(ctx, "jf-b"); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a3", nil); len(m) != 1 {
		t.Fatalf("server away: %d", len(m))
	}
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: b}); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a3", nil); len(m) != 2 {
		t.Fatalf("server back: %d", len(m))
	}

	// Split Alien on the second server away from the first: two entries, and it stays so.
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: &fake{films: []library.Item{{Ref: "b1", Type: "movie", Title: "Alien", Year: 1979, IDs: []string{"tmdb:348"}}}}}); err != nil {
		t.Fatal(err)
	}
	lc, err = x.PlanLink(ctx, OpSplit, Ref{"jf-b", "b1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a1", nil); len(m) != 1 {
		t.Fatalf("split: %d", len(m))
	}
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: &fake{films: []library.Item{{Ref: "b1", Type: "movie", Title: "Alien", Year: 1979, IDs: []string{"tmdb:348"}}}}}); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a1", nil); len(m) != 1 {
		t.Fatalf("split must outlive a resync: %d", len(m))
	}
	// Reset: the id joins them again.
	lc, _ = x.PlanLink(ctx, OpReset, Ref{"jf-b", "b1"}, nil)
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if m, _ := x.Members(ctx, "plex-a", "a1", nil); len(m) != 2 {
		t.Fatalf("reset: %d", len(m))
	}
	if c, _ := x.Corrected(ctx, "jf-b", "b1"); c {
		t.Fatal("reset must drop the correction")
	}
}

func TestLinkRefusals(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		op     string
		item   Ref
		target *Ref
	}{
		"a film and a series": {OpLink, Ref{"plex-a", "a1"}, &Ref{"plex-a", "a4"}},
		"itself":              {OpLink, Ref{"plex-a", "a1"}, &Ref{"plex-a", "a1"}},
		"no target":           {OpLink, Ref{"plex-a", "a1"}, nil},
		"unknown item":        {OpSplit, Ref{"plex-a", "nope"}, nil},
		"unknown target":      {OpLink, Ref{"plex-a", "a1"}, &Ref{"jf-b", "nope"}},
		"already one":         {OpLink, Ref{"plex-a", "a1"}, &Ref{"jf-b", "b1"}},
		"unknown op":          {"merge", Ref{"plex-a", "a1"}, nil},
	} {
		if _, err := x.PlanLink(ctx, c.op, c.item, c.target); !errors.Is(err, ErrLink) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStoredKeysAreEmptyForEntriesThatStandAlone(t *testing.T) {
	x := twoServers(t)
	var n int
	x.db.QueryRow(`SELECT COUNT(*) FROM library_item WHERE title_key LIKE 'local:%'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d stored local keys", n)
	}
	r, _, _ := x.Get(context.Background(), "plex-a", "a3")
	if r.TitleKey != "local:plex-a:a3" {
		t.Fatal(r.TitleKey)
	}
}

// A remembered title whose key is "local:<instance>:<ref>" (an entry that
// stands alone: no id, or a recording of the box) is found by that key, though
// the table keeps such keys empty; a "local:watch:…" key names nothing.
func TestByKeyFindsAStandaloneEntry(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	rows, err := x.ByKey(ctx, "local:plex-a:a3", nil)
	if err != nil || len(rows) != 1 || rows[0].Ref != "a3" || rows[0].Instance != "plex-a" {
		t.Fatalf("standalone entry: %+v, %v", rows, err)
	}
	if rows, _ := x.ByKey(ctx, "local:watch:film:carrie:2013", nil); len(rows) != 0 {
		t.Errorf("a name-only key found %+v", rows)
	}
	if rows, _ := x.ByKey(ctx, "film:tmdb:348", nil); len(rows) != 2 {
		t.Errorf("an id key still finds both servers: %+v", rows)
	}
	if err := x.SyncBox(ctx, "main", recs(film("rec-1", "Fabled", 2011))); err != nil {
		t.Fatal(err)
	}
	if rows, _ := x.ByKey(ctx, "local:box-main:rec-1", nil); len(rows) != 0 {
		t.Errorf("a box's entry counts only for that box: %+v", rows)
	}
	if rows, _ := x.ByKey(ctx, "local:box-main:rec-1", []string{"box-main"}); len(rows) != 1 {
		t.Errorf("the box's own entry: %+v", rows)
	}
}
