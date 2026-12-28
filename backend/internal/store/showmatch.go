package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// ShowMatch is the show on one database a recording title was matched to
// (docs/RENAME_PLAN.md, R2). ID 0 on a manual match says "not a show there".
type ShowMatch struct {
	ID     int64
	Name   string
	Manual bool // the person's choice: a search never replaces it
}

// ShowMatch returns the box's remembered match of a normalized title on a
// source ("tmdb" or "tvmaze"); ok false when there is none.
func (s *Store) ShowMatch(ctx context.Context, titleKey, source string) (ShowMatch, bool, error) {
	var m ShowMatch
	var manual int
	err := s.db.QueryRowContext(ctx, `SELECT show_id, name, manual FROM show_matches WHERE box_id = ? AND title_key = ? AND source = ?`,
		box.Key(ctx), titleKey, source).Scan(&m.ID, &m.Name, &manual)
	if errors.Is(err, sql.ErrNoRows) {
		return ShowMatch{}, false, nil
	}
	m.Manual = manual != 0
	return m, err == nil, err
}

// PutShowMatch remembers a match, replacing the one there. A search result
// (manual false) leaves a manual match alone.
func (s *Store) PutShowMatch(ctx context.Context, titleKey, source string, m ShowMatch) error {
	manual := 0
	if m.Manual {
		manual = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO show_matches (box_id, title_key, source, show_id, name, manual, set_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(box_id, title_key, source) DO UPDATE SET show_id = excluded.show_id, name = excluded.name,
		   manual = excluded.manual, set_at = excluded.set_at WHERE show_matches.manual = 0 OR excluded.manual = 1`,
		box.Key(ctx), titleKey, source, m.ID, m.Name, manual, s.timestamp())
	return err
}

// ForgetShowMatch removes a remembered match (the next batch searches again).
func (s *Store) ForgetShowMatch(ctx context.Context, titleKey, source string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM show_matches WHERE box_id = ? AND title_key = ? AND source = ?`, box.Key(ctx), titleKey, source)
	return err
}
