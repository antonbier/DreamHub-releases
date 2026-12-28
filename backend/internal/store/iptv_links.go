package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

// ErrIPTVLinkNotFound: the folder is not linked to a bouquet.
var ErrIPTVLinkNotFound = errors.New("store: no such link")

// IPTVFolderLink says which bouquet a profile's folder was made into
// (docs/IPTV_REWORK.md §4). The channels put there and the ones seen at the
// last look are kept as for a remembered playlist, in the row SourceID names.
type IPTVFolderLink struct {
	ID          int64
	SourceID    int64
	FolderID    int64
	BouquetRef  string
	BouquetName string
	Kind        string
}

func folderAddress(userID, folderID int64) string {
	return fmt.Sprintf("folder:%d:%d", userID, folderID)
}

// SaveIPTVFolderLink links a folder to the bouquet it was just made into.
// Putting more of the folder into the same bouquet adds to the members; a
// folder made into another bouquet is linked to that one from now on.
func (s *Store) SaveIPTVFolderLink(ctx context.Context, userID, folderID int64, name string, l IPTVFolderLink, members []IPTVMember, seen []uint64) error {
	return s.saveLink(ctx, userID, "folder", strconv.FormatInt(folderID, 10), folderAddress(userID, folderID), name, l, members, seen)
}

