package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Errors a caller can tell apart.
var (
	ErrDeclExtExists = errors.New("store: an extension with this id exists")
	ErrDeclExtLimit  = errors.New("store: too many declarative extensions")
)

// DeclExt is a stored declarative extension. Body is the canonical manifest
// JSON that internal/extdecl validated; this package never looks inside it.
type DeclExt struct {
	ID           string
	CreatedBy    int64 // 0: the profile is gone
	Name         string
	Schema       int
	Body         string
	Enabled      bool
	PausedReason string
	Revision     int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const declExtColumns = `id, COALESCE(created_by, 0), name, schema, body, enabled, paused_reason, revision, created_at, updated_at`

// CreateDeclExt stores e (times and revision are set) unless the id is taken
// or maxTotal extensions exist. The change entry is written in the same
// transaction.
func (s *Store) CreateDeclExt(ctx context.Context, e DeclExt, maxTotal int, entry ChangeEntry) (DeclExt, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DeclExt{}, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM extensions_declarative`).Scan(&n); err != nil {
		return DeclExt{}, err
	}
	if n >= maxTotal {
		return DeclExt{}, ErrDeclExtLimit
	}
	now := s.now().UTC()
	e.CreatedAt, e.UpdatedAt, e.Enabled, e.Revision = now, now, true, 1
	var by any
	if e.CreatedBy != 0 {
		by = e.CreatedBy
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO extensions_declarative (id, created_by, name, schema, body, enabled, revision, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, 1, ?, ?)`,
		e.ID, by, e.Name, e.Schema, e.Body, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		if isUniqueViolation(err) {
			return DeclExt{}, ErrDeclExtExists
		}
		return DeclExt{}, err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return DeclExt{}, err
	}
	return e, tx.Commit()
}

// DeclExt returns one extension.
func (s *Store) DeclExt(ctx context.Context, id string) (DeclExt, error) {
	return scanDeclExt(s.db.QueryRowContext(ctx, `SELECT `+declExtColumns+` FROM extensions_declarative WHERE id = ?`, id))
}

// DeclExts returns all extensions, oldest first.
func (s *Store) DeclExts(ctx context.Context) ([]DeclExt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+declExtColumns+` FROM extensions_declarative ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeclExt
	for rows.Next() {
		e, err := scanDeclExt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpdateDeclExt replaces the manifest. Values of secrets the new manifest no
// longer names (keep is the list of names it does) are deleted; the pause
// state stays.
func (s *Store) UpdateDeclExt(ctx context.Context, id, name string, schema int, body string, keep []string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE extensions_declarative SET name = ?, schema = ?, body = ?, revision = revision + 1, updated_at = ? WHERE id = ?`,
		name, schema, body, s.now().UTC().Format(time.RFC3339Nano), id)
	if err := affectedOrNotFound(res, err); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM extension_secrets WHERE ext_id = ?`, id)
	if err != nil {
		return err
	}
	var drop []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		kept := false
		for _, k := range keep {
			kept = kept || k == n
		}
		if !kept {
			drop = append(drop, n)
		}
	}
	rows.Close()
	for _, n := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM extension_secrets WHERE ext_id = ? AND name = ?`, id, n); err != nil {
			return err
		}
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// SetDeclExtEnabled pauses (with a reason) or resumes an extension.
func (s *Store) SetDeclExtEnabled(ctx context.Context, id string, enabled bool, reason string, entry ChangeEntry) error {
	if enabled {
		reason = ""
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE extensions_declarative SET enabled = ?, paused_reason = ?, updated_at = ? WHERE id = ?`,
		enabled, reason, s.now().UTC().Format(time.RFC3339Nano), id)
	if err := affectedOrNotFound(res, err); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteDeclExt removes an extension with its secrets.
func (s *Store) DeleteDeclExt(ctx context.Context, id string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM extensions_declarative WHERE id = ?`, id)
	if err := affectedOrNotFound(res, err); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// SetDeclExtSecret stores the value behind a secret name. The change entry
// must not contain the value.
func (s *Store) SetDeclExtSecret(ctx context.Context, id, name, value string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM extensions_declarative WHERE id = ?`, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO extension_secrets (ext_id, name, value, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (ext_id, name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		id, name, value, s.timestamp()); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearDeclExtSecret removes one secret value.
func (s *Store) ClearDeclExtSecret(ctx context.Context, id, name string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM extension_secrets WHERE ext_id = ? AND name = ?`, id, name)
	if err := affectedOrNotFound(res, err); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// DeclExtSecret returns a secret's value, for use inside the core only (the
// network layer filling a header). ErrNotFound when it was never set.
func (s *Store) DeclExtSecret(ctx context.Context, id, name string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM extension_secrets WHERE ext_id = ? AND name = ?`, id, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// DeclExtSecretNames returns the names that have a value set, sorted.
func (s *Store) DeclExtSecretNames(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM extension_secrets WHERE ext_id = ? ORDER BY name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func scanDeclExt(row scannable) (DeclExt, error) {
	var e DeclExt
	var created, updated string
	var enabled int
	if err := row.Scan(&e.ID, &e.CreatedBy, &e.Name, &e.Schema, &e.Body, &enabled, &e.PausedReason, &e.Revision, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DeclExt{}, ErrNotFound
		}
		return DeclExt{}, err
	}
	e.Enabled = enabled != 0
	e.CreatedAt, e.UpdatedAt = parseTime(created), parseTime(updated)
	return e, nil
}

// SetDeclExtWebhook stores the hash of an extension's webhook secret
// (replacing the old one: that is the rotation). The entry must not contain
// the secret.
func (s *Store) SetDeclExtWebhook(ctx context.Context, id, hash string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM extensions_declarative WHERE id = ?`, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO extension_webhooks (ext_id, hash, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (ext_id) DO UPDATE SET hash = excluded.hash, updated_at = excluded.updated_at`,
		id, hash, s.timestamp()); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearDeclExtWebhook forgets the webhook secret (no-op when none exists).
func (s *Store) ClearDeclExtWebhook(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM extension_webhooks WHERE ext_id = ?`, id)
	return err
}

// DeclExtWebhookHash returns the stored hash; ErrNotFound when the extension
// has none (or does not exist).
func (s *Store) DeclExtWebhookHash(ctx context.Context, id string) (string, error) {
	var h string
	err := s.db.QueryRowContext(ctx, `SELECT hash FROM extension_webhooks WHERE ext_id = ?`, id).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return h, err
}

// DeclExtHasWebhook reports whether a secret exists, for the extension view.
func (s *Store) DeclExtHasWebhook(ctx context.Context, id string) (bool, error) {
	_, err := s.DeclExtWebhookHash(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
