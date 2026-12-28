package index

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Row is one film or series as a list shows it. A list carries no summary and
// no media versions (they live in the detail).
type Row struct {
	Instance        string   `json:"instance"`
	Ref             string   `json:"ref"`
	Kind            string   `json:"kind"` // film | series
	Title           string   `json:"title"`
	Year            int      `json:"year,omitempty"`
	AddedAt         int64    `json:"addedAt,omitempty"`
	Rating          float64  `json:"rating,omitempty"`
	ContentRating   string   `json:"contentRating,omitempty"`
	Duration        int64    `json:"duration,omitempty"`
	Watched         bool     `json:"watched,omitempty"`
	ViewOffset      int64    `json:"viewOffset,omitempty"`
	LastViewedAt    int64    `json:"lastViewedAt,omitempty"`
	LeafCount       int      `json:"leafCount,omitempty"`
	ViewedLeafCount int      `json:"viewedLeafCount,omitempty"`
	ChildCount      int      `json:"childCount,omitempty"`
	IDs             []string `json:"ids,omitempty"`
	TitleKey        string   `json:"titleKey"`
	Section         string   `json:"section"`
	Poster          string   `json:"poster,omitempty"`
	Backdrop        string   `json:"backdrop,omitempty"`
	Logo            string   `json:"logo,omitempty"`
	// Sources lists every server the title is on when the list is merged
	// (the row itself is the first); empty for an unmerged list.
	Sources []Source `json:"sources,omitempty"`
	// Box is set on an entry that is a box's recordings (see box.go).
	Box *BoxInfo `json:"box,omitempty"`
}

// Source is one server a merged title is on.
type Source struct {
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
	Watched  bool   `json:"watched,omitempty"`
}

// Query asks for one page of the list. Zero values mean "no filter".
type Query struct {
	Tab      string // "all" (default) | "films" | "series"
	Instance string // "" = every instance
	Section  string // one library of the instance ("" = all of them); needs Instance
	Sort     string // "title" (default) | "added" | "year" | "rating"
	After    string // the cursor of the last row of the page before
	Limit    int    // default 60, at most 200
	Genre    string
	// YearFrom and YearTo bound the year (inclusive); 0 = no bound.
	YearFrom int
	YearTo   int
	Watched  string // "all" (default) | "unwatched" | "started" | "watched"
	Q        string // words; each matches a word start of the title
	// Merge lists one row per title instead of one per server: a title on
	// several servers shows once, with its Sources. Ignored when Instance is
	// set (one server's own list).
	Merge bool
	// Boxes are the instance ids of the boxes the list is asked for
	// (BoxInstance): their recordings are listed with the servers' titles, no
	// other box's are. Empty lists no box at all.
	Boxes []string
	// Multi keeps only titles present more than once: another row with the
	// same title key (on another server, a second library of one server, or
	// the box's recording the person confirmed). Needs the merged list.
	Multi bool

	// The filters of the Mediathek (docs/design/library-filters-mock.html).
	// Every list is "any of"; a title on several servers passes when any of
	// its entries does.
	Genres    []string  // genres, any of
	Instances []string  // the places (servers, boxes) a title is on
	Ages      []string  // age ratings "0", "6", "12", "16", "18", "unknown"
	Runtimes  []string  // runtime in minutes as "from-to" ("0-30", "120-" open end)
	RatingMin float64   // 0 = no bound
	Added     string    // "7d" | "30d" | "year": added within
	Now       time.Time // the clock for Added; zero = now

	missing []string // set by onlyMissingData
}

// hasDataFilters reports whether a filter needs data an entry may not have
// (a genre, an age, a runtime, a rating): what such a filter leaves out is
// counted for the "hidden for missing data" line.
func (q Query) hasDataFilters() bool {
	return q.Genre != "" || len(q.Genres) > 0 || len(q.Ages) > 0 || len(q.Runtimes) > 0 || q.RatingMin > 0
}

// onlyMissingData is q turned into "the titles the data filters could not
// judge": the data filters are dropped and the list is cut to the titles that
// lack the data of at least one of them.
func (q Query) onlyMissingData() Query {
	if q.Genre != "" || len(q.Genres) > 0 {
		q.missing = append(q.missing, "NOT EXISTS (SELECT 1 FROM library_genre g WHERE g.instance_id = i.instance_id AND g.item_id = i.item_id)")
	}
	if len(q.Ages) > 0 {
		q.missing = append(q.missing, "("+AgeSQL+") = -1")
	}
	if len(q.Runtimes) > 0 {
		q.missing = append(q.missing, "i.duration_ms = 0")
	}
	if q.RatingMin > 0 {
		q.missing = append(q.missing, "i.rating = 0")
	}
	q.Genre, q.Genres, q.Ages, q.Runtimes, q.RatingMin = "", nil, nil, nil, 0
	return q
}

