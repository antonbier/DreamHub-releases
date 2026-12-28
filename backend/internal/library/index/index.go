// Package index is the library index: one SQLite row per film or series of
// every media server, filled by a throttled mark-and-sweep from the drivers
// and read by keyset paging. It replaces the old "one JSON row per list" caches
// (docs/LIBRARY_MODEL.md, "The index").
//
// The memory a sweep needs is one page, not the library; the answer to a list
// never waits for a server; a sweep that does not finish deletes nothing.
//
// The store keeps one SQLite connection: nothing here holds a transaction or
// a row set open while calling the database again.
package index

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/match"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// The limits of the index (docs/LIBRARY_MODEL.md, "Limits").
const (
	MaxItemsPerInstance = 100_000
	MaxItems            = 250_000
	PageSize            = 500 // items per request and rows per write transaction
	MaxChildren         = 5_000
	MaxDetail           = 5_000
	MaxContinue         = 40
	DefaultPause        = 100 * time.Millisecond
	DefaultDeadline     = 30 * time.Minute
	// ErrTooLarge is written to a status line, never returned partially
	// applied.
	errTooLarge = "too_large"
)

// Index is the library index over the installation's database.
type Index struct {
	db  *sql.DB
	now func() time.Time

	// Pause between two pages of a sweep (the throttle); Deadline is the most
	// time one sweep may take; both can be changed before use.
	Pause    time.Duration
	Deadline time.Duration
	// MaxPerInstance and MaxTotal are the limits on rows (the constants by
	// default); tests lower them.
	MaxPerInstance int

	// PosterFill, when set, names a picture for a box entry that has none stored. It is asked while
	// rows are read and its answer is never written to a table: what a plugin on the box knows is
	// kept in memory only (docs/PLAN_METADATA_SOURCES.md, safeguards).
	PosterFill func(ctx context.Context, r Row) string
	// ServerPosterFill does the same for a media server's entry that has no picture of its own but names a TMDB id.
	// It must not ask anything outside: it answers from what is stored.
	ServerPosterFill func(ctx context.Context, r Row) string
	MaxTotal         int

	sweep chan struct{} // one sweep at a time for the whole installation

	mu     sync.Mutex
	totals map[string]totalEntry // COUNT(*) of a filter, for 30 s
	gen    uint64                // bumped when rows change; a cached total of an older generation is dropped
}

type totalEntry struct {
	n   int
	at  time.Time
	gen uint64
}

// New opens the index over db (the store's database, migrated).
func New(db *sql.DB) *Index {
	return &Index{db: db, now: func() time.Time { return time.Now().UTC() },
		Pause: DefaultPause, Deadline: DefaultDeadline, MaxPerInstance: MaxItemsPerInstance, MaxTotal: MaxItems,
		sweep: make(chan struct{}, 1), totals: map[string]totalEntry{}}
}

// SetClock replaces the clock (tests).
func (x *Index) SetClock(now func() time.Time) { x.now = now }

func (x *Index) unix() int64 { return x.now().Unix() }

func (x *Index) changed() {
	x.mu.Lock()
	x.gen++
	x.mu.Unlock()
}

// ---- the item row ------------------------------------------------------

// kindOf maps the common item type to the index's kind; "" for what the index
// does not hold (seasons, episodes).
func kindOf(typ string) string {
	switch typ {
	case "movie":
		return "film"
	case "show":
		return "series"
	}
	return ""
}

// NormTitle is the title as the index compares and searches it: lower case,
// accents folded, punctuation gone, one space between words.
func NormTitle(s string) string { return titles.Normalize(s) }

var articles = []string{"the ", "a ", "an ", "der ", "die ", "das ", "le ", "la ", "les ", "il ", "lo ", "el "}

// SortTitle is what the title sort uses: the normalised title without a
// leading article, so "The Matrix" sorts under M. A title that is only an
// article keeps it.
func SortTitle(norm string) string {
	for _, a := range articles {
		if strings.HasPrefix(norm, a) && len(norm) > len(a) {
			return norm[len(a):]
		}
	}
	return norm
}

// TitleKey is the key titles of different servers are joined on
// (match.Key): the sure id, or without one the item itself.
func TitleKey(kind, instance, ref string, ids []string) string {
	return match.Key(kind, instance, ref, ids)
}

