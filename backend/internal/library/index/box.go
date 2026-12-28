package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
)

// Box recordings in the index (docs/LIBRARY_MODEL.md, "Title key and
// matching" part 6, and "Where data lives with several boxes").
//
// A box's recognised recordings are rows of library_item under the instance
// "box-<box id>", so the list, the search, the paging and the person's
// correction work for them as for a server. Three rules make them different:
//
//   - they are per box: a list shows the rows of the box it is asked for and
//     never another box's (Query.Box);
//   - they stand alone: the lookup's ids are kept in library_box_match, never
//     in the row, so no id can join them to a server (a recording is at best
//     probable); only the person's link merges one;
//   - they are never the face of a merged title: where a server has the same
//     title, the server's page is the one that opens.

// BoxPrefix starts the instance id of a box.
const BoxPrefix = "box-"

var boxSafe = regexp.MustCompile(`[^a-z0-9_-]`)

// BoxInstance is the instance id of a box's recordings.
func BoxInstance(boxID string) string {
	return BoxPrefix + boxSafe.ReplaceAllString(strings.ToLower(boxID), "_")
}

// IsBox says whether an instance id is a box's.
func IsBox(instance string) bool { return strings.HasPrefix(instance, BoxPrefix) }

// BoxInfo is what the list adds to a box entry.
type BoxInfo struct {
	Certainty string `json:"certainty"`
	Via       string `json:"via,omitempty"`
	Folder    string `json:"folder,omitempty"`
	Files     int    `json:"files"`
	Size      int64  `json:"size,omitempty"`
}

// BoxState says how the last read of a box went.
type BoxState struct {
	Instance   string `json:"instance"`
	Recordings int    `json:"recordings"`
	Entries    int    `json:"entries"`
	Unmatched  int    `json:"unmatched"`
	// Reasons splits Unmatched by why (boxmatch.Reason…).
	Reasons  map[string]int `json:"-"`
	SyncedAt int64          `json:"syncedAt"`
}

// SyncBox replaces a box's entries with what its recordings were recognised
// as. The person's corrections (library_link) are applied to the rows, as a
// sweep does for a server. An entry that is no longer there is removed; the
// correction stays (the same recording recognised again finds it).
func (x *Index) SyncBox(ctx context.Context, boxID string, res boxmatch.Result) error {
	inst := BoxInstance(boxID)
	links, err := x.links(ctx, inst)
	if err != nil {
		return err
	}
	now := x.unix()
	items := make([]library.Item, 0, len(res.Entries))
	for _, e := range res.Entries {
		typ := "movie"
		if e.Kind == "series" {
			typ = "show"
		}
		it := library.Item{Ref: e.Ref, Type: typ, Title: e.Title, Year: e.Year, AddedAt: e.Time}
		if e.Poster != "" {
			it.Poster = &library.ImageRef{Kind: "poster", Ref: e.Poster}
		}
		items = append(items, it)
	}
	var epoch int64
	if err := x.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(epoch), 0) + 1 FROM library_item WHERE instance_id = ?`, inst).Scan(&epoch); err != nil {
		return err
	}
	if _, err := x.writeItems(ctx, inst, "recordings", epoch, items, links); err != nil {
		return err
	}
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_item WHERE instance_id = ? AND epoch != ?`, inst, epoch); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_box_match WHERE box_id = ?`, inst); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_box_rec WHERE box_id = ?`, inst); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_box_left WHERE box_id = ?`, inst); err != nil {
		return err
	}
	for _, l := range res.Left {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO library_box_left (box_id, path, folder, title, time, reason) VALUES (?,?,?,?,?,?)`,
			inst, l.Path, l.Folder, clip(l.Title, 300), l.Time, l.Reason); err != nil {
			return err
		}
	}
	for _, e := range res.Entries {
		for _, r := range e.Recs {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO library_box_rec (box_id, ref, path, title, text, time, size, duration_s, season, episode, resume_s, length_s)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, inst, e.Ref, r.Path, clip(r.Title, 300), clip(r.Text, 600), r.Time, r.Size, int64(r.Duration.Seconds()), r.Season, r.Episode, int64(r.Resume.Seconds()), int64(r.Length.Seconds())); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_box_match (box_id, ref, certainty, via, folder, files, size, ids, checked_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, inst, e.Ref, e.Certainty, e.Via, e.Folder, e.Files, e.Size, strings.Join(e.IDs, " "), now); err != nil {
			return err
		}
	}
	reasons, _ := json.Marshal(res.Reasons)
	if _, err := tx.ExecContext(ctx, `INSERT INTO library_box_state (box_id, recordings, entries, unmatched, synced_at, reasons) VALUES (?,?,?,?,?,?)
		ON CONFLICT (box_id) DO UPDATE SET recordings=excluded.recordings, entries=excluded.entries, unmatched=excluded.unmatched, synced_at=excluded.synced_at, reasons=excluded.reasons`,
		inst, res.Recordings, len(res.Entries), res.Unmatched, now, string(reasons)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	x.changed()
	return x.JoinBox(ctx)
}

