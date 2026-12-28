package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// IPTVRecentMax is how many played channels a profile keeps per box.
const IPTVRecentMax = 12

// IPTVFolderNameMax is the longest folder name, in characters.
const IPTVFolderNameMax = 80

// What one profile may keep on one box. Far above what a person uses; the cap
// is there so that a profile cannot grow the database without end.
const (
	IPTVFoldersMax    = 100
	IPTVFavouritesMax = 5000
	IPTVHiddenMax     = 5000
)

var (
	ErrIPTVLimit          = errors.New("store: too many for one profile")
	ErrIPTVFolderNotFound = errors.New("store: no such folder")
	ErrIPTVFolderExists   = errors.New("store: a folder with that name exists")
	ErrIPTVFolderName     = errors.New("store: invalid folder name")
)

// IPTVFolder is a profile's folder of favourite channels.
type IPTVFolder struct {
	ID       int64
	Name     string
	Position int
}

// IPTVFavourite is one channel a profile starred. Provider is "p:<id>" for a
// stored provider or "netcast:<source>"; Channel is the channel's identity
// there, or "name:<name>" for one migrated from the Netcast page, which only
// kept the name. FolderID 0 is "No folder".
type IPTVFavourite struct {
	Provider string
	Channel  string
	Name     string
	FolderID int64
	Position int
	AddedAt  time.Time
}

// IPTVPlay is a channel a profile played from the IPTV hub.
type IPTVPlay struct {
	Provider string
	Channel  string
	Name     string
	Variant  int
	PlayedAt time.Time
}

func cleanFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > IPTVFolderNameMax || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ErrIPTVFolderName
	}
	return name, nil
}

