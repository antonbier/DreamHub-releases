package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// KeepList remembers the raw bytes of a list a box's plugin made, one per box
// and source, replacing the earlier copy.
func (s *Store) KeepList(ctx context.Context, boxID, sourceID string, data []byte, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO kept_lists (box_id, source_id, saved_at, data) VALUES (?, ?, ?, ?)
		ON CONFLICT (box_id, source_id) DO UPDATE SET saved_at = excluded.saved_at, data = excluded.data`,
		boxID, sourceID, at.UTC().Format(time.RFC3339), data)
	return err
}

// KeptList returns the kept list of a box's source and when it was kept; ok is
// false when there is none.
func (s *Store) KeptList(ctx context.Context, boxID, sourceID string) (data []byte, at time.Time, ok bool, err error) {
	var saved string
	err = s.db.QueryRowContext(ctx, `SELECT saved_at, data FROM kept_lists WHERE box_id = ? AND source_id = ?`, boxID, sourceID).Scan(&saved, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	at, _ = time.Parse(time.RFC3339, saved)
	return data, at, true, nil
}

// HasKeptList says whether a list is kept, without reading it.
func (s *Store) HasKeptList(ctx context.Context, boxID, sourceID string) bool {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM kept_lists WHERE box_id = ? AND source_id = ?`, boxID, sourceID).Scan(&n)
	return n > 0
}
