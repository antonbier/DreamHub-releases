package index

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func newIndex(t *testing.T) (*Index, *store.Store) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	x := New(s.DB())
	x.Pause = 0
	return x, s
}

// fake is a driver over a list of films; it can be told to fail. Only the
// calls a sweep makes are implemented.
type fake struct {
	library.Driver
	mu       sync.Mutex
	films    []library.Item
	sections []library.Section
	failFrom int32 // fail every call from this number on (1-based); 0 = never
	calls    atomic.Int32
	pageSize int
}

func (f *fake) Kind() string       { return "plex" }
func (f *fake) Caps() library.Caps { return library.Caps{Dialect: "plex"} }
func (f *fake) set(items []library.Item) {
	f.mu.Lock()
	f.films = items
	f.mu.Unlock()
}
func (f *fake) down() error {
	n := f.calls.Add(1)
	if f.failFrom > 0 && n >= f.failFrom {
		return fmt.Errorf("%w: down", library.ErrUnreachable)
	}
	return nil
}
func (f *fake) Sections(context.Context, library.Conn) ([]library.Section, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	if f.sections != nil {
		return f.sections, nil
	}
	return []library.Section{{ID: "1", Title: "Films", Kind: "movie"}}, nil
}
func (f *fake) Page(_ context.Context, _ library.Conn, section, cursor string, size int) ([]library.Item, string, int, error) {
	if err := f.down(); err != nil {
		return nil, "", 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if section != "1" {
		return nil, "", 0, nil
	}
	start, _ := strconv.Atoi(cursor)
	ps := size
	if f.pageSize > 0 && f.pageSize < size {
		ps = f.pageSize
	}
	end := min(start+ps, len(f.films))
	next := ""
	if end < len(f.films) {
		next = strconv.Itoa(end)
	}
	return slices.Clone(f.films[start:end]), next, len(f.films), nil
}
func (f *fake) Continue(context.Context, library.Conn) ([]library.Item, error) {
	return []library.Item{{Ref: "c1", Type: "movie", Title: "Cont"}}, nil
}

func films(n int) []library.Item {
	out := make([]library.Item, n)
	for i := range out {
		out[i] = library.Item{Ref: "f" + strconv.Itoa(i), Type: "movie", Title: "Film " + strconv.Itoa(i), Year: 1990 + i%30,
			AddedAt: int64(1_700_000_000 + i*10), Rating: float64(i%100) / 10, Genres: []string{"Drama"},
			IDs: []string{"tmdb:" + strconv.Itoa(1000+i)}}
	}
	return out
}

func walk(t *testing.T, x *Index, q Query) []Row {
	t.Helper()
	var all []Row
	for pages := 0; ; pages++ {
		p, err := x.List(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, p.Items...)
		if p.Next == "" {
			return all
		}
		if pages > 1000 {
			t.Fatal("paging does not end")
		}
		q.After = p.Next
	}
}

func TestSweepFillsTheIndexAndPagesByKeyset(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(137), pageSize: 25}
	in := Instance{ID: "plex-m", Driver: d}
	if err := x.Sweep(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	st, _ := x.State(context.Background(), "plex-m")
	if st.Items != 137 || st.LastSweepAt == 0 || st.Error != "" {
		t.Fatalf("state %+v", st)
	}
	for _, sort := range []string{"title", "added", "year", "rating"} {
		all := walk(t, x, Query{Sort: sort, Limit: 20})
		if len(all) != 137 {
			t.Fatalf("%s: %d rows", sort, len(all))
		}
		seen := map[string]bool{}
		for _, r := range all {
			if seen[r.Ref] {
				t.Fatalf("%s: %s twice", sort, r.Ref)
			}
			seen[r.Ref] = true
		}
	}
	// Ties (many films share a year or rating) must not skip or repeat a row:
	// the walk above would have failed. Check the order for the date sort.
	all := walk(t, x, Query{Sort: "added", Limit: 7})
	for i := 1; i < len(all); i++ {
		if all[i].AddedAt > all[i-1].AddedAt {
			t.Fatalf("not newest first at %d", i)
		}
	}
	first, _ := x.List(context.Background(), Query{Limit: 10})
	if first.Total != 137 || first.Next == "" || len(first.Items) != 10 {
		t.Fatalf("first page %+v", first)
	}
	second, _ := x.List(context.Background(), Query{Limit: 10, After: first.Next})
	if second.Total != 0 {
		t.Fatal("total only on the first page")
	}
	if len(first.Meta) != 1 || first.Meta[0].Items != 137 || first.Meta[0].SyncedAt == 0 {
		t.Fatalf("meta %+v", first.Meta)
	}
	if _, err := x.List(context.Background(), Query{After: "garbage"}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("bad cursor: %v", err)
	}
	if _, err := x.List(context.Background(), Query{Sort: "bogus"}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("bad sort: %v", err)
	}
	if c, _, _ := x.Continue(context.Background(), "plex-m"); len(c) != 1 {
		t.Fatalf("continue %v", c)
	}
}

func TestFiltersAndSearch(t *testing.T) {
	x, _ := newIndex(t)
	items := []library.Item{
		{Ref: "1", Type: "movie", Title: "Zürcher Geheimnis", Genres: []string{"Drama"}, ViewCount: 1},
		{Ref: "2", Type: "movie", Title: "The Matrix", Genres: []string{"Sci-Fi"}, ViewOffset: 5000},
		{Ref: "3", Type: "movie", Title: "Café Express", Genres: []string{"Drama"}},
		{Ref: "4", Type: "show", Title: "Matrix Reloaded Show", LeafCount: 4, ViewedLeafCount: 4},
		{Ref: "5", Type: "show", Title: "A Quiet Show", LeafCount: 4, ViewedLeafCount: 1},
	}
	d := &fake{films: items}
	if err := x.Sweep(context.Background(), Instance{ID: "plex-m", Driver: d}); err != nil {
		t.Fatal(err)
	}
	titles := func(q Query) []string {
		var out []string
		for _, r := range walk(t, x, q) {
			out = append(out, r.Title)
		}
		return out
	}
	if got := titles(Query{Q: "zurcher"}); len(got) != 1 || got[0] != "Zürcher Geheimnis" {
		t.Fatalf("accent-free search: %v", got)
	}
	if got := titles(Query{Q: "Zürcher"}); len(got) != 1 {
		t.Fatalf("accented search: %v", got)
	}
	if got := titles(Query{Q: "matr"}); len(got) != 2 {
		t.Fatalf("word start: %v", got)
	}
	if got := titles(Query{Q: "reloaded matrix"}); len(got) != 1 {
		t.Fatalf("two words: %v", got)
	}
	if got := titles(Query{Q: `"*) OR (`}); len(got) != 0 {
		t.Fatalf("operators must be inert: %v", got)
	}
	if got := titles(Query{Q: "geh"}); len(got) != 1 {
		t.Fatalf("second word start: %v", got)
	}
	if got := titles(Query{Q: "---"}); len(got) != 0 {
		t.Fatalf("punctuation only: %v", got)
	}
	if got := titles(Query{Tab: "series"}); len(got) != 2 {
		t.Fatalf("series tab: %v", got)
	}
	if got := titles(Query{Tab: "films", Genre: "Drama"}); len(got) != 2 {
		t.Fatalf("genre: %v", got)
	}
	if got := titles(Query{Watched: "watched"}); len(got) != 2 {
		t.Fatalf("watched: %v", got)
	}
	if got := titles(Query{Watched: "started"}); len(got) != 2 {
		t.Fatalf("started: %v", got)
	}
	if got := titles(Query{Watched: "unwatched"}); len(got) != 1 {
		t.Fatalf("unwatched: %v", got)
	}
	// "The Matrix" sorts under M.
	all := titles(Query{})
	if all[0] != "A Quiet Show" && all[0] != "Café Express" {
		t.Fatalf("order: %v", all)
	}
	if got := titles(Query{Instance: "other"}); len(got) != 0 {
		t.Fatalf("other instance: %v", got)
	}
}

func TestASweepThatDoesNotFinishDeletesNothing(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(60), pageSize: 20}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	// The server now lists only 10 films, but goes away on the second page
	// call after the sections call: the sweep fails half way.
	d.set(films(10))
	d.failFrom = d.calls.Load() + 3 // sections, page 1 ok, then down
	d.pageSize = 4
	if err := x.Sweep(ctx, in); !errors.Is(err, library.ErrUnreachable) {
		t.Fatalf("sweep: %v", err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 60 {
		t.Fatalf("a half-finished sweep changed the index: %d rows", n)
	}
	st, _ := x.State(ctx, "plex-m")
	if st.Error == "" || st.Items != 60 {
		t.Fatalf("state after the failure: %+v", st)
	}
	if p, _ := x.List(ctx, Query{Limit: 5}); len(p.Items) != 5 || p.Total != 60 || p.Meta[0].Error == "" {
		t.Fatalf("the list must still answer, with the reason in meta: %+v", p.Meta)
	}
	// The server is back: the next sweep completes and removes what is gone.
	d.failFrom = 0
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 10 {
		t.Fatalf("after a complete sweep: %d rows", n)
	}
	if st, _ := x.State(ctx, "plex-m"); st.Error != "" {
		t.Fatalf("error not cleared: %+v", st)
	}
	// Gone items are gone from the search, too.
	if r, _ := x.Search(ctx, "film 59", 20, nil); len(r) != 0 {
		t.Fatalf("a removed film is still found: %v", r)
	}
	if r, _ := x.Search(ctx, "film 5", 20, nil); len(r) != 1 {
		t.Fatalf("film 5: %v", r)
	}
}

func TestAServerThatListsNoLibraryDeletesNothing(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(5)}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	d.sections = []library.Section{}
	if err := x.Sweep(ctx, in); !errors.Is(err, library.ErrBadAnswer) {
		t.Fatalf("sweep: %v", err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 5 {
		t.Fatalf("%d rows", n)
	}
}

func TestADeadlineLeavesTheIndexAlone(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(50), pageSize: 10}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	x.Pause = 50 * time.Millisecond
	x.Deadline = 60 * time.Millisecond
	if err := x.Sweep(ctx, in); err == nil {
		t.Fatal("the sweep must hit its deadline")
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 50 {
		t.Fatalf("%d rows", n)
	}
}

func TestTooLargeStopsAndKeepsEverything(t *testing.T) {
	x, _ := newIndex(t)
	x.MaxPerInstance = 100
	d := &fake{films: films(80)}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	d.set(films(150))
	if err := x.Sweep(ctx, in); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("sweep: %v", err)
	}
	st, _ := x.State(ctx, "plex-m")
	if st.Error != "too_large" {
		t.Fatalf("status %q", st.Error)
	}
	d.set(films(60))
	if n, _ := x.Count(ctx, "plex-m"); n < 80 {
		t.Fatalf("rows lost: %d", n)
	}
	// The installation-wide limit counts the other instances.
	x.MaxPerInstance = 1000
	x.MaxTotal = 100
	if err := x.Sweep(ctx, Instance{ID: "plex-other", Driver: &fake{films: films(40)}}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("total limit: %v", err)
	}
}

func TestOnlyOneSweepAtATime(t *testing.T) {
	x, _ := newIndex(t)
	var running, peak atomic.Int32
	d := &slow{fake: fake{films: films(30), pageSize: 5}, running: &running, peak: &peak}
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := x.Sweep(context.Background(), Instance{ID: "plex-" + strconv.Itoa(i), Driver: d}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() != 1 {
		t.Fatalf("%d sweeps at once", peak.Load())
	}
	if n, _ := x.Count(context.Background(), "plex-2"); n != 30 {
		t.Fatalf("%d", n)
	}
}

type slow struct {
	fake
	running, peak *atomic.Int32
}

func (s *slow) Page(ctx context.Context, c library.Conn, sec, cur string, size int) ([]library.Item, string, int, error) {
	n := s.running.Add(1)
	for {
		p := s.peak.Load()
		if n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(2 * time.Millisecond)
	defer s.running.Add(-1)
	return s.fake.Page(ctx, c, sec, cur, size)
}

func TestReadsDuringASweepAndWritesInSmallTransactions(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(3000), pageSize: 100}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	d.set(films(2500))
	x.Pause = time.Millisecond
	done := make(chan error, 1)
	go func() { done <- x.Sweep(ctx, in) }()
	reads := 0
loop:
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			break loop
		default:
			p, err := x.List(ctx, Query{Limit: 50})
			if err != nil || len(p.Items) != 50 {
				t.Fatalf("read during the sweep: %v %d", err, len(p.Items))
			}
			_, _ = x.Search(ctx, "film 12", 20, nil)
			reads++
		}
	}
	if reads == 0 {
		t.Fatal("no read ran during the sweep")
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 2500 {
		t.Fatalf("%d", n)
	}
}

func TestOfflineAnswerNeverAsksTheServer(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(40)}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	d.failFrom = 1 // from now on every call to the server fails
	before := d.calls.Load()
	p, err := x.List(ctx, Query{Limit: 10})
	if err != nil || len(p.Items) != 10 || p.Total != 40 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := x.Search(ctx, "film 3", 20, nil); err != nil {
		t.Fatal(err)
	}
	if d.calls.Load() != before {
		t.Fatal("a read asked the server")
	}
	if p.Meta[0].SyncedAt == 0 {
		t.Fatal("meta carries no 'as of' time")
	}
}

func TestInterval(t *testing.T) {
	for _, c := range []struct {
		items int
		want  time.Duration
	}{{0, 15 * time.Minute}, {5000, 15 * time.Minute}, {5001, 30 * time.Minute}, {60000, 3 * time.Hour}, {1_000_000, 6 * time.Hour}} {
		if got := Interval(c.items); got != c.want {
			t.Errorf("Interval(%d) = %v, want %v", c.items, got, c.want)
		}
	}
}

func TestRefreshProbesAndSweepsWhenDue(t *testing.T) {
	x, _ := newIndex(t)
	now := time.Unix(1_800_000_000, 0)
	x.SetClock(func() time.Time { return now })
	d := &fake{films: films(30)}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if swept, err := x.Refresh(ctx, in, false); err != nil || !swept {
		t.Fatalf("first refresh must sweep: %v %v", swept, err)
	}
	now = now.Add(5 * time.Minute)
	if swept, err := x.Refresh(ctx, in, false); err != nil || swept {
		t.Fatalf("nothing changed: %v %v", swept, err)
	}
	d.set(films(31)) // a count changed
	now = now.Add(5 * time.Minute)
	if swept, err := x.Refresh(ctx, in, false); err != nil || !swept {
		t.Fatalf("a changed count must sweep: %v %v", swept, err)
	}
	d.set(nil) // emptied on the server: the probe sees it, not only the next full sweep
	now = now.Add(time.Minute)
	if swept, err := x.Refresh(ctx, in, false); err != nil || !swept {
		t.Fatalf("an emptied library must sweep: %v %v", swept, err)
	}
	d.set(films(31))
	now = now.Add(time.Minute)
	_, _ = x.Refresh(ctx, in, false)
	now = now.Add(16 * time.Minute) // older than the interval
	if swept, _ := x.Refresh(ctx, in, false); !swept {
		t.Fatal("an old sweep must repeat")
	}
	now = now.Add(time.Minute)
	if swept, _ := x.Refresh(ctx, in, true); !swept {
		t.Fatal("force must sweep")
	}
	d.failFrom = 1
	now = now.Add(time.Minute)
	if _, err := x.Refresh(ctx, in, false); err == nil {
		t.Fatal("a probe against a dead server must say so")
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 31 {
		t.Fatalf("%d", n)
	}
}

func TestSectionGoneOrDeselectedLosesItsRowsAfterAFullSweep(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(10), sections: []library.Section{{ID: "1", Title: "Films", Kind: "movie"}, {ID: "9", Title: "More", Kind: "movie"}}}
	in := Instance{ID: "plex-m", Driver: d}
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	d.sections = []library.Section{{ID: "9", Title: "More", Kind: "movie"}}
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 0 {
		t.Fatalf("rows of a library that is gone: %d", n)
	}
	if secs, _ := x.Sections(ctx, "plex-m"); len(secs) != 1 || secs[0].ID != "9" {
		t.Fatalf("%+v", secs)
	}
}

func TestDetailChildrenAndContinueHaveLimits(t *testing.T) {
	x, _ := newIndex(t)
	ctx := context.Background()
	for i := range MaxDetail + 20 {
		if err := x.PutDetail(ctx, "plex-m", library.Item{Ref: strconv.Itoa(i), Title: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	x.db.QueryRow(`SELECT COUNT(*) FROM library_detail`).Scan(&n)
	if n != MaxDetail {
		t.Fatalf("detail rows %d", n)
	}
	if _, _, ok, _ := x.Detail(ctx, "plex-m", strconv.Itoa(MaxDetail+19)); !ok {
		t.Fatal("the newest detail is gone")
	}
	if err := x.PutChildren(ctx, "plex-m", "s1", []library.Item{{Ref: "e1", Title: "E"}}); err != nil {
		t.Fatal(err)
	}
	if c, _, ok, _ := x.Children(ctx, "plex-m", "s1"); !ok || len(c) != 1 {
		t.Fatal("children lost")
	}
	big := make([]library.Item, 100)
	if err := x.PutContinue(ctx, "plex-m", big); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := x.Continue(ctx, "plex-m"); len(c) != MaxContinue {
		t.Fatalf("continue %d", len(c))
	}
	// Items that leave the library take their detail and children with them.
	d := &fake{films: films(3)}
	x.PutDetail(ctx, "plex-x", library.Item{Ref: "f0", Title: "t"})
	x.PutChildren(ctx, "plex-x", "f0", []library.Item{{Ref: "e"}})
	if err := x.Sweep(ctx, Instance{ID: "plex-x", Driver: d}); err != nil {
		t.Fatal(err)
	}
	d.set(nil)
	// An empty list with a library present is a real, complete answer.
	if err := x.Sweep(ctx, Instance{ID: "plex-x", Driver: d}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := x.Detail(ctx, "plex-x", "f0"); ok {
		t.Fatal("detail of a removed item stayed")
	}
	if _, _, ok, _ := x.Children(ctx, "plex-x", "f0"); ok {
		t.Fatal("children of a removed item stayed")
	}
}

func TestTitleKey(t *testing.T) {
	if k := TitleKey("film", "plex-m", "7", []string{"imdb:tt1", "tmdb:603"}); k != "film:tmdb:603" {
		t.Fatal(k)
	}
	if k := TitleKey("series", "plex-m", "7", nil); k != "local:plex-m:7" {
		t.Fatal(k)
	}
	if SortTitle("the matrix") != "matrix" || SortTitle("the") != "the" || SortTitle("anna") != "anna" {
		t.Fatal("sort title")
	}
}

func TestManualLinkSurvivesAResyncAndRemove(t *testing.T) {
	x, _ := newIndex(t)
	ctx := context.Background()
	d := &fake{films: films(3)}
	in := Instance{ID: "plex-m", Driver: d}
	x.db.Exec(`INSERT INTO library_link (instance_id, item_id, title_key, set_at) VALUES ('plex-m','f1','film:tmdb:1',1)`)
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := x.Get(ctx, "plex-m", "f1"); r.TitleKey != "film:tmdb:1" {
		t.Fatalf("link ignored: %s", r.TitleKey)
	}
	if err := x.Remove(ctx, "plex-m"); err != nil {
		t.Fatal(err)
	}
	var n int
	x.db.QueryRow(`SELECT COUNT(*) FROM library_link`).Scan(&n)
	if n != 1 {
		t.Fatal("a person's correction must outlive its instance")
	}
	if c, _ := x.Count(ctx, "plex-m"); c != 0 {
		t.Fatal(c)
	}
}

// The libraries chosen in the settings decide what is indexed (L1f-1): a
// library outside the choice has no rows, a change of the choice is noticed
// by the probe and swept at once, and no choice (nil) leaves everything in.
func TestSelectionFromTheSettingsIsApplied(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: films(10), sections: []library.Section{{ID: "1", Title: "Films", Kind: "movie"}, {ID: "9", Title: "More", Kind: "movie"}}}
	ctx := context.Background()
	in := Instance{ID: "plex-m", Driver: d, Selection: map[string]bool{"9": true}}
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 0 {
		t.Fatalf("library 1 is not chosen, rows: %d", n)
	}
	secs, _ := x.Sections(ctx, "plex-m")
	if len(secs) != 2 || secs[0].Selected != false || secs[1].Selected != true {
		t.Fatalf("%+v", secs)
	}
	// The choice changes: the probe sees it and sweeps.
	in.Selection = map[string]bool{"1": true}
	swept, err := x.Refresh(ctx, in, false)
	if err != nil || !swept {
		t.Fatalf("swept %v, %v", swept, err)
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 10 {
		t.Fatalf("rows after the choice changed: %d", n)
	}
	// Nothing changed: the probe finds nothing to do.
	if swept, err := x.Refresh(ctx, in, false); err != nil || swept {
		t.Fatalf("swept %v, %v", swept, err)
	}
	// No choice keeps what is stored.
	in.Selection = nil
	if swept, _ := x.Refresh(ctx, in, false); swept {
		t.Fatal("no choice must not sweep")
	}
	if n, _ := x.Count(ctx, "plex-m"); n != 10 {
		t.Fatalf("rows: %d", n)
	}
}

// A search made only of a symbol no word holds ("½") looks in the title itself
// (found on the box: "1½ Ritter" was not found by "½"); % and _ are not
// wildcards there.
func TestSearchForASymbolFindsItInTheTitle(t *testing.T) {
	x, _ := newIndex(t)
	d := &fake{films: []library.Item{
		{Ref: "1", Type: "movie", Title: "1½ Ritter"},
		{Ref: "2", Type: "movie", Title: "Plain Film"},
		{Ref: "3", Type: "movie", Title: "100% Wolf"},
	}}
	if err := x.Sweep(context.Background(), Instance{ID: "plex-m", Driver: d}); err != nil {
		t.Fatal(err)
	}
	count := func(q string) int { return len(walk(t, x, Query{Q: q})) }
	if n := count("½"); n != 1 {
		t.Errorf("½: %d", n)
	}
	if n := count("%"); n != 1 {
		t.Errorf("%% is a character here, not a wildcard: %d", n)
	}
	if n := count("_"); n != 0 {
		t.Errorf("_ is not a wildcard: %d", n)
	}
}