// storedKey is what the table keeps: an item that stands alone has an empty
// key, so the key index holds only titles that can meet another server's.
func storedKey(key, instance, ref string) string {
	if key == "local:"+instance+":"+ref {
		return ""
	}
	return key
}

// readKey is the inverse: the key a reader sees.
func readKey(stored, instance, ref string) string {
	if stored == "" {
		return "local:" + instance + ":" + ref
	}
	return stored
}

type row struct {
	item  library.Item
	kind  string
	norm  string
	sort  string
	ids   string
	key   string
	watch int
}

func makeRow(instance string, it library.Item, links map[string]string) (row, bool) {
	kind := kindOf(it.Type)
	if kind == "" || it.Ref == "" {
		return row{}, false
	}
	r := row{item: it, kind: kind, norm: NormTitle(it.Title)}
	r.sort = SortTitle(r.norm)
	r.ids = strings.Join(it.IDs, " ")
	r.key = storedKey(TitleKey(kind, instance, it.Ref, it.IDs), instance, it.Ref)
	if k, ok := links[it.Ref]; ok {
		r.key = k
	}
	if it.Watched() {
		r.watch = 1
	}
	return r, true
}

func ref(r *library.ImageRef) string {
	if r == nil {
		return ""
	}
	return r.Ref
}

const upsertItem = `INSERT INTO library_item
	(instance_id, item_id, section_id, kind, title, norm_title, sort_title, year, added_at, rating, content_rating, duration_ms,
	 watched, view_offset_ms, last_viewed_at, leaf_count, viewed_leaf_count, child_count, ids, title_key,
	 poster_ref, backdrop_ref, logo_ref, epoch)
	VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT (instance_id, item_id) DO UPDATE SET
	 section_id=excluded.section_id, kind=excluded.kind, title=excluded.title, norm_title=excluded.norm_title,
	 sort_title=excluded.sort_title, year=excluded.year, added_at=excluded.added_at, rating=excluded.rating,
	 content_rating=excluded.content_rating, duration_ms=excluded.duration_ms, watched=excluded.watched,
	 view_offset_ms=excluded.view_offset_ms, last_viewed_at=excluded.last_viewed_at, leaf_count=excluded.leaf_count,
	 viewed_leaf_count=excluded.viewed_leaf_count, child_count=excluded.child_count, ids=excluded.ids,
	 title_key=excluded.title_key, poster_ref=excluded.poster_ref, backdrop_ref=excluded.backdrop_ref,
	 logo_ref=excluded.logo_ref, epoch=excluded.epoch`

