package store

import (
	"context"
	"database/sql"
	"errors"
)

// DiscoveryPicks returns a user's last saved recommendations (JSON) and
// when they were generated (Unix seconds); ok=false when there are none.
func (s *Store) DiscoveryPicks(ctx context.Context, userID int64) (data string, generatedAt int64, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT data, generated_at FROM discovery_picks WHERE user_id = ?`, userID).Scan(&data, &generatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	return data, generatedAt, err == nil, err
}

// PutDiscoveryPicks replaces a user's saved recommendations.
func (s *Store) PutDiscoveryPicks(ctx context.Context, userID int64, data string, generatedAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO discovery_picks (user_id, generated_at, data) VALUES (?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET generated_at = excluded.generated_at, data = excluded.data`,
		userID, generatedAt, data)
	return err
}

// DiscoveryFeedback is one title a user marked "not for me".
type DiscoveryFeedback struct {
	Key   string
	Label string
}

// DiscoveryNotForMe lists a user's "not for me" titles, newest first.
func (s *Store) DiscoveryNotForMe(ctx context.Context, userID int64) ([]DiscoveryFeedback, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, label FROM discovery_feedback WHERE user_id = ? ORDER BY created_at DESC, key`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DiscoveryFeedback
	for rows.Next() {
		var f DiscoveryFeedback
		if err := rows.Scan(&f.Key, &f.Label); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddDiscoveryNotForMe remembers a title (idempotent).
func (s *Store) AddDiscoveryNotForMe(ctx context.Context, userID int64, key, label string, at int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO discovery_feedback (user_id, key, label, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(user_id, key) DO NOTHING`, userID, key, label, at)
	return err
}

// RemoveDiscoveryNotForMe forgets a title.
func (s *Store) RemoveDiscoveryNotForMe(ctx context.Context, userID int64, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM discovery_feedback WHERE user_id = ? AND key = ?`, userID, key)
	return err
}
