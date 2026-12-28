package index

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

// Instance is one server to sweep: its stable id, its driver and how to reach
// it.
type Instance struct {
	ID     string
	Driver library.Driver
	Conn   library.Conn
	// Selection names the libraries to index (the settings' choice); nil
	// leaves the stored choice alone, which is every library until one is
	// switched off.
	Selection map[string]bool
}

// wants says whether a library is indexed: the settings' choice when there
// is one, else what is stored (true for a library not seen before).
func (in Instance) wants(id string, stored, had bool) bool {
	if in.Selection != nil {
		return in.Selection[id]
	}
	if !had {
		return true
	}
	return stored
}

// wantsSection is wants with the rule for music libraries: until one of them is chosen, all count as chosen.
func (in Instance) wantsSection(secs []library.Section, s library.Section, stored, had bool) bool {
	if s.Kind == "music" && in.Selection != nil {
		for _, o := range secs {
			if o.Kind == "music" && in.Selection[o.ID] {
				return in.Selection[s.ID]
			}
		}
		return true
	}
	return in.wants(s.ID, stored, had)
}

// ErrTooLarge means a server (or all servers together) holds more than the
// index takes. The sweep stops, nothing is deleted, the status says so.
var ErrTooLarge = errors.New("library index: too many items")

// Interval is how often a full sweep runs for a server of that size:
// clamp(15 min × ceil(items / 5 000), 15 min, 6 h). A small server keeps
// today's behaviour, a large one is swept less often than it can afford.
func Interval(items int) time.Duration {
	n := (items + 4999) / 5000
	d := 15 * time.Minute * time.Duration(max(n, 1))
	return min(d, 6*time.Hour)
}

