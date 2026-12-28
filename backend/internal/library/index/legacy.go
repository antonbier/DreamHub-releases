package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// ImportResult says what the one-time import of the old caches took over.
type ImportResult struct {
	Instances []string // the instances that got rows
	Items     int
	Skipped   []string // sources with nothing to take (no cache, or no server id in it)
}

// ImportLegacy takes over the old plex_cache and jellyfin_cache once: the
// library lists and the continue lists become index rows, the seasons and
// episodes of a series become children rows. It never asks a server (the
// import has to work with the server switched off), it leaves the old tables
// as they are (an older DreamHub still reads them), and it is safe to run at
// every start: a source that was taken over is not read again.
//
// The imported rows are marked as not swept (last_sweep_at 0), so the first
// sweep after an upgrade runs at once and replaces them with what the server
// says now.
func (x *Index) ImportLegacy(ctx context.Context) (ImportResult, error) {
	var res ImportResult
	for _, src := range []struct {
		name string
		kind string
		read func(ctx context.Context, key string) (string, int64, bool, error)
		sync string // the key of the continue list
		maps func(data string) []library.Item
		libs func(data string) ([]library.Section, error)
	}{
		{name: "plex", kind: "plex", sync: "ondeck", read: x.legacyReader("plex_cache"), maps: mapPlex, libs: plexSections},
		{name: "jellyfin", kind: "jellyfin", sync: "continue", read: x.legacyReader("jellyfin_cache"), maps: mapJellyfin, libs: jellyfinSections},
	} {
		var done int
		err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_import WHERE source = ?`, src.name).Scan(&done)
		if err != nil {
			return res, err
		}
		if done > 0 {
			continue
		}
		inst, n, err := x.importSource(ctx, src.kind, src.read, src.sync, src.maps, src.libs)
		if err != nil {
			return res, err
		}
		if inst == "" {
			res.Skipped = append(res.Skipped, src.name)
		} else {
			res.Instances = append(res.Instances, inst)
			res.Items += n
		}
		if _, err := x.db.ExecContext(ctx, `INSERT INTO library_import (source, done_at) VALUES (?, ?)`, src.name, x.unix()); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (x *Index) legacyReader(table string) func(ctx context.Context, key string) (string, int64, bool, error) {
	return func(ctx context.Context, key string) (string, int64, bool, error) {
		var data string
		var at int64
		err := x.db.QueryRowContext(ctx, `SELECT data, synced_at FROM `+table+` WHERE key = ?`, key).Scan(&data, &at)
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, false, nil
		}
		return data, at, err == nil, err
	}
}

func mapPlex(data string) []library.Item {
	var in []plex.Item
	if json.Unmarshal([]byte(data), &in) != nil {
		return nil
	}
	out := make([]library.Item, len(in))
	for i, it := range in {
		out[i] = plexdriver.MapItem(it)
	}
	return out
}

func mapJellyfin(data string) []library.Item {
	var in []jellyfin.Item
	if json.Unmarshal([]byte(data), &in) != nil {
		return nil
	}
	out := make([]library.Item, len(in))
	for i, it := range in {
		out[i] = jellyfindriver.MapItem(it)
	}
	return out
}

func plexSections(data string) ([]library.Section, error) {
	var libs []plex.Library
	if err := json.Unmarshal([]byte(data), &libs); err != nil {
		return nil, err
	}
	var out []library.Section
	for _, l := range libs {
		if l.Type == "movie" || l.Type == "show" {
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: l.Type})
		}
	}
	return out, nil
}

func jellyfinSections(data string) ([]library.Section, error) {
	var libs []jellyfin.Library
	if err := json.Unmarshal([]byte(data), &libs); err != nil {
		return nil, err
	}
	var out []library.Section
	for _, l := range libs {
		switch l.Kind {
		case "movies":
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "movie"})
		case "tvshows":
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "show"})
		}
	}
	return out, nil
}

func (x *Index) importSource(ctx context.Context, kind string,
	read func(ctx context.Context, key string) (string, int64, bool, error), continueKey string,
	maps func(string) []library.Item, libs func(string) ([]library.Section, error)) (instance string, n int, err error) {

	raw, _, ok, err := read(ctx, "machine")
	if err != nil || !ok {
		return "", 0, err
	}
	var machine string
	if json.Unmarshal([]byte(raw), &machine) != nil {
		return "", 0, nil
	}
	instance = library.InstanceID(kind, machine)
	if instance == "" {
		return "", 0, nil
	}
	data, _, ok, err := read(ctx, "libraries")
	if err != nil || !ok {
		return "", 0, err
	}
	secs, err := libs(data)
	if err != nil {
		return "", 0, nil // an unreadable cache is as good as none
	}
	// A server swept already (a later start of this version) has the better
	// data; the import then only adds what is missing and never overwrites.
	st, err := x.State(ctx, instance)
	if err != nil {
		return "", 0, err
	}
	if st.LastSweepAt > 0 {
		return instance, 0, nil
	}
	epoch := st.Epoch + 1
	links, err := x.links(ctx, instance)
	if err != nil {
		return "", 0, err
	}
	for _, s := range secs {
		items, at, ok, err := read(ctx, "items:"+s.ID)
		if err != nil {
			return "", 0, err
		}
		count := 0
		if ok {
			mapped := maps(items)
			items = "" // the JSON is not needed twice
			count, err = x.writeItems(ctx, instance, s.ID, epoch, mapped, links)
			if err != nil {
				return "", 0, err
			}
			n += count
		}
		if _, err := x.db.ExecContext(ctx, `INSERT INTO library_section (instance_id, section_id, title, kind, selected, item_count, synced_at) VALUES (?,?,?,?,1,?,?)
			ON CONFLICT (instance_id, section_id) DO UPDATE SET title = excluded.title, kind = excluded.kind, item_count = excluded.item_count, synced_at = excluded.synced_at`,
			instance, s.ID, s.Title, s.Kind, count, at); err != nil {
			return "", 0, err
		}
	}
	if data, _, ok, err := read(ctx, continueKey); err != nil {
		return "", 0, err
	} else if ok {
		if err := x.PutContinue(ctx, instance, maps(data)); err != nil {
			return "", 0, err
		}
	}
	if err := x.importChildren(ctx, instance, kind, maps); err != nil {
		return "", 0, err
	}
	var rows int
	if err := x.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_item WHERE instance_id = ?`, instance).Scan(&rows); err != nil {
		return "", 0, err
	}
	// last_sweep_at stays 0: the first sweep runs at once.
	if _, err := x.db.ExecContext(ctx, `INSERT INTO library_instance_state (instance_id, epoch, item_count) VALUES (?,?,?)
		ON CONFLICT (instance_id) DO UPDATE SET epoch = excluded.epoch, item_count = excluded.item_count`, instance, epoch, rows); err != nil {
		return "", 0, err
	}
	x.changed()
	return instance, n, nil
}

// importChildren copies the "children:<parent>" rows (seasons of a series,
// episodes of a season) one at a time.
func (x *Index) importChildren(ctx context.Context, instance, kind string, maps func(string) []library.Item) error {
	table := "plex_cache"
	if kind == "jellyfin" {
		table = "jellyfin_cache"
	}
	rows, err := x.db.QueryContext(ctx, `SELECT key FROM `+table+` WHERE key LIKE 'children:%' ORDER BY synced_at DESC LIMIT ?`, MaxChildren)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	read := x.legacyReader(table)
	for _, k := range keys {
		data, at, ok, err := read(ctx, k)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		items := maps(data)
		if items == nil {
			continue
		}
		b, err := json.Marshal(items)
		if err != nil {
			return err
		}
		if _, err := x.db.ExecContext(ctx, `INSERT INTO library_children (instance_id, parent_id, data, synced_at, touched_at) VALUES (?,?,?,?,?)
			ON CONFLICT (instance_id, parent_id) DO NOTHING`, instance, strings.TrimPrefix(k, "children:"), string(b), at, x.unix()); err != nil {
			return err
		}
	}
	return nil
}
