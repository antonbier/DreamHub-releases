package store

import (
	"context"
	"strconv"
)

// RequestLogAdd notes that a title was requested through DreamHub (by whom,
// when). A title asked for again keeps one row, the newest.
func (s *Store) RequestLogAdd(ctx context.Context, kind string, tmdb, userID, at int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_request_log (kind, tmdb, user_id, at) VALUES (?,?,?,?)
		ON CONFLICT (kind, tmdb) DO UPDATE SET user_id = excluded.user_id, at = excluded.at`, kind, tmdb, userID, at)
	return err
}

// RequestLogKeys lists the titles requested through DreamHub as "film:603".
func (s *Store) RequestLogKeys(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, tmdb FROM library_request_log`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var kind string
		var id int64
		if err := rows.Scan(&kind, &id); err != nil {
			return nil, err
		}
		out[RequestLogKey(kind, id)] = true
	}
	return out, rows.Err()
}

// RequestLogKey is the key of a title in the log and in the screens.
func RequestLogKey(kind string, tmdb int64) string { return kind + ":" + strconv.FormatInt(tmdb, 10) }