// IPTVFolders lists a profile's folders on the box of ctx in their order.
func (s *Store) IPTVFolders(ctx context.Context, userID int64) ([]IPTVFolder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, position FROM iptv_folders WHERE user_id = ? AND box_id = ? ORDER BY position, id`,
		userID, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVFolder{}
	for rows.Next() {
		var f IPTVFolder
		if err := rows.Scan(&f.ID, &f.Name, &f.Position); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// CreateIPTVFolder adds a folder after the existing ones.
func (s *Store) CreateIPTVFolder(ctx context.Context, userID int64, name string) (IPTVFolder, error) {
	name, err := cleanFolderName(name)
	if err != nil {
		return IPTVFolder{}, err
	}
	boxID := box.Key(ctx)
	if n, err := s.countFor(ctx, "iptv_folders", userID, boxID); err != nil {
		return IPTVFolder{}, err
	} else if n >= IPTVFoldersMax {
		return IPTVFolder{}, ErrIPTVLimit
	}
	var pos int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM iptv_folders WHERE user_id = ? AND box_id = ?`, userID, boxID).Scan(&pos); err != nil {
		return IPTVFolder{}, err
	}
	if taken, err := s.folderNameTaken(ctx, userID, name, 0); err != nil {
		return IPTVFolder{}, err
	} else if taken {
		return IPTVFolder{}, ErrIPTVFolderExists
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO iptv_folders (user_id, box_id, name, position) VALUES (?, ?, ?, ?)
		ON CONFLICT DO NOTHING`, userID, boxID, name, pos)
	if err != nil {
		return IPTVFolder{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return IPTVFolder{}, ErrIPTVFolderExists
	}
	id, _ := res.LastInsertId()
	return IPTVFolder{ID: id, Name: name, Position: pos}, nil
}

// folderNameTaken says whether another folder of the profile has this name,
// ignoring case ("Kids" and "kids" are the same folder to a person).
func (s *Store) folderNameTaken(ctx context.Context, userID int64, name string, exceptID int64) (bool, error) {
	folders, err := s.IPTVFolders(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, f := range folders {
		if f.ID != exceptID && strings.EqualFold(f.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

// RenameIPTVFolder renames one of the profile's folders.
func (s *Store) RenameIPTVFolder(ctx context.Context, userID, id int64, name string) error {
	name, err := cleanFolderName(name)
	if err != nil {
		return err
	}
	if taken, err := s.folderNameTaken(ctx, userID, name, id); err != nil {
		return err
	} else if taken {
		return ErrIPTVFolderExists
	}
	res, err := s.db.ExecContext(ctx, `UPDATE iptv_folders SET name = ? WHERE id = ? AND user_id = ? AND box_id = ?`, name, id, userID, box.Key(ctx))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIPTVFolderNotFound
	}
	return nil
}

// ReorderIPTVFolders puts the profile's folders in the order of ids; a folder
// not named keeps its place after the named ones.
func (s *Store) ReorderIPTVFolders(ctx context.Context, userID int64, ids []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE iptv_folders SET position = ? WHERE id = ? AND user_id = ? AND box_id = ?`, i+1, id, userID, boxID); err != nil {
			return err
		}
	}
	rest := len(ids)
	rows, err := tx.QueryContext(ctx, `SELECT id FROM iptv_folders WHERE user_id = ? AND box_id = ? AND position > ? ORDER BY position, id`, userID, boxID, 0)
	if err != nil {
		return err
	}
	var others []int64
	named := map[int64]bool{}
	for _, id := range ids {
		named[id] = true
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !named[id] {
			others = append(others, id)
		}
	}
	rows.Close()
	for _, id := range others {
		rest++
		if _, err := tx.ExecContext(ctx, `UPDATE iptv_folders SET position = ? WHERE id = ?`, rest, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteIPTVFolder removes a folder; its channels stay favourites, in "No folder".
func (s *Store) DeleteIPTVFolder(ctx context.Context, userID, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	res, err := tx.ExecContext(ctx, `DELETE FROM iptv_folders WHERE id = ? AND user_id = ? AND box_id = ?`, id, userID, boxID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIPTVFolderNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE iptv_favourites SET folder_id = 0 WHERE user_id = ? AND box_id = ? AND folder_id = ?`, userID, boxID, id); err != nil {
		return err
	}
	// the link goes with the folder (the bouquet stays on the box)
	if _, err := tx.ExecContext(ctx, `DELETE FROM iptv_sources WHERE id IN (SELECT source_id FROM iptv_folder_bouquets
		WHERE box_id = ? AND user_id = ? AND scope = 'folder' AND scope_key = ?)`, boxID, userID, strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	return tx.Commit()
}

// IPTVFavourites lists a profile's favourites on the box of ctx: "No folder"
// first, then folder by folder in the folders' order, each in its own order.
func (s *Store) IPTVFavourites(ctx context.Context, userID int64) ([]IPTVFavourite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.provider, f.channel, f.name, f.folder_id, f.position, f.added_at
		FROM iptv_favourites f LEFT JOIN iptv_folders d ON d.id = f.folder_id
		WHERE f.user_id = ? AND f.box_id = ?
		ORDER BY COALESCE(d.position, 0), f.folder_id, f.position, f.name`, userID, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVFavourite{}
	for rows.Next() {
		var f IPTVFavourite
		var added string
		if err := rows.Scan(&f.Provider, &f.Channel, &f.Name, &f.FolderID, &f.Position, &added); err != nil {
			return nil, err
		}
		f.AddedAt = parseTime(added)
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddIPTVFavourite stars a channel. A channel that is a favourite already
// keeps its folder and place; only its name is brought up to date. folderID 0
// is "No folder"; a folder that is not the profile's is an error.
func (s *Store) AddIPTVFavourite(ctx context.Context, userID int64, f IPTVFavourite) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	if err := s.checkFolder(ctx, tx, userID, boxID, f.FolderID); err != nil {
		return err
	}
	var known int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
		userID, boxID, f.Provider, f.Channel).Scan(&known); err != nil {
		return err
	}
	if known == 0 {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM iptv_favourites WHERE user_id = ? AND box_id = ?`, userID, boxID).Scan(&n); err != nil {
			return err
		}
		if n >= IPTVFavouritesMax {
			return ErrIPTVLimit
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_favourites (user_id, box_id, provider, channel, name, folder_id, position, added_at)
		VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND folder_id = ?), ?)
		ON CONFLICT (user_id, box_id, provider, channel) DO UPDATE SET name = excluded.name`,
		userID, boxID, f.Provider, f.Channel, f.Name, f.FolderID, userID, boxID, f.FolderID, s.timestamp()); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveIPTVFavourite un-stars a channel; one that is no favourite is not an error.
func (s *Store) RemoveIPTVFavourite(ctx context.Context, userID int64, provider, channel string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
		userID, box.Key(ctx), provider, channel)
	return err
}

// MoveIPTVFavourite files a favourite into a folder (0: "No folder"), at the end.
func (s *Store) MoveIPTVFavourite(ctx context.Context, userID int64, provider, channel string, folderID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	if err := s.checkFolder(ctx, tx, userID, boxID, folderID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE iptv_favourites SET folder_id = ?,
			position = (SELECT COALESCE(MAX(position), 0) + 1 FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND folder_id = ?)
		WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
		folderID, userID, boxID, folderID, userID, boxID, provider, channel)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (s *Store) checkFolder(ctx context.Context, tx *sql.Tx, userID int64, boxID string, folderID int64) error {
	if folderID == 0 {
		return nil
	}
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM iptv_folders WHERE id = ? AND user_id = ? AND box_id = ?`, folderID, userID, boxID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrIPTVFolderNotFound
	}
	return err
}

// RecordIPTVPlay notes that a profile played a channel, keeping the last
// IPTVRecentMax of them.
func (s *Store) RecordIPTVPlay(ctx context.Context, userID int64, p IPTVPlay) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_history (user_id, box_id, provider, channel, name, variant, played_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, box_id, provider, channel) DO UPDATE SET name = excluded.name, variant = excluded.variant, played_at = excluded.played_at`,
		userID, boxID, p.Provider, p.Channel, p.Name, p.Variant, s.timestamp()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM iptv_history WHERE user_id = ? AND box_id = ? AND rowid NOT IN
		(SELECT rowid FROM iptv_history WHERE user_id = ? AND box_id = ? ORDER BY played_at DESC LIMIT ?)`,
		userID, boxID, userID, boxID, IPTVRecentMax); err != nil {
		return err
	}
	return tx.Commit()
}

// IPTVHistory lists the channels a profile played last, the latest first.
func (s *Store) IPTVHistory(ctx context.Context, userID int64) ([]IPTVPlay, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider, channel, name, variant, played_at FROM iptv_history
		WHERE user_id = ? AND box_id = ? ORDER BY played_at DESC LIMIT ?`, userID, box.Key(ctx), IPTVRecentMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVPlay{}
	for rows.Next() {
		var p IPTVPlay
		var at string
		if err := rows.Scan(&p.Provider, &p.Channel, &p.Name, &p.Variant, &at); err != nil {
			return nil, err
		}
		p.PlayedAt = parseTime(at)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ImportNetcastMarks copies the Netcast page's favourites and played
// channels (netcast_marks, every profile and box) into the IPTV model: the
// step the migration did once, repeatable without harm for when the IPTV
// screens take over from the Netcast page.
func (s *Store) ImportNetcastMarks(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, importNetcastMarksSQL)
	return err
}

// IPTVRekeyFavourite gives a favourite its real channel identity, replacing
// the "name:<name>" one a migrated favourite has. Folder, place and name stay.
// A favourite already kept under the new identity absorbs the old one.
func (s *Store) IPTVRekeyFavourite(ctx context.Context, userID int64, provider, oldChannel, newChannel string) error {
	if oldChannel == newChannel {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
		userID, boxID, provider, newChannel).Scan(&exists)
	switch {
	case err == nil:
		_, err = tx.ExecContext(ctx, `DELETE FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
			userID, boxID, provider, oldChannel)
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, `UPDATE iptv_favourites SET channel = ? WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`,
			newChannel, userID, boxID, provider, oldChannel)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ImportNetcastMarksOnce is ImportNetcastMarks, but only the first time it is
// asked: the IPTV screens call it when they take over from the Netcast page,
// and after that the new model is the only truth (a favourite taken away must
// not come back from netcast_marks).
func (s *Store) ImportNetcastMarksOnce(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO iptv_marks_imported (done) VALUES (1) ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, importNetcastMarksSQL); err != nil {
		return err
	}
	return tx.Commit()
}

// What can be hidden: one channel, or a whole group of a provider.
const (
	IPTVHideChannel = "channel"
	IPTVHideGroup   = "group"
)

// IPTVHidden is a channel or group a profile does not want to see again.
type IPTVHidden struct {
	Kind     string
	Provider string
	Key      string // the channel's identity, or the group's name
	Name     string
	HiddenAt time.Time
}

// IPTVHide hides a channel or a group for the profile on the box of ctx.
func (s *Store) IPTVHide(ctx context.Context, userID int64, h IPTVHidden) error {
	if (h.Kind != IPTVHideChannel && h.Kind != IPTVHideGroup) || h.Provider == "" {
		return errors.New("store: invalid hidden item")
	}
	var known int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM iptv_hidden WHERE user_id = ? AND box_id = ? AND kind = ? AND provider = ? AND key = ?`,
		userID, box.Key(ctx), h.Kind, h.Provider, h.Key).Scan(&known); err != nil {
		return err
	}
	if known == 0 {
		if n, err := s.countFor(ctx, "iptv_hidden", userID, box.Key(ctx)); err != nil {
			return err
		} else if n >= IPTVHiddenMax {
			return ErrIPTVLimit
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO iptv_hidden (user_id, box_id, kind, provider, key, name, hidden_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, box_id, kind, provider, key) DO UPDATE SET name = excluded.name`,
		userID, box.Key(ctx), h.Kind, h.Provider, h.Key, h.Name, s.timestamp())
	return err
}

// IPTVUnhide shows a hidden channel or group again; one not hidden is no error.
func (s *Store) IPTVUnhide(ctx context.Context, userID int64, kind, provider, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM iptv_hidden WHERE user_id = ? AND box_id = ? AND kind = ? AND provider = ? AND key = ?`,
		userID, box.Key(ctx), kind, provider, key)
	return err
}

// IPTVHiddenList lists what a profile hid, groups first, then by provider and name.
func (s *Store) IPTVHiddenList(ctx context.Context, userID int64) ([]IPTVHidden, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, provider, key, name, hidden_at FROM iptv_hidden
		WHERE user_id = ? AND box_id = ? ORDER BY kind DESC, provider, name`, userID, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVHidden{}
	for rows.Next() {
		var h IPTVHidden
		var at string
		if err := rows.Scan(&h.Kind, &h.Provider, &h.Key, &h.Name, &at); err != nil {
			return nil, err
		}
		h.HiddenAt = parseTime(at)
		out = append(out, h)
	}
	return out, rows.Err()
}

// IPTVGuideMatch ties a provider's channel to a channel of a guide file.
type IPTVGuideMatch struct {
	Provider  string
	Channel   string
	GuideURL  string
	GuideID   string
	GuideName string
}

// IPTVGuideMatches lists the manual matches of the box of ctx.
func (s *Store) IPTVGuideMatches(ctx context.Context) ([]IPTVGuideMatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider, channel, guide_url, guide_id, guide_name FROM iptv_guide_matches WHERE box_id = ?`, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVGuideMatch{}
	for rows.Next() {
		var m IPTVGuideMatch
		if err := rows.Scan(&m.Provider, &m.Channel, &m.GuideURL, &m.GuideID, &m.GuideName); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetIPTVGuideMatch remembers (or replaces) a manual match.
func (s *Store) SetIPTVGuideMatch(ctx context.Context, m IPTVGuideMatch) error {
	if m.Provider == "" || m.Channel == "" || m.GuideURL == "" || m.GuideID == "" {
		return errors.New("store: invalid guide match")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO iptv_guide_matches (box_id, provider, channel, guide_url, guide_id, guide_name, set_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (box_id, provider, channel) DO UPDATE SET guide_url = excluded.guide_url, guide_id = excluded.guide_id, guide_name = excluded.guide_name, set_at = excluded.set_at`,
		box.Key(ctx), m.Provider, m.Channel, m.GuideURL, m.GuideID, m.GuideName, s.timestamp())
	return err
}

// ClearIPTVGuideMatch forgets a manual match; one that is not there is no error.
func (s *Store) ClearIPTVGuideMatch(ctx context.Context, provider, channel string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM iptv_guide_matches WHERE box_id = ? AND provider = ? AND channel = ?`, box.Key(ctx), provider, channel)
	return err
}

// IPTVSplit is a channel taken out of its group of "the same channel".
type IPTVSplit struct {
	Provider string
	Channel  string
}

// IPTVSplits lists the channels split off on the box of ctx.
func (s *Store) IPTVSplits(ctx context.Context) ([]IPTVSplit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider, channel FROM iptv_channel_splits WHERE box_id = ? ORDER BY provider, channel`, box.Key(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IPTVSplit{}
	for rows.Next() {
		var x IPTVSplit
		if err := rows.Scan(&x.Provider, &x.Channel); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SetIPTVSplit splits a channel off (on) or puts it back (off); doing either
// twice is no error.
func (s *Store) SetIPTVSplit(ctx context.Context, provider, channel string, on bool) error {
	if provider == "" || channel == "" {
		return errors.New("store: invalid split")
	}
	if !on {
		_, err := s.db.ExecContext(ctx, `DELETE FROM iptv_channel_splits WHERE box_id = ? AND provider = ? AND channel = ?`, box.Key(ctx), provider, channel)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO iptv_channel_splits (box_id, provider, channel, set_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (box_id, provider, channel) DO NOTHING`, box.Key(ctx), provider, channel, s.timestamp())
	return err
}

// countFor counts a profile's rows in one of the IPTV state tables (the name
// is one of ours, never from a request).
func (s *Store) countFor(ctx context.Context, table string, userID int64, boxID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE user_id = ? AND box_id = ?`, userID, boxID).Scan(&n)
	return n, err
}

// IPTVChannelKey names a favourite by its provider and channel.
type IPTVChannelKey struct{ Provider, Channel string }

// ReorderIPTVFavourites puts the favourites of one folder (0: "No folder") in
// the order of keys; one not named, or not in that folder, keeps its place
// after the named ones. The folder's order is the order a bouquet made from
// it gets.
func (s *Store) ReorderIPTVFavourites(ctx context.Context, userID, folderID int64, keys []IPTVChannelKey) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	if folderID > 0 {
		if err := s.checkFolder(ctx, tx, userID, boxID, folderID); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT provider, channel FROM iptv_favourites WHERE user_id = ? AND box_id = ? AND folder_id = ? ORDER BY position, added_at, channel`, userID, boxID, folderID)
	if err != nil {
		return err
	}
	var inFolder []IPTVChannelKey
	for rows.Next() {
		var k IPTVChannelKey
		if err := rows.Scan(&k.Provider, &k.Channel); err != nil {
			rows.Close()
			return err
		}
		inFolder = append(inFolder, k)
	}
	rows.Close()
	here := map[IPTVChannelKey]bool{}
	for _, k := range inFolder {
		here[k] = true
	}
	pos := 0
	named := map[IPTVChannelKey]bool{}
	set := func(k IPTVChannelKey) error {
		pos++
		_, err := tx.ExecContext(ctx, `UPDATE iptv_favourites SET position = ? WHERE user_id = ? AND box_id = ? AND provider = ? AND channel = ?`, pos, userID, boxID, k.Provider, k.Channel)
		return err
	}
	for _, k := range keys {
		if !here[k] || named[k] {
			continue
		}
		named[k] = true
		if err := set(k); err != nil {
			return err
		}
	}
	for _, k := range inFolder {
		if !named[k] {
			if err := set(k); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
