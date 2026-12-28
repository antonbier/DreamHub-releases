package tmdb

import "github.com/antonbier/DreamHub/backend/internal/titles"

// The identity rules every caller shares, so that one title is the same title on every screen (the web
// interface's lookup, the Library's matching, the TV recordings page): the name must be the result's title or
// its original title, compared the way titles.Normalize compares; a film's year, when one is known, must be the
// result's; a series' year is never asked (its first year is not what a recording's text says).

// NameIs reports whether the result carries exactly this name.
func (r Result) NameIs(title string) bool {
	n := titles.Normalize(title)
	if n == "" {
		return false
	}
	return titles.Normalize(r.Title) == n || (r.OriginalTitle != "" && titles.Normalize(r.OriginalTitle) == n)
}

// YearFits reports whether the result is the film of that year; no year (0) fits everything, and a series
// always fits.
func (r Result) YearFits(year int) bool {
	return year <= 0 || r.Kind != "movie" || r.Year == year
}

// Best is the well-known one of several results: the more people rated it, the better (a film over an obscure
// namesake); the first of equals stands.
func Best(rs []Result) (Result, bool) {
	if len(rs) == 0 {
		return Result{}, false
	}
	best := rs[0]
	for _, r := range rs[1:] {
		if r.Votes > best.Votes {
			best = r
		}
	}
	return best, true
}
