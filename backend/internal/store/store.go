// Package store is DreamHub's persistent state: one SQLite database under
// the data directory (see PRINCIPLES.md, "Data storage: one SQLite file, on
// /data"). It uses a pure-Go SQLite driver so the binary stays statically
// cross-compilable with CGO_ENABLED=0.
//
// All timestamps are stored as UTC RFC 3339 strings (PRINCIPLES.md, "UTC
// inside, local time only on screen").
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// FileName is the database file inside the data directory.
const FileName = "dreamhub.db"

// Store wraps the SQLite database.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open creates the data directory if needed, opens (or creates) the
// database, applies pending migrations and restricts file permissions so
// secrets stored in settings aren't world-readable.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: creating data dir: %w", err)
	}
	path := filepath.Join(dataDir, FileName)
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: opening database: %w", err)
	}
	// One connection: a household appliance has little concurrency, and it
	// sidesteps SQLite "database is locked" errors entirely.
	db.SetMaxOpenConns(1)

	s := &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
	if err := s.backupBeforeMigration(context.Background(), path); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		db.Close()
		return nil, fmt.Errorf("store: restricting database permissions: %w", err)
	}
	return s, nil
}

// OpenReadOnly opens an existing database for reading only: no folder is created, nothing is migrated or written, permissions stay
// as they are. For looking before changing (dreamhub reset-auth / reset-pin); the caller closes it and opens the store for
// writing after the yes. A folder name with %, ? or # in it is not usable (SQLite reads it as part of a URI): the caller refuses it.
func OpenReadOnly(dataDir string) (*Store, error) {
	path := filepath.Join(dataDir, FileName)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	// No log file (the service was stopped cleanly): read the file alone, which creates nothing, not even the log's index.
	// With a log file the plain read-only open is needed to see what is only in the log.
	query := "mode=ro&_pragma=busy_timeout(5000)"
	if !hasLog(path) {
		query = "mode=ro&immutable=1"
	}
	db, err := sql.Open("sqlite", "file:"+path+"?"+query)
	if err != nil {
		return nil, fmt.Errorf("store: opening database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: opening database read-only: %w", err)
	}
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}

// UncleanStop: a log file with content and no index file next to the database (the service was killed, or the files were copied
// apart). Reading such a database, even read-only, makes SQLite create the index file, so a look must not be taken; the service
// repairs the state itself at its next start.
func UncleanStop(dataDir string) bool {
	path := filepath.Join(dataDir, FileName)
	if !hasLog(path) {
		return false
	}
	real := path
	if r, err := filepath.EvalSymlinks(path); err == nil {
		real = r
	}
	_, err := os.Stat(real + "-shm")
	return err != nil
}

// hasLog: a non-empty -wal file next to the database file itself (a link to the file is followed: the log sits beside the target).
func hasLog(path string) bool {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	fi, err := os.Stat(path + "-wal")
	return err == nil && fi.Size() > 0
}

// UnsafeFolderName: the folder names SQLite would read as part of its URI (a % is decoded, ? and # end the name).
func UnsafeFolderName(dir string) bool { return strings.ContainsAny(dir, "%?#") }

// InspectSchema reads a database's schema version without changing anything (read-only, no migration, no journal file, nothing
// created): `have` is what the file says, `want` what this version of DreamHub knows. have < want means a start of the service
// would migrate it; an unreadable file is an error.
func InspectSchema(dataDir string) (have, want int, err error) {
	path := filepath.Join(dataDir, FileName)
	read := func(query string) (int, error) {
		db, err := sql.Open("sqlite", "file:"+path+"?"+query)
		if err != nil {
			return 0, err
		}
		defer db.Close()
		var v int
		return v, db.QueryRow("PRAGMA user_version").Scan(&v)
	}
	// A stopped service leaves no log file: the main file alone says it all, and is read without creating a thing (immutable).
	// With a log file next to it the committed schema may be in the log: a plain read-only open sees it; if that cannot be
	// done, the answer is an error, not the possibly older number in the main file.
	if hasLog(path) {
		have, err = read("mode=ro")
	} else {
		have, err = read("mode=ro&immutable=1")
	}
	if err != nil {
		return 0, 0, fmt.Errorf("store: reading schema version: %w", err)
	}
	return have, len(migrations), nil
}

// ProfileState is what a caller saw of a profile and its household when it prepared a PIN change.
type ProfileState struct {
	Name     string
	Role     Role
	PinHash  string
	Created  time.Time // a profile made again under the same number has another one
	Profiles int       // how many profiles there were
}

// ErrChanged: the profile or the household changed after the preview; nothing was written.
var ErrChanged = errors.New("store: the profile changed since it was looked at")

