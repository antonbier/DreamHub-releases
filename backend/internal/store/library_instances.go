package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// LibraryInstance is one media server's credentials and settings (table
// library_instances). Slot is the row's own key: "plex" and "jellyfin" for
// the two servers that came from the old settings keys, "i" + hex for the
// rest. It is not the server's id (that is learned from the server and bound
// in library_slot).
type LibraryInstance struct {
	Slot         string
	Kind         string // "plex" | "jellyfin"
	Dialect      string
	Name         string
	Position     int
	URL          string
	FallbackURLs []string
	Secret       string
	UserID       string
	// Libraries is the chosen library ids; empty means every film and series
	// library.
	Libraries []string
	PlayOnBox bool
	// Legacy: the row still follows the old settings keys (plex.*,
	// jellyfin.*) because the old panels write them; the first edit through
	// the library routes clears it.
	Legacy    bool
	CreatedAt int64
}

const libraryInstanceCols = `slot, kind, dialect, name, position, url, fallback_urls, secret, user_id, libraries, play_on_box, legacy, created_at`

func scanLibraryInstance(r rowScanner) (LibraryInstance, error) {
	var i LibraryInstance
	var fb, libs string
	var box, legacy int
	if err := r.Scan(&i.Slot, &i.Kind, &i.Dialect, &i.Name, &i.Position, &i.URL, &fb, &i.Secret, &i.UserID, &libs, &box, &legacy, &i.CreatedAt); err != nil {
		return i, err
	}
	_ = json.Unmarshal([]byte(fb), &i.FallbackURLs)
	for _, l := range strings.Split(libs, ",") {
		if l = strings.TrimSpace(l); l != "" {
			i.Libraries = append(i.Libraries, l)
		}
	}
	i.PlayOnBox, i.Legacy = box != 0, legacy != 0
	return i, nil
}

// LibraryInstances lists the servers, in the order the person put them.
func (s *Store) LibraryInstances(ctx context.Context) ([]LibraryInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+libraryInstanceCols+` FROM library_instances ORDER BY position, created_at, slot`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LibraryInstance
	for rows.Next() {
		i, err := scanLibraryInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// LibraryInstance reads one server's row; ok is false when there is none.
func (s *Store) LibraryInstance(ctx context.Context, slot string) (LibraryInstance, bool, error) {
	i, err := scanLibraryInstance(s.db.QueryRowContext(ctx, `SELECT `+libraryInstanceCols+` FROM library_instances WHERE slot = ?`, slot))
	if errors.Is(err, sql.ErrNoRows) {
		return LibraryInstance{}, false, nil
	}
	return i, err == nil, err
}

// PutLibraryInstance inserts or replaces a row. A new row without a
// position goes last.
func (s *Store) PutLibraryInstance(ctx context.Context, i LibraryInstance, now int64) error {
	fb, _ := json.Marshal(append([]string{}, i.FallbackURLs...))
	if i.CreatedAt == 0 {
		i.CreatedAt = now
	}
	if i.Position == 0 {
		var max int
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) FROM library_instances`).Scan(&max); err != nil {
			return err
		}
		i.Position = max + 1
	}
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_instances (`+libraryInstanceCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (slot) DO UPDATE SET kind = excluded.kind, dialect = excluded.dialect, name = excluded.name,
			position = excluded.position, url = excluded.url, fallback_urls = excluded.fallback_urls, secret = excluded.secret,
			user_id = excluded.user_id, libraries = excluded.libraries, play_on_box = excluded.play_on_box, legacy = excluded.legacy`,
		i.Slot, i.Kind, i.Dialect, i.Name, i.Position, i.URL, string(fb), i.Secret, i.UserID, strings.Join(i.Libraries, ","),
		b(i.PlayOnBox), b(i.Legacy), i.CreatedAt)
	return err
}

// DeleteLibraryInstance removes the row and the slot's binding, so adding the
// same server again binds afresh. It writes the "copied once" mark of the
// slot too, so a legacy slot is not copied back from the settings keys.
func (s *Store) DeleteLibraryInstance(ctx context.Context, slot string, now int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM library_instances WHERE slot = ?`, slot); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM library_slot WHERE slot = ?`, slot); err != nil {
		return err
	}
	return s.MarkLibraryImport(ctx, "instance:"+slot, now)
}

// LibraryImportDone says whether a one-time copy was made.
func (s *Store) LibraryImportDone(ctx context.Context, source string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_import WHERE source = ?`, source).Scan(&n)
	return n > 0, err
}

// MarkLibraryImport records that a one-time copy was made.
func (s *Store) MarkLibraryImport(ctx context.Context, source string, now int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_import (source, done_at) VALUES (?, ?) ON CONFLICT (source) DO NOTHING`, source, now)
	return err
}

// LibraryDormant counts what an instance leaves behind when it is removed:
// the favourites (any profile) and the match corrections that name it.
func (s *Store) LibraryDormant(ctx context.Context, instanceID string) (favourites, corrections int, err error) {
	if instanceID == "" {
		return 0, 0, nil
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(instanceID)
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM favourites WHERE kind = ? AND fav_key LIKE ? ESCAPE '\'`, FavLibrary, esc+"/%").Scan(&favourites); err != nil {
		return
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM library_link WHERE instance_id = ?`, instanceID).Scan(&corrections)
	return
}
