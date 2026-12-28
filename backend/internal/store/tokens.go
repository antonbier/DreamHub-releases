package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// APIToken is a bearer token for app/API clients (PRINCIPLES.md: separate
// from the Basic Auth password, individually revocable). TokenHash is the
// hex-encoded SHA-256 of the plaintext token, which is never stored.
type APIToken struct {
	ID        int64
	UserID    int64
	Name      string
	TokenHash string
	CreatedAt time.Time
	// Kind is "api", "mcp" or "agent" (internal/apitoken).
	Kind string
	// Allowed is the JSON array of capability ids a non-api token may call.
	Allowed    string
	LastUsedAt time.Time
	// NotifyProposals: a new proposal made with this token raises an inbox
	// notification.
	NotifyProposals bool
}

const tokenColumns = `id, user_id, name, token_hash, created_at, kind, allowed, last_used_at, notify_proposals`

// CreateAPIToken stores a new token. kind and allowed (a JSON array) are
// validated by the caller.
func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, kind, allowed string) (APIToken, error) {
	now := s.timestamp()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, created_at, kind, allowed) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, name, tokenHash, now, kind, allowed)
	if err != nil {
		return APIToken{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return APIToken{}, err
	}
	return APIToken{ID: id, UserID: userID, Name: name, TokenHash: tokenHash, CreatedAt: parseTime(now), Kind: kind, Allowed: allowed}, nil
}

// APITokens returns a user's tokens, newest first.
func (s *Store) APITokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+tokenColumns+` FROM api_tokens WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// APITokenByHash looks up a token by its hash, for verifying a bearer
// request — across all users, since the request doesn't say who it's from.
func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (APIToken, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+tokenColumns+` FROM api_tokens WHERE token_hash = ?`, tokenHash)
	t, err := scanAPIToken(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return APIToken{}, ErrNotFound
		}
		return APIToken{}, err
	}
	return t, nil
}

// TouchAPIToken records a use of the token.
func (s *Store) TouchAPIToken(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, s.timestamp(), id)
	return err
}

// SetAPITokenAllowed replaces a token's allowed capability ids (a JSON
// array), scoped to its owner.
func (s *Store) SetAPITokenAllowed(ctx context.Context, userID, id int64, allowed string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET allowed = ? WHERE id = ? AND user_id = ?`, allowed, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAPITokenNotify switches the inbox notification for new proposals,
// scoped to the token's owner.
func (s *Store) SetAPITokenNotify(ctx context.Context, userID, id int64, on bool) error {
	v := 0
	if on {
		v = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET notify_proposals = ? WHERE id = ? AND user_id = ?`, v, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAPIToken revokes a token, scoped to its owner so one user can't
// revoke another's.
func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanAPIToken(row scannable) (APIToken, error) {
	var t APIToken
	var created, used string
	var notify int
	if err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.TokenHash, &created, &t.Kind, &t.Allowed, &used, &notify); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return APIToken{}, ErrNotFound
		}
		return APIToken{}, err
	}
	t.NotifyProposals = notify != 0
	t.CreatedAt = parseTime(created)
	if used != "" {
		t.LastUsedAt = parseTime(used)
	}
	return t, nil
}
