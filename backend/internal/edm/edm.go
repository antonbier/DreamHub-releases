// Package edm reads what the optional EventDataManager plugin already knows
// about titles: its table "content" names, for a title, the kind (movie or
// series), the TMDB id, the year and the address of a TMDB picture. DreamHub
// uses it so that a recording of a known title gets its picture without a TMDB
// key and without asking TMDB for the title again.
//
// The plugin is "open source but NOT free software" (ARCHITECTURE.md, licences);
// its licence regulates code, execution and distribution and says nothing about
// the data on the user's own box. The safeguards that follow (docs/PLAN_METADATA_SOURCES.md):
//   - read only: the file is opened read-only and never written, indexed or
//     copied; a file in WAL mode is not opened at all (reading it would write
//     a -shm file next to the plugin's database);
//   - the schema is probed before the first query and again after the file was
//     replaced; a missing column, a lock or an unknown layout means "not
//     available", never an error for the person;
//   - what is read is kept in a small memory cache only, never in a table of
//     DreamHub, a cover export, a backup, a feed or an extension API;
//   - an address from the plugin is accepted only as a TMDB image path
//     ("/abc.jpg") and rebuilt against the fixed image host by the caller.
package edm

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

// DefaultPath is where the plugin keeps its database on a Dreambox.
const DefaultPath = "/etc/enigma2/EventDataManager.db"

// Entry is one title as the plugin knows it. Cover and Backdrop are TMDB image
// paths ("/abc.jpg"), "" when the plugin has none or its address is not one.
type Entry struct {
	TMDBID   int64
	Kind     string // "movie" or "tv"
	Title    string
	Year     int // 0 = unknown
	Rating   float64
	Cover    string
	Backdrop string
}

// State says whether the source can be used right now.
type State string

const (
	StateOK          State = "ok"
	StateAbsent      State = "absent"      // no plugin database here
	StateUnsupported State = "unsupported" // another layout, or WAL mode
	StateBusy        State = "busy"        // locked by the plugin, tried again later
)

// Status is what the hub status shows: counts only, never titles.
type Status struct {
	State       State
	Reason      string
	Checked     int64 // titles asked for
	Found       int64 // asked and exactly one title answered
	Ambiguous   int64 // asked and more than one title answered
	LastSuccess time.Time
	// FileModified is when the plugin's file was last written: the age of the file, not of a title's data.
	FileModified time.Time
	// LastError is the last reason a read failed (not a lock), "" when none; no title is in it.
	LastError string
}

// Reader looks titles up. The zero value reads DefaultPath.
type Reader struct {
	Path string
	Now  func() time.Time

	checked, found, ambiguous atomic.Int64

	mu       sync.Mutex
	lastErr  string
	gen      int       // raised when what was read must not be published any more (Forget, a replaced file)
	statAt   time.Time // when the file was last looked at
	busyTill time.Time // a locked file is left alone until then
	probed   probeKey  // the file the probe below belongs to
	probe    probeResult
	cache    map[string]cached
	lastGood time.Time
}

type probeKey struct {
	size  int64
	mtime int64
	ino   uint64
}

type probeResult struct {
	state  State
	reason string
}

type cached struct {
	at      time.Time
	entries []Entry
}

const (
	cacheTTL = 10 * time.Minute
	cacheMax = 512
	// statEvery is how often the file itself is looked at (a page of rows asks for dozens of titles
	// within a moment); busyFor is how long a locked file is left alone.
	statEvery = 2 * time.Second
	busyFor   = 30 * time.Second
)

func (r *Reader) path() string {
	if r.Path != "" {
		return r.Path
	}
	return DefaultPath
}

