package hubs

import (
	"context"
	"io/fs"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// F4 (R2-01 to R2-03): the real Media folder reads, with a changeable list of locations and a file system that can stall.

// locWC answers Locations from a list the test changes; every other call would panic (nil embedded client).
type locWC struct {
	webcontrol.Client
	mu   sync.Mutex
	locs []string
}

func (w *locWC) Locations(context.Context) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.locs...), nil
}

func (w *locWC) set(l ...string) { w.mu.Lock(); w.locs = l; w.mu.Unlock() }

// stallFS blocks every call below a path prefix while stalled, and counts the calls that got in.
type stallFS struct {
	recfs.FS
	prefix  string
	stalled bool
	gate    chan struct{}
	mu      sync.Mutex
	entered int
}

func (s *stallFS) hit(name string) {
	if s.stalled && strings.HasPrefix(name, s.prefix) {
		s.mu.Lock()
		s.entered++
		s.mu.Unlock()
		<-s.gate
	}
}
func (s *stallFS) Lstat(n string) (fs.FileInfo, error)     { s.hit(n); return s.FS.Lstat(n) }
func (s *stallFS) ReadDir(n string) ([]fs.DirEntry, error) { s.hit(n); return s.FS.ReadDir(n) }
func (s *stallFS) count() int                              { s.mu.Lock(); defer s.mu.Unlock(); return s.entered }

func resetFolderGuard(t *testing.T, limit time.Duration) {
	t.Helper()
	old := folderGuard
	folderGuard = &fsGuard{slots: 1, limit: limit}
	clear := func() {
		rootsMu.Lock()
		rootsCache = map[string]rootsEntry{}
		rootsMu.Unlock()
	}
	clear()
	t.Cleanup(func() { folderGuard = old; clear() })
}

func TestFolderFile_TrailingSlashRootSharesOneWorkerSlot(t *testing.T) {
	resetFolderGuard(t, 30*time.Millisecond)
	st := &stallFS{FS: recfs.NewMem(map[string]string{"/movie/x.ts": "x"}), prefix: "/movie", gate: make(chan struct{})}
	t.Cleanup(func() { close(st.gate) })
	wc := &locWC{locs: []string{"/movie/"}}
	h := &Media{WC: wc, FS: st}
	ctx := box.With(context.Background(), "main")
	roots, ok := h.FolderRoots(ctx)
	if !ok || len(roots) != 1 {
		t.Fatalf("roots %v %v", roots, ok)
	}
	st.stalled = true
	if got := h.FolderProbe(ctx, "/movie/"); got != folderOffline {
		t.Fatalf("probe of a stalled location: %v", got)
	}
	if _, _, got := h.FolderFile(ctx, "/movie/x.ts"); got != folderOffline {
		t.Errorf("an action on a stalled location: %v", got)
	}
	if _, got := h.FolderRead(ctx, "/movie", ""); got != folderOffline {
		t.Errorf("a read of a stalled location: %v", got)
	}
	if n := st.count(); n != 1 {
		t.Errorf("%d calls reached the stalled file system, want 1 (one slot per location)", n)
	}
}

func TestFolderRoots_EquivalentRootsAreOneAndClean(t *testing.T) {
	resetFolderGuard(t, time.Second)
	h := &Media{WC: &locWC{locs: []string{"/movie/", "/movie", "/mnt/nas/movie//"}}, FS: recfs.NewMem(nil)}
	roots, _ := h.FolderRoots(box.With(context.Background(), "main"))
	if want := []string{"/movie", "/mnt/nas/movie"}; !reflect.DeepEqual(roots, want) {
		t.Errorf("roots %v, want %v", roots, want)
	}
}

