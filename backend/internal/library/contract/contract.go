// Package contract is the one test suite every library.Driver must pass
// (docs/LIBRARY_MODEL.md, "The contract test"). A driver's test file builds a
// Fixture over its mock server and calls Run (the behaviour) and RunPaging
// (the paged read at size); the HTTP details of each server stay in the
// client's own tests.
package contract

import (
	"context"
	"errors"
	"io"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/bigdata"
)

// Fixture describes a mock server the suite can use. Refs name items that
// exist on it.
type Fixture struct {
	Driver library.Driver
	Conn   library.Conn // opens the server
	// WrongKey reaches the server but is refused; Dead reaches nothing.
	WrongKey, Dead library.Conn
	// BadAnswer and Oversize (optional) reach something that answers, but
	// not as this server kind does: a web page, and an answer over 64 MB.
	BadAnswer, Oversize *library.Conn

	Sections    int    // the films and series sections the server has (others must be dropped)
	FilmSection string // a section of films
	Films       int    // how many films it has
	ShowSection string // a section of series
	PageSize    int    // small enough to need several pages for FilmSection

	Film    string // a film with versions, ids and a file; not watched
	Show    string // a series with seasons and episodes, not fully watched
	Season  string // one season of Show
	Episode string // one episode of Season
	// Continue is true when the server's "continue watching" is not empty.
	Continue bool
	// IDs is true when the items carry ids (Caps.Guids).
	IDs bool
}

