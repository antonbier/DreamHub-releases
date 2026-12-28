package store

import (
	"context"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// IPTVSourceSetting is what a person decided about one source on the IPTV
// page (docs/IPTV_REWORK.md §5): its place, whether the navigation shows it
// and which profiles see it. Profiles empty means every profile.
type IPTVSourceSetting struct {
	Ref      string
	Position int
	Hidden   bool
	Profiles []int64
}

// SeenBy says whether the profile may see the source: it is not hidden and
// either everyone sees it or the profile is named.
func (c IPTVSourceSetting) SeenBy(userID int64) bool {
	if c.Hidden {
		return false
	}
	return c.Open(userID)
}

// Open says whether the profile is among those who see the source, hidden or not.
func (c IPTVSourceSetting) Open(userID int64) bool {
	if len(c.Profiles) == 0 {
		return true
	}
	for _, id := range c.Profiles {
		if id == userID {
			return true
		}
	}
	return false
}

func encodeProfiles(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}

func decodeProfiles(raw string) []int64 {
	var out []int64
	for _, p := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(p, 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// IPTVSourceSettings returns the settings of the box of ctx by source ref.
func (s *Store) IPTVSourceSettings(ctx context.Context) (map[string]IPTVSourceSetting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT ref, position, hidden, profiles FROM iptv_source_settings WHERE box_id = ?`, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]IPTVSourceSetting{}
	for rows.Next() {
		var c IPTVSourceSetting
		var hidden int
		var profiles string
		if err := rows.Scan(&c.Ref, &c.Position, &hidden, &profiles); err != nil {
			return nil, err
		}
		c.Hidden, c.Profiles = hidden != 0, decodeProfiles(profiles)
		out[c.Ref] = c
	}
	return out, rows.Err()
}

// PutIPTVSourceSettings stores the given settings, replacing those of the same
// source; the others stay. One transaction, so a reorder is all or nothing.
func (s *Store) PutIPTVSourceSettings(ctx context.Context, list []IPTVSourceSetting) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range list {
		hidden := 0
		if c.Hidden {
			hidden = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_source_settings (box_id, ref, position, hidden, profiles) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (box_id, ref) DO UPDATE SET position = excluded.position, hidden = excluded.hidden, profiles = excluded.profiles`,
			box.Key(ctx), c.Ref, c.Position, hidden, encodeProfiles(c.Profiles)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteIPTVSourceSetting forgets what was decided about a source (it was removed).
func (s *Store) DeleteIPTVSourceSetting(ctx context.Context, ref string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM iptv_source_settings WHERE box_id = ? AND ref = ?`, box.Key(ctx), ref)
	return err
}