// Meta says how fresh an instance's rows are; the "as of" line and the
// sleeping-server dot read it.
type Meta struct {
	Instance string `json:"instance"`
	SyncedAt int64  `json:"syncedAt"` // the last complete sweep, 0 = never
	Items    int    `json:"items"`
	Error    string `json:"error,omitempty"`
}

// Page is one answer of List.
type Page struct {
	// Hidden counts the titles a genre, age, runtime or rating filter left
	// out because they have no such data at all (first page only).
	Hidden int    `json:"hidden,omitempty"`
	Items  []Row  `json:"items"`
	Next   string `json:"next,omitempty"`
	// Total is the size of the whole filtered list, on the first page only.
	Total int    `json:"total,omitempty"`
	Meta  []Meta `json:"meta"`
}

// ErrBadQuery is returned for a query the index cannot answer (an unknown
// sort, a cursor that is not ours).
var ErrBadQuery = errors.New("library index: bad query")

const (
	defaultLimit = 60
	maxLimit     = 200
	totalTTL     = 30 * time.Second
	totalMax     = 64
)

type sortSpec struct {
	col  string
	desc bool
	num  bool // the column is numeric (the cursor value is a number)
}

var sorts = map[string]sortSpec{
	"title":  {col: "sort_title"},
	"added":  {col: "added_at", desc: true, num: true},
	"year":   {col: "year", desc: true, num: true},
	"rating": {col: "rating", desc: true, num: true},
}

