package store

import (
	"context"
	"time"
)

// CallRetention is how long the call log is kept.
const CallRetention = 30 * 24 * time.Hour

// MaxCalls bounds the table whatever the age: a token that keeps hitting its
// limit still writes a row per call, and the box's storage is small.
const MaxCalls = 50000

// Call is one logged call by an assistant token. It holds no input or
// output on purpose.
type Call struct {
	ID         int64
	At         time.Time
	TokenID    int64
	TokenName  string
	Capability string
	Kind       string
	Result     string
	Code       string
	DurationMS int64
}

// AppendCall records a call.
func (s *Store) AppendCall(ctx context.Context, c Call) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO capability_calls (at, token_id, token_name, capability, kind, result, code, duration_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.At.UTC().Format(time.RFC3339Nano), c.TokenID, c.TokenName, c.Capability, c.Kind, c.Result, c.Code, c.DurationMS)
	return err
}

// Calls returns the most recent calls, newest first. tokenID 0 means every
// token's.
func (s *Store) Calls(ctx context.Context, tokenID int64, limit int) ([]Call, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, at, token_id, token_name, capability, kind, result, code, duration_ms FROM capability_calls
		 WHERE ? = 0 OR token_id = ? ORDER BY id DESC LIMIT ?`, tokenID, tokenID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Call
	for rows.Next() {
		var c Call
		var at string
		if err := rows.Scan(&c.ID, &at, &c.TokenID, &c.TokenName, &c.Capability, &c.Kind, &c.Result, &c.Code, &c.DurationMS); err != nil {
			return nil, err
		}
		c.At = parseTime(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// PruneCalls deletes calls older than CallRetention and, beyond that, all but
// the newest MaxCalls.
func (s *Store) PruneCalls(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM capability_calls WHERE at < ?`,
		s.now().UTC().Add(-CallRetention).Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	res, err = s.db.ExecContext(ctx,
		`DELETE FROM capability_calls WHERE id <= (SELECT id FROM capability_calls ORDER BY id DESC LIMIT 1 OFFSET ?)`, MaxCalls)
	if err != nil {
		return n, err
	}
	m, _ := res.RowsAffected()
	return n + m, nil
}
