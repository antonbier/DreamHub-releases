package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrProposalLimit: the token (or rule) already has the maximum of open proposals.
var ErrProposalLimit = errors.New("store: too many open proposals for this token")

// Proposal is a saved intent: a capability and its input, made by an
// assistant (or a rule) and waiting for a person (internal/proposal).
type Proposal struct {
	ID         int64
	TokenID    int64 // 0: not made through a token
	UserID     int64 // the token owner's profile
	BoxID      string
	Origin     string // token name, "agent" or "rule:<id>"
	Capability string
	Input      string // JSON
	Reason     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	PlanID     string // the plan of the last review
}

const proposalColumns = `id, COALESCE(token_id, 0), user_id, box_id, origin, capability, input, reason, created_at, expires_at, plan_id`

// CreateProposal stores p unless its token already has maxOpen unexpired
// proposals (ErrProposalLimit). ID, CreatedAt and ExpiresAt are set.
func (s *Store) CreateProposal(ctx context.Context, p Proposal, ttl time.Duration, maxOpen int) (Proposal, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback()
	now := s.now().UTC()
	// A token has maxOpen open proposals; a rule (no token, origin
	// "rule:<id>") has the same number of its own, so a busy rule cannot
	// flood the list.
	var open int
	switch {
	case p.TokenID != 0:
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM proposals WHERE token_id = ? AND expires_at > ?`,
			p.TokenID, now.Format(time.RFC3339Nano)).Scan(&open); err != nil {
			return Proposal{}, err
		}
	case strings.HasPrefix(p.Origin, "rule:"):
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM proposals WHERE token_id IS NULL AND origin = ? AND expires_at > ?`,
			p.Origin, now.Format(time.RFC3339Nano)).Scan(&open); err != nil {
			return Proposal{}, err
		}
	}
	// The same thing proposed again while the first still waits is that
	// proposal, not a second card in the Inbox (an assistant that did not
	// look at its open proposals first, a rule firing twice for one event).
	if p.TokenID != 0 || strings.HasPrefix(p.Origin, "rule:") {
		var owner string
		args := []any{p.BoxID, p.Capability, p.Input, now.Format(time.RFC3339Nano)}
		if p.TokenID != 0 {
			owner, args = `token_id = ?`, append([]any{p.TokenID}, args...)
		} else {
			owner, args = `token_id IS NULL AND origin = ?`, append([]any{p.Origin}, args...)
		}
		row := tx.QueryRowContext(ctx, `SELECT `+proposalColumns+` FROM proposals WHERE `+owner+
			` AND box_id = ? AND capability = ? AND input = ? AND expires_at > ? ORDER BY id LIMIT 1`, args...)
		if dup, err := scanProposal(row); err == nil {
			return dup, nil
		} else if !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, ErrNotFound) {
			return Proposal{}, err
		}
	}
	if open >= maxOpen {
		return Proposal{}, ErrProposalLimit
	}
	p.CreatedAt, p.ExpiresAt = now, now.Add(ttl)
	var token any
	if p.TokenID != 0 {
		token = p.TokenID
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO proposals (token_id, user_id, box_id, origin, capability, input, reason, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		token, p.UserID, p.BoxID, p.Origin, p.Capability, p.Input, p.Reason,
		p.CreatedAt.Format(time.RFC3339Nano), p.ExpiresAt.Format(time.RFC3339Nano))
	if err != nil {
		return Proposal{}, err
	}
	if p.ID, err = res.LastInsertId(); err != nil {
		return Proposal{}, err
	}
	return p, tx.Commit()
}

// Proposals returns the unexpired proposals, newest first. tokenID 0 means
// every token's.
func (s *Store) Proposals(ctx context.Context, tokenID int64) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+proposalColumns+` FROM proposals WHERE (? = 0 OR token_id = ?) ORDER BY id DESC`, tokenID, tokenID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := s.now()
	var out []Proposal
	for rows.Next() {
		p, err := scanProposal(rows)
		if err != nil {
			return nil, err
		}
		if p.ExpiresAt.After(now) {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// Proposal returns one unexpired proposal.
func (s *Store) Proposal(ctx context.Context, id int64) (Proposal, error) {
	p, err := scanProposal(s.db.QueryRowContext(ctx, `SELECT `+proposalColumns+` FROM proposals WHERE id = ?`, id))
	if err != nil {
		return Proposal{}, err
	}
	if !p.ExpiresAt.After(s.now()) {
		return Proposal{}, ErrNotFound
	}
	return p, nil
}

// ProposalByPlan returns the proposal whose last review created planID.
func (s *Store) ProposalByPlan(ctx context.Context, planID string) (Proposal, error) {
	if planID == "" {
		return Proposal{}, ErrNotFound
	}
	return scanProposal(s.db.QueryRowContext(ctx, `SELECT `+proposalColumns+` FROM proposals WHERE plan_id = ?`, planID))
}

// SetProposalPlan records the plan a review created.
func (s *Store) SetProposalPlan(ctx context.Context, id int64, planID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE proposals SET plan_id = ? WHERE id = ?`, planID, id)
	return err
}

// DeleteProposal removes a proposal (discarded, withdrawn or applied).
func (s *Store) DeleteProposal(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM proposals WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteExpiredProposals removes proposals past their expiry and returns how
// many went.
func (s *Store) DeleteExpiredProposals(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM proposals WHERE expires_at <= ?`, s.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func scanProposal(row scannable) (Proposal, error) {
	var p Proposal
	var created, expires string
	if err := row.Scan(&p.ID, &p.TokenID, &p.UserID, &p.BoxID, &p.Origin, &p.Capability, &p.Input, &p.Reason, &created, &expires, &p.PlanID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Proposal{}, ErrNotFound
		}
		return Proposal{}, err
	}
	p.CreatedAt, p.ExpiresAt = parseTime(created), parseTime(expires)
	return p, nil
}
