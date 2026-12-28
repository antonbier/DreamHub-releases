package tmdb

import "testing"

func TestIdentityRules(t *testing.T) {
	r := Result{Kind: "movie", Title: "Das Boot", OriginalTitle: "Das Boot", Year: 1981, Votes: 10}
	for title, want := range map[string]bool{"Das Boot": true, "das boot!": true, "Das Boot 2": false, "": false} {
		if got := r.NameIs(title); got != want {
			t.Errorf("NameIs(%q) = %v", title, got)
		}
	}
	if !(Result{Title: "Der Titel", OriginalTitle: "The Title"}).NameIs("the title") {
		t.Error("the original title counts")
	}
	if !r.YearFits(0) || !r.YearFits(1981) || r.YearFits(2018) {
		t.Error("a film's year, when known, must be the result's")
	}
	if !(Result{Kind: "tv", Year: 1999}).YearFits(2010) {
		t.Error("a series' year is never asked")
	}
	if b, ok := Best([]Result{{ID: 1, Votes: 3}, {ID: 2, Votes: 90}, {ID: 3, Votes: 90}}); !ok || b.ID != 2 {
		t.Errorf("the best-known stands, the first of equals: %+v", b)
	}
	if _, ok := Best(nil); ok {
		t.Error("nothing is no one")
	}
}
