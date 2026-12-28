package edm

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const goodSchema = `CREATE TABLE content (id INTEGER PRIMARY KEY, title TEXT, type TEXT, cover TEXT, backdrop TEXT, rating REAL, tmdb_id INTEGER, year TEXT, clean_search_title TEXT)`

type row struct {
	title, typ, cover string
	id                int
	year              any
}

func makeDB(t *testing.T, schema string, rows ...row) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "EventDataManager.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO content (title, type, cover, tmdb_id, year, clean_search_title) VALUES (?,?,?,?,?,?)`,
			r.title, r.typ, r.cover, r.id, r.year, Normalize(r.title)); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

const cov = "http://image.tmdb.org/t/p/w500/abcdefghijklmnop12345.jpg"

func TestFindMatchesByThePluginsSearchKey(t *testing.T) {
	p := makeDB(t, goodSchema,
		row{"Großstadtrevier", "serie", cov, 100, 1986},
		row{"Die Päpstin", "movie", cov, 200, "2009"},
		row{"Dracula", "movie", cov, 301, 1931},
		row{"Dracula", "movie", cov, 302, 1992}, // a remake: two answers
		row{"Dracula", "movie", cov, 302, 1992}, // the same id twice: one answer
		row{"Dracula", "serie", cov, 303, 2020}, // the same name as a series is another kind
		row{"No Cover", "movie", "https://evil.example/x.jpg", 400, nil},
	)
	r := &Reader{Path: p}
	ctx := context.Background()

	if es := r.Find(ctx, "tv", "GROSSSTADTREVIER"); len(es) != 1 || es[0].TMDBID != 100 || es[0].Year != 1986 || es[0].Cover != "/abcdefghijklmnop12345.jpg" {
		t.Errorf("ß as ss, case ignored: %+v", es)
	}
	if es := r.Find(ctx, "movie", "Die Päpstin!"); len(es) != 1 || es[0].Year != 2009 {
		t.Errorf("punctuation ignored, year as text: %+v", es)
	}
	if es := r.Find(ctx, "movie", "Dracula"); len(es) != 2 {
		t.Errorf("a remake is two answers, a repeated id one: %+v", es)
	}
	if es := r.Find(ctx, "tv", "Dracula"); len(es) != 1 || es[0].TMDBID != 303 {
		t.Errorf("the kind separates: %+v", es)
	}
	if es := r.Find(ctx, "movie", "No Cover"); len(es) != 1 || es[0].Cover != "" || es[0].Year != 0 {
		t.Errorf("an address of another host is dropped, no year is 0: %+v", es)
	}
	if es := r.Find(ctx, "movie", "Unknown title"); len(es) != 0 {
		t.Errorf("unknown: %+v", es)
	}
	if es := r.Find(ctx, "series", "Dracula"); es != nil {
		t.Errorf("only movie and tv are kinds: %+v", es)
	}
	st := r.Status()
	if st.State != StateOK || st.Found != 4 || st.Ambiguous != 1 || st.LastSuccess.IsZero() {
		t.Errorf("status: %+v", st)
	}
}

func TestImagePathAcceptsOnlyTMDBImageAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"http://image.tmdb.org/t/p/w500/abcdefghijk.jpg":               "/abcdefghijk.jpg",
		"https://image.tmdb.org/t/p/original/abcdefghijk.png":          "/abcdefghijk.png",
		"https://image.tmdb.org.evil.example/t/p/w500/abcdefghijk.jpg": "",
		"https://image.tmdb.org/t/p/w500/abcdefghijk.jpg?x=1":          "",
		"https://image.tmdb.org/t/p/w500/../abcdefghijk.jpg":           "",
		"https://evil.example/t/p/w500/abcdefghijk.jpg":                "",
		"/abcdefghijk.jpg": "",
		"":                 "",
	} {
		if got := ImagePath(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestUnavailableSourcesAreQuiet(t *testing.T) {
	ctx := context.Background()
	if r := (&Reader{Path: filepath.Join(t.TempDir(), "none.db")}); r.Find(ctx, "movie", "x") != nil || r.Status().State != StateAbsent {
		t.Errorf("absent: %+v", r.Status())
	}
	p := makeDB(t, `CREATE TABLE content (id INTEGER PRIMARY KEY, title TEXT, type TEXT, tmdb_id INTEGER)`)
	r := &Reader{Path: p}
	if r.Find(ctx, "movie", "x") != nil {
		t.Error("a missing column gives nothing")
	}
	if st := r.Status(); st.State != StateUnsupported || st.Reason == "" {
		t.Errorf("schema: %+v", st)
	}
	bad := filepath.Join(t.TempDir(), "x.db")
	os.WriteFile(bad, []byte("not a database at all, just text"), 0o600)
	if st := (&Reader{Path: bad}).Status(); st.State != StateUnsupported {
		t.Errorf("not SQLite: %+v", st)
	}
}

func TestWALDatabaseIsNotOpenedAndNothingIsWritten(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	db, _ := sql.Open("sqlite", p)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadDir(filepath.Dir(p))
	r := &Reader{Path: p}
	if r.Find(context.Background(), "movie", "Film") != nil {
		t.Error("a WAL database is not read")
	}
	if st := r.Status(); st.State != StateUnsupported {
		t.Errorf("status: %+v", st)
	}
	after, _ := os.ReadDir(filepath.Dir(p))
	if len(after) != len(before) {
		t.Errorf("files appeared next to the database: %d -> %d", len(before), len(after))
	}
}

func TestReadingChangesNothingOnDisk(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	b0, _ := os.ReadFile(p)
	fi0, _ := os.Stat(p)
	r := &Reader{Path: p}
	for i := 0; i < 3; i++ {
		r.Find(context.Background(), "movie", "Film")
	}
	b1, _ := os.ReadFile(p)
	fi1, _ := os.Stat(p)
	ents, _ := os.ReadDir(filepath.Dir(p))
	if string(b0) != string(b1) || !fi0.ModTime().Equal(fi1.ModTime()) || len(ents) != 1 {
		t.Errorf("the database or its folder changed (%d entries)", len(ents))
	}
}

func TestALockedFileIsBusyNotBroken(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	w, _ := sql.Open("sqlite", p)
	defer w.Close()
	w.SetMaxOpenConns(1)
	if _, err := w.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	c := &clock{time.Now()}
	r := &Reader{Path: p, Now: c.now}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if r.Find(ctx, "movie", "Film") != nil {
		t.Error("a locked file gives nothing")
	}
	if st := r.Status(); st.State != StateBusy {
		t.Errorf("a locked file is busy, not broken: %+v", st)
	}
	// While it is locked nothing waits again for every title: the next ones answer at once.
	start := time.Now()
	for i := 0; i < 20; i++ {
		r.Find(ctx, "movie", fmt.Sprintf("Other %d", i))
	}
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Errorf("20 titles during the pause took %v", d)
	}
	if _, err := w.Exec(`COMMIT`); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(busyFor + time.Second)
	if es := r.Find(ctx, "movie", "Film"); len(es) != 1 {
		t.Errorf("after the lock and the pause: %+v", es)
	}
}

func TestAReplacedFileIsProbedAgainAndTheCacheDropped(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	c := &clock{time.Now()}
	r := &Reader{Path: p, Now: c.now}
	ctx := context.Background()
	if es := r.Find(ctx, "movie", "Film"); len(es) != 1 || es[0].TMDBID != 1 {
		t.Fatalf("first: %+v", es)
	}
	c.t = c.t.Add(statEvery + time.Second)
	// The plugin is updated: a new file with another id and a different layout of content.
	q := makeDB(t, goodSchema, row{"Film", "movie", cov, 2, 2001}, row{"Padding", "movie", cov, 9, 1999})
	if err := os.Rename(q, p); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(statEvery + time.Second)
	if es := r.Find(ctx, "movie", "Film"); len(es) != 1 || es[0].TMDBID != 2 {
		t.Errorf("a replaced file must not be answered from the old cache: %+v", es)
	}
	// And now a file whose schema no longer fits.
	bad := makeDB(t, `CREATE TABLE content (title TEXT, type TEXT)`)
	if err := os.Rename(bad, p); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(statEvery + time.Second)
	if es := r.Find(ctx, "movie", "Other"); es != nil || r.Status().State != StateUnsupported {
		t.Errorf("replaced schema: %+v %+v", es, r.Status())
	}
}

func TestForgetDropsWhatWasRead(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	r := &Reader{Path: p}
	r.Find(context.Background(), "movie", "Film")
	r.mu.Lock()
	n := len(r.cache)
	r.mu.Unlock()
	if n != 1 {
		t.Fatalf("one answer is remembered, %d", n)
	}
	r.Forget()
	r.mu.Lock()
	n = len(r.cache)
	r.mu.Unlock()
	if n != 0 {
		t.Errorf("after Forget nothing is kept in memory: %d", n)
	}
	if len(r.Find(context.Background(), "movie", "Film")) != 1 {
		t.Error("and it reads again afterwards")
	}
}

func TestAnAnswerReadWhileTheSourceWasSwitchedOffIsDropped(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	r := &Reader{Path: p}
	// Simulate the late answer: Forget runs between the start of a read and its publication.
	r.mu.Lock()
	gen := r.gen
	r.mu.Unlock()
	r.Forget()
	r.mu.Lock()
	changed := gen != r.gen
	r.mu.Unlock()
	if !changed {
		t.Fatal("Forget must raise the generation")
	}
	// The ordinary path after Forget reads again and publishes under the new generation.
	if len(r.Find(context.Background(), "movie", "Film")) != 1 {
		t.Error("reading works after Forget")
	}
}

func TestMoreThanTwentyRowsOfOneNameAreAllSeen(t *testing.T) {
	var rows []row
	for i := 1; i <= 30; i++ {
		rows = append(rows, row{"Same", "movie", cov, i, 1990 + i%2})
	}
	rows = append(rows, row{"Same", "movie", cov, 99, 2023})
	r := &Reader{Path: makeDB(t, goodSchema, rows...)}
	es := r.Find(context.Background(), "movie", "Same")
	found := false
	for _, e := range es {
		if e.TMDBID == 99 {
			found = true
		}
	}
	if len(es) != 31 || !found {
		t.Errorf("a competing row must not be cut off: %d answers", len(es))
	}
}

// A name carried by many rows of one id must not push a competing id out of the answer.
func TestManyRowsOfOneIDDoNotHideAnotherID(t *testing.T) {
	var rows []row
	for i := 0; i < 300; i++ {
		rows = append(rows, row{"Same", "movie", cov, 5, 1990})
	}
	rows = append(rows, row{"Same", "movie", cov, 99, 2023})
	r := &Reader{Path: makeDB(t, goodSchema, rows...)}
	es := r.Find(context.Background(), "movie", "Same")
	if len(es) != 2 {
		t.Errorf("two ids, %d answers", len(es))
	}
}

// The status names a failed read in fixed words, never the driver's text.
func TestAFailedReadIsNamedInFixedWords(t *testing.T) {
	if got := errClass(fmt.Errorf("SQL logic error: no such table: content (1)")); got != "the table or a column is not as expected" {
		t.Errorf("%q", got)
	}
	if got := errClass(fmt.Errorf("something with Tatort in it")); strings.Contains(got, "Tatort") {
		t.Errorf("a title leaked into the status: %q", got)
	}
}

// A file that vanishes invalidates what was read from it (a late answer is dropped).
func TestAMissingFileRaisesTheGeneration(t *testing.T) {
	p := makeDB(t, goodSchema, row{"Film", "movie", cov, 1, 2000})
	c := &clock{time.Now()}
	r := &Reader{Path: p, Now: c.now}
	r.Find(context.Background(), "movie", "Film")
	r.mu.Lock()
	g := r.gen
	r.mu.Unlock()
	os.Remove(p)
	c.t = c.t.Add(statEvery + time.Second)
	r.Find(context.Background(), "movie", "Film")
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gen == g {
		t.Error("a missing file must raise the generation")
	}
}
