package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Notification is one persisted event from the core event bus
// (docs/archive/V1_PLAN.md, WP7): "detection, not automation" — a recording
// started/finished, disk crossed a threshold, a hub's status changed.
// Key+params, never finished text — translated client-side the same way
// status.Problem is everywhere else.
type Notification struct {
	ID     int64
	At     time.Time
	Key    string
	Params json.RawMessage
	ReadAt *time.Time
}

// AppendNotification records a new event.
func (s *Store) AppendNotification(ctx context.Context, key string, params json.RawMessage) (Notification, error) {
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	at := s.timestamp()
	res, err := s.db.ExecContext(ctx, `INSERT INTO notifications (at, key, params) VALUES (?, ?, ?)`, at, key, string(params))
	if err != nil {
		return Notification{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Notification{}, err
	}
	return Notification{ID: id, At: parseTime(at), Key: key, Params: params}, nil
}

// unreadFor is the SQL that says a notification is read by user ?: it is at
// or below the profile's mark, or older than the profile itself.
const readFor = `((r.up_to IS NOT NULL AND n.id <= r.up_to) OR (u.created_at IS NOT NULL AND n.at < u.created_at))`

// hiddenFor says the profile pushed the entry out of its inbox: cleared up to
// it, or dismissed on its own.
const hiddenFor = `((c.up_to IS NOT NULL AND n.id <= c.up_to) OR EXISTS (SELECT 1 FROM notification_dismissed d WHERE d.user_id = ?1 AND d.notification_id = n.id))`

const notificationsFrom = ` FROM notifications n
	LEFT JOIN notification_reads r ON r.user_id = ?1
	LEFT JOIN notification_clears c ON c.user_id = ?1
	LEFT JOIN users u ON u.id = ?1`

// Notifications returns the most recent events, newest first, with ReadAt
// set for those the profile has read.
func (s *Store) Notifications(ctx context.Context, userID int64, limit int, unreadOnly bool) ([]Notification, error) {
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT n.id, n.at, n.key, n.params, ` + readFor + notificationsFrom + ` WHERE NOT ` + hiddenFor
	if unreadOnly {
		q += ` AND NOT ` + readFor
	}
	q += ` ORDER BY n.id DESC LIMIT ?2`
	rows, err := s.db.QueryContext(ctx, q, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		var at, params string
		var read bool
		if err := rows.Scan(&n.ID, &at, &n.Key, &params, &read); err != nil {
			return nil, err
		}
		n.At = parseTime(at)
		n.Params = json.RawMessage(params)
		if read {
			t := n.At
			n.ReadAt = &t
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// UnreadNotifications counts the events the profile has not read.
func (s *Store) UnreadNotifications(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+notificationsFrom+` WHERE NOT `+hiddenFor+` AND NOT `+readFor, userID).Scan(&n)
	return n, err
}

// MarkNotificationsRead marks everything so far as read for one profile only.
func (s *Store) MarkNotificationsRead(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO notification_reads (user_id, up_to)
		VALUES (?1, COALESCE((SELECT MAX(id) FROM notifications), 0))
		ON CONFLICT(user_id) DO UPDATE SET up_to = excluded.up_to`, userID)
	return err
}

// DismissNotification pushes one entry out of one profile's inbox.
func (s *Store) DismissNotification(ctx context.Context, userID, id int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO notification_dismissed (user_id, notification_id) VALUES (?, ?)`, userID, id)
	return err
}

// ClearNotifications pushes everything so far out of one profile's inbox.
func (s *Store) ClearNotifications(ctx context.Context, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO notification_clears (user_id, up_to)
		VALUES (?1, COALESCE((SELECT MAX(id) FROM notifications), 0))
		ON CONFLICT(user_id) DO UPDATE SET up_to = excluded.up_to`, userID); err != nil {
		return err
	}
	// The single dismissals below the mark are covered by it now.
	if _, err := tx.ExecContext(ctx, `DELETE FROM notification_dismissed WHERE user_id = ?1 AND notification_id <= (SELECT up_to FROM notification_clears WHERE user_id = ?1)`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// HasNotification reports whether an entry with this key and this value of one
// of its params exists (any age, any profile's marks) — so an event that is
// announced once per value, like a new DreamHub version, is not announced again
// after a restart.
func (s *Store) HasNotification(ctx context.Context, key, param, value string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE key = ? AND json_extract(params, '$.' || ?) = ?`, key, param, value).Scan(&n)
	return n > 0, err
}

// PruneNotifications deletes entries older than the cutoff, and the
// dismissals that point at entries no longer there.
func (s *Store) PruneNotifications(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notifications WHERE at < ?`, before.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		_, err = s.db.ExecContext(ctx, `DELETE FROM notification_dismissed WHERE notification_id NOT IN (SELECT id FROM notifications)`)
		if err == nil {
			_, err = s.db.ExecContext(ctx, `DELETE FROM tv_inbox_seen WHERE notification_id NOT IN (SELECT id FROM notifications)`)
		}
	}
	return n, err
}

// TVInbox lists the newest events of the given keys that the TV has not shown
// this profile yet (and the profile has not pushed out of its own inbox),
// newest first.
func (s *Store) TVInbox(ctx context.Context, userID int64, keys []string, since time.Time, limit int) ([]Notification, error) {
	if limit <= 0 || len(keys) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	args := []any{userID}
	for _, k := range keys {
		args = append(args, k)
	}
	args = append(args, since.UTC().Format(time.RFC3339Nano), limit)
	rows, err := s.db.QueryContext(ctx, `SELECT n.id, n.at, n.key, n.params FROM notifications n
		LEFT JOIN notification_clears c ON c.user_id = ?1
		WHERE n.key IN (`+ph+`) AND n.at >= ?
		AND NOT ((c.up_to IS NOT NULL AND n.id <= c.up_to) OR EXISTS (SELECT 1 FROM notification_dismissed d WHERE d.user_id = ?1 AND d.notification_id = n.id))
		AND NOT EXISTS (SELECT 1 FROM tv_inbox_seen t WHERE t.user_id = ?1 AND t.notification_id = n.id)
		ORDER BY n.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		var at, params string
		if err := rows.Scan(&n.ID, &at, &n.Key, &params); err != nil {
			return nil, err
		}
		n.At = parseTime(at)
		n.Params = json.RawMessage(params)
		out = append(out, n)
	}
	return out, rows.Err()
}

// MarkTVInboxSeen notes that the TV showed these entries to a profile.
func (s *Store) MarkTVInboxSeen(ctx context.Context, userID int64, ids []int64) error {
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO tv_inbox_seen (user_id, notification_id) VALUES (?, ?)`, userID, id); err != nil {
			return err
		}
	}
	return nil
}