// saveLink is the one write behind every link; scope and key say what the
// bouquet was made from, address is what the row of iptv_sources that keeps
// the members is called (it is no address anybody reads).
func (s *Store) saveLink(ctx context.Context, userID int64, scope, key, address, name string, l IPTVFolderLink, members []IPTVMember, seen []uint64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boxID := box.Key(ctx)
	now := s.timestamp()
	var sourceID int64
	err = tx.QueryRowContext(ctx, `SELECT source_id FROM iptv_folder_bouquets WHERE box_id = ? AND user_id = ? AND scope = ? AND scope_key = ?`, boxID, userID, scope, key).Scan(&sourceID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.ExecContext(ctx, `INSERT INTO iptv_sources (box_id, name, url, display_url, bouquet_ref, bouquet_name, kind, created_at, compared_at, seen)
			VALUES (?, ?, ?, '', ?, ?, ?, ?, ?, ?)`, boxID, name, address, l.BouquetRef, l.BouquetName, l.Kind, now, now, encodeSeen(seen))
		if err != nil {
			return err
		}
		if sourceID, err = res.LastInsertId(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO iptv_folder_bouquets (box_id, user_id, scope, scope_key, source_id, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			boxID, userID, scope, key, sourceID, now); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		var ref string
		if err := tx.QueryRowContext(ctx, `SELECT bouquet_ref FROM iptv_sources WHERE id = ?`, sourceID).Scan(&ref); err != nil {
			return err
		}
		if ref != l.BouquetRef { // another bouquet: what was put in the old one does not count
			if _, err := tx.ExecContext(ctx, `DELETE FROM iptv_source_entries WHERE source_id = ?`, sourceID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE iptv_sources SET name = ?, bouquet_ref = ?, bouquet_name = ?, kind = ?, compared_at = ?, seen = ? WHERE id = ?`,
			name, l.BouquetRef, l.BouquetName, l.Kind, now, encodeSeen(seen), sourceID); err != nil {
			return err
		}
	}
	if err := putMembers(ctx, tx, sourceID, members); err != nil {
		return err
	}
	return tx.Commit()
}

// IPTVFolderLink returns the link of a profile's folder.
func (s *Store) IPTVFolderLink(ctx context.Context, userID, folderID int64) (IPTVFolderLink, error) {
	var l IPTVFolderLink
	err := s.db.QueryRowContext(ctx, `SELECT l.id, l.source_id, s.bouquet_ref, s.bouquet_name, s.kind
		FROM iptv_folder_bouquets l JOIN iptv_sources s ON s.id = l.source_id
		WHERE l.box_id = ? AND l.user_id = ? AND l.scope = 'folder' AND l.scope_key = ?`, box.Key(ctx), userID, strconv.FormatInt(folderID, 10)).
		Scan(&l.ID, &l.SourceID, &l.BouquetRef, &l.BouquetName, &l.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return IPTVFolderLink{}, ErrIPTVLinkNotFound
	}
	l.FolderID = folderID
	return l, err
}

// IPTVFolderLinks lists a profile's folder links by folder id.
func (s *Store) IPTVFolderLinks(ctx context.Context, userID int64) (map[int64]IPTVFolderLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.id, l.source_id, l.scope_key, s.bouquet_ref, s.bouquet_name, s.kind
		FROM iptv_folder_bouquets l JOIN iptv_sources s ON s.id = l.source_id
		WHERE l.box_id = ? AND l.user_id = ? AND l.scope = 'folder'`, box.Key(ctx), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]IPTVFolderLink{}
	for rows.Next() {
		var l IPTVFolderLink
		var key string
		if err := rows.Scan(&l.ID, &l.SourceID, &key, &l.BouquetRef, &l.BouquetName, &l.Kind); err != nil {
			return nil, err
		}
		if l.FolderID, err = strconv.ParseInt(key, 10, 64); err == nil {
			out[l.FolderID] = l
		}
	}
	return out, rows.Err()
}

// ForgetIPTVFolderLink makes DreamHub forget a folder's link; the bouquet on
// the box stays as it is.
func (s *Store) ForgetIPTVFolderLink(ctx context.Context, userID, folderID int64) error {
	l, err := s.IPTVFolderLink(ctx, userID, folderID)
	if err != nil {
		return err
	}
	return s.DeleteIPTVSource(ctx, l.SourceID)
}

// Scopes of a link besides a folder: the whole of a source, or one group of
// it (docs/IPTV_REWORK.md §4, "A bouquet made from a source or a group is
// linked the same way"). The key of a source is its provider ("p:3",
// "netcast:bigtv"); the key of a group is the provider, a "|" and the group's
// name as the source gives it.
const (
	IPTVScopeSource = "source"
	IPTVScopeGroup  = "group"
)

// IPTVScopeKey is the key a source (group empty) or one of its groups is
// linked by.
func IPTVScopeKey(provider, group string) (scope, key string) {
	if group == "" {
		return IPTVScopeSource, provider
	}
	return IPTVScopeGroup, provider + "|" + group
}

// IPTVScopeLink is what a source or a group was made into.
type IPTVScopeLink struct {
	ID          int64
	SourceID    int64
	Scope       string
	Key         string
	BouquetRef  string
	BouquetName string
	Kind        string
}

func scopeAddress(userID int64, scope, key string) string {
	return fmt.Sprintf("link:%d:%s:%s", userID, scope, key)
}

// SaveIPTVScopeLink links a source or a group to the bouquet it was just made
// into, as SaveIPTVFolderLink does for a folder: more of it put into the same
// bouquet adds to the members, another bouquet replaces the link.
func (s *Store) SaveIPTVScopeLink(ctx context.Context, userID int64, provider, group, name string, l IPTVFolderLink, members []IPTVMember, seen []uint64) error {
	scope, key := IPTVScopeKey(provider, group)
	return s.saveLink(ctx, userID, scope, key, scopeAddress(userID, scope, key), name, l, members, seen)
}

// IPTVScopeLink returns the link of a profile's source or group.
func (s *Store) IPTVScopeLink(ctx context.Context, userID int64, provider, group string) (IPTVScopeLink, error) {
	scope, key := IPTVScopeKey(provider, group)
	l := IPTVScopeLink{Scope: scope, Key: key}
	err := s.db.QueryRowContext(ctx, `SELECT l.id, l.source_id, s.bouquet_ref, s.bouquet_name, s.kind
		FROM iptv_folder_bouquets l JOIN iptv_sources s ON s.id = l.source_id
		WHERE l.box_id = ? AND l.user_id = ? AND l.scope = ? AND l.scope_key = ?`, box.Key(ctx), userID, scope, key).
		Scan(&l.ID, &l.SourceID, &l.BouquetRef, &l.BouquetName, &l.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return IPTVScopeLink{}, ErrIPTVLinkNotFound
	}
	return l, err
}

// IPTVScopeLinks lists a profile's links of sources and groups, by key.
func (s *Store) IPTVScopeLinks(ctx context.Context, userID int64) ([]IPTVScopeLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.id, l.source_id, l.scope, l.scope_key, s.bouquet_ref, s.bouquet_name, s.kind
		FROM iptv_folder_bouquets l JOIN iptv_sources s ON s.id = l.source_id
		WHERE l.box_id = ? AND l.user_id = ? AND l.scope IN ('source', 'group') ORDER BY l.id`, box.Key(ctx), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IPTVScopeLink
	for rows.Next() {
		var l IPTVScopeLink
		if err := rows.Scan(&l.ID, &l.SourceID, &l.Scope, &l.Key, &l.BouquetRef, &l.BouquetName, &l.Kind); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ForgetIPTVScopeLink makes DreamHub forget a source's or group's link; the
// bouquet on the box stays as it is.
func (s *Store) ForgetIPTVScopeLink(ctx context.Context, userID int64, provider, group string) error {
	l, err := s.IPTVScopeLink(ctx, userID, provider, group)
	if err != nil {
		return err
	}
	return s.DeleteIPTVSource(ctx, l.SourceID)
}
