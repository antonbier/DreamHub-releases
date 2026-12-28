package hubs

import (
	"context"
	"image/color"
	"io/fs"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// stalledFS is a share that does not answer until it is released.
type stalledFS struct {
	recfs.FS
	mu      sync.Mutex
	release chan struct{}
	started int
}

func (s *stalledFS) wait() {
	s.mu.Lock()
	s.started++
	ch := s.release
	s.mu.Unlock()
	if ch != nil {
		<-ch
	}
}
func (s *stalledFS) calls() int                              { s.mu.Lock(); defer s.mu.Unlock(); return s.started }
func (s *stalledFS) ReadDir(n string) ([]fs.DirEntry, error) { s.wait(); return s.FS.ReadDir(n) }
func (s *stalledFS) Lstat(n string) (fs.FileInfo, error)     { s.wait(); return s.FS.Lstat(n) }
func (s *stalledFS) ReadFile(n string) ([]byte, error)       { s.wait(); return s.FS.ReadFile(n) }

func TestAStalledShareCostsOneShortWaitNotEveryRequest(t *testing.T) {
	old := coverGuard
	coverGuard = &fsGuard{limit: 100 * time.Millisecond}
	defer func() { coverGuard = old }()
	now := time.Now()
	coverGuard.now = func() time.Time { return now }

	wc := mock.New()
	wc.FS.Put(mock.Root+"A.ts", "ts")
	wc.FS.Put(mock.Root+"A.jpg", string(jpegOf(200, 300, color.RGBA{9, 9, 9, 255})))
	rec := "/" + mock.Root + "A.ts"
	s := &stalledFS{FS: wc.FS}
	h := &Media{WC: wc, FS: s}
	ctx := context.Background()

	// The share answers: a cover is found.
	if !h.HasLocalCover(ctx, rec) {
		t.Fatal("a healthy share gives the cover")
	}
	// The folder is cached for the next requests, then the share stalls.
	s.mu.Lock()
	s.release = make(chan struct{})
	s.mu.Unlock()

	start := time.Now()
	if h.HasLocalCover(ctx, rec) {
		t.Error("a stalled share gives no cover")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("the first request waited %v", d)
	}
	calls := s.calls()
	// Within the pause nothing touches the share any more.
	start = time.Now()
	for i := 0; i < 20; i++ {
		h.HasLocalCover(ctx, rec)
		h.LocalCover(ctx, rec)
		h.LocalCoverPaths(ctx, []string{rec})
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("60 requests during the pause took %v", d)
	}
	if s.calls() != calls {
		t.Errorf("the stalled share was touched again: %d -> %d calls", calls, s.calls())
	}
	// After the pause the share is tried again; it answers now and the covers are back.
	close(s.release)
	s.mu.Lock()
	s.release = nil
	s.mu.Unlock()
	now = now.Add(downFor + time.Second)
	if !h.HasLocalCover(ctx, rec) {
		t.Error("a recovered share gives the cover again")
	}
}

func TestStuckCallsAreBoundedPerBox(t *testing.T) {
	g := &fsGuard{limit: 200 * time.Millisecond}
	block := make(chan struct{})
	defer close(block)
	var mu sync.Mutex
	started := map[string]int{}
	var wg sync.WaitGroup
	// Many callers of one box at once, before the first timeout can mark it: only a few are let in.
	for i := 0; i < 5*maxStuck; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			guarded(g, context.Background(), "stalled", func() int {
				mu.Lock()
				started["stalled"]++
				mu.Unlock()
				<-block
				return 1
			})
		}()
	}
	wg.Wait()
	// Another box is not affected by the first one's stuck calls.
	if v, ok := guarded(g, context.Background(), "healthy", func() int { return 7 }); !ok || v != 7 {
		t.Errorf("a healthy box next to a stalled one: %v %v", v, ok)
	}
	mu.Lock()
	defer mu.Unlock()
	if started["stalled"] > maxStuck {
		t.Errorf("%d calls of one box were left running, at most %d may be", started["stalled"], maxStuck)
	}
}

func TestAnEndedRequestDoesNotWaitForTheShare(t *testing.T) {
	g := &fsGuard{limit: 5 * time.Second}
	block := make(chan struct{})
	defer close(block)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, ok := guarded(g, ctx, "b", func() int { <-block; return 1 }); ok || time.Since(start) > time.Second {
		t.Errorf("ok=%v after %v", ok, time.Since(start))
	}
}