type cursor struct {
	S string  `json:"s,omitempty"`
	N float64 `json:"n,omitempty"`
	I string  `json:"i"`
	R string  `json:"r"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &c) != nil || c.I == "" || c.R == "" {
		return c, fmt.Errorf("%w: cursor", ErrBadQuery)
	}
	return c, nil
}

// matchExpr turns the words typed into an FTS5 query: every word is a prefix
// of a word in the title. Quotes and operators are stripped, so no input can
// break the query.
func matchExpr(q string) string {
	var parts []string
	for _, w := range strings.Fields(NormTitle(q)) {
		parts = append(parts, `"`+w+`"*`)
	}
	return strings.Join(parts, " ")
}

// boxCond lets through every server's rows and the rows of the named boxes
// only: a box's recordings never show unless the box is asked for.
func boxCond(col string, boxes []string) (string, []any) {
	if len(boxes) == 0 {
		return "(" + col + " NOT LIKE 'box-%')", nil
	}
	args := make([]any, len(boxes))
	for i, b := range boxes {
		args[i] = b
	}
	return "(" + col + " NOT LIKE 'box-%' OR " + col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(boxes)), ",") + "))", args
}

// AgeSQL is the age rating of an entry as 0, 6, 12, 16, 18 or -1 (not known),
// worked out from what the servers keep ("de/12", "us/PG-13", "FSK 12",
// "TV-MA"). Anything it does not know is -1.
const AgeSQL = `CASE replace(replace(replace(replace(lower(trim(i.content_rating)), 'de/', ''), 'us/', ''), 'fsk ', ''), 'fsk', '')
	WHEN '0' THEN 0 WHEN 'g' THEN 0 WHEN 'tv-y' THEN 0 WHEN 'tv-g' THEN 0 WHEN 'all' THEN 0
	WHEN '6' THEN 6 WHEN 'pg' THEN 6 WHEN 'tv-y7' THEN 6 WHEN 'tv-pg' THEN 6
	WHEN '12' THEN 12 WHEN '14' THEN 12 WHEN 'pg-13' THEN 12 WHEN 'tv-14' THEN 12
	WHEN '16' THEN 16 WHEN '15' THEN 16 WHEN 'r' THEN 16
	WHEN '18' THEN 18 WHEN 'nc-17' THEN 18 WHEN 'tv-ma' THEN 18
	ELSE -1 END`

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// parseRange reads "30-60" (minutes) or "120-" (open end).
func parseRange(s string) (from, to int, ok bool) {
	a, b, found := strings.Cut(s, "-")
	if !found {
		return 0, 0, false
	}
	from, err := strconv.Atoi(a)
	if err != nil || from < 0 {
		return 0, 0, false
	}
	if b == "" {
		return from, 0, true
	}
	to, err = strconv.Atoi(b)
	return from, to, err == nil && to > from
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func andWhere(where, clause string) string {
	if where == "" {
		return " WHERE " + clause
	}
	return where + " AND " + clause
}

var aliasI = regexp.MustCompile(`\bi\.`)

// whereAs is where with the table alias another one (the inner side of the
// merge's subquery).
func (q Query) whereAs(alias string) (string, []any, error) {
	w, a, err := q.where()
	return aliasI.ReplaceAllString(w, alias+"."), a, err
}

// where builds the filter of a query (without the cursor).
func (q Query) where() (string, []any, error) {
	var conds []string
	var args []any
	// Only the recordings of the boxes asked for count.
	bc, bargs := boxCond("i.instance_id", q.Boxes)
	conds = append(conds, bc)
	args = append(args, bargs...)
	switch q.Tab {
	case "", "all":
	case "films":
		conds = append(conds, "i.kind = 'film'")
	case "series":
		conds = append(conds, "i.kind = 'series'")
	default:
		return "", nil, fmt.Errorf("%w: tab %q", ErrBadQuery, q.Tab)
	}
	if q.Instance != "" {
		conds = append(conds, "i.instance_id = ?")
		args = append(args, q.Instance)
	}
	if q.Section != "" && q.Instance != "" {
		conds = append(conds, "i.section_id = ?")
		args = append(args, q.Section)
	}
	if q.Genre != "" {
		conds = append(conds, "EXISTS (SELECT 1 FROM library_genre g WHERE g.instance_id = i.instance_id AND g.item_id = i.item_id AND g.genre = ?)")
		args = append(args, q.Genre)
	}
	if len(q.Instances) > 0 {
		conds = append(conds, "i.instance_id IN ("+placeholders(len(q.Instances))+")")
		for _, v := range q.Instances {
			args = append(args, v)
		}
	}
	if len(q.Genres) > 0 {
		conds = append(conds, "EXISTS (SELECT 1 FROM library_genre g WHERE g.instance_id = i.instance_id AND g.item_id = i.item_id AND g.genre IN ("+placeholders(len(q.Genres))+"))")
		for _, v := range q.Genres {
			args = append(args, v)
		}
	}
	if len(q.Ages) > 0 {
		var ages []any
		for _, a := range q.Ages {
			switch a {
			case "0", "6", "12", "16", "18":
				n, _ := strconv.Atoi(a)
				ages = append(ages, n)
			case "unknown":
				ages = append(ages, -1)
			default:
				return "", nil, fmt.Errorf("%w: age %q", ErrBadQuery, a)
			}
		}
		conds = append(conds, "("+AgeSQL+") IN ("+placeholders(len(ages))+")")
		args = append(args, ages...)
	}
	if len(q.Runtimes) > 0 {
		var parts []string
		for _, r := range q.Runtimes {
			from, to, ok := parseRange(r)
			if !ok {
				return "", nil, fmt.Errorf("%w: runtime %q", ErrBadQuery, r)
			}
			if to > 0 {
				parts = append(parts, "(i.duration_ms >= ? AND i.duration_ms < ?)")
				args = append(args, from*60000, to*60000)
			} else {
				parts = append(parts, "i.duration_ms >= ?")
				args = append(args, from*60000)
			}
		}
		// A runtime of 0 is "not known": it never passes a runtime filter.
		conds = append(conds, "(i.duration_ms > 0 AND ("+strings.Join(parts, " OR ")+"))")
	}
	if q.RatingMin > 0 {
		conds = append(conds, "i.rating >= ?")
		args = append(args, q.RatingMin)
	}
	switch q.Added {
	case "":
	case "7d", "30d", "year":
		now := q.Now
		if now.IsZero() {
			now = time.Now()
		}
		since := map[string]time.Time{"7d": now.AddDate(0, 0, -7), "30d": now.AddDate(0, 0, -30), "year": time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())}[q.Added]
		conds = append(conds, "i.added_at >= ?")
		args = append(args, since.Unix())
	default:
		return "", nil, fmt.Errorf("%w: added %q", ErrBadQuery, q.Added)
	}
	if len(q.missing) > 0 {
		conds = append(conds, "("+strings.Join(q.missing, " OR ")+")")
	}
	if q.YearFrom > 0 {
		conds = append(conds, "i.year >= ?")
		args = append(args, q.YearFrom)
	}
	if q.YearTo > 0 {
		conds = append(conds, "i.year <= ?")
		args = append(args, q.YearTo)
	}
	switch q.Watched {
	case "", "all":
	case "unwatched":
		conds = append(conds, "i.watched = 0 AND i.view_offset_ms = 0 AND i.viewed_leaf_count = 0")
	case "started":
		conds = append(conds, "i.watched = 0 AND (i.view_offset_ms > 0 OR i.viewed_leaf_count > 0)")
	case "watched":
		conds = append(conds, "i.watched = 1")
	default:
		return "", nil, fmt.Errorf("%w: watched %q", ErrBadQuery, q.Watched)
	}
	if m := matchExpr(q.Q); m != "" {
		conds = append(conds, "i.rowid IN (SELECT rowid FROM library_fts WHERE library_fts MATCH ?)")
		args = append(args, m)
	} else if strings.TrimSpace(q.Q) != "" {
		// Only symbols that no word is made of ("½", "%", "["): the words of
		// the index cannot hold them, so look for them in the title itself.
		conds = append(conds, `i.title LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscaper.Replace(strings.TrimSpace(q.Q))+"%")
	}
	return " WHERE " + strings.Join(conds, " AND "), args, nil
}