// Run runs every behaviour check against f.
func Run(t *testing.T, f Fixture) {
	t.Helper()
	ctx := context.Background()
	d, c := f.Driver, f.Conn

	t.Run("identify is stable", func(t *testing.T) {
		a, err := d.Identify(ctx, c)
		if err != nil || a.ServerID == "" || a.Dialect == "" {
			t.Fatalf("Identify: %+v, %v", a, err)
		}
		b, _ := d.Identify(ctx, c)
		if a.ServerID != b.ServerID {
			t.Fatalf("id changed: %q then %q", a.ServerID, b.ServerID)
		}
		if library.InstanceID(d.Kind(), a.ServerID) == "" {
			t.Fatalf("no instance id for %q", a.ServerID)
		}
		if a.Dialect != d.Caps().Dialect && d.Caps().Dialect != "" && a.Dialect != "jellyfin" && a.Dialect != "emby" {
			t.Fatalf("dialect %q vs caps %q", a.Dialect, d.Caps().Dialect)
		}
	})

	t.Run("sections drop other types", func(t *testing.T) {
		secs, err := d.Sections(ctx, c)
		if err != nil {
			t.Fatalf("Sections: %v", err)
		}
		// films and series are indexed; music libraries are listed too (chosen in the settings, read live)
		indexed := 0
		for _, s := range secs {
			if s.Kind == "movie" || s.Kind == "show" {
				indexed++
			}
		}
		if indexed != f.Sections {
			t.Fatalf("Sections: %+v (want %d films and series)", secs, f.Sections)
		}
		var film, show bool
		for _, s := range secs {
			if s.Kind != "movie" && s.Kind != "show" && s.Kind != "music" {
				t.Fatalf("kind %q", s.Kind)
			}
			film = film || s.ID == f.FilmSection
			show = show || s.ID == f.ShowSection
		}
		if !film || !show {
			t.Fatalf("film or series section missing: %+v", secs)
		}
	})

	t.Run("page covers a section once", func(t *testing.T) {
		seen := map[string]bool{}
		cursor, pages := "", 0
		for {
			items, next, total, err := d.Page(ctx, c, f.FilmSection, cursor, f.PageSize)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) > f.PageSize {
				t.Fatalf("page of %d items, size %d", len(items), f.PageSize)
			}
			if total != 0 && total != f.Films {
				t.Fatalf("total %d, want %d", total, f.Films)
			}
			for _, it := range items {
				if it.Ref == "" || it.Title == "" || it.Type != "movie" {
					t.Fatalf("incomplete item %+v", it)
				}
				if seen[it.Ref] {
					t.Fatalf("%s twice", it.Ref)
				}
				seen[it.Ref] = true
			}
			if pages++; pages > f.Films+2 {
				t.Fatal("paging does not end")
			}
			if next == "" {
				break
			}
			if len(items) == 0 {
				t.Fatal("an empty page with a next cursor")
			}
			cursor = next
		}
		if len(seen) != f.Films || pages < 2 {
			t.Fatalf("saw %d of %d films in %d pages", len(seen), f.Films, pages)
		}
	})

	t.Run("item has versions and ids", func(t *testing.T) {
		it, err := d.Item(ctx, c, f.Film)
		if err != nil || it.Ref != f.Film {
			t.Fatalf("Item: %+v, %v", it, err)
		}
		if len(it.Versions) == 0 || len(it.Versions[0].Parts) == 0 || it.Versions[0].Parts[0].Ref == "" || it.Versions[0].ID == "" {
			t.Fatalf("no playable version: %+v", it.Versions)
		}
		if f.IDs {
			if !d.Caps().Guids || len(it.IDs) == 0 {
				t.Fatalf("no ids: %+v caps %+v", it.IDs, d.Caps())
			}
			for _, id := range it.IDs {
				if ns, v, ok := strings.Cut(id, ":"); !ok || ns == "" || v == "" || strings.Contains(id, "://") {
					t.Fatalf("id %q is not namespace:id", id)
				}
			}
		}
		if _, err := d.Item(ctx, c, "no-such-ref"); !errors.Is(err, library.ErrNotFound) {
			t.Fatalf("a missing item gave %v", err)
		}
	})

	t.Run("children of a series and a season", func(t *testing.T) {
		seasons, err := d.Children(ctx, c, f.Show)
		if err != nil || len(seasons) == 0 {
			t.Fatalf("seasons: %v, %v", seasons, err)
		}
		for _, s := range seasons {
			if s.Type != "season" || s.ShowRef != f.Show {
				t.Fatalf("season %+v", s)
			}
		}
		eps, err := d.Children(ctx, c, f.Season)
		if err != nil || len(eps) == 0 {
			t.Fatalf("episodes: %v, %v", eps, err)
		}
		for _, e := range eps {
			if e.Type != "episode" || e.Index == 0 {
				t.Fatalf("episode %+v", e)
			}
		}
	})

	t.Run("continue", func(t *testing.T) {
		items, err := d.Continue(ctx, c)
		if err != nil || (f.Continue && len(items) == 0) {
			t.Fatalf("Continue: %v, %v", items, err)
		}
	})

	t.Run("watched round trip, a series too", func(t *testing.T) {
		for _, ref := range []string{f.Film, f.Show} {
			if err := d.SetWatched(ctx, c, ref, true); err != nil {
				t.Fatal(err)
			}
			it, _ := d.Item(ctx, c, ref)
			if !it.Watched() {
				t.Fatalf("%s not watched after marking it: %+v", ref, it)
			}
			if err := d.SetWatched(ctx, c, ref, false); err != nil {
				t.Fatal(err)
			}
			if it, _ = d.Item(ctx, c, ref); it.Watched() {
				t.Fatalf("%s still watched after undo: %+v", ref, it)
			}
		}
	})

	t.Run("scan", func(t *testing.T) {
		if err := d.Scan(ctx, c, ""); err != nil {
			t.Fatalf("Scan all: %v", err)
		}
		if err := d.Scan(ctx, c, f.FilmSection); err != nil {
			t.Fatalf("Scan section: %v", err)
		}
	})

	t.Run("open a file", func(t *testing.T) {
		it, err := d.Item(ctx, c, f.Film)
		if err != nil {
			t.Fatal(err)
		}
		v := it.Versions[0]
		resp, err := d.Open(ctx, c, library.VersionRef{ItemRef: it.Ref, VersionID: v.ID, PartRef: v.Parts[0].Ref}, "bytes=0-")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10)); resp.StatusCode/100 != 2 || len(b) == 0 {
			t.Fatalf("Open: %d, %d bytes", resp.StatusCode, len(b))
		}
		if _, err := d.Open(ctx, c, library.VersionRef{ItemRef: it.Ref, PartRef: "/etc/passwd"}, ""); err == nil {
			t.Fatal("Open took a path that is no file of the server")
		}
	})

	t.Run("report", func(t *testing.T) {
		for _, state := range []string{"start", "progress", "paused", "stopped"} {
			ev := library.PlayEvent{ItemRef: f.Film, State: state, SessionID: "s1", PositionMs: 60_000, DurationMs: 3_600_000}
			if err := d.Report(ctx, c, ev); err != nil {
				t.Fatalf("Report %s: %v", state, err)
			}
		}
		if err := d.Report(ctx, c, library.PlayEvent{ItemRef: f.Film, State: "dancing"}); err == nil {
			t.Fatal("an unknown state was accepted")
		}
	})

	t.Run("images", func(t *testing.T) {
		it, err := d.Item(ctx, c, f.Film)
		if err != nil || it.Poster == nil {
			t.Fatalf("no poster: %+v, %v", it, err)
		}
		if !d.ValidImageRef(*it.Poster) {
			t.Fatalf("the driver's own ref %+v is not valid", *it.Poster)
		}
		b, ct, err := d.Image(ctx, c, *it.Poster, 200, 300)
		if err != nil || len(b) == 0 || !strings.HasPrefix(ct, "image/") {
			t.Fatalf("Image: %d bytes, %q, %v", len(b), ct, err)
		}
		for _, bad := range []library.ImageRef{
			{Kind: "poster", Ref: ""}, {Kind: "poster", Ref: "/etc/passwd"}, {Kind: "poster", Ref: "http://elsewhere/x.jpg"},
			{Kind: "poster", Ref: it.Poster.Ref + "/../../../x"}, {Kind: "other", Ref: it.Poster.Ref},
		} {
			if d.ValidImageRef(bad) {
				t.Fatalf("ref %+v accepted", bad)
			}
			if _, _, err := d.Image(ctx, c, bad, 10, 10); err == nil {
				t.Fatalf("Image fetched %+v", bad)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		if _, err := d.Sections(ctx, f.WrongKey); !errors.Is(err, library.ErrUnauthorized) || !library.Offline(err) {
			t.Fatalf("a wrong key gave %v", err)
		}
		if _, err := d.Sections(ctx, f.Dead); !errors.Is(err, library.ErrUnreachable) || !library.Offline(err) {
			t.Fatalf("a dead address gave %v", err)
		}
		if _, err := d.Identify(ctx, f.Dead); !errors.Is(err, library.ErrUnreachable) {
			t.Fatalf("Identify on a dead address gave %v", err)
		}
		for name, bad := range map[string]*library.Conn{"web page": f.BadAnswer, "oversize": f.Oversize} {
			if bad == nil {
				continue
			}
			_, err := d.Sections(ctx, *bad)
			if !errors.Is(err, library.ErrBadAnswer) || library.Offline(err) {
				t.Fatalf("%s: got %v, want a bad answer that is not offline", name, err)
			}
		}
	})
}

// RunPaging reads a section of n films page by page and checks what a big
// library needs: every item exactly once, never more than one page per call,
// and a heap that does not grow with the library (the same walk over small
// and large counts peaks within 20 %). newFixture builds the fixture for a
// server with that many films; film section id in FilmSection.
func RunPaging(t *testing.T, newFixture func(films int) Fixture, small, large int) {
	t.Helper()
	ctx := context.Background()
	walk := func(f Fixture, keep map[string]struct{}) (count int) {
		cursor := ""
		for {
			items, next, total, err := f.Driver.Page(ctx, f.Conn, f.FilmSection, cursor, 500)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) > 500 {
				t.Fatalf("a page of %d", len(items))
			}
			if total != 0 && total != f.Films {
				t.Fatalf("total %d, want %d", total, f.Films)
			}
			for _, it := range items {
				count++
				if keep != nil {
					if _, dup := keep[it.Ref]; dup {
						t.Fatalf("%s twice", it.Ref)
					}
					keep[it.Ref] = struct{}{}
				}
			}
			if next == "" {
				return count
			}
			cursor = next
		}
	}
	fl := newFixture(large)
	if got := walk(fl, map[string]struct{}{}); got != large {
		t.Fatalf("walked %d of %d", got, large)
	}
	fs := newFixture(small)
	if got := walk(fs, nil); got != small {
		t.Fatalf("walked %d of %d", got, small)
	}
	// A tight collector pace, so the peak is the live data of the walk and not
	// the slack the runtime leaves before its first collection (a short walk
	// would otherwise end before one and a long one after several).
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	ps := bigdata.Peak(func() { walk(fs, nil) })
	pl := bigdata.Peak(func() { walk(fl, nil) })
	t.Logf("heap peak: %d films %d KB, %d films %d KB", small, ps>>10, large, pl>>10)
	if !bigdata.SameWithin(ps, pl, 0.2) {
		t.Fatalf("the heap grows with the library: %d films peak %d bytes, %d films %d bytes", small, ps, large, pl)
	}
}
