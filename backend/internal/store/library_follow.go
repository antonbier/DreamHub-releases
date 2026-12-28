package store

import (
	"context"
	"database/sql"
	"errors"
)

// Levels of a follow (docs/PLAN_LIBRARY.md, decision 9). "auto" (do it
// myself) needs a confirmed rule and arrives with stage 5.
const (
	FollowRemember = "remember"
	FollowTell     = "tell"
	FollowSuggest  = "suggest"
)

// Follow is the person's intent for one series. It is installation-wide; the
// box that records is stored on it, never "whatever box is selected".
type Follow struct {
	TitleKey    string `json:"titleKey"`
	Instance    string `json:"instance"` // the entry the follow was made on (a face for the title)
	Ref         string `json:"ref"`
	Title       string `json:"title"`
	Level       string `json:"level"`
	Daily       bool   `json:"daily,omitempty"`
	Paused      bool   `json:"paused,omitempty"`
	RecordBoxID string `json:"recordBox,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

const followCols = `title_key, instance_id, item_id, title, level, daily, paused, record_box_id, created_at, updated_at`

func scanFollow(r rowScanner) (Follow, error) {
	var f Follow
	var daily, paused int
	err := r.Scan(&f.TitleKey, &f.Instance, &f.Ref, &f.Title, &f.Level, &daily, &paused, &f.RecordBoxID, &f.CreatedAt, &f.UpdatedAt)
	f.Daily, f.Paused = daily != 0, paused != 0
	return f, err
}

// LibraryFollow reads the follow of a title; ok is false when there is none.
func (s *Store) LibraryFollow(ctx context.Context, titleKey string) (Follow, bool, error) {
	f, err := scanFollow(s.db.QueryRowContext(ctx, `SELECT `+followCols+` FROM library_follow WHERE title_key = ?`, titleKey))
	if errors.Is(err, sql.ErrNoRows) {
		return Follow{}, false, nil
	}
	return f, err == nil, err
}

// LibraryFollows lists every follow, newest first.
func (s *Store) LibraryFollows(ctx context.Context) ([]Follow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+followCols+` FROM library_follow ORDER BY created_at DESC, title_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Follow{}
	for rows.Next() {
		f, err := scanFollow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveLibraryFollow creates or replaces a follow. The creation time of an
// existing one is kept.
func (s *Store) SaveLibraryFollow(ctx context.Context, f Follow, now int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_follow (`+followCols+`) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (title_key) DO UPDATE SET instance_id = excluded.instance_id, item_id = excluded.item_id, title = excluded.title,
			level = excluded.level, daily = excluded.daily, paused = excluded.paused, record_box_id = excluded.record_box_id, updated_at = excluded.updated_at`,
		f.TitleKey, f.Instance, f.Ref, f.Title, f.Level, b2i(f.Daily), b2i(f.Paused), f.RecordBoxID, now, now)
	return err
}

// DeleteLibraryFollow stops following a title.
func (s *Store) DeleteLibraryFollow(ctx context.Context, titleKey string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM library_follow WHERE title_key = ?`, titleKey)
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