// SetPINChecked is SetPIN for a change prepared earlier: inside the transaction the profile is read again and must still be
// what `saw` says (same name, role, PIN hash and creation time, as many profiles), and an administrator among several profiles may not be left
// without a PIN. Otherwise ErrChanged and nothing is written (a preview of minutes ago may be wrong by now).
func (s *Store) SetPINChecked(ctx context.Context, id int64, saw ProfileState, pinHash string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var name, role, pin, created string
	if err := tx.QueryRowContext(ctx, `SELECT name, role, pin_hash, created_at FROM users WHERE id = ?`, id).Scan(&name, &role, &pin, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if name != saw.Name || Role(role) != saw.Role || pin != saw.PinHash || n != saw.Profiles || !parseTime(created).Equal(saw.Created) {
		return ErrChanged
	}
	if Role(role) == RoleAdmin && n > 1 && pinHash == "" {
		return ErrChanged // an administrator among several profiles needs a PIN
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET pin_hash = ? WHERE id = ?`, pinHash, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetAuthChecked removes the web sign-in settings (auth.enabled, auth.username, auth.password) and logs it, in one transaction,
// but only if they are still what `saw` says (their stored values, "" for none): a sign-in set in the meantime is not deleted.
func (s *Store) ResetAuthChecked(ctx context.Context, saw map[string]string, entry ChangeEntry) error {
	keys := []string{"auth.enabled", "auth.username", "auth.password"}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, k := range keys {
		var v string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE user_id = ? AND key = ?`, GlobalScope, k).Scan(&v)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if v != saw[k] {
			return ErrChanged
		}
	}
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE user_id = ? AND key = ?`, GlobalScope, k); err != nil {
			return err
		}
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPIN sets a profile's PIN hash ("" clears it), ends that profile's sessions and appends `entry` to the change log, in one
// transaction: only the PIN is touched, so a profile edited elsewhere in the meantime keeps its other changes.
func (s *Store) SetPIN(ctx context.Context, id int64, pinHash string, entry ChangeEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE users SET pin_hash = ? WHERE id = ?`, pinHash, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	if err := s.appendChange(ctx, tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// SetClock replaces the store's clock. It exists for tests of time-dependent
// logic (caps that count runs in a rolling hour); call it before use.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// DB is the database for packages that own their tables (the library
// index). The store holds one connection: never keep a transaction or a row
// set open while calling the store or the database again.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) timestamp() string { return s.now().Format(time.RFC3339Nano) }

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

// migrations are applied in order; the index+1 is stored in PRAGMA
// user_version. Never edit an applied migration — append a new one.
var migrations = []string{
	`
	CREATE TABLE users (
		id         INTEGER PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		role       TEXT NOT NULL CHECK (role IN ('admin', 'user')),
		created_at TEXT NOT NULL
	);

	-- user_id 0 means a global setting; otherwise the owning user.
	CREATE TABLE settings (
		user_id    INTEGER NOT NULL,
		key        TEXT NOT NULL,
		value      TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		PRIMARY KEY (user_id, key)
	);

	-- Multiple dashboards per user are supported by the model; v1 shows one.
	CREATE TABLE dashboards (
		id         INTEGER PRIMARY KEY,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		position   INTEGER NOT NULL DEFAULT 0,
		layout     TEXT NOT NULL DEFAULT '[]',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE change_log (
		id      INTEGER PRIMARY KEY,
		at      TEXT NOT NULL,
		user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
		action  TEXT NOT NULL,
		summary TEXT NOT NULL,
		detail  TEXT NOT NULL DEFAULT '{}'
	);
	CREATE INDEX change_log_at ON change_log (at);
	`,
	`
	-- API tokens (PRINCIPLES.md: "a separate, user-generatable API token,
	-- not tied to the Basic Auth password"). Only the SHA-256 hash is
	-- stored; the plaintext token is shown once, at creation.
	CREATE TABLE api_tokens (
		id         INTEGER PRIMARY KEY,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		created_at TEXT NOT NULL
	);
	`,
	`
	-- DiscoveryHub's daily AI call budget (ROADMAP.md: "ai.dailyLimit" is a
	-- cost guard) — one row per UTC calendar date, incremented before each
	-- real AI call so a hung/slow response can't be retried past the limit.
	CREATE TABLE ai_usage (
		date  TEXT PRIMARY KEY,
		count INTEGER NOT NULL DEFAULT 0
	);
	`,
	`
	-- The core event bus's persisted feed (docs/archive/V1_PLAN.md, WP7):
	-- detection, not automation — recording.started/finished,
	-- disk.aboveThreshold, hub.statusChanged. No user_id: v1 has exactly
	-- one user and every event here is system-detected, never a user
	-- action (those already go to change_log). key+params, never finished
	-- text, translated client-side like status.Problem everywhere else.
	CREATE TABLE notifications (
		id      INTEGER PRIMARY KEY,
		at      TEXT NOT NULL,
		key     TEXT NOT NULL,
		params  TEXT NOT NULL DEFAULT '{}',
		read_at TEXT
	);
	CREATE INDEX notifications_at ON notifications (at);
	`,
	`
	-- Enrichment cache (internal/enrich): what an external database (TMDB
	-- first) said about a title, so lists don't ask it again on every view
	-- and still show pictures and ratings while it's unreachable. key is
	-- source, language, kind and normalized title; info is the JSON result,
	-- '' for "known not to match" (cached too, for a shorter time).
	CREATE TABLE enrichment (
		key        TEXT PRIMARY KEY,
		info       TEXT NOT NULL,
		fetched_at INTEGER NOT NULL
	);
	`,
	`
	-- DiscoveryHub's last recommendations per user (internal/hubs/
	-- discovery_saved.go): kept so the day's picks are still there after
	-- leaving the page, a reload, or on another device — generating costs
	-- an AI call, so it shouldn't have to be repeated. data is the JSON
	-- answer; replaced on every new generation.
	CREATE TABLE discovery_picks (
		user_id      INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		generated_at INTEGER NOT NULL,
		data         TEXT NOT NULL
	);
	`,
	`
	-- PlexHub's copy of what the Plex server last said (internal/hubs/
	-- plex.go): the library list, each library's films or series, a
	-- series' seasons and episodes — so the library is still there while
	-- the server is switched off. key names the list ("libraries",
	-- "items:<library>", "children:<ratingKey>"), data is its JSON.
	CREATE TABLE plex_cache (
		key       TEXT PRIMARY KEY,
		data      TEXT NOT NULL,
		synced_at INTEGER NOT NULL
	);
	`,
	`
	-- Profiles (docs/archive/PROFILES_PLAN.md): an optional PIN (bcrypt), a color
	-- for the picker, and the admin's per-profile permission switches as a
	-- JSON object {"<perm>": true|false}. role 'user' is the viewer role.
	ALTER TABLE users ADD COLUMN pin_hash TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN color TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN overrides TEXT NOT NULL DEFAULT '{}';

	-- A device's chosen profile: the frontend sends the token, only its
	-- SHA-256 is stored. Remembered until signed out, the profile is
	-- deleted, or its PIN changes.
	CREATE TABLE profile_sessions (
		id           INTEGER PRIMARY KEY,
		user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		token_hash   TEXT NOT NULL UNIQUE,
		created_at   TEXT NOT NULL,
		last_used_at TEXT NOT NULL
	);

	-- Which profile made a timer through DreamHub, so a viewer can delete
	-- their own timers but nobody else's. The box's timers have no owner;
	-- one is identified by channel and start time, like everywhere else.
	CREATE TABLE timer_owners (
		service_ref TEXT NOT NULL,
		begin_at    INTEGER NOT NULL,
		user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at  TEXT NOT NULL,
		PRIMARY KEY (service_ref, begin_at)
	);
	`,
	`
	-- The start page an admin designs for a role (docs/archive/PROFILES_PLAN.md,
	-- P4): a profile of that role that hasn't customized its own sees it.
	CREATE TABLE dashboard_templates (
		role       TEXT PRIMARY KEY,
		layout     TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	`,
	`
	-- ChannelHub's snapshot of every channel the box knows
	-- (docs/CHANNELHUB_PLAN.md): the box doesn't record when a channel
	-- appeared, so DreamHub does. Times in Unix seconds; *_look count
	-- DreamHub's looks at the list (1, 2, …), so "new" and "gone" don't
	-- depend on two looks being seconds apart.
	CREATE TABLE channel_snapshot (
		service_ref TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		provider    TEXT NOT NULL,
		kind        TEXT NOT NULL CHECK (kind IN ('tv', 'radio')),
		first_seen  INTEGER NOT NULL,
		last_seen   INTEGER NOT NULL,
		first_look  INTEGER NOT NULL,
		last_look   INTEGER NOT NULL
	);

	-- The bouquets a profile sees (docs/CHANNELHUB_PLAN.md, C5) as a JSON
	-- list of bouquet references; empty means all. Prepared, no interface
	-- sets it yet.
	ALTER TABLE users ADD COLUMN bouquets TEXT NOT NULL DEFAULT '[]';

	-- The channel-list backups DreamHub made before each change (through
	-- the BouquetEditor plugin, which keeps the files on the box).
	CREATE TABLE channel_backups (
		filename   TEXT PRIMARY KEY,
		created_at TEXT NOT NULL,
		summary    TEXT NOT NULL,
		user_id    INTEGER
	);
	`,
	`
	-- Background jobs (internal/jobs, #41): long work such as ad detection
	-- that outlives a request. message/params are an i18n key and its
	-- parameters; checkpoint is the job kind's own resume state.
	CREATE TABLE jobs (
		id          INTEGER PRIMARY KEY,
		kind        TEXT NOT NULL,
		key         TEXT NOT NULL DEFAULT '',
		owner_id    INTEGER NOT NULL,
		params      TEXT NOT NULL DEFAULT '{}',
		state       TEXT NOT NULL,
		done        INTEGER NOT NULL DEFAULT 0,
		total       INTEGER NOT NULL DEFAULT 0,
		message     TEXT NOT NULL DEFAULT '',
		msg_params  TEXT NOT NULL DEFAULT '{}',
		error       TEXT NOT NULL DEFAULT '',
		checkpoint  TEXT NOT NULL DEFAULT '',
		created_at  TEXT NOT NULL,
		started_at  TEXT NOT NULL DEFAULT '',
		finished_at TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX jobs_state ON jobs (state);
	`,
	`
	-- Ad detection (docs/ADSCAN_PLAN.md, #44): a channel's learned logo
	-- (internal/adscan.Mask as JSON) and each recording's last analysis.
	CREATE TABLE adscan_logos (
		service_ref TEXT PRIMARY KEY,
		mask        TEXT NOT NULL,
		learned_at  TEXT NOT NULL,
		learned_from TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE adscan_results (
		path        TEXT PRIMARY KEY,
		service_ref TEXT NOT NULL DEFAULT '',
		result      TEXT NOT NULL,
		analyzed_at TEXT NOT NULL
	);
	`,
	`
	-- AdminHub's script library (docs/ADMINHUB_PLAN.md, A3, #47): scripts an
	-- admin uploaded and may run by hand, with a confirm step and a record
	-- of every run (AutomationHub, later, triggers the same stored scripts
	-- rather than keeping its own copies).
	CREATE TABLE admin_scripts (
		id          INTEGER PRIMARY KEY,
		name        TEXT NOT NULL,
		content     TEXT NOT NULL,
		uploaded_at TEXT NOT NULL,
		uploaded_by INTEGER NOT NULL
	);
	CREATE TABLE admin_script_runs (
		id          INTEGER PRIMARY KEY,
		script_id   INTEGER NOT NULL REFERENCES admin_scripts(id) ON DELETE CASCADE,
		started_at  TEXT NOT NULL,
		finished_at TEXT NOT NULL,
		exit_code   INTEGER NOT NULL,
		output      TEXT NOT NULL DEFAULT '',
		user_id     INTEGER NOT NULL
	);
	CREATE INDEX admin_script_runs_script ON admin_script_runs (script_id);
	`,
	`
	-- Multi-box (docs/MULTIDEVICE_PLAN.md, M1): the boxes DreamHub controls,
	-- and everything that belongs to one box is keyed by it. All data so
	-- far belongs to the first box, "main". The first box's address and
	-- login stay in the configuration and the WebControl settings (empty
	-- here); further boxes keep theirs in their row.
	CREATE TABLE boxes (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		color      TEXT NOT NULL DEFAULT '',
		url        TEXT NOT NULL DEFAULT '',
		username   TEXT NOT NULL DEFAULT '',
		password   TEXT NOT NULL DEFAULT '',
		position   INTEGER NOT NULL,
		created_at TEXT NOT NULL
	);
	INSERT INTO boxes (id, name, position, created_at) VALUES ('main', 'Dreambox', 0, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));

	ALTER TABLE timer_owners RENAME TO timer_owners_old;
	CREATE TABLE timer_owners (
		box_id      TEXT NOT NULL DEFAULT 'main',
		service_ref TEXT NOT NULL,
		begin_at    INTEGER NOT NULL,
		user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at  TEXT NOT NULL,
		PRIMARY KEY (box_id, service_ref, begin_at)
	);
	INSERT INTO timer_owners (service_ref, begin_at, user_id, created_at) SELECT service_ref, begin_at, user_id, created_at FROM timer_owners_old;
	DROP TABLE timer_owners_old;

	ALTER TABLE channel_snapshot RENAME TO channel_snapshot_old;
	CREATE TABLE channel_snapshot (
		box_id      TEXT NOT NULL DEFAULT 'main',
		service_ref TEXT NOT NULL,
		name        TEXT NOT NULL,
		provider    TEXT NOT NULL,
		kind        TEXT NOT NULL CHECK (kind IN ('tv', 'radio')),
		first_seen  INTEGER NOT NULL,
		last_seen   INTEGER NOT NULL,
		first_look  INTEGER NOT NULL,
		last_look   INTEGER NOT NULL,
		PRIMARY KEY (box_id, service_ref)
	);
	INSERT INTO channel_snapshot (service_ref, name, provider, kind, first_seen, last_seen, first_look, last_look)
		SELECT service_ref, name, provider, kind, first_seen, last_seen, first_look, last_look FROM channel_snapshot_old;
	DROP TABLE channel_snapshot_old;

	ALTER TABLE channel_backups RENAME TO channel_backups_old;
	CREATE TABLE channel_backups (
		box_id     TEXT NOT NULL DEFAULT 'main',
		filename   TEXT NOT NULL,
		created_at TEXT NOT NULL,
		summary    TEXT NOT NULL,
		user_id    INTEGER,
		PRIMARY KEY (box_id, filename)
	);
	INSERT INTO channel_backups (filename, created_at, summary, user_id) SELECT filename, created_at, summary, user_id FROM channel_backups_old;
	DROP TABLE channel_backups_old;

	ALTER TABLE adscan_logos RENAME TO adscan_logos_old;
	CREATE TABLE adscan_logos (
		box_id       TEXT NOT NULL DEFAULT 'main',
		service_ref  TEXT NOT NULL,
		mask         TEXT NOT NULL,
		learned_at   TEXT NOT NULL,
		learned_from TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (box_id, service_ref)
	);
	INSERT INTO adscan_logos (service_ref, mask, learned_at, learned_from) SELECT service_ref, mask, learned_at, learned_from FROM adscan_logos_old;
	DROP TABLE adscan_logos_old;

	ALTER TABLE adscan_results RENAME TO adscan_results_old;
	CREATE TABLE adscan_results (
		box_id      TEXT NOT NULL DEFAULT 'main',
		path        TEXT NOT NULL,
		service_ref TEXT NOT NULL DEFAULT '',
		result      TEXT NOT NULL,
		analyzed_at TEXT NOT NULL,
		PRIMARY KEY (box_id, path)
	);
	INSERT INTO adscan_results (path, service_ref, result, analyzed_at) SELECT path, service_ref, result, analyzed_at FROM adscan_results_old;
	DROP TABLE adscan_results_old;

	-- A job runs against the box it was queued for.
	ALTER TABLE jobs ADD COLUMN box_id TEXT NOT NULL DEFAULT 'main';
	`,
	`
	-- The boxes a profile may use (docs/MULTIDEVICE_PLAN.md, M3) as a JSON
	-- list of box IDs; empty means all boxes.
	ALTER TABLE users ADD COLUMN boxes TEXT NOT NULL DEFAULT '[]';
	`,
	`
	-- Pairing to the DreamHub on a box and how that box reaches this hub
	-- (docs/MULTIDEVICE_PLAN.md, M6).
	ALTER TABLE boxes ADD COLUMN peer_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE boxes ADD COLUMN peer_token TEXT NOT NULL DEFAULT '';
	ALTER TABLE boxes ADD COLUMN stream_base TEXT NOT NULL DEFAULT '';
	`,
	`
	-- How a box that is off is switched on (docs/MULTIDEVICE_PLAN.md, M9).
	ALTER TABLE boxes ADD COLUMN wake_method TEXT NOT NULL DEFAULT '';
	ALTER TABLE boxes ADD COLUMN wake_mac TEXT NOT NULL DEFAULT '';
	ALTER TABLE boxes ADD COLUMN wake_ext TEXT NOT NULL DEFAULT '';
	ALTER TABLE boxes ADD COLUMN wake_action TEXT NOT NULL DEFAULT '';
	`,
	`
	-- Playlists remembered for a later comparison (docs/NETCAST_PLAN.md, N1):
	-- the address of an M3U list, the bouquet it fills, and which channels of
	-- it were put there. The bouquet on the box stays the truth; "seen" is a
	-- list of 8-byte keys of every channel the list had at the last look, so a
	-- channel that is new in the list can be told from one never picked. The
	-- address may hold a login and is never sent to the browser.
	CREATE TABLE iptv_sources (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		box_id       TEXT NOT NULL DEFAULT 'main',
		name         TEXT NOT NULL,
		url          TEXT NOT NULL,
		display_url  TEXT NOT NULL,
		bouquet_ref  TEXT NOT NULL,
		bouquet_name TEXT NOT NULL,
		kind         TEXT NOT NULL CHECK (kind IN ('tv', 'radio')),
		created_at   TEXT NOT NULL,
		compared_at  TEXT NOT NULL DEFAULT '',
		seen         BLOB NOT NULL DEFAULT x'',
		UNIQUE (box_id, url, bouquet_ref)
	);
	CREATE TABLE iptv_source_entries (
		source_id INTEGER NOT NULL REFERENCES iptv_sources(id) ON DELETE CASCADE,
		url_hash  TEXT NOT NULL,
		ident     TEXT NOT NULL,
		name      TEXT NOT NULL,
		PRIMARY KEY (source_id, url_hash)
	);
	`,
	`
	-- Which channel of the box carries the guide of an internet channel
	-- (docs/NETCAST_PLAN.md, "Linking a guide"), chosen once and used again
	-- the next time the list is compared. ident is the channel's key in the
	-- list (its tvg-id, else its name).
	CREATE TABLE iptv_twins (
		box_id       TEXT NOT NULL DEFAULT 'main',
		ident        TEXT NOT NULL,
		service_ref  TEXT NOT NULL,
		service_name TEXT NOT NULL,
		PRIMARY KEY (box_id, ident)
	);
	`,
	`
	-- What a profile keeps of the Netcast page (docs/NETCAST_PLAN.md, "Per
	-- profile"), per box: its favourite channels, the ones it played last,
	-- and which stream of a channel with several it picked. A channel is its
	-- source's id and its name — the number of a channel in a read list is
	-- not stable from one read to the next. played_at is '' for a channel
	-- never played from the page.
	CREATE TABLE netcast_marks (
		user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id    TEXT NOT NULL DEFAULT 'main',
		source_id TEXT NOT NULL,
		channel   TEXT NOT NULL,
		favourite INTEGER NOT NULL DEFAULT 0,
		variant   INTEGER NOT NULL DEFAULT 0,
		played_at TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (user_id, box_id, source_id, channel)
	);
	`,
	`
	-- Who has read which notifications: a mark per profile (everything up to
	-- an id), not one global flag. Seeded from the old global read marks.
	CREATE TABLE notification_reads (
		user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		up_to   INTEGER NOT NULL
	);
	INSERT INTO notification_reads (user_id, up_to)
		SELECT id, COALESCE((SELECT MAX(id) FROM notifications WHERE read_at IS NOT NULL), 0) FROM users;
	`,
	`
	-- Simple view (docs/SIMPLEVIEW_PLAN.md): a profile that sees the small
	-- front instead of the whole tool. A display choice, not a permission.
	ALTER TABLE users ADD COLUMN simple INTEGER NOT NULL DEFAULT 0;
	`,
	`
	-- Favourites per profile (docs/SIMPLEVIEW_PLAN.md, E3): a series or title
	-- of the box's recordings ("recording", key = the series name) or a Plex
	-- film or series ("plex", key = its rating key). The title is what to show
	-- while the item itself is not loaded.
	CREATE TABLE favourites (
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id     TEXT NOT NULL DEFAULT 'main',
		kind       TEXT NOT NULL,
		fav_key    TEXT NOT NULL,
		title      TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (user_id, box_id, kind, fav_key)
	);
	`,
	`
	-- Token kinds (docs/assistant/CAPABILITIES_PLAN.md): 'api' is today's
	-- token, 'mcp' and 'agent' are for assistants and can never apply a
	-- plan. allowed lists the capability ids a non-api token may call
	-- (JSON array); last_used_at is empty until first use.
	ALTER TABLE api_tokens ADD COLUMN kind TEXT NOT NULL DEFAULT 'api';
	ALTER TABLE api_tokens ADD COLUMN allowed TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE api_tokens ADD COLUMN last_used_at TEXT NOT NULL DEFAULT '';
	`,
	`
	-- Proposals (docs/assistant/CAPABILITIES_PLAN.md): a saved intent made by
	-- an assistant — capability id and input, never a plan — waiting for a
	-- person to open it (the plan is recomputed then) and apply or discard
	-- it. They go with the token that made them. plan_id is the plan the
	-- last review created, so applying it can be tied back to the proposal.
	ALTER TABLE api_tokens ADD COLUMN notify_proposals INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE proposals (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		token_id   INTEGER REFERENCES api_tokens(id) ON DELETE CASCADE,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id     TEXT NOT NULL DEFAULT '',
		origin     TEXT NOT NULL,
		capability TEXT NOT NULL,
		input      TEXT NOT NULL,
		reason     TEXT NOT NULL,
		created_at TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		plan_id    TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX proposals_token ON proposals (token_id);
	`,
	`
	-- Calls by assistant tokens (docs/assistant/CAPABILITIES_PLAN.md): who
	-- called what, when, with what outcome — never the input or the output.
	-- No foreign key: the log outlives a revoked token (token_name stays).
	-- Kept 30 days.
	CREATE TABLE capability_calls (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		at          TEXT NOT NULL,
		token_id    INTEGER NOT NULL,
		token_name  TEXT NOT NULL,
		capability  TEXT NOT NULL,
		kind        TEXT NOT NULL,
		result      TEXT NOT NULL,
		code        TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX capability_calls_token ON capability_calls (token_id, id);
	CREATE INDEX capability_calls_at ON capability_calls (at);
	`,
	`
	-- Rules (docs/assistant/RULES_PLAN.md): a person or an assistant writes
	-- one, a person confirms it, then it runs without any AI. body is the
	-- canonical JSON of a validated rule (internal/rules); schema is its
	-- format version. A rule belongs to a profile and goes with it (it runs
	-- with that profile's permissions, so without the profile nothing could
	-- run it). envelope is the hash of what the person confirmed (R4); an
	-- edit clears it. paused_reason is empty while the rule is active.
	CREATE TABLE rules (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name          TEXT NOT NULL,
		schema        INTEGER NOT NULL,
		body          TEXT NOT NULL,
		enabled       INTEGER NOT NULL DEFAULT 1,
		paused_reason TEXT NOT NULL DEFAULT '',
		failures      INTEGER NOT NULL DEFAULT 0,
		envelope      TEXT NOT NULL DEFAULT '',
		created_at    TEXT NOT NULL,
		updated_at    TEXT NOT NULL
	);
	CREATE INDEX rules_user ON rules (user_id);
	-- One row per run. event_key is the event's id for the dedupe "at most
	-- once per rule per event" (empty for time triggers and dry runs).
	CREATE TABLE rule_runs (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		rule_id   INTEGER NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
		at        TEXT NOT NULL,
		event_key TEXT NOT NULL DEFAULT '',
		chain     TEXT NOT NULL DEFAULT '',
		result    TEXT NOT NULL,
		detail    TEXT NOT NULL DEFAULT '',
		changes   INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX rule_runs_rule ON rule_runs (rule_id, id);
	CREATE UNIQUE INDEX rule_runs_event ON rule_runs (rule_id, event_key) WHERE event_key <> '';
	`,
	`
	-- Declarative extensions (docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md):
	-- body is the canonical manifest JSON validated by internal/extdecl;
	-- schema is its format version; revision counts edits. An extension
	-- belongs to the box, not to a profile (created_by is only attribution).
	-- extension_secrets holds the values behind the manifest's secret names;
	-- they are never returned by the API and go with the extension.
	CREATE TABLE extensions_declarative (
		id            TEXT PRIMARY KEY,
		created_by    INTEGER REFERENCES users(id) ON DELETE SET NULL,
		name          TEXT NOT NULL,
		schema        INTEGER NOT NULL,
		body          TEXT NOT NULL,
		enabled       INTEGER NOT NULL DEFAULT 1,
		paused_reason TEXT NOT NULL DEFAULT '',
		revision      INTEGER NOT NULL DEFAULT 1,
		created_at    TEXT NOT NULL,
		updated_at    TEXT NOT NULL
	);
	CREATE TABLE extension_secrets (
		ext_id     TEXT NOT NULL REFERENCES extensions_declarative(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		value      TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		PRIMARY KEY (ext_id, name)
	);
	`,
	`
	-- Inbound webhook of a declarative extension (X5): only a SHA-256 of the
	-- generated URL secret is kept, so the secret cannot be read back; it is
	-- shown once when generated or rotated.
	CREATE TABLE extension_webhooks (
		ext_id     TEXT PRIMARY KEY REFERENCES extensions_declarative(id) ON DELETE CASCADE,
		hash       TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	`,
	`
	-- The shared daily AI token budget (docs/assistant/ASSISTANT_PLAN.md):
	-- tokens counted from the provider's usage fields, next to the request
	-- count above. Recommendations and the Ask agent draw from the same pool.
	ALTER TABLE ai_usage ADD COLUMN tokens INTEGER NOT NULL DEFAULT 0;
	`,
	`
	-- Run stage of rules (docs/assistant/RULES_PLAN.md, R4): which capabilities
	-- an automatic run applied (comma list), so the per-hour, per-day and
	-- per-extension caps survive a restart.
	ALTER TABLE rule_runs ADD COLUMN applied TEXT NOT NULL DEFAULT '';
	`,
	`
	-- Providers of internet channels (docs/IPTV_PLAN.md, I1): one record per
	-- place channels come from, whatever its type. config is the type's own
	-- JSON (for a playlist its address, which may hold a login); it is never
	-- sent to the browser, display_url is the part that may be shown. The
	-- remembered playlists above become providers of the type "playlist";
	-- iptv_sources stays as it is (an older DreamHub still reads it) and now
	-- points at its provider.
	CREATE TABLE iptv_providers (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		box_id      TEXT NOT NULL DEFAULT 'main',
		kind        TEXT NOT NULL,
		name        TEXT NOT NULL,
		display_url TEXT NOT NULL DEFAULT '',
		config      TEXT NOT NULL DEFAULT '{}',
		created_at  TEXT NOT NULL
	);
	ALTER TABLE iptv_sources ADD COLUMN provider_id INTEGER NOT NULL DEFAULT 0;
	INSERT INTO iptv_providers (box_id, kind, name, display_url, config, created_at)
		SELECT box_id, 'playlist', MIN(name), MIN(display_url), json_object('url', url), MIN(created_at)
		FROM iptv_sources GROUP BY box_id, url ORDER BY MIN(id);
	UPDATE iptv_sources SET provider_id = COALESCE((SELECT p.id FROM iptv_providers p
		WHERE p.box_id = iptv_sources.box_id AND p.kind = 'playlist'
		AND json_extract(p.config, '$.url') = iptv_sources.url), 0);
	`,
	`
	-- Favourites, folders and the channels played last of the IPTV hub
	-- (docs/IPTV_PLAN.md, "Favourites and folders"): a profile's own state
	-- on DreamHub, per box, nothing on the box. A favourite is its provider
	-- ("p:<id>" for a stored provider, "netcast:<source>" for a Netcast
	-- source) and the channel's stable identity there; name is kept so a
	-- channel that has left its provider can still be shown. A channel is in
	-- one folder at most; folder_id 0 is "No folder". Folders do not nest.
	CREATE TABLE iptv_folders (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id     TEXT NOT NULL DEFAULT 'main',
		name       TEXT NOT NULL,
		position   INTEGER NOT NULL DEFAULT 0,
		UNIQUE (user_id, box_id, name)
	);
	CREATE TABLE iptv_favourites (
		user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id   TEXT NOT NULL DEFAULT 'main',
		provider TEXT NOT NULL,
		channel  TEXT NOT NULL,
		name     TEXT NOT NULL,
		folder_id INTEGER NOT NULL DEFAULT 0,
		position INTEGER NOT NULL DEFAULT 0,
		added_at TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (user_id, box_id, provider, channel)
	);
	CREATE TABLE iptv_history (
		user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id    TEXT NOT NULL DEFAULT 'main',
		provider  TEXT NOT NULL,
		channel   TEXT NOT NULL,
		name      TEXT NOT NULL,
		variant   INTEGER NOT NULL DEFAULT 0,
		played_at TEXT NOT NULL,
		PRIMARY KEY (user_id, box_id, provider, channel)
	);
	` + importNetcastMarksSQL,
	`
	-- What a profile hid in the IPTV hub (docs/IPTV_PLAN.md, "Channels"): a
	-- channel or a whole group of a provider, "don't show again". Its own
	-- state on DreamHub, per box. kind is 'channel' (key = the channel's
	-- identity at the provider) or 'group' (key = the group's name); name is
	-- kept so the way back can say what was hidden.
	CREATE TABLE iptv_hidden (
		user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		box_id    TEXT NOT NULL DEFAULT 'main',
		kind      TEXT NOT NULL,
		provider  TEXT NOT NULL,
		key       TEXT NOT NULL,
		name      TEXT NOT NULL,
		hidden_at TEXT NOT NULL,
		PRIMARY KEY (user_id, box_id, kind, provider, key)
	);
	-- The Netcast page's marks are copied into the IPTV model once more when
	-- the IPTV screens take over (Store.ImportNetcastMarksOnce); this row says
	-- it happened, so a favourite taken away later does not come back.
	CREATE TABLE iptv_marks_imported (done INTEGER PRIMARY KEY);
	`,
	`
	-- A channel of an internet provider tied by hand to a channel of a guide
	-- file (docs/IPTV_PLAN.md, "The detail panel"). Shared by every profile of
	-- the box, so it is a box setting, not a profile's own state. provider is
	-- "p:<id>" or "netcast:<source>"; channel is the channel's identity there;
	-- guide_url is the guide file's address (never one with a login), guide_id
	-- the channel id inside it.
	CREATE TABLE iptv_guide_matches (
		box_id    TEXT NOT NULL DEFAULT 'main',
		provider  TEXT NOT NULL,
		channel   TEXT NOT NULL,
		guide_url TEXT NOT NULL,
		guide_id  TEXT NOT NULL,
		guide_name TEXT NOT NULL DEFAULT '',
		set_at    TEXT NOT NULL,
		PRIMARY KEY (box_id, provider, channel)
	);
	`,
	`
	-- "Not for me" in DiscoveryHub (internal/hubs/discovery_feedback.go): a
	-- title (series part, normalised in key) a user does not want proposed
	-- again. Per user; label is the title as shown.
	CREATE TABLE discovery_feedback (
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		key        TEXT NOT NULL,
		label      TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		PRIMARY KEY (user_id, key)
	);
	`,
	`
	-- A channel a person took out of the group of "the same channel from
	-- several sources" (docs/IPTV_REWORK.md, channel sheet → Properties →
	-- "Not the same channel"). A box setting, like the guide matches:
	-- provider is "p:<id>" or "netcast:<source>", channel the identity there.
	CREATE TABLE iptv_channel_splits (
		box_id   TEXT NOT NULL DEFAULT 'main',
		provider TEXT NOT NULL,
		channel  TEXT NOT NULL,
		set_at   TEXT NOT NULL,
		PRIMARY KEY (box_id, provider, channel)
	);
	`,
	`
	-- What a bouquet was made from (docs/IPTV_REWORK.md §4, "A folder stays
	-- linked to its bouquet"). scope is 'folder' (a profile's folder: user_id
	-- and scope_key = the folder's id) or 'list' (a remembered playlist, box
	-- wide: user_id 0). What was put into the bouquet, and the channels seen
	-- at the last look, live in the iptv_sources row source_id points to (a
	-- folder's row has the address 'folder:<user>:<id>', which is no address);
	-- the link says what the row stands for. Forgetting a link deletes the
	-- row; the bouquet on the box is not touched. The remembered playlists
	-- already there get their link here.
	CREATE TABLE iptv_folder_bouquets (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		box_id     TEXT NOT NULL DEFAULT 'main',
		user_id    INTEGER NOT NULL DEFAULT 0,
		scope      TEXT NOT NULL CHECK (scope IN ('folder', 'list')),
		scope_key  TEXT NOT NULL DEFAULT '',
		source_id  INTEGER NOT NULL UNIQUE REFERENCES iptv_sources(id) ON DELETE CASCADE,
		created_at TEXT NOT NULL,
		UNIQUE (box_id, user_id, scope, scope_key)
	);
	INSERT INTO iptv_folder_bouquets (box_id, user_id, scope, scope_key, source_id, created_at)
		SELECT box_id, 0, 'list', CAST(id AS TEXT), id, created_at FROM iptv_sources;
	`,
	`
	-- What a person decided about a source on the IPTV page (docs/IPTV_REWORK.md
	-- §5, "Manage sources"): its place in the navigation, whether it shows
	-- there at all, and which profiles see it. A box setting. ref is the source
	-- as favourites name it ("p:<id>" or "netcast:<id>"); a source without a
	-- row is shown to everyone, last, in the order it came. profiles holds the
	-- ids of the profiles that see it, comma-separated; empty means all.
	-- Hiding deletes nothing: bouquets made from the source keep working.
	CREATE TABLE iptv_source_settings (
		box_id   TEXT NOT NULL DEFAULT 'main',
		ref      TEXT NOT NULL,
		position INTEGER NOT NULL DEFAULT 0,
		hidden   INTEGER NOT NULL DEFAULT 0,
		profiles TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (box_id, ref)
	);
	`,
	`
	-- A bouquet made from a whole source or one of its groups stays linked to
	-- it like a folder's (docs/IPTV_REWORK.md §4, step P5): the scope check
	-- of iptv_folder_bouquets allowed 'folder' and 'list' only, and SQLite
	-- cannot change a CHECK, so the table is rebuilt. scope_key is the
	-- provider for 'source' ("p:3", "netcast:bigtv") and provider, "|" and the
	-- group's name for 'group'; user_id is the profile. The database is copied
	-- before a migration (backupBeforeMigration).
	CREATE TABLE iptv_folder_bouquets_new (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		box_id     TEXT NOT NULL DEFAULT 'main',
		user_id    INTEGER NOT NULL DEFAULT 0,
		scope      TEXT NOT NULL CHECK (scope IN ('folder', 'list', 'source', 'group')),
		scope_key  TEXT NOT NULL DEFAULT '',
		source_id  INTEGER NOT NULL UNIQUE REFERENCES iptv_sources(id) ON DELETE CASCADE,
		created_at TEXT NOT NULL,
		UNIQUE (box_id, user_id, scope, scope_key)
	);
	INSERT INTO iptv_folder_bouquets_new (id, box_id, user_id, scope, scope_key, source_id, created_at)
		SELECT id, box_id, user_id, scope, scope_key, source_id, created_at FROM iptv_folder_bouquets;
	DROP TABLE iptv_folder_bouquets;
	ALTER TABLE iptv_folder_bouquets_new RENAME TO iptv_folder_bouquets;
	`,
	`
	-- What a profile has pushed out of its inbox (the X on an entry, or Clear
	-- all): per profile, so one person's tidying leaves the others' bell alone.
	-- Nothing is deleted from notifications itself; old rows are pruned by age.
	CREATE TABLE notification_dismissed (
		user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		notification_id INTEGER NOT NULL,
		PRIMARY KEY (user_id, notification_id)
	);
	CREATE TABLE notification_clears (
		user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		up_to   INTEGER NOT NULL
	);
	`,
	`
	-- Which show on TMDB / TVmaze a recording's title is (docs/RENAME_PLAN.md,
	-- R2): remembered per box so a show is asked about once. title_key is the
	-- normalized title (titles.Normalize), source "tmdb" or "tvmaze". manual
	-- rows are the person's correction and are never replaced by a search;
	-- show_id 0 on a manual row says "not a show there".
	CREATE TABLE show_matches (
		box_id    TEXT NOT NULL DEFAULT 'main',
		title_key TEXT NOT NULL,
		source    TEXT NOT NULL,
		show_id   INTEGER NOT NULL,
		name      TEXT NOT NULL DEFAULT '',
		manual    INTEGER NOT NULL DEFAULT 0,
		set_at    TEXT NOT NULL,
		PRIMARY KEY (box_id, title_key, source)
	);
	`,
	`
	-- Feeds (docs/PLAN_FEEDS.md, F2): the channels and guide of the boxes for
	-- other players, as an M3U and an XMLTV file. feed_key is the random
	-- credential in the feed's URLs (/feeds/<key>/playlist.m3u); id is what the
	-- admin API and the logs use, so the key never appears in either. boxes is a
	-- JSON list of {box, bouquets, streamAddress}; an empty bouquets list means
	-- all. The last-fetch columns say when and by which player a file was read.
	CREATE TABLE feeds (
		id                    INTEGER PRIMARY KEY AUTOINCREMENT,
		feed_key              TEXT NOT NULL UNIQUE,
		name                  TEXT NOT NULL,
		address_mode          TEXT NOT NULL DEFAULT 'auto' CHECK (address_mode IN ('auto', 'lan', 'own')),
		address               TEXT NOT NULL DEFAULT '',
		boxes                 TEXT NOT NULL DEFAULT '[]',
		guide_days            INTEGER NOT NULL DEFAULT 3,
		max_streams           INTEGER NOT NULL DEFAULT 0,
		enrich                INTEGER NOT NULL DEFAULT 0,
		created_at            TEXT NOT NULL,
		last_playlist_at      TEXT NOT NULL DEFAULT '',
		last_playlist_agent   TEXT NOT NULL DEFAULT '',
		last_epg_at           TEXT NOT NULL DEFAULT '',
		last_epg_agent        TEXT NOT NULL DEFAULT ''
	);
	`,
	`
	-- Feeds X1 (docs/PLAN_FEEDS.md): how the playlist's stream addresses reach
	-- the box — 'box' (port 8001 directly, as before), 'redirect' (DreamHub's
	-- /feeds/<key>/stream/… redirects there) or 'relay' (DreamHub passes the
	-- stream through, with the box's login).
	ALTER TABLE feeds ADD COLUMN stream_via TEXT NOT NULL DEFAULT 'box' CHECK (stream_via IN ('box', 'redirect', 'relay'));
	`,
	`
	-- Feeds X4: the feed carries the box's radio stations as well.
	ALTER TABLE feeds ADD COLUMN radio INTEGER NOT NULL DEFAULT 0;
	`,
	`
	-- Feeds X5: a stream asked for through DreamHub switches a box that is
	-- off on (Wake-on-LAN).
	ALTER TABLE feeds ADD COLUMN wake INTEGER NOT NULL DEFAULT 0;
	`,
	`
	-- Feeds X3: the feed's Xtream account offers the boxes' recordings as
	-- films and series.
	ALTER TABLE feeds ADD COLUMN recordings INTEGER NOT NULL DEFAULT 0;
	`,
	`
	-- Feeds X6: the feed's network tuner on the dedicated tuner port, without
	-- the key. One feed at most holds the port.
	ALTER TABLE feeds ADD COLUMN tuner_port INTEGER NOT NULL DEFAULT 0;
	CREATE UNIQUE INDEX feeds_tuner_port ON feeds (tuner_port) WHERE tuner_port = 1;
	`,
	`
	-- A list the box's Netcast plugin made (Vavoo's), kept so it is still there
	-- when the plugin's own copy has expired and until its screen is opened at
	-- the TV again.
	CREATE TABLE kept_lists (
		box_id    TEXT NOT NULL,
		source_id TEXT NOT NULL,
		saved_at  TEXT NOT NULL,
		data      BLOB NOT NULL,
		PRIMARY KEY (box_id, source_id)
	);
	`,
	`
	-- The Jellyfin / Emby hub's copy of what the server last said
	-- (internal/hubs/jellyfin.go), the same shape as plex_cache: the library
	-- list, each library's films or series, an item's seasons or episodes,
	-- "continue watching". key names the list ("libraries", "items:<library>",
	-- "children:<id>"), data is its JSON.
	CREATE TABLE jellyfin_cache (
		key       TEXT PRIMARY KEY,
		data      TEXT NOT NULL,
		synced_at INTEGER NOT NULL
	);
	`,
	`
	-- The library index (internal/library/index, docs/LIBRARY_MODEL.md, "The
	-- index"): one row per film or series of every media server, so a list is
	-- a keyset-paged query and never a whole library in memory. It is derived
	-- from the servers (a resync rebuilds it) except library_link, which is the
	-- person's own correction. Times are Unix seconds.
	CREATE TABLE library_section (
		instance_id TEXT NOT NULL,
		section_id  TEXT NOT NULL,
		title       TEXT NOT NULL DEFAULT '',
		kind        TEXT NOT NULL,
		selected    INTEGER NOT NULL DEFAULT 1,
		item_count  INTEGER NOT NULL DEFAULT 0,
		synced_at   INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (instance_id, section_id)
	);
	CREATE TABLE library_item (
		instance_id       TEXT NOT NULL,
		item_id           TEXT NOT NULL,
		section_id        TEXT NOT NULL,
		kind              TEXT NOT NULL,
		title             TEXT NOT NULL,
		norm_title        TEXT NOT NULL,
		sort_title        TEXT NOT NULL,
		year              INTEGER NOT NULL DEFAULT 0,
		added_at          INTEGER NOT NULL DEFAULT 0,
		rating            REAL NOT NULL DEFAULT 0,
		content_rating    TEXT NOT NULL DEFAULT '',
		duration_ms       INTEGER NOT NULL DEFAULT 0,
		watched           INTEGER NOT NULL DEFAULT 0,
		view_offset_ms    INTEGER NOT NULL DEFAULT 0,
		last_viewed_at    INTEGER NOT NULL DEFAULT 0,
		leaf_count        INTEGER NOT NULL DEFAULT 0,
		viewed_leaf_count INTEGER NOT NULL DEFAULT 0,
		child_count       INTEGER NOT NULL DEFAULT 0,
		ids               TEXT NOT NULL DEFAULT '',
		title_key         TEXT NOT NULL DEFAULT '',
		poster_ref        TEXT NOT NULL DEFAULT '',
		backdrop_ref      TEXT NOT NULL DEFAULT '',
		logo_ref          TEXT NOT NULL DEFAULT '',
		epoch             INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (instance_id, item_id)
	);
	CREATE INDEX library_item_title   ON library_item (sort_title, instance_id, item_id);
	CREATE INDEX library_item_added   ON library_item (added_at, instance_id, item_id);
	CREATE INDEX library_item_year    ON library_item (year, instance_id, item_id);
	CREATE INDEX library_item_rating  ON library_item (rating, instance_id, item_id);
	CREATE INDEX library_item_section ON library_item (instance_id, section_id, epoch);
	CREATE TABLE library_genre (
		instance_id TEXT NOT NULL,
		item_id     TEXT NOT NULL,
		genre       TEXT NOT NULL,
		PRIMARY KEY (instance_id, item_id, genre)
	) WITHOUT ROWID;
	CREATE INDEX library_genre_by_genre ON library_genre (genre, instance_id, item_id);
	CREATE TABLE library_detail (
		instance_id TEXT NOT NULL,
		item_id     TEXT NOT NULL,
		data        TEXT NOT NULL,
		synced_at   INTEGER NOT NULL,
		touched_at  INTEGER NOT NULL,
		PRIMARY KEY (instance_id, item_id)
	);
	CREATE INDEX library_detail_touched ON library_detail (touched_at);
	CREATE TABLE library_children (
		instance_id TEXT NOT NULL,
		parent_id   TEXT NOT NULL,
		data        TEXT NOT NULL,
		synced_at   INTEGER NOT NULL,
		touched_at  INTEGER NOT NULL,
		PRIMARY KEY (instance_id, parent_id)
	);
	CREATE INDEX library_children_touched ON library_children (touched_at);
	CREATE TABLE library_continue (
		instance_id TEXT NOT NULL,
		position    INTEGER NOT NULL,
		data        TEXT NOT NULL,
		synced_at   INTEGER NOT NULL,
		PRIMARY KEY (instance_id, position)
	);
	CREATE TABLE library_instance_state (
		instance_id   TEXT PRIMARY KEY,
		epoch         INTEGER NOT NULL DEFAULT 0,
		last_probe_at INTEGER NOT NULL DEFAULT 0,
		last_sweep_at INTEGER NOT NULL DEFAULT 0,
		item_count    INTEGER NOT NULL DEFAULT 0,
		error         TEXT NOT NULL DEFAULT ''
	);
	-- The person's correction of which title an item is (stage 3); never
	-- cleared by a resync.
	CREATE TABLE library_link (
		instance_id TEXT NOT NULL,
		item_id     TEXT NOT NULL,
		title_key   TEXT NOT NULL,
		set_at      INTEGER NOT NULL,
		PRIMARY KEY (instance_id, item_id)
	);
	-- What was taken over from plex_cache / jellyfin_cache, once.
	CREATE TABLE library_import (
		source  TEXT PRIMARY KEY,
		done_at INTEGER NOT NULL
	);
	-- Search by word start: FTS5 over the normalised title (checked in L1a:
	-- a prefix match at 100 000 rows takes tens of milliseconds, the LIKE form
	-- a second). External content: the text is not stored twice.
	CREATE VIRTUAL TABLE library_fts USING fts5(norm_title, content='library_item', content_rowid='rowid', tokenize='unicode61 remove_diacritics 2');
	CREATE TRIGGER library_item_ai AFTER INSERT ON library_item BEGIN
		INSERT INTO library_fts(rowid, norm_title) VALUES (new.rowid, new.norm_title);
	END;
	CREATE TRIGGER library_item_ad AFTER DELETE ON library_item BEGIN
		INSERT INTO library_fts(library_fts, rowid, norm_title) VALUES ('delete', old.rowid, old.norm_title);
		DELETE FROM library_genre WHERE instance_id = old.instance_id AND item_id = old.item_id;
		DELETE FROM library_detail WHERE instance_id = old.instance_id AND item_id = old.item_id;
		DELETE FROM library_children WHERE instance_id = old.instance_id AND parent_id = old.item_id;
	END;
	CREATE TRIGGER library_item_au AFTER UPDATE OF norm_title ON library_item WHEN old.norm_title IS NOT new.norm_title BEGIN
		INSERT INTO library_fts(library_fts, rowid, norm_title) VALUES ('delete', old.rowid, old.norm_title);
		INSERT INTO library_fts(rowid, norm_title) VALUES (new.rowid, new.norm_title);
	END;
	`,
	`
	-- Which server a legacy settings slot ("plex", "jellyfin") points at
	-- (internal/library/instances, docs/LIBRARY_MODEL.md, "The legacy slot
	-- binding"). instance_id is "<kind>-<server id>"; a slot that now answers
	-- with another server is rebound and the old server's index rows stay.
	CREATE TABLE library_slot (
		slot        TEXT PRIMARY KEY,
		instance_id TEXT NOT NULL,
		name        TEXT NOT NULL DEFAULT '',
		dialect     TEXT NOT NULL DEFAULT '',
		bound_at    INTEGER NOT NULL
	);
	`,
	// The credentials of the media servers (stage 3 of the library rework):
	// one row per server, secret included. Before this the first Plex and the
	// first Jellyfin server lived in the settings keys plex.* and jellyfin.*;
	// those are copied once (library_import 'instance:<slot>').
	`
	CREATE TABLE library_instances (
		slot          TEXT PRIMARY KEY,
		kind          TEXT NOT NULL,
		dialect       TEXT NOT NULL DEFAULT '',
		name          TEXT NOT NULL DEFAULT '',
		position      INTEGER NOT NULL DEFAULT 0,
		url           TEXT NOT NULL DEFAULT '',
		fallback_urls TEXT NOT NULL DEFAULT '[]',
		secret        TEXT NOT NULL DEFAULT '',
		user_id       TEXT NOT NULL DEFAULT '',
		libraries     TEXT NOT NULL DEFAULT '',
		play_on_box   INTEGER NOT NULL DEFAULT 0,
		legacy        INTEGER NOT NULL DEFAULT 0,
		created_at    INTEGER NOT NULL
	);
	`,
	// The merge of stage 3 (L3d): items of several servers with one title key
	// are one entry. An item that stands alone keeps an empty key (it is its
	// own entry; the reader names it "local:<instance>:<ref>"), so the index
	// below carries only the titles that can meet another server's and the
	// size budget of the index holds.
	`
	UPDATE library_item SET title_key = '' WHERE title_key = 'local:' || instance_id || ':' || item_id;
	CREATE INDEX library_item_key ON library_item (title_key) WHERE title_key != '';
	`,
	// Box recordings in the library (L3e): what each box's recordings were
	// recognised as (a film or a series, how sure, from what), per box. The
	// entries themselves are rows of library_item under the instance
	// "box-<box id>"; this table keeps what a list does not carry (the
	// folder to open, the files, the lookup's ids that are never a key) and
	// library_box_state how the last read of a box went, so the screen can
	// say how many recordings stay under Recordings.
	`
	CREATE TABLE library_box_match (
		box_id     TEXT NOT NULL,
		ref        TEXT NOT NULL,
		certainty  TEXT NOT NULL,
		via        TEXT NOT NULL DEFAULT '',
		folder     TEXT NOT NULL DEFAULT '',
		files      INTEGER NOT NULL DEFAULT 1,
		size       INTEGER NOT NULL DEFAULT 0,
		ids        TEXT NOT NULL DEFAULT '',
		checked_at INTEGER NOT NULL,
		PRIMARY KEY (box_id, ref)
	);
	CREATE TABLE library_box_state (
		box_id     TEXT PRIMARY KEY,
		recordings INTEGER NOT NULL DEFAULT 0,
		entries    INTEGER NOT NULL DEFAULT 0,
		unmatched  INTEGER NOT NULL DEFAULT 0,
		synced_at  INTEGER NOT NULL DEFAULT 0
	);
	-- The person's intent to follow a series (stage 4): installation-wide,
	-- keyed by the series' title key. Only intent is stored; what is on a
	-- server or on the box is derived.
	CREATE TABLE library_follow (
		title_key     TEXT PRIMARY KEY,
		instance_id   TEXT NOT NULL,
		item_id       TEXT NOT NULL,
		title         TEXT NOT NULL,
		level         TEXT NOT NULL DEFAULT 'tell',
		daily         INTEGER NOT NULL DEFAULT 0,
		paused        INTEGER NOT NULL DEFAULT 0,
		record_box_id TEXT NOT NULL DEFAULT '',
		created_at    INTEGER NOT NULL,
		updated_at    INTEGER NOT NULL
	);
	`,
	// The watchlist (stage 6): titles the person wants to see, installation-
	// wide, kept as intent only. What is on a server, on the box or requested
	// is derived each time it is read.
	`
	CREATE TABLE library_watch (
		title_key  TEXT PRIMARY KEY,
		kind       TEXT NOT NULL,
		title      TEXT NOT NULL,
		year       INTEGER NOT NULL DEFAULT 0,
		ids        TEXT NOT NULL DEFAULT '',
		source     TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	`,
	// Why the box's recordings that are in no library entry are not (a JSON
	// object of counts by reason), for the hint on the library screen.
	`ALTER TABLE library_box_state ADD COLUMN reasons TEXT NOT NULL DEFAULT ''`,
	// One-time steps of the library that must not run twice (D2: the library
	// favourites moved into the watchlist).
	`CREATE TABLE library_once (name TEXT PRIMARY KEY, done_at INTEGER NOT NULL)`,
	// The recordings of each box entry (U1/D1): what a box page lists and the
	// episode boxes of a joined series show. Derived, rebuilt by every read.
	`CREATE TABLE library_box_rec (
		box_id     TEXT NOT NULL,
		ref        TEXT NOT NULL,
		path       TEXT NOT NULL,
		title      TEXT NOT NULL DEFAULT '',
		text       TEXT NOT NULL DEFAULT '',
		time       INTEGER NOT NULL DEFAULT 0,
		size       INTEGER NOT NULL DEFAULT 0,
		duration_s INTEGER NOT NULL DEFAULT 0,
		season     INTEGER NOT NULL DEFAULT 0,
		episode    INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (box_id, ref, path)
	);
	CREATE INDEX library_box_rec_ref ON library_box_rec (box_id, ref)`,
	// The recordings no entry took, with the reason (U2): the list behind
	// "61 recordings could not be assigned". Derived, rebuilt by every read.
	`CREATE TABLE library_box_left (
		box_id TEXT NOT NULL,
		path   TEXT NOT NULL,
		folder TEXT NOT NULL DEFAULT '',
		title  TEXT NOT NULL DEFAULT '',
		time   INTEGER NOT NULL DEFAULT 0,
		reason TEXT NOT NULL,
		PRIMARY KEY (box_id, path)
	)`,
	// What the person marked as seen among a box's recordings (D1/U1): the
	// household's own note, kept by DreamHub; nothing on the box changes.
	`CREATE TABLE library_box_seen (
		box_id TEXT NOT NULL,
		path   TEXT NOT NULL,
		at     INTEGER NOT NULL,
		PRIMARY KEY (box_id, path)
	)`,
	// Where the box's own player stopped in each recording and how long it is
	// (seconds): from the box's cut list, so what was watched on the TV counts.
	`ALTER TABLE library_box_rec ADD COLUMN resume_s INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE library_box_rec ADD COLUMN length_s INTEGER NOT NULL DEFAULT 0`,
	// The person's mark overrides what the box says: 1 seen, 0 not seen.
	`ALTER TABLE library_box_seen ADD COLUMN seen INTEGER NOT NULL DEFAULT 1`,
	// Who asked for a title through DreamHub (UX4, X-D6): one API key cannot
	// say whose a request in the manager is, so DreamHub notes its own.
	`CREATE TABLE library_request_log (
		kind    TEXT NOT NULL,
		tmdb    INTEGER NOT NULL,
		user_id INTEGER NOT NULL DEFAULT 0,
		at      INTEGER NOT NULL,
		PRIMARY KEY (kind, tmdb)
	)`,
	// What the TV's inbox has shown a profile (N3): per profile, apart from the
	// web's bell, so a note seen on the sofa stays unread on the phone.
	`CREATE TABLE tv_inbox_seen (
		user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		notification_id INTEGER NOT NULL,
		PRIMARY KEY (user_id, notification_id)
	)`,
	// The list of all bouquets (references, names, headings) as it was before a
	// change, kept by DreamHub itself so a restore works after the box
	// restarted and took its backups in /tmp (channel list R4).
	`ALTER TABLE channel_backups ADD COLUMN snapshot TEXT NOT NULL DEFAULT ''`,
	// Titles the person took out of the TV's Continue watching row (RC100 step
	// 5): DreamHub's own note, nothing changes on a server. A title watched
	// again after `at` comes back by itself.
	`CREATE TABLE library_continue_hidden (
		instance TEXT NOT NULL,
		ref      TEXT NOT NULL,
		at       INTEGER NOT NULL,
		PRIMARY KEY (instance, ref)
	)`,
	// The TV's first-start wizard (docs/PLAN_TV_HOME_SHORTCUTS.md, M1): an installation that already has users,
	// settings or a change log counts as onboarded and never sees it after the update; a database that is made
	// right now has none of these, so the setting stays at its default (false).
	`INSERT OR IGNORE INTO settings (user_id, key, value, updated_at)
	 SELECT 0, 'tv.onboarded', 'true', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
	 WHERE EXISTS (SELECT 1 FROM users) OR EXISTS (SELECT 1 FROM settings) OR EXISTS (SELECT 1 FROM change_log)`,
}

// importNetcastMarksSQL copies what the Netcast page keeps (netcast_marks)
// into the IPTV model: favourites land in "No folder", played channels in the
// history. netcast_marks stays as it is (an older DreamHub still uses it) and
// the page keeps writing to it until the IPTV screens replace it, so this is
// idempotent and is run again (Store.ImportNetcastMarks) when they do. A mark
// has the channel's name only, so its identity is "name:<name>"; the screen
// replaces it by the real one the first time it sees the channel.
const importNetcastMarksSQL = `
	INSERT INTO iptv_favourites (user_id, box_id, provider, channel, name, folder_id, position, added_at)
		SELECT m.user_id, m.box_id, 'netcast:' || m.source_id, 'name:' || m.channel, m.channel, 0,
			COALESCE((SELECT MAX(f.position) FROM iptv_favourites f WHERE f.user_id = m.user_id AND f.box_id = m.box_id AND f.folder_id = 0), 0)
				+ ROW_NUMBER() OVER (PARTITION BY m.user_id, m.box_id ORDER BY m.rowid),
			m.played_at
		FROM netcast_marks m WHERE m.favourite = 1
		ON CONFLICT (user_id, box_id, provider, channel) DO NOTHING;
	INSERT INTO iptv_history (user_id, box_id, provider, channel, name, variant, played_at)
		SELECT user_id, box_id, 'netcast:' || source_id, 'name:' || channel, channel, variant, played_at
		FROM netcast_marks WHERE played_at != ''
		ON CONFLICT (user_id, box_id, provider, channel) DO UPDATE SET variant = excluded.variant, played_at = excluded.played_at
			WHERE excluded.played_at > iptv_history.played_at;
`

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("store: reading schema version: %w", err)
	}
	if version > len(migrations) {
		// Written by a newer DreamHub (a downgrade, or a backup restored from
		// a newer box). Running on would fail in obscure ways and could
		// damage the data: stop with a clear message instead.
		return fmt.Errorf("store: the database was written by a newer DreamHub (schema %d, this version knows %d); install that version or newer, or restore an older backup", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
	}
	return nil
}

// backupBeforeMigration copies the database next to itself when an
// existing one is about to be migrated ("dreamhub.db.pre-migration-<from>"):
// the multi-box migration re-keys several tables, and a user must be able
// to go back to the version they came from. A fresh database has nothing
// worth saving; the previous backup of the same step is replaced.
func (s *Store) backupBeforeMigration(ctx context.Context, path string) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("store: reading schema version: %w", err)
	}
	if version == 0 || version >= len(migrations) {
		return nil
	}
	// Fold the WAL into the main file so the copy is complete.
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("store: checkpointing before migration: %w", err)
	}
	in, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("store: backing up before migration: %w", err)
	}
	defer in.Close()
	out, err := os.OpenFile(fmt.Sprintf("%s.pre-migration-%d", path, version), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("store: backing up before migration: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("store: backing up before migration: %w", err)
	}
	return out.Close()
}

// SchemaVersion reports the applied migration count.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}
