package index

import (
	"context"
	"sort"
)

// Facets are the counts behind the Mediathek's filter chips: how many titles
// there are per place, genre, age rating and runtime. They are counted over
// the list the tab and the shown boxes make (not over the other filters), one
// title once even when it lies on several servers.
type Facets struct {
	Instances map[string]int `json:"instances"`
	Genres    []FacetCount   `json:"genres"`
	Ages      map[string]int `json:"ages"`
	Runtimes  map[string]int `json:"runtimes"`
	YearMin   int            `json:"yearMin,omitempty"`
	YearMax   int            `json:"yearMax,omitempty"`
}

// FacetCount is one genre and its titles.
type FacetCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// RuntimeBuckets are the runtime chips, in minutes ("from-to", open end "n-").
var RuntimeBuckets = []string{"0-30", "30-60", "60-90", "90-120", "120-"}

// titleID is one value per title: the title key, else the entry itself.
const titleID = `CASE WHEN i.title_key = '' THEN i.instance_id || '/' || i.item_id ELSE i.title_key END`

// Facets counts the chips for a tab ("", "all", "films", "series") and the boxes shown.
func (x *Index) Facets(ctx context.Context, tab string, boxes []string) (Facets, error) {
	where, args, err := Query{Tab: tab, Boxes: boxes}.where()
	if err != nil {
		return Facets{}, err
	}
	f := Facets{Instances: map[string]int{}, Ages: map[string]int{}, Runtimes: map[string]int{}, Genres: []FacetCount{}}

	rows, err := x.db.QueryContext(ctx, `SELECT i.instance_id, COUNT(DISTINCT `+titleID+`) FROM library_item i`+where+` GROUP BY i.instance_id`, args...)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return f, err
		}
		f.Instances[id] = n
	}
	rows.Close()

	rows, err = x.db.QueryContext(ctx, `SELECT g.genre, COUNT(DISTINCT `+titleID+`) FROM library_item i JOIN library_genre g
		ON g.instance_id = i.instance_id AND g.item_id = i.item_id`+andWhere(where, "g.genre <> ''")+` GROUP BY g.genre`, args...)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var c FacetCount
		if err := rows.Scan(&c.Name, &c.Count); err != nil {
			rows.Close()
			return f, err
		}
		f.Genres = append(f.Genres, c)
	}
	rows.Close()
	sort.SliceStable(f.Genres, func(i, j int) bool {
		if f.Genres[i].Count != f.Genres[j].Count {
			return f.Genres[i].Count > f.Genres[j].Count
		}
		return f.Genres[i].Name < f.Genres[j].Name
	})

	rows, err = x.db.QueryContext(ctx, `SELECT (`+AgeSQL+`), COUNT(DISTINCT `+titleID+`) FROM library_item i`+where+` GROUP BY 1`, args...)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var age, n int
		if err := rows.Scan(&age, &n); err != nil {
			rows.Close()
			return f, err
		}
		key := "unknown"
		if age >= 0 {
			key = map[int]string{0: "0", 6: "6", 12: "12", 16: "16", 18: "18"}[age]
		}
		f.Ages[key] = n
	}
	rows.Close()

	for _, b := range RuntimeBuckets {
		w, a, _ := Query{Tab: tab, Boxes: boxes, Runtimes: []string{b}}.where()
		var n int
		if err := x.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT `+titleID+`) FROM library_item i`+w, a...).Scan(&n); err != nil {
			return f, err
		}
		f.Runtimes[b] = n
	}

	err = x.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(NULLIF(i.year, 0)), 0), COALESCE(MAX(i.year), 0) FROM library_item i`+where, args...).Scan(&f.YearMin, &f.YearMax)
	return f, err
}
