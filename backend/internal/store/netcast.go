package store

import (
	"context"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// NetcastRecentMax is how many played channels a profile keeps per box.
const NetcastRecentMax = 12

// NetcastMark is what a profile keeps of one Netcast channel on the box of
// the context (docs/archive/NETCAST_PLAN.md, "Per profile").
type NetcastMark struct {
	Source    string
	Channel   string
	Favourite bool
	Variant   int
	PlayedAt  time.Time // zero: never played from the page
}

// NetcastMarkChange is a change to one channel's mark; a nil field is left as
// it is. Played sets PlayedAt to now and drops the oldest played channels
// beyond NetcastRecentMax.
type NetcastMarkChange struct {
	Source    string
	Channel   string
	Favourite *bool
	Variant   *int
	Played    bool
}

// NetcastMarks lists a profile's marks on the box of ctx, the last played first.
func (s *Store) NetcastMarks(ctx context.Context, userID int64) ([]NetcastMark, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_id, channel, favourite, variant, played_at FROM netcast_marks
		WHERE user_id = ? AND box_id = ? ORDER BY played_at DESC, source_id, channel`, userID, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NetcastMark{}
	for rows.Next() {
		var m NetcastMark
		var fav int
		var played string
		if err := rows.Scan(&m.Source, &m.Channel, &fav, &m.Variant, &played); err != nil {
			return nil, err
		}
		m.Favourite = fav != 0
		if played != "" {
			m.PlayedAt = parseTime(played)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ChangeNetcastMark applies c for a profile on the box of ctx. A mark that
// keeps nothing any more (no favourite, the first stream, not played) is
// removed.
func (s *Store) ChangeNetcastMark(ctx context.Context, userID int64, c NetcastMarkChange) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	if _, err := tx.ExecContext(ctx, `INSERT INTO netcast_marks (user_id, box_id, source_id, channel) VALUES (?, ?, ?, ?)
		ON CONFLICT DO NOTHING`, userID, boxID, c.Source, c.Channel); err != nil {
		return err
	}
	key := []any{userID, boxID, c.Source, c.Channel}
	const where = ` WHERE user_id = ? AND box_id = ? AND source_id = ? AND channel = ?`
	if c.Favourite != nil {
		fav := 0
		if *c.Favourite {
			fav = 1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE netcast_marks SET favourite = ?`+where, append([]any{fav}, key...)...); err != nil {
			return err
		}
	}
	if c.Variant != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE netcast_marks SET variant = ?`+where, append([]any{*c.Variant}, key...)...); err != nil {
			return err
		}
	}
	if c.Played {
		if _, err := tx.ExecContext(ctx, `UPDATE netcast_marks SET played_at = ?`+where, append([]any{s.timestamp()}, key...)...); err != nil {
			return err
		}
		// Older played channels beyond the limit are forgotten as played.
		if _, err := tx.ExecContext(ctx, `UPDATE netcast_marks SET played_at = '' WHERE user_id = ? AND box_id = ? AND played_at != ''
			AND rowid NOT IN (SELECT rowid FROM netcast_marks WHERE user_id = ? AND box_id = ? AND played_at != '' ORDER BY played_at DESC LIMIT ?)`,
			userID, boxID, userID, boxID, NetcastRecentMax); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM netcast_marks WHERE user_id = ? AND box_id = ? AND favourite = 0 AND variant = 0 AND played_at = ''`,
		userID, boxID); err != nil {
		return err
	}
	return tx.Commit()
}
