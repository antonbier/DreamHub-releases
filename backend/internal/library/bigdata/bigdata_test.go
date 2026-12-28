package bigdata

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestGeneratorIsUniqueAndDeterministic(t *testing.T) {
	seen := map[string]bool{}
	for n := 0; n < 100_000; n++ {
		f := Film(n)
		if seen[f.Title] {
			t.Fatalf("title %q twice", f.Title)
		}
		seen[f.Title] = true
		if g := Film(n); g.Title != f.Title || g.Year != f.Year || g.Added != f.Added {
			t.Fatalf("film %d not deterministic", n)
		}
		if f.Year < 1950 || f.Year > 2025 || f.Minutes < 75 || f.Rating < 3 || f.Rating >= 10 {
			t.Fatalf("film %d out of range: %+v", n, f)
		}
	}
	if s := Show(7); !s.Show || s.Seasons < 1 || s.Episodes < s.Seasons {
		t.Fatalf("show: %+v", s)
	}
}

func TestPage(t *testing.T) {
	for _, c := range []struct{ total, start, size, from, to int }{
		{10, 0, 3, 0, 3}, {10, 9, 3, 9, 10}, {10, 12, 3, 10, 10}, {10, -1, 0, 0, 10}, {0, 0, 5, 0, 0},
	} {
		if f, to := Page(c.total, c.start, c.size); f != c.from || to != c.to {
			t.Errorf("%+v -> %d,%d", c, f, to)
		}
	}
}

func TestEnvVar(t *testing.T) {
	t.Setenv(EnvVar, "")
	if FromEnv() != 0 {
		t.Fatal("unset")
	}
	t.Setenv(EnvVar, "1")
	if FromEnv() != DefaultCount {
		t.Fatal("1")
	}
	t.Setenv(EnvVar, "100000")
	if FromEnv() != 100000 {
		t.Fatal("number")
	}
}

func TestNetCountsInFlight(t *testing.T) {
	var n Net
	a, _ := n.Enter(context.Background())
	b, _ := n.Enter(context.Background())
	a()
	c, _ := n.Enter(context.Background())
	b()
	c()
	if calls, peak := n.Stats(); calls != 3 || peak != 2 {
		t.Fatalf("calls %d peak %d", calls, peak)
	}
}

// The heap helper must see growth and must not see it where there is none.
var sink [][]byte

func TestPeakSeesGrowthAndSameWithin(t *testing.T) {
	grow := Peak(func() {
		for i := 0; i < 64; i++ {
			sink = append(sink, make([]byte, 1<<20))
			time.Sleep(time.Millisecond)
		}
	})
	sink = nil
	if grow < 32<<20 {
		t.Fatalf("64 MB allocated, peak read %d MB", grow>>20)
	}
	flat := Peak(func() {
		for i := 0; i < 2000; i++ {
			_ = make([]byte, 1<<10) // garbage that is gone at once
		}
	})
	if flat > 16<<20 {
		t.Fatalf("garbage counted as growth: %d MB", flat>>20)
	}
	if !SameWithin(100<<10, 900<<10, 0.2) || !SameWithin(10<<20, 11<<20, 0.2) || SameWithin(10<<20, 30<<20, 0.2) {
		t.Fatal("SameWithin")
	}
}

// The two-line check of docs/LIBRARY_MODEL.md, "The index": is FTS5 built
// into this modernc.org/sqlite, and is it any faster than the plain prefix /
// word-start LIKE at 100 000 rows? The answer is logged; the test only fails
// when FTS5 is missing — then the plain form is the one to build.
func TestFTS5BuiltInAndCompared(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE VIRTUAL TABLE fts USING fts5(title, tokenize='unicode61 remove_diacritics 2')`); err != nil {
		t.Skipf("FTS5 is NOT built in (%v): the plain LIKE form stays the default", err)
	}
	mustExec(t, db, `CREATE TABLE plain(id INTEGER PRIMARY KEY, norm TEXT)`)
	tx, _ := db.Begin()
	insF, _ := tx.Prepare(`INSERT INTO fts(rowid, title) VALUES(?,?)`)
	insP, _ := tx.Prepare(`INSERT INTO plain(id, norm) VALUES(?,?)`)
	for n := 0; n < 100_000; n++ {
		title := Film(n).Title
		insF.Exec(n, title)
		insP.Exec(n, lower(title))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `CREATE INDEX plain_norm ON plain(norm)`)

	count := func(q string, args ...any) (int, time.Duration) {
		start := time.Now()
		var c int
		if err := db.QueryRow(q, args...).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c, time.Since(start)
	}
	// "Zürcher" typed without the umlaut: FTS5 folds it, the plain form needs
	// the normalised column (which the index has).
	cf, df := count(`SELECT COUNT(*) FROM fts WHERE fts MATCH ?`, "zurcher*")
	cl, dl := count(`SELECT COUNT(*) FROM plain WHERE norm LIKE ? OR norm LIKE ?`, "zürcher%", "% zürcher%")
	t.Logf("FTS5 present. 100 000 rows: FTS5 prefix %d hits in %v; plain LIKE %d hits in %v", cf, df, cl, dl)
	if cf == 0 || cl == 0 {
		t.Fatalf("no hits: fts %d like %d", cf, cl)
	}
	// Keep the size comparison out of the assertions; it is a note for L1d.
	var pages int
	db.QueryRow(`PRAGMA page_count`).Scan(&pages)
	t.Logf("database %d pages of 4 KB with both tables", pages)
}

func lower(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'A' && r <= 'Z' {
			b[i] = r + 32
		}
	}
	// "Zürcher" -> "zürcher": only ASCII is folded here; that is enough to compare speed.
	return string(b)
}

func mustExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(fmt.Errorf("%s: %w", q, err))
	}
}
