package store

import (
	"context"
	"database/sql"
	"errors"
)

// JellyfinCache returns the Jellyfin hub's cached list for key, when it was synced (Unix
// seconds) and whether there is one.
func (s *Store) JellyfinCache(ctx context.Context, key string) (data string, syncedAt int64, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT data, synced_at FROM jellyfin_cache WHERE key = ?`, key).Scan(&data, &syncedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	return data, syncedAt, err == nil, err
}

// PutJellyfinCache stores or replaces the Jellyfin hub's cached list for key.
func (s *Store) PutJellyfinCache(ctx context.Context, key, data string, syncedAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO jellyfin_cache (key, data, synced_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET data = excluded.data, synced_at = excluded.synced_at`,
		key, data, syncedAt)
	return err
}

// ClearJellyfinCache forgets everything cached from the server — another server was
// set up, so the old one's library must not show under its name.
func (s *Store) ClearJellyfinCache(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM jellyfin_cache`)
	return err
}
