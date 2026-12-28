package index

import (
	"context"
	"testing"
)

// The plugin source is asked for the rows of the page that is read, not for the index: 3,000 rows, a page of 40
// (docs/PLAN_METADATA_SOURCES.md, addition 5: work in proportion to the page).
func TestPosterFillWorksInProportionToThePage(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(3000), pageSize: 100}
	ctx := context.Background()
	if err := x.Sweep(ctx, Instance{ID: "box-m", Driver: d}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	x.PosterFill = func(context.Context, Row) string { calls++; return "plugin:/x.jpg" }
	p, err := x.List(ctx, Query{Limit: 40, Boxes: []string{"box-m"}})
	if err != nil || len(p.Items) != 40 {
		t.Fatalf("%v %d", err, len(p.Items))
	}
	if calls != 40 {
		t.Errorf("asked %d times for a page of 40 in an index of 3000", calls)
	}
	for _, r := range p.Items {
		if r.Poster != "plugin:/x.jpg" {
			t.Fatalf("a row without a stored picture takes the plugin's: %+v", r)
		}
	}
	calls = 0
	if _, _, err := x.Get(ctx, "box-m", p.Items[0].Ref); err != nil || calls != 1 {
		t.Errorf("one row, %d questions (%v)", calls, err)
	}
	// A server's rows are never asked about.
	calls = 0
	if err := x.Sweep(ctx, Instance{ID: "plex-s", Driver: &fake{films: films(60), pageSize: 100}}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.List(ctx, Query{Instance: "plex-s", Limit: 40, Boxes: []string{"box-m"}}); err != nil || calls != 0 {
		t.Errorf("a server's rows: %d questions (%v)", calls, err)
	}
}