func (x *Index) acquire(ctx context.Context) (release func(), err error) {
	select {
	case x.sweep <- struct{}{}:
		return func() { <-x.sweep }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (x *Index) sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (x *Index) links(ctx context.Context, instance string) (map[string]string, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT item_id, title_key FROM library_link WHERE instance_id = ?`, instance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		out[id] = key
	}
	return out, rows.Err()
}

func (x *Index) othersCount(ctx context.Context, instance string) (int, error) {
	var n int
	err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_item WHERE instance_id != ? AND instance_id NOT LIKE 'box-%'`, instance).Scan(&n)
	return n, err
}

// Sweep reads every selected library of the instance a page at a time and
// writes it into the index, then removes what the server no longer lists
// (mark-and-sweep). Only one sweep runs at a time for the whole installation;
// a second one waits. A sweep that does not finish — error, deadline, a
// server that goes away — deletes nothing and records why.
func (x *Index) Sweep(ctx context.Context, in Instance) (err error) {
	release, err := x.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if x.Deadline > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, x.Deadline)
		defer cancel()
	}
	defer func() {
		if err != nil {
			msg := err.Error()
			if errors.Is(err, ErrTooLarge) {
				msg = errTooLarge
			}
			x.setError(in.ID, msg)
		}
	}()

	st, err := x.State(ctx, in.ID)
	if err != nil {
		return err
	}
	epoch := st.Epoch + 1
	// The epoch is taken before the first row is written: a failed sweep
	// leaves rows of this epoch behind and the next sweep uses a higher one,
	// so "older than the current epoch" always means "not seen in this sweep".
	if _, err := x.db.ExecContext(ctx, `INSERT INTO library_instance_state (instance_id, epoch) VALUES (?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET epoch = excluded.epoch`, in.ID, epoch); err != nil {
		return err
	}

	secs, err := in.Driver.Sections(ctx, in.Conn)
	if err != nil {
		return err
	}
	if len(secs) == 0 {
		if n, _ := x.Count(ctx, in.ID); n > 0 {
			// A server that suddenly shows no library at all is more likely
			// broken or misconfigured than emptied: keep what we have.
			return fmt.Errorf("%w: the server lists no library", library.ErrBadAnswer)
		}
	}
	known, err := x.Sections(ctx, in.ID)
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	for _, k := range known {
		selected[k.ID] = k.Selected
	}
	// Music libraries are listed so they can be chosen, and read live by the TV's music page (never indexed).
	// Until one is chosen they all count as chosen: that is what the TV read before they were listed.
	for _, s := range secs {
		stored, had := selected[s.ID]
		sel := in.wantsSection(secs, s, stored, had)
		v := 0
		if sel {
			v = 1
		}
		if _, err := x.db.ExecContext(ctx, `INSERT INTO library_section (instance_id, section_id, title, kind, selected) VALUES (?,?,?,?,?)
			ON CONFLICT (instance_id, section_id) DO UPDATE SET title = excluded.title, kind = excluded.kind, selected = excluded.selected`,
			in.ID, s.ID, s.Title, s.Kind, v); err != nil {
			return err
		}
		selected[s.ID] = sel
	}
	links, err := x.links(ctx, in.ID)
	if err != nil {
		return err
	}
	others, err := x.othersCount(ctx, in.ID)
	if err != nil {
		return err
	}

	total := 0
	counts := map[string]int{}
	swept := map[string]bool{}
	for _, s := range secs {
		if !selected[s.ID] {
			continue
		}
		if s.Kind == "music" {
			swept[s.ID] = true
			continue
		}
		cursor := ""
		for pages := 0; ; pages++ {
			if pages > x.MaxPerInstance/PageSize+10 {
				return fmt.Errorf("%w: the server does not end its list", library.ErrBadAnswer)
			}
			items, next, _, err := in.Driver.Page(ctx, in.Conn, s.ID, cursor, PageSize)
			if err != nil {
				return err
			}
			total += len(items)
			if total > x.MaxPerInstance || others+total > x.MaxTotal {
				return ErrTooLarge
			}
			n, err := x.writeItems(ctx, in.ID, s.ID, epoch, items, links)
			if err != nil {
				return err
			}
			counts[s.ID] += n
			if next == "" {
				break
			}
			if next == cursor {
				return fmt.Errorf("%w: the server repeats its cursor", library.ErrBadAnswer)
			}
			cursor = next
			if err := x.sleep(ctx, x.Pause); err != nil {
				return err
			}
		}
		swept[s.ID] = true
	}

	// Every selected library was read to its end: now, and only now, what
	// was not seen goes.
	if err := x.finish(ctx, in.ID, epoch, secs, selected, swept, counts); err != nil {
		return err
	}
	// "Continue watching" is best effort; the list does not depend on it.
	if cont, cerr := in.Driver.Continue(ctx, in.Conn); cerr == nil {
		_ = x.PutContinue(ctx, in.ID, cont)
	}
	return nil
}

