package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrRuleRunDuplicate: this rule already ran for this event.
var ErrRuleRunDuplicate = errors.New("store: rule already ran for this event")

// Rule is a stored rule. Body is the canonical JSON that internal/rules
// validated; this package never looks inside it.
type Rule struct {
	ID           int64
	UserID       int64
	Name         string
	Schema       int
	Body         string
	Enabled      bool
	PausedReason string
	Failures     int
	Envelope     string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const ruleColumns = `id, user_id, name, schema, body, enabled, paused_reason, failures, envelope, created_at, updated_at`

// CreateRule stores r (ID and times are set) unless the profile already has
// maxPerUser rules (ErrRuleLimit).
func (s *Store) CreateRule(ctx context.Context, r Rule, maxPerUser int) (Rule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM rules WHERE user_id = ?`, r.UserID).Scan(&n); err != nil {
		return Rule{}, err
	}
	if n >= maxPerUser {
		return Rule{}, ErrRuleLimit
	}
	now := s.now().UTC()
	r.CreatedAt, r.UpdatedAt = now, now
	r.Enabled = true
	res, err := tx.ExecContext(ctx,
		`INSERT INTO rules (user_id, name, schema, body, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
		r.UserID, r.Name, r.Schema, r.Body, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return Rule{}, err
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return Rule{}, err
	}
	return r, tx.Commit()
}

// ErrRuleLimit: the profile already has the maximum number of rules.
var ErrRuleLimit = errors.New("store: too many rules for this profile")

// Rule returns one rule.
func (s *Store) Rule(ctx context.Context, id int64) (Rule, error) {
	return scanRule(s.db.QueryRowContext(ctx, `SELECT `+ruleColumns+` FROM rules WHERE id = ?`, id))
}

// Rules returns the rules of a profile, oldest first; userID 0 means all.
func (s *Store) Rules(ctx context.Context, userID int64) ([]Rule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+ruleColumns+` FROM rules WHERE (? = 0 OR user_id = ?) ORDER BY id`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRule replaces a rule's content. The envelope (what a person
// confirmed) is cleared: an edited rule needs a new confirmation. The rule
// keeps its pause state.
func (s *Store) UpdateRule(ctx context.Context, id int64, name string, schema int, body string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE rules SET name = ?, schema = ?, body = ?, envelope = '', updated_at = ? WHERE id = ?`,
		name, schema, body, s.now().UTC().Format(time.RFC3339Nano), id)
	return affectedOrNotFound(res, err)
}

// SetRuleEnabled pauses (enabled false, with a reason) or resumes a rule.
// Resuming also resets the failure count.
func (s *Store) SetRuleEnabled(ctx context.Context, id int64, enabled bool, reason string) error {
	if enabled {
		reason = ""
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE rules SET enabled = ?, paused_reason = ?, failures = CASE WHEN ? THEN 0 ELSE failures END, updated_at = ? WHERE id = ?`,
		enabled, reason, enabled, s.now().UTC().Format(time.RFC3339Nano), id)
	return affectedOrNotFound(res, err)
}

// SetRuleEnvelope records the hash of what a person confirmed (R4).
func (s *Store) SetRuleEnvelope(ctx context.Context, id int64, envelope string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE rules SET envelope = ? WHERE id = ?`, envelope, id)
	return affectedOrNotFound(res, err)
}

// ConfirmRuleRun stores a rule's run-stage body together with the hash of the
// envelope a person confirmed, in one statement that only matches while the
// rule is still exactly as that person saw it (oldBody): an edit between the
// preview and the confirmation makes it ErrNotFound-like (ErrRuleChanged).
func (s *Store) ConfirmRuleRun(ctx context.Context, id int64, oldBody, newBody, envelope string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE rules SET body = ?, envelope = ?, updated_at = ? WHERE id = ? AND body = ?`,
		newBody, envelope, s.now().UTC().Format(time.RFC3339Nano), id, oldBody)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRuleChanged
	}
	return nil
}

// ErrRuleChanged: the rule is not what the confirmation was made for.
var ErrRuleChanged = errors.New("store: the rule changed since it was shown")

// DemoteRule drops a rule to another stage (body is the new canonical JSON)
// and clears its envelope; used when a confirmed envelope no longer matches.
// It only acts when the stored envelope is still envelope, so a concurrent
// re-confirmation is not undone.
func (s *Store) DemoteRule(ctx context.Context, id int64, body, envelope string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE rules SET body = ?, envelope = '', updated_at = ? WHERE id = ? AND envelope = ?`,
		body, s.now().UTC().Format(time.RFC3339Nano), id, envelope)
	return affectedOrNotFound(res, err)
}

// SetRuleRunApplied records which capabilities a run applied.
func (s *Store) SetRuleRunApplied(ctx context.Context, runID int64, applied string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE rule_runs SET applied = ? WHERE id = ?`, applied, runID)
	return affectedOrNotFound(res, err)
}

