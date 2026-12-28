package hubs

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// T4b-01 (docs/REVIEW_TV_ROUND6.md): one configured location that does not exist (an unmounted share whose mount point
// was never made) must not switch the whole file index off. Only the index input is filtered; recfs.Available and every
// file-operation guard keep wanting all locations.

func missingFixture() (*mock.Client, *recfs.Mem, []string) {
	wc := mock.New()
	a, b, gone := "/media/hdd/movie", "/media/nas", "/media/missing"
	wc.Locs = []string{a, gone, b}
	mem := recfs.NewMem(map[string]string{
		path.Join(a, "20260101 2000 - Eins - Film.ts"):      "x",
		path.Join(a, "20260101 2000 - Eins - Film.ts.meta"): "1:0:0:0:0:0:0:0:0:0:\nEins\nText\n1767297600\n",
		path.Join(b, "20260102 2000 - Zwei - Film.ts"):      "x",
	})
	return wc, mem, wc.Locs
}

func indexPaths(es []indexEntry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Path)
	}
	return out
}

func TestIndexSkipsAMissingLocation(t *testing.T) {
	wc, mem, _ := missingFixture()
	h := &Media{WC: wc, FS: mem}
	es, ok := h.recordingIndex(context.Background())
	if !ok || len(es) != 2 {
		t.Fatalf("ok=%v entries=%v, want the two recordings of the existing locations", ok, indexPaths(es))
	}
}

// The file-operation guards stay as they were: with one location missing, nothing is moved, renamed or trashed.
func TestMissingLocationStillRefusesFileOperations(t *testing.T) {
	wc, mem, roots := missingFixture()
	h := &Media{WC: wc, FS: mem}
	if recfs.Available(mem, roots) {
		t.Fatal("recfs.Available must still want every location")
	}
	if h.fileOps(context.Background(), roots).Available {
		t.Fatal("fileOps must stay unavailable")
	}
	_, err := h.fileOpsRoots(context.Background())
	var pe *planError
	if !errors.As(err, &pe) || pe.Status != http.StatusConflict || pe.Code != CodeFileOpsUnavailable {
		t.Fatalf("fileOpsRoots = %v, want the file-operations-unavailable refusal", err)
	}
}

// Another error than "not there" (a stale share answering EIO, a link) is not a missing location: fall back as before.
type errLstatFS struct {
	recfs.FS
	bad string
	err error
}

func (f errLstatFS) Lstat(name string) (fs.FileInfo, error) {
	if strings.HasPrefix(name, f.bad) {
		return nil, f.err
	}
	return f.FS.Lstat(name)
}

func TestIndexFallsBackOnAnyOtherError(t *testing.T) {
	wc, mem, _ := missingFixture()
	h := &Media{WC: wc, FS: errLstatFS{FS: mem, bad: "/media/missing", err: &fs.PathError{Op: "lstat", Path: "/media/missing", Err: fs.ErrPermission}}}
	if es, ok := h.recordingIndex(context.Background()); ok {
		t.Fatalf("a permission error on a location must not be skipped, got %v", indexPaths(es))
	}
}

func TestIndexFallsBackWhenNoRootIsUsable(t *testing.T) {
	wc := mock.New()
	wc.Locs = []string{"/media/gone1", "/media/gone2"}
	h := &Media{WC: wc, FS: recfs.NewMem(nil)}
	if _, ok := h.recordingIndex(context.Background()); ok {
		t.Fatal("no usable location must fall back")
	}
}

// The set of usable roots changes inside the cache window: paths of a removed location must not survive.
func TestIndexRebuildsWhenTheSetOfUsableRootsChanges(t *testing.T) {
	wc, mem, _ := missingFixture()
	h := &Media{WC: wc, FS: mem}
	if es, _ := h.recordingIndex(context.Background()); len(es) != 2 {
		t.Fatalf("setup: %v", indexPaths(es))
	}
	wc.Locs = []string{"/media/hdd/movie", "/media/missing"} // the share is gone from the configuration
	es, ok := h.recordingIndex(context.Background())
	if !ok || len(es) != 1 || strings.HasPrefix(es[0].Path, "/media/nas") {
		t.Fatalf("ok=%v entries=%v, want only the remaining location", ok, indexPaths(es))
	}
	// and when the location itself disappears from disk while still configured
	wc.Locs = []string{"/media/hdd/movie", "/media/nas"}
	if es, _ := h.recordingIndex(context.Background()); len(es) != 2 {
		t.Fatalf("back again: %v", indexPaths(es))
	}
	mem.Remove("/media/nas/20260102 2000 - Zwei - Film.ts")
	es, ok = h.recordingIndex(context.Background())
	if len(es) != 1 {
		t.Fatalf("ok=%v after the location vanished: %v", ok, indexPaths(es))
	}
}