// finish removes what the sweep did not see and writes the counts. It runs
// only after every library was read completely.
func (x *Index) finish(ctx context.Context, instance string, epoch int64, secs []library.Section, selected, swept map[string]bool, counts map[string]int) error {
	live := map[string]bool{}
	for _, s := range secs {
		live[s.ID] = true
	}
	known, err := x.Sections(ctx, instance)
	if err != nil {
		return err
	}
	for _, k := range known {
		switch {
		case !live[k.ID]: // the library is gone from the server
			if err := x.deleteWhere(ctx, `instance_id = ? AND section_id = ?`, instance, k.ID); err != nil {
				return err
			}
			if _, err := x.db.ExecContext(ctx, `DELETE FROM library_section WHERE instance_id = ? AND section_id = ?`, instance, k.ID); err != nil {
				return err
			}
		case !selected[k.ID]: // deselected: its rows go
			if err := x.deleteWhere(ctx, `instance_id = ? AND section_id = ?`, instance, k.ID); err != nil {
				return err
			}
			if _, err := x.db.ExecContext(ctx, `UPDATE library_section SET item_count = 0 WHERE instance_id = ? AND section_id = ?`, instance, k.ID); err != nil {
				return err
			}
		case swept[k.ID]:
			if err := x.deleteWhere(ctx, `instance_id = ? AND section_id = ? AND epoch < ?`, instance, k.ID, epoch); err != nil {
				return err
			}
			if _, err := x.db.ExecContext(ctx, `UPDATE library_section SET item_count = ?, synced_at = ? WHERE instance_id = ? AND section_id = ?`,
				counts[k.ID], x.unix(), instance, k.ID); err != nil {
				return err
			}
		}
	}
	// An item that moved to another library of the same server was upserted
	// with the new section and the new epoch, so it is not touched above.
	var n int
	if err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_item WHERE instance_id = ?`, instance).Scan(&n); err != nil {
		return err
	}
	now := x.unix()
	if _, err := x.db.ExecContext(ctx, `INSERT INTO library_instance_state (instance_id, epoch, last_probe_at, last_sweep_at, item_count, error)
		VALUES (?, ?, ?, ?, ?, '')
		ON CONFLICT (instance_id) DO UPDATE SET epoch = excluded.epoch, last_probe_at = excluded.last_probe_at,
			last_sweep_at = excluded.last_sweep_at, item_count = excluded.item_count, error = ''`,
		instance, epoch, now, now, n); err != nil {
		return err
	}
	x.changed()
	return x.JoinBox(ctx)
}

// deleteWhere removes rows in transactions of at most PageSize rows, so
// another writer never waits for a whole library to go.
func (x *Index) deleteWhere(ctx context.Context, where string, args ...any) error {
	for {
		res, err := x.db.ExecContext(ctx, `DELETE FROM library_item WHERE rowid IN (SELECT rowid FROM library_item WHERE `+where+` LIMIT ?)`,
			append(append([]any{}, args...), PageSize)...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n < PageSize {
			return nil
		}
	}
}

// Refresh keeps an instance up to date the cheap way: a probe (the libraries'
// sizes and "continue watching") every call, and a full sweep when a size
// changed, when the last sweep is older than Interval, when the index has
// never swept, or when force is set. It reports whether it swept.
func (x *Index) Refresh(ctx context.Context, in Instance, force bool) (swept bool, err error) {
	st, err := x.State(ctx, in.ID)
	if err != nil {
		return false, err
	}
	now := x.unix()
	due := force || st.LastSweepAt == 0 || now-st.LastSweepAt >= int64(Interval(st.Items).Seconds())
	if !due {
		changed, perr := x.probe(ctx, in)
		if perr != nil {
			x.setError(in.ID, perr.Error())
			return false, perr
		}
		due = changed
	}
	if !due {
		return false, nil
	}
	return true, x.Sweep(ctx, in)
}

// probe reads the sizes of the selected libraries (one item each) and
// "continue watching", and reports whether a size differs from the index.
func (x *Index) probe(ctx context.Context, in Instance) (changed bool, err error) {
	secs, err := in.Driver.Sections(ctx, in.Conn)
	if err != nil {
		return false, err
	}
	known, err := x.Sections(ctx, in.ID)
	if err != nil {
		return false, err
	}
	have := map[string]Section{}
	for _, k := range known {
		have[k.ID] = k
	}
	for _, s := range secs {
		k, ok := have[s.ID]
		if !ok {
			changed = true // a new library
			continue
		}
		if want := in.wantsSection(secs, s, k.Selected, true); want != k.Selected {
			changed = true // the choice of libraries changed
			continue
		}
		if !k.Selected || s.Kind == "music" {
			continue
		}
		items, _, total, err := in.Driver.Page(ctx, in.Conn, s.ID, "", 1)
		if err != nil {
			return false, err
		}
		// An answer of 0 with no item at all is an emptied library; 0 with an
		// item is a server that gives no total (R5-1-03).
		if (total != 0 && total != k.Items) || (total == 0 && len(items) == 0 && k.Items > 0) {
			changed = true
		}
	}
	for _, k := range known {
		found := false
		for _, s := range secs {
			found = found || s.ID == k.ID
		}
		if !found {
			changed = true // a library went away
		}
	}
	if cont, cerr := in.Driver.Continue(ctx, in.Conn); cerr == nil {
		_ = x.PutContinue(ctx, in.ID, cont)
	}
	_, _ = x.db.ExecContext(ctx, `INSERT INTO library_instance_state (instance_id, last_probe_at) VALUES (?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET last_probe_at = excluded.last_probe_at, error = ''`, in.ID, x.unix())
	return changed, nil
}
