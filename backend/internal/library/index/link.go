package index

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/library/match"
)

// The person's correction of which title an item is (library_link). It is
// the only part of the index a resync never rebuilds and a removed server
// never takes along: the same server added back finds its links again.
//
//   - link: the item joins the title another item belongs to (a title key
//     shared by both); beats every id, even a conflict (match.Manual);
//   - split: the item stands alone, whatever its ids say;
//   - reset: the correction is dropped and the item takes the key its ids give.

// Link operations.
const (
	OpLink  = "link"
	OpSplit = "split"
	OpReset = "reset"
)

// ErrLink is returned for a correction the index cannot make (an unknown
// item, two kinds, an item linked to itself).
var ErrLink = errors.New("library index: bad link")

// Ref names one item of one server.
type Ref struct {
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
}

// LinkChange is what a correction would do to the keys, for the preview and
// for the apply.
type LinkChange struct {
	Op     string
	Item   Ref
	Target *Ref
	// Key is the key the item (and the target, when it had none worth
	// keeping) will carry.
	Key string
	// Moves are the items whose key changes: the item itself and, for a link
	// between two entries that stand alone, the target.
	Moves []Ref
}

func (x *Index) storedKeyOf(ctx context.Context, r Ref) (kind, stored string, ok bool, err error) {
	err = x.db.QueryRowContext(ctx, `SELECT kind, title_key FROM library_item WHERE instance_id = ? AND item_id = ?`, r.Instance, r.Ref).Scan(&kind, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return kind, stored, err == nil, err
}

func mintKey(prefix string) string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return prefix + ":" + hex.EncodeToString(b[:])
}

// PlanLink works out what a correction does without writing anything.
func (x *Index) PlanLink(ctx context.Context, op string, item Ref, target *Ref) (LinkChange, error) {
	lc := LinkChange{Op: op, Item: item, Target: target}
	kind, stored, ok, err := x.storedKeyOf(ctx, item)
	if err != nil {
		return lc, err
	}
	if !ok {
		return lc, fmt.Errorf("%w: unknown item", ErrLink)
	}
	switch op {
	case OpSplit:
		lc.Key = "split:" + item.Instance + ":" + item.Ref
		lc.Moves = []Ref{item}
	case OpReset:
		var ids, typ string
		var k string
		err := x.db.QueryRowContext(ctx, `SELECT ids, kind FROM library_item WHERE instance_id = ? AND item_id = ?`, item.Instance, item.Ref).Scan(&ids, &typ)
		if err != nil {
			return lc, err
		}
		k = storedKey(match.Key(typ, item.Instance, item.Ref, strings.Fields(ids)), item.Instance, item.Ref)
		lc.Key = k
		lc.Moves = []Ref{item}
	case OpLink:
		if target == nil || (target.Instance == item.Instance && target.Ref == item.Ref) {
			return lc, fmt.Errorf("%w: needs another item", ErrLink)
		}
		tkind, tstored, tok, err := x.storedKeyOf(ctx, *target)
		if err != nil {
			return lc, err
		}
		if !tok {
			return lc, fmt.Errorf("%w: unknown target", ErrLink)
		}
		if tkind != kind {
			return lc, fmt.Errorf("%w: a film and a series are not one title", ErrLink)
		}
		if tstored != "" && tstored == stored {
			return lc, fmt.Errorf("%w: already one title", ErrLink)
		}
		if tstored != "" {
			lc.Key = tstored
			lc.Moves = []Ref{item}
		} else {
			// The target stands alone: both get a new key of their own.
			lc.Key = mintKey("manual")
			lc.Moves = []Ref{item, *target}
		}
	default:
		return lc, fmt.Errorf("%w: operation %q", ErrLink, op)
	}
	return lc, nil
}

// ApplyLink writes a planned correction: the link rows (so a resync keeps
// it) and the keys of the rows now (so the list changes at once).
func (x *Index) ApplyLink(ctx context.Context, lc LinkChange) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := x.unix()
	for _, m := range lc.Moves {
		if lc.Op == OpReset {
			if _, err := tx.ExecContext(ctx, `DELETE FROM library_link WHERE instance_id = ? AND item_id = ?`, m.Instance, m.Ref); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `INSERT INTO library_link (instance_id, item_id, title_key, set_at) VALUES (?,?,?,?)
			ON CONFLICT (instance_id, item_id) DO UPDATE SET title_key = excluded.title_key, set_at = excluded.set_at`,
			m.Instance, m.Ref, lc.Key, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE library_item SET title_key = ? WHERE instance_id = ? AND item_id = ?`, lc.Key, m.Instance, m.Ref); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	x.changed()
	if lc.Op == OpReset {
		return x.JoinBox(ctx) // a dropped correction lets a box entry join again
	}
	return nil
}

// Members lists every row that is the same title as the item (itself first),
// by the key. An item that stands alone has itself only.
func (x *Index) Members(ctx context.Context, instance, ref string, boxes []string) ([]Row, error) {
	self, ok, err := x.Get(ctx, instance, ref)
	if err != nil || !ok {
		return nil, err
	}
	out := []Row{self}
	if strings.HasPrefix(self.TitleKey, "local:") {
		return out, nil
	}
	bc, bargs := boxCond("i.instance_id", boxes)
	rows, err := x.db.QueryContext(ctx, `SELECT `+rowCols+` FROM library_item i WHERE i.title_key = ? AND NOT (i.instance_id = ? AND i.item_id = ?)
		AND `+bc+` ORDER BY i.instance_id, i.item_id`, append([]any{self.TitleKey, instance, ref}, bargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, _, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, x.fillBox(ctx, out)
}

// Corrected says whether the person has corrected the item (a link row).
func (x *Index) Corrected(ctx context.Context, instance, ref string) (bool, error) {
	var one int
	err := x.db.QueryRowContext(ctx, `SELECT 1 FROM library_link WHERE instance_id = ? AND item_id = ?`, instance, ref).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ByKey lists the rows of one title by its key (the watchlist asks this to say
// where a remembered title is now). A "local:" key names one entry only, so it
// finds that entry and nothing else. boxes are the boxes whose recordings count
// (none = no box).
func (x *Index) ByKey(ctx context.Context, key string, boxes []string) ([]Row, error) {
	bc, bargs := boxCond("i.instance_id", boxes)
	query, args := `SELECT `+rowCols+` FROM library_item i WHERE i.title_key = ?
		AND `+bc+` ORDER BY i.instance_id, i.item_id`, append([]any{key}, bargs...)
	// A standalone entry keeps an empty key in the table (storedKey), so its
	// "local:<instance>:<ref>" is read as the entry it names; a "local:watch:…"
	// key names no entry and finds nothing.
	if rest, ok := strings.CutPrefix(key, "local:"); ok {
		instance, ref, _ := strings.Cut(rest, ":")
		query = `SELECT ` + rowCols + ` FROM library_item i WHERE i.title_key = '' AND i.instance_id = ? AND i.item_id = ?
			AND ` + bc
		args = append([]any{instance, ref}, bargs...)
	}
	rows, err := x.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		r, _, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, x.fillBox(ctx, out)
}