// List reads one page of the index. It never asks a server: a sleeping server
// changes the Meta, not the answer. The page is keyset-paged (no OFFSET): the
// cursor names the last row seen.
func (x *Index) List(ctx context.Context, q Query) (Page, error) {
	name := q.Sort
	if name == "" {
		name = "title"
	}
	sp, ok := sorts[name]
	if !ok {
		return Page{}, fmt.Errorf("%w: sort %q", ErrBadQuery, q.Sort)
	}
	limit := q.Limit
	switch {
	case limit <= 0:
		limit = defaultLimit
	case limit > maxLimit:
		limit = maxLimit
	}
	where, args, merge, err := q.fullWhere()
	if err != nil {
		return Page{}, err
	}
	cond, cargs := where, args
	if q.After != "" {
		c, err := decodeCursor(q.After)
		if err != nil {
			return Page{}, err
		}
		op := ">"
		if sp.desc {
			op = "<"
		}
		var v any = c.S
		if sp.num {
			v = c.N
			if sp.col != "rating" {
				v = int64(c.N)
			}
		}
		clause := fmt.Sprintf("(i.%s, i.instance_id, i.item_id) %s (?, ?, ?)", sp.col, op)
		cond = andWhere(cond, clause)
		cargs = append(append([]any{}, args...), v, c.I, c.R)
	}
	dir := ""
	if sp.desc {
		dir = " DESC"
	}
	order := fmt.Sprintf(" ORDER BY i.%[1]s%[2]s, i.instance_id%[2]s, i.item_id%[2]s", sp.col, dir)
	sqlq := `SELECT ` + rowCols + ` FROM library_item i` + cond + order + " LIMIT ?"
	rows, err := x.db.QueryContext(ctx, sqlq, append(cargs, limit+1)...)
	if err != nil {
		return Page{}, err
	}
	var out []Row
	var sortVals []string
	for rows.Next() {
		r, sortTitle, err := scanRow(rows)
		if err != nil {
			rows.Close()
			return Page{}, err
		}
		out = append(out, r)
		sortVals = append(sortVals, sortTitle)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Page{}, err
	}
	rows.Close()

	page := Page{}
	if merge {
		if err := x.fillSources(ctx, out, q.Boxes); err != nil {
			return Page{}, err
		}
	}
	if err := x.fillBox(ctx, out); err != nil {
		return Page{}, err
	}
	if len(out) > limit {
		last := out[limit-1]
		c := cursor{I: last.Instance, R: last.Ref}
		switch sp.col {
		case "sort_title":
			c.S = sortVals[limit-1]
		case "added_at":
			c.N = float64(last.AddedAt)
		case "year":
			c.N = float64(last.Year)
		case "rating":
			c.N = last.Rating
		}
		page.Next = encodeCursor(c)
		out = out[:limit]
	}
	x.fillPosters(ctx, out)
	page.Items = out
	if page.Items == nil {
		page.Items = []Row{}
	}
	if q.After == "" {
		n, err := x.total(ctx, where, args)
		if err != nil {
			return Page{}, err
		}
		page.Total = n
		if q.hasDataFilters() {
			w2, a2, _, err := q.onlyMissingData().fullWhere()
			if err != nil {
				return Page{}, err
			}
			if page.Hidden, err = x.total(ctx, w2, a2); err != nil {
				return Page{}, err
			}
		}
	}
	if page.Meta, err = x.meta(ctx, q.Instance); err != nil {
		return Page{}, err
	}
	return page, nil
}