func (r *Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Normalize is the plugin's own search key for a title: lower case, "ß" as
// "ss", everything but letters and digits removed (umlauts stay).
func Normalize(title string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(strings.ReplaceAll(title, "ß", "ss")) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Find returns every title of kind ("movie" or "tv") that has this name, one
// per TMDB id. An empty answer and an unavailable source look the same to the
// caller on purpose; Status says which it is.
func (r *Reader) Find(ctx context.Context, kind, title string) []Entry {
	norm := Normalize(title)
	if norm == "" || (kind != "movie" && kind != "tv") {
		return nil
	}
	key := kind + "|" + norm
	// First the file (a replaced one empties the cache), then what is remembered.
	if !r.usable() {
		return nil
	}
	r.mu.Lock()
	if c, ok := r.cache[key]; ok && r.now().Sub(c.at) < cacheTTL {
		r.mu.Unlock()
		return c.entries
	}
	gen := r.gen
	r.mu.Unlock()

	es, err := r.query(ctx, kind, norm)
	if err != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if gen != r.gen {
			return nil // late: the source was switched off or the file replaced meanwhile
		}
		r.probed = probeKey{} // look at the file again next time
		if !isBusy(err) {
			r.lastErr = errClass(err)
		}
		if isBusy(err) {
			r.probe = probeResult{StateBusy, "the plugin's database is locked"}
			r.busyTill = r.now().Add(busyFor)
		}
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen {
		return nil // the source was switched off or the file replaced while this was read: late answers are dropped
	}
	r.checked.Add(1)
	switch {
	case len(es) == 1:
		r.found.Add(1)
	case len(es) > 1:
		r.ambiguous.Add(1)
	}
	if r.cache == nil || len(r.cache) >= cacheMax {
		r.cache = map[string]cached{}
	}
	r.cache[key] = cached{at: r.now(), entries: es}
	r.lastGood = r.now()
	return es
}

// Status reports the state of the source and its counts.
func (r *Reader) Status() Status {
	r.usable()
	r.mu.Lock()
	defer r.mu.Unlock()
	var mod time.Time
	if fi, err := os.Stat(r.path()); err == nil {
		mod = fi.ModTime()
	}
	return Status{State: r.probe.state, Reason: r.probe.reason, Checked: r.checked.Load(), Found: r.found.Load(), Ambiguous: r.ambiguous.Load(), LastSuccess: r.lastGood, FileModified: mod, LastError: r.lastErr}
}

// Forget drops everything read so far (the person switched the source off).
func (r *Reader) Forget() {
	r.mu.Lock()
	r.cache = nil
	r.probed = probeKey{}
	r.gen++
	r.mu.Unlock()
}

// usable probes the file when it is new or has changed.
func (r *Reader) usable() bool {
	r.mu.Lock()
	now := r.now()
	if now.Before(r.busyTill) {
		r.mu.Unlock()
		return false // a locked file is not asked again for every row
	}
	if r.probed != (probeKey{}) && now.Sub(r.statAt) < statEvery {
		ok := r.probe.state == StateOK
		r.mu.Unlock()
		return ok
	}
	r.statAt = now
	r.mu.Unlock()
	fi, err := os.Stat(r.path())
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil || !fi.Mode().IsRegular() {
		r.probe, r.probed, r.cache = probeResult{StateAbsent, ""}, probeKey{}, nil
		r.gen++ // what was read before is gone with the file
		return false
	}
	k := probeKey{fi.Size(), fi.ModTime().UnixNano(), inode(fi)}
	if k == r.probed {
		return r.probe.state == StateOK
	}
	res := probeFile(r.path())
	if r.probed != k {
		r.cache = nil // a replaced file: what was read before may be wrong
		r.gen++
	}
	r.probe, r.probed = res, k
	if res.state == StateBusy {
		r.probed = probeKey{} // not a verdict about the file: ask again, but not for every row
		r.busyTill = now.Add(busyFor)
	}
	return res.state == StateOK
}

var wanted = []string{"title", "type", "cover", "tmdb_id", "year", "clean_search_title"}

func probeFile(path string) probeResult {
	if wal, err := isWAL(path); err != nil {
		return probeResult{StateUnsupported, "the file cannot be read"}
	} else if wal {
		return probeResult{StateUnsupported, "the database is in WAL mode"}
	}
	db, err := open(path)
	if err != nil {
		return probeResult{StateUnsupported, "the file cannot be opened"}
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(content)`)
	if err != nil {
		if isBusy(err) {
			return probeResult{StateBusy, "the plugin's database is locked"}
		}
		return probeResult{StateUnsupported, "no table content"}
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk) == nil {
			have[strings.ToLower(name)] = true
		}
	}
	if rows.Err() != nil {
		return probeResult{StateBusy, "the plugin's database is locked"}
	}
	for _, c := range wanted {
		if !have[c] {
			return probeResult{StateUnsupported, "the table content has no column " + c}
		}
	}
	return probeResult{StateOK, ""}
}

// isWAL reads the file header (bytes 18 and 19 are 2 in WAL mode) without
// opening the database.
func isWAL(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := make([]byte, 20)
	if _, err := f.ReadAt(h, 0); err != nil {
		return false, err
	}
	if string(h[:15]) != "SQLite format 3" {
		return false, errors.New("not an SQLite file")
	}
	return h[18] == 2 || h[19] == 2, nil
}

func open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(1500)&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// errClass names a read failure in a few fixed words: the status shows it, and a driver's own text could carry
// what was asked.
func errClass(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no such table") || strings.Contains(s, "no such column"):
		return "the table or a column is not as expected"
	case strings.Contains(s, "unable to open") || strings.Contains(s, "no such file"):
		return "the file cannot be opened"
	case strings.Contains(s, "malformed") || strings.Contains(s, "not a database"):
		return "the file is damaged"
	}
	return "a read failed"
}

func isBusy(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "locked") || strings.Contains(s, "busy")
}

// query reads the rows whose search key is norm. The year column may be NULL
// or text; a cover that is not a TMDB image address is dropped.
func (r *Reader) query(ctx context.Context, kind, norm string) ([]Entry, error) {
	db, err := open(r.path())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	typ := "movie"
	if kind == "tv" {
		typ = "serie"
	}
	rows, err := db.QueryContext(ctx, `SELECT title, cover, tmdb_id, year FROM content WHERE clean_search_title = ? AND type = ? GROUP BY tmdb_id LIMIT 200`, norm, typ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	var out []Entry
	for rows.Next() {
		var title, cover sql.NullString
		var id, year sql.NullString
		if err := rows.Scan(&title, &cover, &id, &year); err != nil {
			return nil, err
		}
		tid, _ := strconv.ParseInt(strings.TrimSpace(id.String), 10, 64)
		if tid <= 0 || seen[tid] {
			continue
		}
		seen[tid] = true
		e := Entry{TMDBID: tid, Kind: kind, Title: title.String, Cover: ImagePath(cover.String)}
		if y, err := strconv.Atoi(strings.TrimSpace(year.String)); err == nil && y >= 1870 && y <= 2200 {
			e.Year = y
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// imageAddress is a picture address of TMDB's image server, as the plugin
// stores it ("http://image.tmdb.org/t/p/w500/abc.jpg"); only the path is kept.
var imageAddress = regexp.MustCompile(`^https?://image\.tmdb\.org/t/p/(?:w\d{2,4}|original)(/[A-Za-z0-9_-]{5,64}\.(?:jpg|png))$`)

// ImagePath returns the TMDB image path of an address, or "" for anything
// else (another host, a query string, a redirect-looking address).
func ImagePath(address string) string {
	m := imageAddress.FindStringSubmatch(strings.TrimSpace(address))
	if m == nil {
		return ""
	}
	return m[1]
}
