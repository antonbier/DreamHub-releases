// Package match decides whether two library entries are the same title, and
// how sure that is (docs/LIBRARY_MODEL.md, "Title key and matching").
//
// It is pure code: no database, no network, no clock (the year guess takes
// the current year as an argument). The rules are fixed by the corpus test;
// changing a rule changes a row of the corpus on purpose.
//
// The one invariant: only Sure and Manual may merge entries. Probable and
// Uncertain are suggestions. A wrong merge is therefore impossible by
// construction — it needs a shared id or the person's word.
package match

import (
	"strings"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// Certainty is how sure a match is.
type Certainty string

const (
	None      Certainty = "none"
	Uncertain Certainty = "uncertain" // the title agrees, the year does not or is unknown
	Probable  Certainty = "probable"  // title and year agree, no id on one side
	Sure      Certainty = "sure"      // a shared id
	Manual    Certainty = "manual"    // the person said so
)

// MayMerge reports whether entries of this certainty may be merged.
func (c Certainty) MayMerge() bool { return c == Sure || c == Manual }

// Item is what the matcher knows about one entry of a server or of the box.
type Item struct {
	Kind   string // "film" | "series"
	Title  string
	Year   int      // 0 = unknown; first aired year for a series
	IDs    []string // "tmdb:603", "imdb:tt0133093", "tvdb:78804"
	Source string   // instance id or box id; with Ref it names the entry
	Ref    string
	Manual string // a link the person set: entries with the same non-empty value belong together
}

// Result is the verdict for a pair.
type Result struct {
	Certainty Certainty
	Merge     bool // Certainty.MayMerge() and no conflict
	Conflict  bool // an id is shared but another id of the same namespace differs
	Differ    bool // the ids name two different works
	Via       string
}

// Result.Via values.
const (
	ViaID     = "id"
	ViaManual = "manual"
	ViaTitle  = "title"
	ViaAlias  = "alias" // one half of an "Original - Deutscher Titel"
	ViaSeries = "series"
)

func namespace(id string) string {
	if i := strings.IndexByte(id, ':'); i > 0 {
		return id[:i]
	}
	return ""
}

func idsByNamespace(ids []string) map[string]map[string]bool {
	m := map[string]map[string]bool{}
	for _, id := range ids {
		ns := namespace(id)
		if ns == "" || len(id) == len(ns)+1 {
			continue
		}
		if m[ns] == nil {
			m[ns] = map[string]bool{}
		}
		m[ns][id] = true
	}
	return m
}

// Compare is the verdict for a and b.
func Compare(a, b Item) Result {
	if a.Manual != "" && a.Manual == b.Manual {
		return Result{Certainty: Manual, Merge: true, Via: ViaManual}
	}
	if a.Kind == "" || a.Kind != b.Kind {
		return Result{Certainty: None}
	}
	ia, ib := idsByNamespace(a.IDs), idsByNamespace(b.IDs)
	shared, differ := false, false
	for ns, sa := range ia {
		sb, ok := ib[ns]
		if !ok {
			continue
		}
		hit := false
		for id := range sa {
			if sb[id] {
				hit = true
			}
		}
		if hit {
			shared = true
		} else {
			differ = true
		}
	}
	switch {
	case shared && differ:
		return Result{Certainty: None, Conflict: true, Via: ViaID}
	case shared:
		return Result{Certainty: Sure, Merge: true, Via: ViaID}
	case differ:
		// Both name the work and the names differ: two different works,
		// whatever the titles say (Doctor Who 1963 / 2005).
		return Result{Certainty: None, Differ: true}
	}
	return compareTitles(a, b)
}

func compareTitles(a, b Item) Result {
	fa, fb := Forms(a.Title), Forms(b.Title)
	if len(fa.Whole) == 0 || len(fb.Whole) == 0 {
		return Result{Certainty: None} // "=" or "!!!" matches nothing
	}
	via := ""
	switch {
	case intersects(fa.Whole, fb.Whole):
		via = ViaTitle
	case a.Kind == "series" && (titles.Matches(a.Title, b.Title) || titles.Matches(b.Title, a.Title)):
		via = ViaSeries
	case a.Kind == "film" && (intersects(fa.Halves, fb.Whole) || intersects(fa.Whole, fb.Halves) || intersects(fa.Halves, fb.Halves)):
		via = ViaAlias
	default:
		return Result{Certainty: None}
	}
	c := Uncertain
	if a.Year != 0 && a.Year == b.Year {
		c = Probable
	}
	return Result{Certainty: c, Via: via}
}

// Best picks the verdict for target among candidates: a Probable match only
// counts when it is the only one; with several the best is downgraded to
// Uncertain (a lookup that hits twice is a guess). Returns the index of the
// best candidate, or -1.
func Best(target Item, candidates []Item) (int, Result) {
	best, bestRes := -1, Result{Certainty: None}
	rank := map[Certainty]int{None: 0, Uncertain: 1, Probable: 2, Sure: 3, Manual: 4}
	probable := 0
	for i, c := range candidates {
		r := Compare(target, c)
		if r.Certainty == Probable {
			probable++
		}
		if rank[r.Certainty] > rank[bestRes.Certainty] {
			best, bestRes = i, r
		}
	}
	if bestRes.Certainty == Probable && probable > 1 {
		bestRes.Certainty = Uncertain
	}
	return best, bestRes
}

// Group puts items into groups of entries that may be merged. An item joins a
// group when it merges with at least one member and no member contradicts it
// (a conflict, or ids that name another work), so A–B by imdb and B–C by tmdb
// join, but A and C never end up together when their ids disagree. The result
// depends on the input order; callers sort by (source, ref).
func Group(items []Item) [][]int {
	var groups [][]int
next:
	for i, it := range items {
		for g, members := range groups {
			merges, clash := false, false
			for _, m := range members {
				r := Compare(items[m], it)
				merges = merges || r.Merge
				clash = clash || r.Conflict || r.Differ
			}
			if merges && !clash {
				groups[g] = append(groups[g], i)
				continue next
			}
		}
		groups = append(groups, []int{i})
	}
	return groups
}

// Key is the value a title is grouped by: kind plus the preferred id, or the
// entry itself when it has no id. Film: tmdb, else imdb. Series: tvdb, else
// tmdb, else imdb. Two entries with different keys can still be one title
// (one carries only an imdb id); Group is the authority, Key is for the
// index's GROUP BY and the common case.
func Key(kind, source, ref string, ids []string) string {
	order := []string{"tmdb", "imdb"}
	if kind == "series" {
		order = []string{"tvdb", "tmdb", "imdb"}
	}
	m := idsByNamespace(ids)
	for _, ns := range order {
		best := ""
		for id := range m[ns] {
			if best == "" || id < best {
				best = id
			}
		}
		if best != "" {
			return kind + ":" + best
		}
	}
	return "local:" + source + ":" + ref
}

func intersects(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func isEmpty(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0
}
