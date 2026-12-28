package store

import (
	"context"
	"errors"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// Favourite kinds.
const (
	FavRecording = "recording" // a series or title of the box's recordings; Key is its name
	FavPlex      = "plex"      // a Plex film or series; Key is its rating key
	FavJellyfin  = "jellyfin"  // a Jellyfin / Emby film or series; Key is its item id
	// FavLibrary is a film or series of a library server of any kind; Key is
	// "<instance id>/<item ref>" and the row belongs to the installation
	// (box id FavInstallation), not to a box: a library is not a box's.
	FavLibrary = "library"
)

// FavInstallation is the box id of a favourite that holds for every box.
const FavInstallation = "*"

// MaxFavourites caps what one profile keeps per box.
const MaxFavourites = 100

// ErrTooManyFavourites: the profile has MaxFavourites already.
var ErrTooManyFavourites = errors.New("store: too many favourites")

// Favourite is something a profile starred.
type Favourite struct {
	Kind  string `json:"kind"`
	Key   string `json:"key"`
	Title string `json:"title"`
}

// legacySlot says whether a kind is one of the two old library kinds, which
// name a settings slot.
func legacySlot(kind string) bool { return kind == FavPlex || kind == FavJellyfin }

// slotInstance is the instance a settings slot is bound to ("" when never).
func (s *Store) slotInstance(ctx context.Context, slot string) string {
	var id string
	_ = s.db.QueryRowContext(ctx, `SELECT instance_id FROM library_slot WHERE slot = ?`, slot).Scan(&id)
	return id
}

// MigrateFavourites rewrites the old per-box "plex" and "jellyfin" favourites
// of every profile into installation-wide "library" ones, for each slot that
// is bound to a server (docs/LIBRARY_MODEL.md, "Migration list"). A slot that
// never answered keeps its rows; they are rewritten on the first call after
// it has. The same item starred on two boxes becomes one row; nothing is
// lost, and a second call changes nothing.
func (s *Store) MigrateFavourites(ctx context.Context) error {
	for _, slot := range []string{FavPlex, FavJellyfin} {
		id := s.slotInstance(ctx, slot)
		if id == "" {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO favourites (user_id, box_id, kind, fav_key, title, created_at)
			SELECT user_id, ?, ?, ? || '/' || fav_key, MAX(title), MIN(created_at) FROM favourites WHERE kind = ? GROUP BY user_id, fav_key`,
			FavInstallation, FavLibrary, id, slot); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM favourites WHERE kind = ?`, slot); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Favourites lists a profile's favourites on the box of ctx, oldest first,
// the installation-wide ones (library items) among them. A library item of a
// server that a settings slot is bound to is listed in the old shape
// (kind "plex" / "jellyfin", key = the item's own id) so that screens which
// have not moved yet keep working; FavouritesRaw gives the stored rows.
func (s *Store) Favourites(ctx context.Context, userID int64) ([]Favourite, error) {
	list, err := s.FavouritesRaw(ctx, userID)
	if err != nil {
		return nil, err
	}
	slots := map[string]string{}
	for _, slot := range []string{FavPlex, FavJellyfin} {
		if id := s.slotInstance(ctx, slot); id != "" {
			slots[id] = slot
		}
	}
	for i, f := range list {
		if f.Kind != FavLibrary {
			continue
		}
		if id, ref, ok := strings.Cut(f.Key, "/"); ok && slots[id] != "" {
			list[i] = Favourite{Kind: slots[id], Key: ref, Title: f.Title}
		}
	}
	return list, nil
}

// FavouritesRaw lists the rows as they are stored.
func (s *Store) FavouritesRaw(ctx context.Context, userID int64) ([]Favourite, error) {
	if err := s.MigrateFavourites(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT kind, fav_key, title FROM favourites WHERE user_id = ? AND box_id IN (?, ?) ORDER BY created_at, rowid`, userID, box.Key(ctx), FavInstallation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Favourite{}
	for rows.Next() {
		var f Favourite
		if err := rows.Scan(&f.Kind, &f.Key, &f.Title); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetFavourite stars or unstars one item; starring an item again only
// refreshes its title. An old "plex" / "jellyfin" kind is stored as a
// library favourite once its slot is bound to a server (the item's key then
// carries the instance id); before that it stays as it was sent.
func (s *Store) SetFavourite(ctx context.Context, userID int64, f Favourite, on bool) error {
	if err := s.MigrateFavourites(ctx); err != nil {
		return err
	}
	legacy := f
	if legacySlot(f.Kind) {
		if id := s.slotInstance(ctx, f.Kind); id != "" {
			f = Favourite{Kind: FavLibrary, Key: id + "/" + f.Key, Title: f.Title}
		}
	}
	scope := box.Key(ctx)
	if f.Kind == FavLibrary {
		scope = FavInstallation
	}
	if !on {
		_, err := s.db.ExecContext(ctx, `DELETE FROM favourites WHERE user_id = ? AND ((box_id = ? AND kind = ? AND fav_key = ?) OR (box_id = ? AND kind = ? AND fav_key = ?))`,
			userID, scope, f.Kind, f.Key, box.Key(ctx), legacy.Kind, legacy.Key)
		return err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM favourites WHERE user_id = ? AND box_id IN (?, ?) AND NOT (kind = ? AND fav_key = ?)`, userID, box.Key(ctx), FavInstallation, f.Kind, f.Key).Scan(&n); err != nil {
		return err
	}
	if n >= MaxFavourites {
		return ErrTooManyFavourites
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO favourites (user_id, box_id, kind, fav_key, title, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, box_id, kind, fav_key) DO UPDATE SET title = excluded.title`, userID, scope, f.Kind, f.Key, f.Title, s.timestamp())
	return err
}
