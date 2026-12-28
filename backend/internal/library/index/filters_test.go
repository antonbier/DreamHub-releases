package index

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

func filterFixture(t *testing.T) *Index {
	t.Helper()
	x, _ := newIndex(t)
	now := time.Now().Unix()
	items := []library.Item{
		{Ref: "1", Type: "movie", Title: "Kinderfilm", Genres: []string{"Animation"}, ContentRating: "de/0", Duration: 80 * 60000, Rating: 7.5, Year: 2019, AddedAt: now - 2*86400},
		{Ref: "2", Type: "movie", Title: "Familienfilm", Genres: []string{"Komödie", "Animation"}, ContentRating: "de/6", Duration: 95 * 60000, Rating: 6.1, Year: 2005, AddedAt: now - 20*86400},
		{Ref: "3", Type: "movie", Title: "Actionfilm", Genres: []string{"Action"}, ContentRating: "us/PG-13", Duration: 130 * 60000, Rating: 8.2, Year: 1999, AddedAt: now - 400*86400},
		{Ref: "4", Type: "movie", Title: "Horrorfilm", Genres: []string{"Horror"}, ContentRating: "FSK 18", Duration: 100 * 60000, Rating: 5, Year: 2010, AddedAt: now - 3*86400},
		{Ref: "5", Type: "movie", Title: "Ohne Daten"},
		{Ref: "6", Type: "show", Title: "Eine Serie", Genres: []string{"Drama"}, ContentRating: "tv-14", Duration: 45 * 60000, Rating: 7, Year: 2020},
	}
	if err := x.Sweep(context.Background(), Instance{ID: "plex-a", Driver: &fake{films: items}}); err != nil {
		t.Fatal(err)
	}
	return x
}

func titlesOf(t *testing.T, x *Index, q Query) []string {
	t.Helper()
	var out []string
	for _, r := range walk(t, x, q) {
		out = append(out, r.Title)
	}
	slices.Sort(out)
	return out
}

func TestMediathekFilters(t *testing.T) {
	x := filterFixture(t)
	want := func(name string, q Query, titles ...string) {
		t.Helper()
		slices.Sort(titles)
		if got := titlesOf(t, x, q); !slices.Equal(got, titles) {
			t.Errorf("%s: got %v, want %v", name, got, titles)
		}
	}
	want("genre any-of", Query{Genres: []string{"Komödie", "Horror"}}, "Familienfilm", "Horrorfilm")
	want("age 0 and 6", Query{Ages: []string{"0", "6"}}, "Kinderfilm", "Familienfilm")
	want("age PG-13 is 12", Query{Ages: []string{"12"}}, "Actionfilm", "Eine Serie")
	want("age FSK 18", Query{Ages: []string{"18"}}, "Horrorfilm")
	want("age unknown", Query{Ages: []string{"unknown"}}, "Ohne Daten")
	want("runtime 90-120", Query{Runtimes: []string{"90-120"}}, "Familienfilm", "Horrorfilm")
	want("runtime open end", Query{Runtimes: []string{"120-"}}, "Actionfilm")
	want("runtime two buckets", Query{Runtimes: []string{"0-60", "120-"}}, "Actionfilm", "Eine Serie")
	want("rating", Query{RatingMin: 7}, "Kinderfilm", "Actionfilm", "Eine Serie")
	want("added 7d", Query{Added: "7d"}, "Kinderfilm", "Horrorfilm")
	want("added 30d", Query{Added: "30d"}, "Kinderfilm", "Familienfilm", "Horrorfilm")
	want("place", Query{Instances: []string{"plex-a"}, Tab: "series"}, "Eine Serie")
	want("no such place", Query{Instances: []string{"nowhere"}})
	want("combined", Query{Genres: []string{"Animation"}, Ages: []string{"0", "6"}, Runtimes: []string{"90-120"}}, "Familienfilm")
	for _, bad := range []Query{{Ages: []string{"21"}}, {Runtimes: []string{"x"}}, {Runtimes: []string{"60-30"}}, {Added: "never"}} {
		if _, err := x.List(context.Background(), bad); err == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}
}

func TestHiddenForMissingData(t *testing.T) {
	x := filterFixture(t)
	// "Ohne Daten" has no genre; Familienfilm etc. have one that just is not Drama.
	p, err := x.List(context.Background(), Query{Genres: []string{"Drama"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 1 || p.Hidden != 1 {
		t.Fatalf("total %d hidden %d, want 1 and 1", p.Total, p.Hidden)
	}
	if p, _ = x.List(context.Background(), Query{Watched: "all"}); p.Hidden != 0 {
		t.Fatalf("no data filter, nothing hidden: %d", p.Hidden)
	}
}

func TestFacets(t *testing.T) {
	x := filterFixture(t)
	f, err := x.Facets(context.Background(), "films", nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.Instances["plex-a"] != 5 {
		t.Errorf("instances: %v", f.Instances)
	}
	if len(f.Genres) == 0 || f.Genres[0].Name != "Animation" || f.Genres[0].Count != 2 {
		t.Errorf("genres: %+v", f.Genres)
	}
	if f.Ages["0"] != 1 || f.Ages["12"] != 1 || f.Ages["unknown"] != 1 {
		t.Errorf("ages: %v", f.Ages)
	}
	if f.Runtimes["90-120"] != 2 || f.Runtimes["120-"] != 1 {
		t.Errorf("runtimes: %v", f.Runtimes)
	}
	if f.YearMin != 1999 || f.YearMax != 2019 {
		t.Errorf("years: %d-%d", f.YearMin, f.YearMax)
	}
	if _, err := x.Facets(context.Background(), "bogus", nil); err == nil {
		t.Error("unknown tab")
	}
}
