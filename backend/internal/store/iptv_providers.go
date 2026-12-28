package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// ErrIPTVProviderNotFound: no provider with that ID on this box.
var ErrIPTVProviderNotFound = errors.New("store: no such provider")

// IPTVProvider is a place internet channels come from (docs/archive/IPTV_PLAN.md, I1).
type IPTVProvider struct {
	ID         int64
	Kind       string // "playlist"; later "xtream", "netcast"
	Name       string
	DisplayURL string // may be shown
	Config     string // the type's own JSON, may hold a login; never sent to the browser
	CreatedAt  time.Time
}

// SaveIPTVProvider adds a provider on the box of ctx and returns its ID.
func (s *Store) SaveIPTVProvider(ctx context.Context, p IPTVProvider) (int64, error) {
	if p.Config == "" {
		p.Config = "{}"
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO iptv_providers (box_id, kind, name, display_url, config, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		box.Key(ctx), p.Kind, p.Name, p.DisplayURL, p.Config, s.timestamp())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// IPTVProviders lists the providers of the box of ctx, without their config.
func (s *Store) IPTVProviders(ctx context.Context) ([]IPTVProvider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, name, display_url, created_at FROM iptv_providers WHERE box_id = ? ORDER BY name, id`, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IPTVProvider
	for rows.Next() {
		var p IPTVProvider
		var created string
		if err := rows.Scan(&p.ID, &p.Kind, &p.Name, &p.DisplayURL, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = parseTime(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

// IPTVProvider returns one provider in full, config included.
func (s *Store) IPTVProvider(ctx context.Context, id int64) (IPTVProvider, error) {
	var p IPTVProvider
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT id, kind, name, display_url, config, created_at FROM iptv_providers WHERE id = ? AND box_id = ?`,
		id, box.Key(ctx)).Scan(&p.ID, &p.Kind, &p.Name, &p.DisplayURL, &p.Config, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return IPTVProvider{}, ErrIPTVProviderNotFound
	}
	if err != nil {
		return IPTVProvider{}, err
	}
	p.CreatedAt = parseTime(created)
	return p, nil
}

// DeleteIPTVProvider makes DreamHub forget a provider. Remembered playlists
// that pointed at it keep their address and lose the link.
func (s *Store) DeleteIPTVProvider(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM iptv_providers WHERE id = ? AND box_id = ?`, id, box.Key(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIPTVProviderNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE iptv_sources SET provider_id = 0 WHERE provider_id = ? AND box_id = ?`, id, box.Key(ctx)); err != nil {
		return err
	}
	ref := "p:" + strconv.FormatInt(id, 10)
	if _, err := tx.ExecContext(ctx, `DELETE FROM iptv_source_settings WHERE box_id = ? AND ref = ?`, box.Key(ctx), ref); err != nil {
		return err
	}
	// the links of the source and of its groups go with it (the bouquets stay on the box)
	if _, err := tx.ExecContext(ctx, `DELETE FROM iptv_sources WHERE id IN (SELECT source_id FROM iptv_folder_bouquets
		WHERE box_id = ? AND ((scope = 'source' AND scope_key = ?) OR (scope = 'group' AND substr(scope_key, 1, ?) = ?)))`,
		box.Key(ctx), ref, len(ref)+1, ref+"|"); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateIPTVProvider changes a provider's name, shown address and config. The
// remembered playlists linked to it follow its address, so "Compare again"
// reads the list from where the provider now is.
func (s *Store) UpdateIPTVProvider(ctx context.Context, p IPTVProvider, url string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE iptv_providers SET name = ?, display_url = ?, config = ? WHERE id = ? AND box_id = ?`,
		p.Name, p.DisplayURL, p.Config, p.ID, box.Key(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIPTVProviderNotFound
	}
	if url != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE iptv_sources SET url = ?, display_url = ? WHERE provider_id = ? AND box_id = ?`,
			url, p.DisplayURL, p.ID, box.Key(ctx)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