// BoxState reads how the last read of a box went (zero when it never was).
func (x *Index) BoxState(ctx context.Context, boxID string) (BoxState, error) {
	inst := BoxInstance(boxID)
	st := BoxState{Instance: inst}
	var reasons string
	err := x.db.QueryRowContext(ctx, `SELECT recordings, entries, unmatched, synced_at, reasons FROM library_box_state WHERE box_id = ?`, inst).
		Scan(&st.Recordings, &st.Entries, &st.Unmatched, &st.SyncedAt, &reasons)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if reasons != "" {
		_ = json.Unmarshal([]byte(reasons), &st.Reasons)
	}
	return st, err
}

// RemoveBox forgets a box's entries (its recordings are no longer readable
// or the box was removed). The corrections stay.
func (x *Index) RemoveBox(ctx context.Context, boxID string) error {
	inst := BoxInstance(boxID)
	if err := x.deleteWhere(ctx, `instance_id = ?`, inst); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM library_box_match WHERE box_id = ?`, `DELETE FROM library_box_rec WHERE box_id = ?`, `DELETE FROM library_box_left WHERE box_id = ?`, `DELETE FROM library_box_state WHERE box_id = ?`} {
		if _, err := x.db.ExecContext(ctx, q, inst); err != nil {
			return err
		}
	}
	x.changed()
	return nil
}

// fillBox adds what a list does not carry to the rows that are a box's.
func (x *Index) fillBox(ctx context.Context, rows []Row) error {
	for i := range rows {
		if !IsBox(rows[i].Instance) {
			continue
		}
		var b BoxInfo
		err := x.db.QueryRowContext(ctx, `SELECT certainty, via, folder, files, size FROM library_box_match WHERE box_id = ? AND ref = ?`,
			rows[i].Instance, rows[i].Ref).Scan(&b.Certainty, &b.Via, &b.Folder, &b.Files, &b.Size)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		rows[i].Box = &b
	}
	return nil
}

// JoinBox applies decision D1 (docs/archive/PLAN_LIBRARY_UX2.md): a box entry that
// is unmistakably a title on a server takes that title's key, so *All
// sources* shows one title with the box among its sources.
//
//   - a series joins when SerienRecorder named it (via "marker") or its name
//     equals (folded) the name of a server series, and exactly one server
//     title (one key) has that name;
//   - a film joins only when its year and a TMDB number from the lookup agree
//     with one server film;
//   - only titles a server knows by an id (a stored key) are joined: nothing
//     is minted here;
//   - the person's correction always wins: an entry with a library_link row
//     (Not the same title, or a manual link) is left alone, and an entry
//     that no longer qualifies goes back to standing alone.
//
// The key is derived, never stored as a link, so the next read or sweep
// recomputes it. It is called after every box read and every server sweep.
func (x *Index) JoinBox(ctx context.Context) error {
	type boxRow struct {
		inst, ref, kind, norm, stored, via, ids string
		year                                    int
	}
	var rows []boxRow
	br, err := x.db.QueryContext(ctx, `SELECT i.instance_id, i.item_id, i.kind, i.norm_title, i.title_key, i.year, COALESCE(m.via,''), COALESCE(m.ids,'')
		FROM library_item i LEFT JOIN library_box_match m ON m.box_id = i.instance_id AND m.ref = i.item_id
		WHERE i.instance_id LIKE 'box-%' AND NOT EXISTS (SELECT 1 FROM library_link l WHERE l.instance_id = i.instance_id AND l.item_id = i.item_id)`)
	if err != nil {
		return err
	}
	for br.Next() {
		var r boxRow
		if err := br.Scan(&r.inst, &r.ref, &r.kind, &r.norm, &r.stored, &r.year, &r.via, &r.ids); err != nil {
			br.Close()
			return err
		}
		rows = append(rows, r)
	}
	if err := br.Err(); err != nil {
		br.Close()
		return err
	}
	br.Close()
	// No box entry to join: the server rows are not read at all (a sweep of a
	// 100 000-title library would otherwise hold them all in memory for nothing).
	if len(rows) == 0 {
		return nil
	}

	type server struct {
		key, ids string
		year     int
	}
	byName := map[string]map[string]bool{} // kind|norm title -> keys
	films := map[int][]server{}            // year -> film rows
	srv, err := x.db.QueryContext(ctx, `SELECT kind, norm_title, year, ids, title_key FROM library_item WHERE instance_id NOT LIKE 'box-%' AND title_key != ''`)
	if err != nil {
		return err
	}
	for srv.Next() {
		var kind, norm, ids, key string
		var year int
		if err := srv.Scan(&kind, &norm, &year, &ids, &key); err != nil {
			srv.Close()
			return err
		}
		k := kind + "|" + norm
		if byName[k] == nil {
			byName[k] = map[string]bool{}
		}
		byName[k][key] = true
		if kind == "film" {
			films[year] = append(films[year], server{key: key, ids: ids, year: year})
		}
	}
	if err := srv.Err(); err != nil {
		srv.Close()
		return err
	}
	srv.Close()

	changed := false
	for _, r := range rows {
		want := ""
		switch r.kind {
		case "series":
			if keys := byName["series|"+r.norm]; len(keys) == 1 && r.norm != "" {
				for k := range keys {
					want = k
				}
			}
		case "film":
			if r.year > 0 {
				tmdb := map[string]bool{}
				for _, id := range strings.Fields(r.ids) {
					if strings.HasPrefix(id, "tmdb:") {
						tmdb[id] = true
					}
				}
				found := map[string]bool{}
				for _, f := range films[r.year] {
					for _, id := range strings.Fields(f.ids) {
						if tmdb[id] {
							found[f.key] = true
						}
					}
				}
				if len(found) == 1 {
					for k := range found {
						want = k
					}
				}
			}
		}
		if want == r.stored {
			continue
		}
		if _, err := x.db.ExecContext(ctx, `UPDATE library_item SET title_key = ? WHERE instance_id = ? AND item_id = ?`, want, r.inst, r.ref); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		x.changed()
	}
	return nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// BoxRec is one recording of a box entry.
type BoxRec struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Text     string `json:"text,omitempty"`
	Time     int64  `json:"time"`
	Size     int64  `json:"size"`
	Duration int64  `json:"duration,omitempty"` // seconds, 0 = unknown
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	// Resume and Length (seconds) are what the box's player kept: where it
	// stopped, and how long the recording is (0 = unknown).
	Resume int64 `json:"resume,omitempty"`
	Length int64 `json:"length,omitempty"`
	// Seen and Started are worked out by the caller (the person's mark first,
	// then the box's player); not part of the index.
	Seen    bool  `json:"seen,omitempty"`
	Started int64 `json:"started,omitempty"` // seconds into it, when left part-way
}

// BoxRecs lists the recordings of a box entry, newest first.
func (x *Index) BoxRecs(ctx context.Context, instance, ref string) ([]BoxRec, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT path, title, text, time, size, duration_s, season, episode, resume_s, length_s FROM library_box_rec
		WHERE box_id = ? AND ref = ? ORDER BY time DESC, path`, instance, ref)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoxRec{}
	for rows.Next() {
		var r BoxRec
		if err := rows.Scan(&r.Path, &r.Title, &r.Text, &r.Time, &r.Size, &r.Duration, &r.Season, &r.Episode, &r.Resume, &r.Length); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// BoxRecOf is a recording of a box together with the entry (film or series) it belongs to.
type BoxRecOf struct {
	Ref string
	BoxRec
}

// BoxAllRecs lists every recording of the box that belongs to an entry, newest first (the recordings in no entry are BoxLefts).
func (x *Index) BoxAllRecs(ctx context.Context, instance string) ([]BoxRecOf, error) {
	rows, err := x.db.QueryContext(ctx, `SELECT ref, path, title, text, time, size, duration_s, season, episode, resume_s, length_s FROM library_box_rec
		WHERE box_id = ? ORDER BY time DESC, path`, instance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoxRecOf{}
	for rows.Next() {
		var r BoxRecOf
		if err := rows.Scan(&r.Ref, &r.Path, &r.Title, &r.Text, &r.Time, &r.Size, &r.Duration, &r.Season, &r.Episode, &r.Resume, &r.Length); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FillBox adds the box facts (folder, files, certainty) to the rows that are a
// box's.
func (x *Index) FillBox(ctx context.Context, rows []Row) error { return x.fillBox(ctx, rows) }

// BoxLeft is one recording of a box that is in no library entry.
type BoxLeft struct {
	Path   string `json:"path"`
	Folder string `json:"folder"`
	Title  string `json:"title"`
	Time   int64  `json:"time"`
	Reason string `json:"reason"`
}

// BoxLefts lists the recordings of a box that are in no entry, newest first;
// reason "" lists them all.
func (x *Index) BoxLefts(ctx context.Context, instance, reason string) ([]BoxLeft, error) {
	q, args := `SELECT path, folder, title, time, reason FROM library_box_left WHERE box_id = ?`, []any{instance}
	if reason != "" {
		q += ` AND reason = ?`
		args = append(args, reason)
	}
	rows, err := x.db.QueryContext(ctx, q+` ORDER BY time DESC, path`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoxLeft{}
	for rows.Next() {
		var l BoxLeft
		if err := rows.Scan(&l.Path, &l.Folder, &l.Title, &l.Time, &l.Reason); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// BoxKnows says whether the index knows the recording of the box at all: in an entry or in none.
func (x *Index) BoxKnows(ctx context.Context, instance, path string) bool {
	var one int
	return x.db.QueryRowContext(ctx, `SELECT 1 FROM library_box_rec WHERE box_id = ? AND path = ?
		UNION ALL SELECT 1 FROM library_box_left WHERE box_id = ? AND path = ? LIMIT 1`, instance, path, instance, path).Scan(&one) == nil
}

// BoxHasRec says whether a box's entry lists the recording.
func (x *Index) BoxHasRec(ctx context.Context, instance, path string) bool {
	var one int
	return x.db.QueryRowContext(ctx, `SELECT 1 FROM library_box_rec WHERE box_id = ? AND path = ? LIMIT 1`, instance, path).Scan(&one) == nil
}
