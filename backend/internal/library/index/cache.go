package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

// touchAfter is how stale a row's last-use time may get before a read renews
// it: renewing on every read would turn each read into a write.
const touchAfter = 3600

func (x *Index) trim(ctx context.Context, table string, limit int) error {
	var n int
	if err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		return err
	}
	if n <= limit {
		return nil
	}
	_, err := x.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE rowid IN (SELECT rowid FROM `+table+` ORDER BY touched_at LIMIT ?)`, n-limit)
	return err
}

// PutDetail stores one item's page (summary, versions) as the server last
// said it. At most MaxDetail rows are kept, the least recently used go.
func (x *Index) PutDetail(ctx context.Context, instance string, it library.Item) error {
	b, err := json.Marshal(it)
	if err != nil {
		return err
	}
	now := x.unix()
	if _, err := x.db.ExecContext(ctx, `INSERT INTO library_detail (instance_id, item_id, data, synced_at, touched_at) VALUES (?,?,?,?,?)
		ON CONFLICT (instance_id, item_id) DO UPDATE SET data = excluded.data, synced_at = excluded.synced_at, touched_at = excluded.touched_at`,
		instance, it.Ref, string(b), now, now); err != nil {
		return err
	}
	return x.trim(ctx, "library_detail", MaxDetail)
}

// Detail returns what the index holds of one item's page and when it was read
// from the server.
func (x *Index) Detail(ctx context.Context, instance, ref string) (it library.Item, syncedAt int64, ok bool, err error) {
	var data string
	var touched int64
	err = x.db.QueryRowContext(ctx, `SELECT data, synced_at, touched_at FROM library_detail WHERE instance_id = ? AND item_id = ?`, instance, ref).
		Scan(&data, &syncedAt, &touched)
	if errors.Is(err, sql.ErrNoRows) {
		return it, 0, false, nil
	}
	if err != nil {
		return it, 0, false, err
	}
	if err := json.Unmarshal([]byte(data), &it); err != nil {
		return library.Item{}, 0, false, nil // unreadable: as if it were not there
	}
	if now := x.unix(); now-touched > touchAfter {
		_, _ = x.db.ExecContext(ctx, `UPDATE library_detail SET touched_at = ? WHERE instance_id = ? AND item_id = ?`, now, instance, ref)
	}
	return it, syncedAt, true, nil
}

// PutChildren stores a series' seasons or a season's episodes. At most
// MaxChildren parents are kept, the least recently used go.
func (x *Index) PutChildren(ctx context.Context, instance, parent string, items []library.Item) error {
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	now := x.unix()
	if _, err := x.db.ExecContext(ctx, `INSERT INTO library_children (instance_id, parent_id, data, synced_at, touched_at) VALUES (?,?,?,?,?)
		ON CONFLICT (instance_id, parent_id) DO UPDATE SET data = excluded.data, synced_at = excluded.synced_at, touched_at = excluded.touched_at`,
		instance, parent, string(b), now, now); err != nil {
		return err
	}
	return x.trim(ctx, "library_children", MaxChildren)
}

// Children returns the stored children of a parent.
func (x *Index) Children(ctx context.Context, instance, parent string) (items []library.Item, syncedAt int64, ok bool, err error) {
	var data string
	var touched int64
	err = x.db.QueryRowContext(ctx, `SELECT data, synced_at, touched_at FROM library_children WHERE instance_id = ? AND parent_id = ?`, instance, parent).
		Scan(&data, &syncedAt, &touched)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		return nil, 0, false, nil
	}
	if now := x.unix(); now-touched > touchAfter {
		_, _ = x.db.ExecContext(ctx, `UPDATE library_children SET touched_at = ? WHERE instance_id = ? AND parent_id = ?`, now, instance, parent)
	}
	return items, syncedAt, true, nil
}

// PutContinue replaces an instance's "continue watching" list (at most
// MaxContinue entries).
func (x *Index) PutContinue(ctx context.Context, instance string, items []library.Item) error {
	if len(items) > MaxContinue {
		items = items[:MaxContinue]
	}
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_continue WHERE instance_id = ?`, instance); err != nil {
		return err
	}
	now := x.unix()
	for i, it := range items {
		b, err := json.Marshal(it)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_continue (instance_id, position, data, synced_at) VALUES (?,?,?,?)`,
			instance, i, string(b), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Continue returns an instance's stored "continue watching" list and when it
// was read from the server (0 when there is none).
func (x *Index) Continue(ctx context.Context, instance string) (items []library.Item, syncedAt int64, err error) {
	rows, err := x.db.QueryContext(ctx, `SELECT data, synced_at FROM library_continue WHERE instance_id = ? ORDER BY position`, instance)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		var it library.Item
		if err := rows.Scan(&data, &syncedAt); err != nil {
			return nil, 0, err
		}
		if json.Unmarshal([]byte(data), &it) == nil {
			items = append(items, it)
		}
	}
	return items, syncedAt, rows.Err()
}

// Patch brings the stored list rows of films and series up to date with
// items just read from the server (after a watched change): the watched
// flag, the position and the counters. Rows the index does not hold
// (episodes, seasons, items of no sweep yet) are left alone; nothing is
// added and nothing removed.
func (x *Index) Patch(ctx context.Context, instance string, items []library.Item) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, it := range items {
		w := 0
		if it.Watched() {
			w = 1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE library_item SET watched = ?, view_offset_ms = ?, last_viewed_at = ?,
			leaf_count = ?, viewed_leaf_count = ? WHERE instance_id = ? AND item_id = ?`,
			w, it.ViewOffset, it.LastViewedAt, it.LeafCount, it.ViewedLeafCount, instance, it.Ref); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	x.changed()
	return nil
}
