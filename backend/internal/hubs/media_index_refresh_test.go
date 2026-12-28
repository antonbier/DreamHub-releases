package hubs

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// U4b-01, U4b-02 and the rest of T4b-01 (docs/REVIEW_TV_ROUND7.md): a refresh after a file operation must register the
// locations it validated, wake the readers it blocks when it fails, and an empty usable set must drop the cache.

// traceFS records every ReadDir.
type traceFS struct {
	recfs.FS
	mu   sync.Mutex
	dirs []string
}

func (f *traceFS) ReadDir(name string) ([]fs.DirEntry, error) {
	f.mu.Lock()
	f.dirs = append(f.dirs, name)
	f.mu.Unlock()
	return f.FS.ReadDir(name)
}

func (f *traceFS) reset() { f.mu.Lock(); f.dirs = nil; f.mu.Unlock() }

func (f *traceFS) read(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.dirs {
		if len(d) >= len(prefix) && d[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// gateWC lets a test hold or fail Locations.
type gateWC struct {
	webcontrol.Client
	mu     sync.Mutex
	locs   []string
	gate   chan struct{} // when set, Locations waits for it to close
	fail   error
	calls  chan struct{} // receives one value per call that reached the gate
	inHook bool
	n      int               // number of Locations calls
	onN    func(n int) error // when set, runs on every call (n counts from 1); an error fails that call
}

func (g *gateWC) Locations(ctx context.Context) ([]string, error) {
	g.mu.Lock()
	onN := g.onN
	if onN != nil && !g.inHook {
		g.n++
		n := g.n
		g.inHook = true
		g.mu.Unlock()
		err := onN(n)
		g.mu.Lock()
		g.inHook = false
		if err != nil {
			g.mu.Unlock()
			return nil, err
		}
	}
	gate, locs := g.gate, append([]string(nil), g.locs...)
	g.gate = nil // only the first call is held
	g.mu.Unlock()
	if gate != nil {
		if g.calls != nil {
			g.calls <- struct{}{}
		}
		<-gate
	}
	g.mu.Lock()
	fail := g.fail
	g.mu.Unlock()
	if fail != nil {
		return nil, fail
	}
	return locs, nil
}

func (g *gateWC) set(f func()) { g.mu.Lock(); f(); g.mu.Unlock() }

func twoRootFixture() (*gateWC, *traceFS) {
	mem := recfs.NewMem(map[string]string{
		"/a/one.ts": "x",
		"/b/two.ts": "x",
	})
	return &gateWC{Client: mock.New(), locs: []string{"/a", "/b"}}, &traceFS{FS: mem}
}

func waitIndexIdle(t *testing.T, h *Media) {
	t.Helper()
	x := h.index(context.Background())
	for i := 0; i < 500; i++ {
		x.mu.Lock()
		b := x.building
		x.mu.Unlock()
		if !b {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the build did not finish")
}

// U4b-01: B leaves the configuration; the refresh must not walk it again.
func TestRefreshDoesNotWalkARemovedLocation(t *testing.T) {
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	if es, _ := h.recordingIndex(context.Background()); len(es) != 2 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	wc.set(func() { wc.locs = []string{"/a"} })
	tfs.reset()
	h.refreshIndex(context.Background())
	waitIndexIdle(t, h)
	if tfs.read("/b") {
		t.Fatalf("the refresh read the removed location: %v", tfs.dirs)
	}
	es, ok := h.recordingIndex(context.Background())
	if !ok || len(es) != 1 || es[0].Path != "/a/one.ts" {
		t.Fatalf("ok=%v entries=%v", ok, indexPaths(es))
	}
}

// U4b-02: a reader parked on a refresh that fails is woken and retries (or falls back); it never waits for its context.
func TestFailedRefreshWakesBlockedReaders(t *testing.T) {
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	if es, _ := h.recordingIndex(context.Background()); len(es) != 2 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	gate := make(chan struct{})
	wc.set(func() { wc.gate = gate; wc.calls = make(chan struct{}, 8) })
	go h.refreshIndex(context.Background())
	<-wc.calls // the refresh holds Locations
	wc.set(func() { wc.locs = []string{"/a"} })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	type res struct {
		es []indexEntry
		ok bool
	}
	got := make(chan res, 1)
	go func() { es, ok := h.recordingIndex(ctx); got <- res{es, ok} }()
	x := h.index(context.Background())
	for i := 0; ; i++ { // wait until the reader is parked
		x.mu.Lock()
		parked := x.first != nil
		x.mu.Unlock()
		if parked {
			break
		}
		if i > 500 {
			t.Fatal("the reader did not park")
		}
		time.Sleep(10 * time.Millisecond)
	}
	wc.set(func() { wc.fail = errors.New("webcontrol down") })
	close(gate)
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("a reader stayed blocked after the refresh failed")
	}
}

// The direct form: the refresh dropped the entries (changed set) and fails afterwards; the reader that waits on it must wake.
func TestReaderWaitingOnAFailingRefreshIsWoken(t *testing.T) {
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	if _, ok := h.recordingIndex(context.Background()); !ok {
		t.Fatal("setup")
	}
	x := h.index(context.Background())
	// a refresh in flight (building) whose waiters exist: a reader saw a changed set and parked on first
	x.mu.Lock()
	x.building = true
	x.mu.Unlock()
	wc.set(func() { wc.locs = []string{"/a"} })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := make(chan bool, 1)
	go func() { _, ok := h.recordingIndex(ctx); got <- ok }()
	for i := 0; ; i++ { // wait until the reader is parked
		x.mu.Lock()
		parked := x.first != nil
		x.mu.Unlock()
		if parked {
			break
		}
		if i > 500 {
			t.Fatal("the reader did not park")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// the refresh that owned the build fails
	x.mu.Lock()
	x.building = false
	if x.first != nil {
		close(x.first)
		x.first = nil
	}
	x.mu.Unlock()
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("the woken reader should retry and build A")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the reader stayed blocked")
	}
}

// T4b-01 rest: the sole root disappears (fallback), then returns with new files; the old entries must not be served.
func TestEmptyUsableSetDropsTheCache(t *testing.T) {
	mem := recfs.NewMem(map[string]string{"/a/x.ts": "x"})
	wc := mock.New()
	wc.Locs = []string{"/a"}
	h := &Media{WC: wc, FS: mem}
	if es, _ := h.recordingIndex(context.Background()); len(es) != 1 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	wc.Locs = []string{"/gone"}
	if _, ok := h.recordingIndex(context.Background()); ok {
		t.Fatal("no usable location must fall back")
	}
	mem.Remove("/a/x.ts")
	if err := mem.Create(path.Join("/a", "y.ts"), []byte("x")); err != nil {
		t.Fatal(err)
	}
	wc.Locs = []string{"/a"}
	es, ok := h.recordingIndex(context.Background())
	if !ok || len(es) != 1 || es[0].Path != "/a/y.ts" {
		t.Fatalf("ok=%v entries=%v, want only y.ts", ok, indexPaths(es))
	}
}

// U7-01: a refresh delayed in Locations must not overwrite a newer read, also when that read saw unchanged roots.
func TestDelayedRefreshDoesNotOverwriteANewerRead(t *testing.T) {
	ctx := context.Background()
	wc, tfs := twoRootFixture()
	wc.set(func() { wc.locs = []string{"/a"} })
	h := &Media{WC: wc, FS: tfs}
	if es, _ := h.recordingIndex(ctx); len(es) != 1 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	gate := make(chan struct{})
	wc.set(func() { wc.locs = []string{"/a", "/b"}; wc.gate = gate; wc.calls = make(chan struct{}, 1) })
	done := make(chan struct{})
	go func() { h.refreshIndex(ctx); close(done) }()
	<-wc.calls // the refresh captured A+B and is held
	wc.set(func() { wc.locs = []string{"/a"} })
	if es, _ := h.recordingIndex(ctx); len(es) != 1 {
		t.Fatalf("read A: %v", indexPaths(es))
	}
	close(gate)
	<-done
	waitIndexIdle(t, h)
	// B changes while it is not in the set, then comes back.
	if err := tfs.FS.(*recfs.Mem).Rename("/b/two.ts", "/b/new.ts"); err != nil {
		t.Fatal(err)
	}
	wc.set(func() { wc.locs = []string{"/a", "/b"} })
	h.recordingIndex(ctx)
	waitIndexIdle(t, h)
	es, _ := h.recordingIndex(ctx)
	got := indexPaths(es)
	if len(got) != 2 || !contains(got, "/b/new.ts") || contains(got, "/b/two.ts") {
		t.Fatalf("stale B: %v", got)
	}
}

// U8-01: readers that keep seeing the same roots must not keep a refresh looking again.
func TestRefreshWithBusyReadersDoesBoundedLookups(t *testing.T) {
	ctx := context.Background()
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	if es, _ := h.recordingIndex(ctx); len(es) != 2 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	if err := tfs.FS.(*recfs.Mem).Rename("/b/two.ts", "/b/new.ts"); err != nil {
		t.Fatal(err)
	}
	wc.set(func() {
		wc.n = 0
		wc.onN = func(n int) error {
			if n <= 25 {
				h.recordingIndex(ctx) // a same-root read during each refresh lookup
			}
			return nil
		}
	})
	h.refreshIndex(ctx)
	waitIndexIdle(t, h)
	wc.mu.Lock()
	n := wc.n
	wc.mu.Unlock()
	if n > 2 {
		t.Fatalf("too many lookups: %d", n)
	}
	wc.set(func() { wc.onN = nil })
	es, _ := h.recordingIndex(ctx)
	if got := indexPaths(es); !contains(got, "/b/new.ts") || contains(got, "/b/two.ts") {
		t.Fatalf("stale: %v", got)
	}
}

// U8-01: a failed lookup in a refresh must not leave the old files cached after recovery.
func TestFailedRefreshLookupDoesNotLeaveStaleFiles(t *testing.T) {
	ctx := context.Background()
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	h.recordingIndex(ctx)
	if err := tfs.FS.(*recfs.Mem).Rename("/b/two.ts", "/b/new.ts"); err != nil {
		t.Fatal(err)
	}
	wc.set(func() {
		wc.n = 0
		wc.onN = func(n int) error {
			if n == 2 {
				return errors.New("unreachable")
			}
			if n == 1 {
				h.recordingIndex(ctx) // a same-root read during the first refresh lookup
			}
			return nil
		}
	})
	h.refreshIndex(ctx)
	waitIndexIdle(t, h)
	wc.set(func() { wc.onN = nil })
	es, _ := h.recordingIndex(ctx)
	waitIndexIdle(t, h)
	es2, _ := h.recordingIndex(ctx)
	if got := indexPaths(es2); !contains(got, "/b/new.ts") || contains(got, "/b/two.ts") {
		t.Fatalf("stale after recovery: %v (first read %v)", got, indexPaths(es))
	}
}

// U8-01: when the only lookup of a refresh fails, the old files are not served after recovery.
func TestFailedOnlyLookupDoesNotLeaveStaleFiles(t *testing.T) {
	ctx := context.Background()
	wc, tfs := twoRootFixture()
	h := &Media{WC: wc, FS: tfs}
	h.recordingIndex(ctx)
	if err := tfs.FS.(*recfs.Mem).Rename("/b/two.ts", "/b/new.ts"); err != nil {
		t.Fatal(err)
	}
	wc.set(func() { wc.fail = errors.New("unreachable") })
	h.refreshIndex(ctx)
	waitIndexIdle(t, h)
	wc.set(func() { wc.fail = nil })
	h.recordingIndex(ctx)
	waitIndexIdle(t, h)
	es, _ := h.recordingIndex(ctx)
	if got := indexPaths(es); !contains(got, "/b/new.ts") || contains(got, "/b/two.ts") {
		t.Fatalf("stale after recovery: %v", got)
	}
}
