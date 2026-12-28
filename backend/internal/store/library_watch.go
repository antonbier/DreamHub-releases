package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Watch is one title on the watchlist: the person's intent to see it. It is
// installation-wide (the household shares it) and keyed by the title key, so
// a title that later appears on a server is the same entry.
type Watch struct {
	TitleKey  string   `json:"titleKey"`
	Kind      string   `json:"kind"` // film | series
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	IDs       []string `json:"ids,omitempty"` // "tmdb:603", "imdb:tt0133093"
	Source    string   `json:"source,omitempty"`
	CreatedAt int64    `json:"createdAt"`
}

const watchCols = `title_key, kind, title, year, ids, source, created_at`

func scanWatch(r rowScanner) (Watch, error) {
	var w Watch
	var ids string
	err := r.Scan(&w.TitleKey, &w.Kind, &w.Title, &w.Year, &ids, &w.Source, &w.CreatedAt)
	w.IDs = strings.Fields(ids)
	return w, err
}

// LibraryWatchlist lists the watchlist, newest first.
func (s *Store) LibraryWatchlist(ctx context.Context) ([]Watch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+watchCols+` FROM library_watch ORDER BY created_at DESC, title_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Watch{}
	for rows.Next() {
		w, err := scanWatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// LibraryWatch reads one entry; ok is false when the title is not on the list.
func (s *Store) LibraryWatch(ctx context.Context, titleKey string) (Watch, bool, error) {
	w, err := scanWatch(s.db.QueryRowContext(ctx, `SELECT `+watchCols+` FROM library_watch WHERE title_key = ?`, titleKey))
	if errors.Is(err, sql.ErrNoRows) {
		return Watch{}, false, nil
	}
	return w, err == nil, err
}

// AddLibraryWatch remembers a title. Remembering it again changes nothing (the
// first time and source stay); it reports whether the entry is new.
func (s *Store) AddLibraryWatch(ctx context.Context, w Watch, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO library_watch (`+watchCols+`) VALUES (?,?,?,?,?,?,?)`,
		w.TitleKey, w.Kind, w.Title, w.Year, strings.Join(w.IDs, " "), w.Source, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteLibraryWatch takes a title off the list.
func (s *Store) DeleteLibraryWatch(ctx context.Context, titleKey string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM library_watch WHERE title_key = ?`, titleKey)
	return err
}

// LibraryFavouriteKeys lists the library items any profile starred, as
// "<instance>/<ref>" with the title it was starred under (oldest first, one
// row per item).
func (s *Store) LibraryFavouriteKeys(ctx context.Context) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT fav_key, MAX(title) FROM favourites WHERE kind = ? GROUP BY fav_key ORDER BY MIN(created_at), fav_key`, FavLibrary)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var k [2]string
		if err := rows.Scan(&k[0], &k[1]); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// LibraryDone says whether a one-time step of the library has been done.
func (s *Store) LibraryDone(ctx context.Context, name string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM library_once WHERE name = ?`, name).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// LibraryOnce marks a one-time step done and reports true to the first
// caller only.
func (s *Store) LibraryOnce(ctx context.Context, name string, now int64) (first bool, err error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO library_once (name, done_at) VALUES (?, ?)`, name, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// BoxSeen lists the person's marks among a box's recordings: true = marked
// as seen, false = marked as not seen (which beats what the box's own player
// says). A recording without a mark is not in the map.
func (s *Store) BoxSeen(ctx context.Context, boxID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, seen FROM library_box_seen WHERE box_id = ?`, boxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var p string
		var seen int
		if err := rows.Scan(&p, &seen); err != nil {
			return nil, err
		}
		out[p] = seen != 0
	}
	return out, rows.Err()
}

// SetBoxSeen records the person's mark: seen, or not seen (an explicit mark
// that beats the box's own player). Clearing it (forget = true) hands the
// decision back to the box.
func (s *Store) SetBoxSeen(ctx context.Context, boxID, path string, seen bool, now int64) error {
	v := 0
	if seen {
		v = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_box_seen (box_id, path, at, seen) VALUES (?,?,?,?)
		ON CONFLICT (box_id, path) DO UPDATE SET seen = excluded.seen, at = excluded.at`, boxID, path, now, v)
	return err
}

// ClearBoxSeen drops the person's mark: what the box's player says counts again.
func (s *Store) ClearBoxSeen(ctx context.Context, boxID, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM library_box_seen WHERE box_id = ? AND path = ?`, boxID, path)
	return err
}

// HideContinue takes a title out of the Continue watching row (the household's
// own note); watching it again after `now` brings it back.
func (s *Store) HideContinue(ctx context.Context, instance, ref string, now int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_continue_hidden (instance, ref, at) VALUES (?,?,?)
		ON CONFLICT (instance, ref) DO UPDATE SET at = excluded.at`, instance, ref, now)
	return err
}

// HiddenContinue lists what was taken out of Continue watching: "instance\x00ref" → when.
func (s *Store) HiddenContinue(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT instance, ref, at FROM library_continue_hidden`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var i, r string
		var at int64
		if err := rows.Scan(&i, &r, &at); err != nil {
			return nil, err
		}
		out[i+"\x00"+r] = at
	}
	return out, rows.Err()
}