func TestContainingRoot_MostSpecificWins(t *testing.T) {
	roots := []string{"/mnt/a/movie", "/mnt/a", "/other"}
	for p, want := range map[string]string{
		"/mnt/a/movie/x.ts": "/mnt/a/movie",
		"/mnt/a/y.ts":       "/mnt/a",
		"/elsewhere/z.ts":   "",
	} {
		if got := containingRoot(roots, p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
}

func TestFolderFile_RemovedLocationAuthorizesNothing(t *testing.T) {
	resetFolderGuard(t, time.Second)
	mem := recfs.NewMem(map[string]string{"/movie/x.ts": "x", "/other/y.ts": "x"})
	wc := &locWC{locs: []string{"/movie", "/other"}}
	h := &Media{WC: wc, FS: mem}
	ctx := box.With(context.Background(), "main")
	if _, ok := h.FolderRoots(ctx); !ok { // primes the roots cache
		t.Fatal("no roots")
	}
	if _, _, st := h.FolderFile(ctx, "/movie/x.ts"); st != folderOK {
		t.Fatalf("a listed file: %v", st)
	}
	wc.set("/other") // removed in WebControl, files still mounted
	if _, _, st := h.FolderFile(ctx, "/movie/x.ts"); st != folderBad {
		t.Errorf("a file of a removed location: %v, want folderBad", st)
	}
	if _, _, st := h.FolderFile(ctx, "/other/y.ts"); st != folderOK {
		t.Errorf("a file of a remaining location: %v", st)
	}
}

func TestFolderProbe_RefusesALinkedRootAndCleansIt(t *testing.T) {
	resetFolderGuard(t, time.Second)
	mem := recfs.NewMem(map[string]string{"/movie/x.ts": "x"})
	h := &Media{WC: &locWC{locs: []string{"/movie/"}}, FS: linkedRootFS{mem}}
	ctx := box.With(context.Background(), "main")
	if st := h.FolderProbe(ctx, "/movie/"); st == folderOK {
		t.Error("a linked root probes as fine")
	}
	if _, _, st := h.FolderFile(ctx, "/movie/x.ts"); st != folderBad {
		t.Errorf("a file below a linked root: %v, want folderBad", st)
	}
}

// linkedRootFS reports "/movie" as a link, but follows it (like an OS does) when the name has a trailing slash.
type linkedRootFS struct{ recfs.FS }

type linkMode struct{ fs.FileInfo }

func (linkMode) Mode() fs.FileMode { return fs.ModeSymlink | 0o777 }
func (linkMode) IsDir() bool       { return false }

func (l linkedRootFS) Lstat(n string) (fs.FileInfo, error) {
	fi, err := l.FS.Lstat(strings.TrimSuffix(n, "/"))
	if err == nil && n == "/movie" {
		return linkMode{fi}, nil
	}
	return fi, err
}

// G2e (R2-02 residual): nested locations share one worker slot, whichever way the blocked one is reached.
func TestFolderRead_NestedLocationSharesTheMostSpecificWorker(t *testing.T) {
	resetFolderGuard(t, 30*time.Millisecond)
	st := &stallFS{FS: recfs.NewMem(map[string]string{"/movie/nas/x.ts": "x", "/movie/y.ts": "x"}), prefix: "/movie/nas", gate: make(chan struct{})}
	t.Cleanup(func() { close(st.gate) })
	h := &Media{WC: &locWC{locs: []string{"/movie", "/movie/nas"}}, FS: st}
	ctx := box.With(context.Background(), "main")
	if _, ok := h.FolderRoots(ctx); !ok {
		t.Fatal("no roots")
	}
	st.stalled = true
	if _, got := h.FolderRead(ctx, "/movie", "nas"); got != folderOffline {
		t.Fatalf("a read of the blocked nested folder via the parent location: %v", got)
	}
	if _, _, got := h.FolderFile(ctx, "/movie/nas/x.ts"); got != folderOffline {
		t.Errorf("an action in the blocked nested location: %v", got)
	}
	if _, got := h.FolderRead(ctx, "/movie/nas", ""); got != folderOffline {
		t.Errorf("a read of the blocked nested location itself: %v", got)
	}
	if n := st.count(); n != 1 {
		t.Errorf("%d calls reached the stalled file system, want 1", n)
	}
}