// fullWhere is the filter of a list: where() plus "only titles present more
// than once" and the merge's one row per title.
func (q Query) fullWhere() (string, []any, bool, error) {
	where, args, err := q.where()
	if err != nil {
		return "", nil, false, err
	}
	merge := q.Merge && q.Instance == ""
	if q.Multi && q.Instance == "" {
		mc, margs := boxCond("m.instance_id", q.Boxes)
		where = andWhere(where, `(i.title_key != '' AND EXISTS (SELECT 1 FROM library_item m WHERE m.title_key = i.title_key AND m.rowid != i.rowid
			AND `+mc+`))`)
		args = append(append([]any{}, args...), margs...)
	}
	if merge {
		// One row per title: the first member (the oldest row) that passes
		// the filter stands for the title.
		jw, jargs, _ := q.whereAs("j")
		clause := `(i.title_key = '' OR NOT EXISTS (SELECT 1 FROM library_item j WHERE j.title_key = i.title_key AND j.title_key != ''
			AND (` + betterRep + `)` + strings.Replace(jw, " WHERE ", " AND ", 1) + `))`
		where = andWhere(where, clause)
		args = append(append([]any{}, args...), jargs...)
	}
	return where, args, merge, nil
}

// betterRep: j is a better face for the title than i — a server's entry
// before a box's recording (the server's page is the one that opens), else
// the older row.
const betterRep = `(j.instance_id NOT LIKE 'box-%' AND i.instance_id LIKE 'box-%')
	OR ((j.instance_id LIKE 'box-%') = (i.instance_id LIKE 'box-%') AND j.rowid < i.rowid)`

const rowCols = `i.instance_id, i.item_id, i.kind, i.title, i.year, i.added_at, i.rating, i.content_rating, i.duration_ms, i.watched,
	i.view_offset_ms, i.last_viewed_at, i.leaf_count, i.viewed_leaf_count, i.child_count, i.ids, i.title_key, i.section_id,
	i.poster_ref, i.backdrop_ref, i.logo_ref, i.sort_title`

func scanRow(sc interface{ Scan(...any) error }) (Row, string, error) {
	var r Row
	var watched int
	var ids, sortTitle string
	if err := sc.Scan(&r.Instance, &r.Ref, &r.Kind, &r.Title, &r.Year, &r.AddedAt, &r.Rating, &r.ContentRating, &r.Duration, &watched,
		&r.ViewOffset, &r.LastViewedAt, &r.LeafCount, &r.ViewedLeafCount, &r.ChildCount, &ids, &r.TitleKey, &r.Section,
		&r.Poster, &r.Backdrop, &r.Logo, &sortTitle); err != nil {
		return Row{}, "", err
	}
	r.Watched = watched != 0
	r.TitleKey = readKey(r.TitleKey, r.Instance, r.Ref)
	if ids != "" {
		r.IDs = strings.Fields(ids)
	}
	return r, sortTitle, nil
}

