package index

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
)

func recs(entries ...boxmatch.Entry) boxmatch.Result {
	for i := range entries {
		if entries[i].Certainty == "" {
			entries[i].Certainty = boxmatch.Probable
		}
		if entries[i].Files == 0 {
			entries[i].Files = 1
		}
	}
	return boxmatch.Result{Entries: entries, Recordings: len(entries) + 2, Unmatched: 2}
}

func film(ref, title string, year int) boxmatch.Entry {
	return boxmatch.Entry{Ref: ref, Kind: "film", Title: title, Year: year, Time: 100, Folder: "/media/hdd/movie/"}
}

func TestEachBoxSeesItsOwnRecordingsOnly(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	if err := x.SyncBox(ctx, "main", recs(film("rec-1", "Fabled", 2011), film("rec-2", "Alien", 1979))); err != nil {
		t.Fatal(err)
	}
	if err := x.SyncBox(ctx, "second", recs(film("rec-9", "Zorro", 1975))); err != nil {
		t.Fatal(err)
	}
	main, second := BoxInstance("main"), BoxInstance("second")
	list := func(q Query) Page {
		t.Helper()
		p, err := x.List(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// No box asked for: no recordings at all.
	if p := list(Query{Merge: true}); p.Total != 6 {
		t.Fatalf("a list without a box shows %d entries, want the 6 of the servers", p.Total)
	}
	// All: the servers' titles and this box's, not the other's.
	p := list(Query{Merge: true, Boxes: []string{main}})
	if p.Total != 8 {
		t.Fatalf("main sees %d entries, want 8: %v", p.Total, titleList(p))
	}
	for _, r := range p.Items {
		if r.Instance == second {
			t.Errorf("a second box's recording shows in the first box's list: %+v", r)
		}
	}
	// The Box chip: the box's own entries only, with what it carries.
	b := list(Query{Instance: main, Boxes: []string{main}})
	if b.Total != 2 || b.Items[0].Box == nil || b.Items[0].Box.Certainty != "probable" || b.Items[0].Box.Folder != "/media/hdd/movie/" {
		t.Fatalf("box chip: %+v", b)
	}
	// Asking for another box's instance while addressed to this one gives nothing.
	if o := list(Query{Instance: second, Boxes: []string{main}}); o.Total != 0 {
		t.Fatalf("another box's chip: %d", o.Total)
	}
	// Search is per box too.
	if rows, _ := x.Search(ctx, "zorro", 10, []string{main}); len(rows) != 0 {
		t.Errorf("search found another box's recording: %+v", rows)
	}
	if rows, _ := x.Search(ctx, "zorro", 10, []string{second}); len(rows) != 1 {
		t.Errorf("search missed the box's own recording: %+v", rows)
	}
	// A recording is not "already in your library".
	if x.HasFilm(ctx, "Fabled") {
		t.Error("a box recording must not count as a film in a library")
	}
	// A box's state.
	st, _ := x.BoxState(ctx, "main")
	if st.Entries != 2 || st.Unmatched != 2 || st.SyncedAt == 0 {
		t.Errorf("state %+v", st)
	}
}

func series(ref, title string) boxmatch.Entry {
	return boxmatch.Entry{Ref: ref, Kind: "series", Title: title, Time: 100, Via: boxmatch.ViaMarker, Folder: "/media/hdd/movie/"}
}

func keyOf(t *testing.T, x *Index, inst, ref string) string {
	t.Helper()
	row, ok, err := x.Get(context.Background(), inst, ref)
	if err != nil || !ok {
		t.Fatalf("get %s/%s: %v %v", inst, ref, ok, err)
	}
	return row.TitleKey
}

// D1: a box series with the name of exactly one server series joins it; a
// film joins only with the year and a TMDB number agreeing; the person's
// "not the same title" wins; ids never go into the box row.
func TestABoxEntryJoinsATitleOnlyWhenItIsUnmistakable(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	main := BoxInstance("main")
	alien := film("rec-2", "Alien", 1979)
	alien.IDs = []string{"tmdb:348"}
	noYear := film("rec-3", "Brazil", 0)
	noYear.IDs = []string{"tmdb:68"}
	wrongYear := film("rec-4", "Brazil", 1986)
	wrongYear.IDs = []string{"tmdb:68"}
	noID := film("rec-5", "Carrie", 2013)
	if err := x.SyncBox(ctx, "main", recs(alien, noYear, wrongYear, noID, series("rec-6", "dark"), series("rec-7", "Unknown Show"))); err != nil {
		t.Fatal(err)
	}
	if got := keyOf(t, x, main, "rec-6"); got != "series:tvdb:334824" {
		t.Errorf("the series did not join: %q", got)
	}
	if got := keyOf(t, x, main, "rec-2"); got != "film:tmdb:348" {
		t.Errorf("the film did not join: %q", got)
	}
	for _, ref := range []string{"rec-3", "rec-4", "rec-5", "rec-7"} {
		if got := keyOf(t, x, main, ref); got != "local:"+main+":"+ref {
			t.Errorf("%s joined without proof: %q", ref, got)
		}
	}
	row, _, _ := x.Get(ctx, main, "rec-2")
	if len(row.IDs) != 0 {
		t.Errorf("the lookup's ids went into the row: %v", row.IDs)
	}
	// All sources: one Dark, the box among its sources.
	p, _ := x.List(ctx, Query{Merge: true, Boxes: []string{main}, Q: "dark"})
	var dark *Row
	for i := range p.Items {
		if p.Items[i].Kind == "series" {
			dark = &p.Items[i]
		}
	}
	if dark == nil || len(dark.Sources) != 3 {
		t.Fatalf("Dark: want one series with 3 sources (2 servers and the box): %+v", p.Items)
	}
	// A new sweep of a server keeps the join.
	if err := x.Sweep(ctx, Instance{ID: "plex-a", Driver: &fake{films: []library.Item{
		{Ref: "a4", Type: "show", Title: "Dark", Year: 2017, IDs: []string{"tvdb:334824"}}}}}); err != nil {
		t.Fatal(err)
	}
	if got := keyOf(t, x, main, "rec-6"); got != "series:tvdb:334824" {
		t.Errorf("the join was lost by a sweep: %q", got)
	}
	// Not the same title: stays alone, also over the next read; a reset joins again.
	lc, err := x.PlanLink(ctx, OpSplit, Ref{main, "rec-6"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if err := x.SyncBox(ctx, "main", recs(series("rec-6", "Dark"))); err != nil {
		t.Fatal(err)
	}
	if got := keyOf(t, x, main, "rec-6"); got == "series:tvdb:334824" {
		t.Errorf("Not the same title was undone by a read: %q", got)
	}
	lc, _ = x.PlanLink(ctx, OpReset, Ref{main, "rec-6"}, nil)
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if got := keyOf(t, x, main, "rec-6"); got != "series:tvdb:334824" {
		t.Errorf("a reset did not let it join again: %q", got)
	}
}

func TestTwoServerSeriesOfTheSameNameAreNotGuessed(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	if err := x.Sweep(ctx, Instance{ID: "jf-b", Driver: &fake{films: []library.Item{
		{Ref: "b4", Type: "show", Title: "Dark", Year: 1999, IDs: []string{"tvdb:999"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := x.SyncBox(ctx, "main", recs(series("rec-6", "Dark"))); err != nil {
		t.Fatal(err)
	}
	main := BoxInstance("main")
	if got := keyOf(t, x, main, "rec-6"); got != "local:"+main+":rec-6" {
		t.Errorf("an ambiguous name joined: %q", got)
	}
}

func TestTheConfirmationOfARecordingSurvivesTheNextRead(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	main := BoxInstance("main")
	e := film("rec-2", "Alien", 1979)
	if err := x.SyncBox(ctx, "main", recs(e, film("rec-1", "Fabled", 2011))); err != nil {
		t.Fatal(err)
	}
	// The person says the recording is the server's Alien.
	lc, err := x.PlanLink(ctx, OpLink, Ref{main, "rec-2"}, &Ref{"plex-a", "a1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	p, _ := x.List(ctx, Query{Merge: true, Boxes: []string{main}, Q: "alien"})
	if len(p.Items) == 0 || p.Items[0].Instance != "plex-a" || len(p.Items[0].Sources) != 3 {
		t.Fatalf("after the link: %v %+v", titleList(p), p.Items)
	}
	// The next read of the box (the recording is recognised again) keeps it.
	if err := x.SyncBox(ctx, "main", recs(e, film("rec-1", "Fabled", 2011))); err != nil {
		t.Fatal(err)
	}
	p, _ = x.List(ctx, Query{Merge: true, Boxes: []string{main}, Q: "alien"})
	if len(p.Items) == 0 || len(p.Items[0].Sources) != 3 {
		t.Fatalf("after the next read: %v %+v", titleList(p), p.Items)
	}
	// Another box does not see the link as its own recording.
	p, _ = x.List(ctx, Query{Merge: true, Boxes: []string{BoxInstance("second")}, Q: "alien"})
	for _, r := range p.Items {
		for _, s := range r.Sources {
			if s.Instance == main {
				t.Errorf("another box sees this box's recording: %+v", r)
			}
		}
	}
	// A recording that is gone from the box leaves the list; its correction stays.
	if err := x.SyncBox(ctx, "main", recs(film("rec-1", "Fabled", 2011))); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := x.Get(ctx, main, "rec-2"); ok {
		t.Error("a deleted recording is still listed")
	}
	if c, _ := x.Corrected(ctx, main, "rec-2"); !c {
		t.Error("the correction was dropped with the recording")
	}
	// ... and returns when the recording is recognised again.
	if err := x.SyncBox(ctx, "main", recs(e)); err != nil {
		t.Fatal(err)
	}
	p, _ = x.List(ctx, Query{Merge: true, Boxes: []string{main}, Q: "alien"})
	if len(p.Items) == 0 || len(p.Items[0].Sources) != 3 {
		t.Fatalf("after it came back: %v %+v", titleList(p), p.Items)
	}
}

func TestRemovingABoxKeepsTheCorrections(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	main := BoxInstance("main")
	if err := x.SyncBox(ctx, "main", recs(film("rec-2", "Alien", 1979))); err != nil {
		t.Fatal(err)
	}
	lc, _ := x.PlanLink(ctx, OpLink, Ref{main, "rec-2"}, &Ref{"plex-a", "a1"})
	if err := x.ApplyLink(ctx, lc); err != nil {
		t.Fatal(err)
	}
	if err := x.RemoveBox(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if p, _ := x.List(ctx, Query{Instance: main, Boxes: []string{main}}); p.Total != 0 {
		t.Fatal("entries of a removed box are listed")
	}
	if st, _ := x.BoxState(ctx, "main"); st.SyncedAt != 0 {
		t.Fatalf("state %+v", st)
	}
	if c, _ := x.Corrected(ctx, main, "rec-2"); !c {
		t.Error("the correction was dropped with the box")
	}
}

func TestBoxStateKeepsWhyRecordingsAreUnmatched(t *testing.T) {
	x := twoServers(t)
	ctx := context.Background()
	res := recs(film("rec-1", "Fabled", 2011))
	res.Unmatched, res.Reasons = 3, map[string]int{boxmatch.ReasonUnknown: 2, boxmatch.ReasonFilmOpen: 1}
	if err := x.SyncBox(ctx, "main", res); err != nil {
		t.Fatal(err)
	}
	st, err := x.BoxState(ctx, "main")
	if err != nil || st.Unmatched != 3 || st.Reasons[boxmatch.ReasonUnknown] != 2 || st.Reasons[boxmatch.ReasonFilmOpen] != 1 {
		t.Fatalf("state %+v, %v", st, err)
	}
}