// AppliedSince returns the applied-capability lists of every automatic run
// (of any rule) at or after since, newest first: the input of the per-hour
// and per-extension caps. Runs that applied nothing are not listed.
func (s *Store) AppliedSince(ctx context.Context, since time.Time) ([]AppliedRun, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rule_id, at, applied FROM rule_runs WHERE at >= ? AND applied <> '' ORDER BY id DESC`,
		since.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppliedRun
	for rows.Next() {
		var a AppliedRun
		var at string
		if err := rows.Scan(&a.RuleID, &at, &a.Applied); err != nil {
			return nil, err
		}
		a.At = parseTime(at)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AppliedRun is one automatic run that applied something.
type AppliedRun struct {
	RuleID  int64
	At      time.Time
	Applied string // comma-separated capability ids
}

// RecordRuleOutcome counts a run: a success resets the consecutive failures,
// a failure adds one. It returns the new count.
func (s *Store) RecordRuleOutcome(ctx context.Context, id int64, ok bool) (int, error) {
	q := `UPDATE rules SET failures = failures + 1 WHERE id = ?`
	if ok {
		q = `UPDATE rules SET failures = 0 WHERE id = ?`
	}
	res, err := s.db.ExecContext(ctx, q, id)
	if err := affectedOrNotFound(res, err); err != nil {
		return 0, err
	}
	var n int
	err = s.db.QueryRowContext(ctx, `SELECT failures FROM rules WHERE id = ?`, id).Scan(&n)
	return n, err
}

// DeleteRule removes a rule and, with it, its run history.
func (s *Store) DeleteRule(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rules WHERE id = ?`, id)
	return affectedOrNotFound(res, err)
}

// RuleRun is one run of a rule.
type RuleRun struct {
	ID       int64
	RuleID   int64
	At       time.Time
	EventKey string // dedupe key; empty: none
	Chain    string // run-chain id, for the loop guard
	Result   string
	Detail   string
	Changes  int
}

// AddRuleRun records a run. A second run with the same non-empty EventKey
// for the same rule returns ErrRuleRunDuplicate, so a repeated event is
// handled once.
func (s *Store) AddRuleRun(ctx context.Context, r RuleRun) (RuleRun, error) {
	r.At = s.now().UTC()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO rule_runs (rule_id, at, event_key, chain, result, detail, changes) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.RuleID, r.At.Format(time.RFC3339Nano), r.EventKey, r.Chain, r.Result, r.Detail, r.Changes)
	if err != nil {
		if r.EventKey != "" && isUniqueViolation(err) {
			return RuleRun{}, ErrRuleRunDuplicate
		}
		return RuleRun{}, err
	}
	r.ID, err = res.LastInsertId()
	return r, err
}

// FinishRuleRun sets the outcome of a run that AddRuleRun claimed.
func (s *Store) FinishRuleRun(ctx context.Context, id int64, result, detail string, changes int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE rule_runs SET result = ?, detail = ?, changes = ? WHERE id = ?`, result, detail, changes, id)
	return affectedOrNotFound(res, err)
}

// InterruptRuleRuns marks runs still "pending" (a restart cut them short) as
// "interrupted" and returns how many there were.
func (s *Store) InterruptRuleRuns(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE rule_runs SET result = 'interrupted' WHERE result = 'pending'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// RuleRuns returns a rule's runs, newest first, at most limit.
func (s *Store) RuleRuns(ctx context.Context, ruleID int64, limit int) ([]RuleRun, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, rule_id, at, event_key, chain, result, detail, changes FROM rule_runs WHERE rule_id = ? ORDER BY id DESC LIMIT ?`,
		ruleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RuleRun
	for rows.Next() {
		var r RuleRun
		var at string
		if err := rows.Scan(&r.ID, &r.RuleID, &at, &r.EventKey, &r.Chain, &r.Result, &r.Detail, &r.Changes); err != nil {
			return nil, err
		}
		r.At = parseTime(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountRuleRunsSince counts a rule's runs at or after since (the per-day
// limit). Only runs that acted or tried to (result notified, proposed, ran or
// failed) count; skipped, held and duplicate events do not use up the day.
func (s *Store) CountRuleRunsSince(ctx context.Context, ruleID int64, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rule_runs WHERE rule_id = ? AND at >= ? AND result IN ('notified', 'proposed', 'failed', 'ran')`,
		ruleID, since.UTC().Format(time.RFC3339Nano)).Scan(&n)
	return n, err
}

// PruneRuleRuns keeps each rule's newest keep runs and drops everything
// older than maxAge. It returns how many rows went.
func (s *Store) PruneRuleRuns(ctx context.Context, keep int, maxAge time.Duration) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM rule_runs WHERE at < ? OR id IN (
			SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY rule_id ORDER BY id DESC) AS n FROM rule_runs) WHERE n > ?)`,
		s.now().UTC().Add(-maxAge).Format(time.RFC3339Nano), keep)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func affectedOrNotFound(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanRule(row scannable) (Rule, error) {
	var r Rule
	var created, updated string
	var enabled int
	if err := row.Scan(&r.ID, &r.UserID, &r.Name, &r.Schema, &r.Body, &enabled, &r.PausedReason, &r.Failures, &r.Envelope, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Rule{}, ErrNotFound
		}
		return Rule{}, err
	}
	r.Enabled = enabled != 0
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	return r, nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
