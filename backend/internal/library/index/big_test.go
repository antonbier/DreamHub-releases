package index

import (
	"context"
	"errors"
	"runtime/debug"
	"testing"
	"time"

	jmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/bigdata"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	pmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func plexBig(films int) (*pmock.Big, Instance) {
	b := pmock.NewBig(films, 0)
	return b, Instance{ID: "plex-big", Driver: plexdriver.New(b), Conn: library.Conn{URL: pmock.URL, Secret: pmock.Token}}
}

// sweepPeak sweeps a fresh index over a Plex-shaped mock with n films and
// returns the largest heap growth during the sweep. The collector runs at
// GOGC=10 so the figure is the live data, not the runtime's slack (the same
// as the contract's paging check).
func sweepPeak(t *testing.T, n int) (uint64, *Index, *store.Store) {
	t.Helper()
	old := debug.SetGCPercent(10)
	defer debug.SetGCPercent(old)
	x, s := newIndex(t)
	_, in := plexBig(n)
	var err error
	peak := bigdata.Peak(func() { err = x.Sweep(context.Background(), in) })
	if err != nil {
		t.Fatal(err)
	}
	return peak, x, s
}

// The heap a sweep needs is a page, not the library: 10 000 and 100 000 films
// must peak alike. Afterwards the size and the speed of the read are checked
// on the large one.
func TestBigSweepHeapSizeAndReads(t *testing.T) {
	if testing.Short() {
		t.Skip("100 000 items")
	}
	if raceOn {
		t.Skip("heap and speed figures are meaningless under -race; run without it")
	}
	// The smallest of a few measurements: a collector that happens to lag
	// raises a peak, it never lowers one, so the minimum is the live data.
	small, _, _ := sweepPeak(t, 10_000)
	for range 2 {
		again, _, _ := sweepPeak(t, 10_000)
		small = min(small, again)
	}
	large, x, s := sweepPeak(t, 100_000)
	if !bigdata.SameWithin(small, large, 0.2) {
		again, x2, s2 := sweepPeak(t, 100_000) // one more look before it counts as growth
		if again < large {
			large, x, s = again, x2, s2
		}
	}
	t.Logf("sweep heap growth: 10 000 films %d KB, 100 000 films %d KB", small>>10, large>>10)
	if !bigdata.SameWithin(small, large, 0.2) {
		t.Fatalf("heap grows with the library: %d vs %d bytes", small, large)
	}
	if large > 40<<20 {
		t.Fatalf("a sweep took %d MB of heap, the budget is 40", large>>20)
	}
	ctx := context.Background()
	if n, _ := x.Count(ctx, "plex-big"); n != 100_000 {
		t.Fatalf("%d rows", n)
	}

	// Size: 0.5 KB per item with indexes, at most 65 MB at 100 000 (60 before the merge's title-key index, L3d,
	// which costs 3 MB when every film has an id).
	if _, err := s.DB().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	var pages, pageSize, free int64
	s.DB().QueryRow(`PRAGMA page_count`).Scan(&pages)
	s.DB().QueryRow(`PRAGMA page_size`).Scan(&pageSize)
	s.DB().QueryRow(`PRAGMA freelist_count`).Scan(&free)
	size := (pages - free) * pageSize
	t.Logf("database size with 100 000 films: %d MB", size>>20)
	if rows, err := s.DB().Query(`SELECT name, SUM(pgsize) FROM dbstat GROUP BY name ORDER BY 2 DESC LIMIT 12`); err == nil {
		for rows.Next() {
			var n string
			var b int64
			rows.Scan(&n, &b)
			t.Logf("  %-32s %5d KB", n, b>>10)
		}
		rows.Close()
	}
	if size > 65<<20 {
		t.Fatalf("database is %d MB, the budget is 65", size>>20)
	}

	// A page of 60 near the start and near the end costs about the same
	// (keyset, not offset), and a search finds a word start quickly.
	timeOf := func(q Query) time.Duration {
		start := time.Now()
		if _, err := x.List(ctx, q); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	first := timeOf(Query{Limit: 60})
	var cur string
	for range 1600 { // 96 000 rows in
		p, err := x.List(ctx, Query{Limit: 60, After: cur})
		if err != nil {
			t.Fatal(err)
		}
		cur = p.Next
	}
	deep := timeOf(Query{Limit: 60, After: cur})
	search := timeOf(Query{Q: "zurch", Limit: 20})
	t.Logf("first page %v, page at 96 000 %v, search %v", first, deep, search)
	if deep > 10*first+50*time.Millisecond {
		t.Fatalf("a deep page costs %v against %v for the first: that is offset behaviour", deep, first)
	}
	if search > 1500*time.Millisecond {
		t.Fatalf("search took %v", search)
	}
}

// A server that stops answering half way (the paused-network switch) must
// leave the old index as it was.
func TestBigPausedNetworkDeletesNothing(t *testing.T) {
	x, _ := newIndex(t)
	b, in := plexBig(5_000)
	ctx := context.Background()
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	b.Films = 1_000 // the server now lists fewer films ...
	x.Deadline = 300 * time.Millisecond
	b.Net.Pause() // ... but stops answering
	err := x.Sweep(ctx, in)
	b.Net.Resume()
	if err == nil {
		t.Fatal("the sweep must fail while the network is paused")
	}
	if n, _ := x.Count(ctx, "plex-big"); n != 5_000 {
		t.Fatalf("the half-finished sweep changed the index: %d rows", n)
	}
	x.Deadline = DefaultDeadline
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if n, _ := x.Count(ctx, "plex-big"); n != 1_000 {
		t.Fatalf("after the complete sweep: %d rows", n)
	}
}

func TestBigTooLarge(t *testing.T) {
	x, _ := newIndex(t)
	x.MaxPerInstance = 3_000
	_, in := plexBig(3_001)
	if err := x.Sweep(context.Background(), in); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	if n, _ := x.Count(context.Background(), "plex-big"); n > 3_001 {
		t.Fatal(n)
	}
	if st, _ := x.State(context.Background(), "plex-big"); st.Error != "too_large" {
		t.Fatalf("%+v", st)
	}
}

// Both dialects fill the same index.
func TestJellyfinAndEmbyThroughTheIndex(t *testing.T) {
	x, _ := newIndex(t)
	ctx := context.Background()
	jf := jmock.NewBig(2_000, 300)
	in := Instance{ID: "jellyfin-j", Driver: jellyfindriver.New(jf, "jellyfin"), Conn: library.Conn{URL: jmock.URL, Secret: jmock.APIKey, UserID: jmock.UserID}}
	if err := x.Sweep(ctx, in); err != nil {
		t.Fatal(err)
	}
	if n, _ := x.Count(ctx, "jellyfin-j"); n != 2_300 {
		t.Fatalf("%d rows", n)
	}
	p, err := x.List(ctx, Query{Tab: "series", Limit: 5})
	if err != nil || p.Total != 300 {
		t.Fatalf("%v %+v", err, p.Total)
	}
	if r, _ := x.Search(ctx, "zurcher", 20, nil); len(r) == 0 {
		t.Fatal("search finds nothing")
	}
}
