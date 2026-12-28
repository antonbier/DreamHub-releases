package mock

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/bigdata"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

var bigConn = plex.Conn{URL: URL, Token: Token}

func TestBigPagesCoverTheLibraryOnce(t *testing.T) {
	b := NewBig(25_000, 3_000)
	seen := map[string]bool{}
	titles := map[string]bool{}
	for start := 0; ; start += 1000 {
		page, total, err := b.ItemsPage(context.Background(), bigConn, "1", start, 1000)
		if err != nil || total != 25_000 {
			t.Fatalf("page %d: total %d err %v", start, total, err)
		}
		for _, it := range page {
			if seen[it.RatingKey] || titles[it.Title] {
				t.Fatalf("duplicate %s %q", it.RatingKey, it.Title)
			}
			seen[it.RatingKey], titles[it.Title] = true, true
		}
		if start+1000 >= total {
			break
		}
	}
	if len(seen) != 25_000 {
		t.Fatalf("saw %d films", len(seen))
	}
	shows, _ := b.Items(context.Background(), bigConn, "2")
	if len(shows) != 3_000 || shows[10].Type != "show" || shows[10].LeafCount == 0 {
		t.Fatalf("shows: %d, %+v", len(shows), shows[10])
	}
	it, err := b.Item(context.Background(), bigConn, FilmKey(24_999))
	if err != nil || it.Type != "movie" {
		t.Fatalf("item: %+v %v", it, err)
	}
	if _, err := b.Item(context.Background(), bigConn, FilmKey(25_000)); !errors.Is(err, plex.ErrNotFound) {
		t.Fatalf("past the end: %v", err)
	}
	if old, err := b.Item(context.Background(), bigConn, "101"); err != nil || old.Title != "Das Boot" {
		t.Fatalf("old fixture: %+v %v", old, err)
	}
}

func TestBigIsDeterministic(t *testing.T) {
	a, _, _ := NewBig(100, 10).ItemsPage(context.Background(), bigConn, "1", 40, 5)
	c, _, _ := NewBig(100_000, 10).ItemsPage(context.Background(), bigConn, "1", 40, 5)
	for i := range a {
		if a[i].Title != c[i].Title || a[i].AddedAt != c[i].AddedAt {
			t.Fatalf("item %d differs: %+v vs %+v", i, a[i], c[i])
		}
	}
}

func TestBigPausedNetworkWaitsAndResumes(t *testing.T) {
	b := NewBig(10, 1)
	b.Net.Pause()
	done := make(chan error, 1)
	go func() { _, _, err := b.ItemsPage(context.Background(), bigConn, "1", 0, 5); done <- err }()
	select {
	case <-done:
		t.Fatal("answered while paused")
	case <-time.After(50 * time.Millisecond):
	}
	b.Net.Resume()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A caller that gives up while paused gets its context's error, not a hang.
	b.Net.Pause()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := b.ItemsPage(ctx, bigConn, "1", 0, 5); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("paused + timeout: %v", err)
	}
	b.Net.Resume()
	b.Offline = true
	if _, _, err := b.ItemsPage(context.Background(), bigConn, "1", 0, 5); !errors.Is(err, plex.ErrUnreachable) {
		t.Fatalf("offline: %v", err)
	}
	if calls, peak := b.Net.Stats(); calls != 1 || peak != 1 {
		t.Fatalf("stats: %d calls, peak %d", calls, peak)
	}
}

// The heap gate on the mock itself: reading a library page by page and
// dropping each page costs the same at 10 000 and at 100 000 items, so the
// mock adds no growth the index tests would have to subtract.
func TestBigStreamingHeapDoesNotGrowWithTheLibrary(t *testing.T) {
	stream := func(n int) uint64 {
		b := NewBig(n, 0)
		return bigdata.Peak(func() {
			for start := 0; start < n; start += 500 {
				page, _, _ := b.ItemsPage(context.Background(), bigConn, "1", start, 500)
				_ = len(page)
			}
		})
	}
	small, large := stream(10_000), stream(100_000)
	t.Logf("peak heap growth: 10 000 items %d KB, 100 000 items %d KB", small>>10, large>>10)
	if !bigdata.SameWithin(small, large, 0.2) {
		t.Fatalf("heap grows with the library: %d vs %d bytes", small, large)
	}
}