// writeItems upserts items of one section in transactions of at most PageSize
// rows (a caller with a longer slice gets several). It returns how many rows
// it wrote (items of a kind the index does not hold are skipped).
func (x *Index) writeItems(ctx context.Context, instance, section string, epoch int64, items []library.Item, links map[string]string) (int, error) {
	written := 0
	for len(items) > 0 {
		n := min(len(items), PageSize)
		chunk := items[:n]
		items = items[n:]
		w, err := x.writeChunk(ctx, instance, section, epoch, chunk, links)
		written += w
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func (x *Index) writeChunk(ctx context.Context, instance, section string, epoch int64, items []library.Item, links map[string]string) (int, error) {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	up, err := tx.PrepareContext(ctx, upsertItem)
	if err != nil {
		return 0, err
	}
	defer up.Close()
	delGenre, err := tx.PrepareContext(ctx, `DELETE FROM library_genre WHERE instance_id = ? AND item_id = ?`)
	if err != nil {
		return 0, err
	}
	defer delGenre.Close()
	addGenre, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO library_genre (instance_id, item_id, genre) VALUES (?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer addGenre.Close()
	n := 0
	for _, it := range items {
		r, ok := makeRow(instance, it, links)
		if !ok {
			continue
		}
		if _, err := up.ExecContext(ctx, instance, it.Ref, section, r.kind, it.Title, r.norm, r.sort, it.Year, it.AddedAt, it.Rating,
			it.ContentRating, it.Duration, r.watch, it.ViewOffset, it.LastViewedAt, it.LeafCount, it.ViewedLeafCount, it.ChildCount,
			r.ids, r.key, ref(it.Poster), ref(it.Backdrop), ref(it.Logo), epoch); err != nil {
			return 0, err
		}
		if _, err := delGenre.ExecContext(ctx, instance, it.Ref); err != nil {
			return 0, err
		}
		for _, g := range it.Genres {
			if g = strings.TrimSpace(g); g != "" {
				if _, err := addGenre.ExecContext(ctx, instance, it.Ref, g); err != nil {
					return 0, err
				}
			}
		}
		n++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	x.changed()
	return n, nil
}

// ---- instance state ----------------------------------------------------

// State is what the index knows about one instance.
type State struct {
	Instance    string `json:"instance"`
	Epoch       int64  `json:"epoch"`
	LastProbeAt int64  `json:"lastProbeAt"`
	LastSweepAt int64  `json:"lastSweepAt"`
	Items       int    `json:"items"`
	Error       string `json:"error,omitempty"`
}

// State reads the state of an instance (zero when it has none).
func (x *Index) State(ctx context.Context, instance string) (State, error) {
	st := State{Instance: instance}
	err := x.db.QueryRowContext(ctx, `SELECT epoch, last_probe_at, last_sweep_at, item_count, error FROM library_instance_state WHERE instance_id = ?`,
		instance).Scan(&st.Epoch, &st.LastProbeAt, &st.LastSweepAt, &st.Items, &st.Error)
	if err == sql.ErrNoRows {
		return st, nil
	}
	return st, err
}

func (x *Index) setError(instance, msg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = x.db.ExecContext(ctx, `INSERT INTO library_instance_state (instance_id, error) VALUES (?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET error = excluded.error`, instance, msg)
}

// Instances lists the instances the index holds anything of.
func (x *Index) Instances(ctx context.Context) ([]State, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT instance_id, epoch, last_probe_at, last_sweep_at, item_count, error FROM library_instance_state ORDER BY instance_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []State
	for rows.Next() {
		var st State
		if err := rows.Scan(&st.Instance, &st.Epoch, &st.LastProbeAt, &st.LastSweepAt, &st.Items, &st.Error); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// Section is one library of an instance as the index holds it.
type Section struct {
	Instance string `json:"instance"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"` // movie | show
	Selected bool   `json:"selected"`
	Items    int    `json:"items"`
	SyncedAt int64  `json:"syncedAt"`
}

// Sections lists an instance's libraries.
func (x *Index) Sections(ctx context.Context, instance string) ([]Section, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT instance_id, section_id, title, kind, selected, item_count, synced_at
		FROM library_section WHERE instance_id = ? ORDER BY title, section_id`, instance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Section
	for rows.Next() {
		var s Section
		var sel int
		if err := rows.Scan(&s.Instance, &s.ID, &s.Title, &s.Kind, &sel, &s.Items, &s.SyncedAt); err != nil {
			return nil, err
		}
		s.Selected = sel != 0
		out = append(out, s)
	}
	return out, rows.Err()
}

// SelectSection chooses whether a library is indexed. A deselected library
// loses its rows at the next sweep.
func (x *Index) SelectSection(ctx context.Context, instance, section string, selected bool) error {
	v := 0
	if selected {
		v = 1
	}
	_, err := x.db.ExecContext(ctx, `UPDATE library_section SET selected = ? WHERE instance_id = ? AND section_id = ?`, v, instance, section)
	return err
}

// Count is the number of rows of an instance.
func (x *Index) Count(ctx context.Context, instance string) (int, error) {
	var n int
	err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_item WHERE instance_id = ?`, instance).Scan(&n)
	return n, err
}

// Remove forgets everything of an instance except the person's corrections
// (library_link).
func (x *Index) Remove(ctx context.Context, instance string) error {
	if err := x.deleteWhere(ctx, `instance_id = ?`, instance); err != nil { // triggers clean genres, details, children
		return fmt.Errorf("index: removing %s: %w", instance, err)
	}
	for _, q := range []string{
		`DELETE FROM library_section WHERE instance_id = ?`,
		`DELETE FROM library_children WHERE instance_id = ?`,
		`DELETE FROM library_detail WHERE instance_id = ?`,
		`DELETE FROM library_continue WHERE instance_id = ?`,
		`DELETE FROM library_instance_state WHERE instance_id = ?`,
	} {
		if _, err := x.db.ExecContext(ctx, q, instance); err != nil {
			return fmt.Errorf("index: removing %s: %w", instance, err)
		}
	}
	x.changed()
	return nil
}