// total counts the filtered list, remembered for totalTTL while no row
// changes.
func (x *Index) total(ctx context.Context, where string, args []any) (int, error) {
	key := where + fmt.Sprint(args...)
	x.mu.Lock()
	e, ok := x.totals[key]
	gen := x.gen
	x.mu.Unlock()
	if ok && e.gen == gen && x.now().Sub(e.at) < totalTTL {
		return e.n, nil
	}
	var n int
	if err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_item i`+where, args...).Scan(&n); err != nil {
		return 0, err
	}
	x.mu.Lock()
	if len(x.totals) >= totalMax {
		x.totals = map[string]totalEntry{}
	}
	x.totals[key] = totalEntry{n: n, at: x.now(), gen: gen}
	x.mu.Unlock()
	return n, nil
}

func (x *Index) meta(ctx context.Context, instance string) ([]Meta, error) {
	q := `SELECT instance_id, last_sweep_at, item_count, error FROM library_instance_state`
	var args []any
	if instance != "" {
		q += ` WHERE instance_id = ?`
		args = append(args, instance)
	}
	rows, err := x.db.QueryContext(ctx, q+` ORDER BY instance_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Meta{}
	for rows.Next() {
		var m Meta
		if err := rows.Scan(&m.Instance, &m.SyncedAt, &m.Items, &m.Error); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Search is the palette's search: films and series of every instance, at most
// limit (20 by default) rows, matched by word start.
func (x *Index) Search(ctx context.Context, q string, limit int, boxes []string) ([]Row, error) {
	if limit <= 0 {
		limit = 20
	}
	p, err := x.List(ctx, Query{Q: q, Limit: limit, Merge: true, Boxes: boxes})
	return p.Items, err
}

// Get returns one row of the index, with the picture a plugin names for it when it has none stored.
func (x *Index) Get(ctx context.Context, instance, ref string) (Row, bool, error) {
	r, ok, err := x.GetStored(ctx, instance, ref)
	if err == nil && ok {
		rs := []Row{r}
		x.fillPosters(ctx, rs)
		r = rs[0]
	}
	return r, ok, err
}

// GetStored returns one row as the index holds it: no question is put to a plugin source (for a caller that
// needs the title or the ids, not the picture).
func (x *Index) GetStored(ctx context.Context, instance, ref string) (Row, bool, error) {
	r, _, err := scanRow(x.db.QueryRowContext(ctx, `SELECT `+rowCols+` FROM library_item i WHERE i.instance_id = ? AND i.item_id = ?`, instance, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, false, nil
	}
	return r, err == nil, err
}

// HasFilm says whether any instance holds a film with this title (compared
// the way the index compares titles: case, accents and punctuation do not
// matter). It asks the index one title at a time and holds nothing in memory.
func (x *Index) HasFilm(ctx context.Context, title string) bool {
	norm := NormTitle(title)
	if norm == "" {
		return false
	}
	var one int
	// The phrase narrows it through the full-text table (no extra index to
	// carry: the size budget has no room), the equality makes it exact.
	err := x.db.QueryRowContext(ctx, `SELECT 1 FROM library_fts f JOIN library_item i ON i.rowid = f.rowid
		WHERE library_fts MATCH ? AND i.kind = 'film' AND i.norm_title = ? AND i.instance_id NOT LIKE 'box-%' LIMIT 1`, `"`+norm+`"`, norm).Scan(&one)
	return err == nil
}

// fillSources names every server each row's title is on. A row that stands
// alone has itself as its only source. One query for the page, through the
// key index.
func (x *Index) fillSources(ctx context.Context, rows []Row, boxes []string) error {
	var keys []any
	at := map[string][]int{}
	for i := range rows {
		rows[i].Sources = []Source{{Instance: rows[i].Instance, Ref: rows[i].Ref, Watched: rows[i].Watched}}
		if k := rows[i].TitleKey; !strings.HasPrefix(k, "local:") {
			if at[k] == nil {
				keys = append(keys, k)
			}
			at[k] = append(at[k], i)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	bc, bargs := boxCond("instance_id", boxes)
	rs, err := x.db.QueryContext(ctx, `SELECT title_key, instance_id, item_id, watched FROM library_item WHERE title_key != '' AND title_key IN (`+marks+`)
		AND `+bc+` ORDER BY instance_id, item_id`, append(keys, bargs...)...)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		var k, inst, ref string
		var w int
		if err := rs.Scan(&k, &inst, &ref, &w); err != nil {
			return err
		}
		for _, i := range at[k] {
			if rows[i].Instance == inst && rows[i].Ref == ref {
				continue
			}
			rows[i].Sources = append(rows[i].Sources, Source{Instance: inst, Ref: ref, Watched: w != 0})
		}
	}
	return rs.Err()
}

// Genres lists every genre of the index, sorted, for a filter list.
// Years lists the years the index has titles of, newest first (0 = unknown is left out).
func (x *Index) Years(ctx context.Context) ([]int, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT DISTINCT year FROM library_item WHERE year > 0 ORDER BY year DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int{}
	for rows.Next() {
		var y int
		if err := rows.Scan(&y); err != nil {
			return nil, err
		}
		out = append(out, y)
	}
	return out, rows.Err()
}

func (x *Index) Genres(ctx context.Context) ([]string, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT DISTINCT genre FROM library_genre WHERE genre <> '' ORDER BY genre COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
