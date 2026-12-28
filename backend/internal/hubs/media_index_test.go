package hubs

import (
	"context"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"io/fs"
	"net/url"
	"os"
	"path"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// slowFS holds ReadDir until released, so a first index build stays running.
type slowFS struct {
	recfs.FS
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *slowFS) ReadDir(name string) ([]fs.DirEntry, error) {
	s.once.Do(func() { close(s.started) })
	<-s.release
	return s.FS.ReadDir(name)
}

func TestRecordingIndexConcurrentFirstCallersWait(t *testing.T) {
	wc := mock.New()
	roots, _ := wc.Locations(context.Background())
	mem := recfs.NewMem(map[string]string{path.Join(roots[0], "a.ts"): "x"})
	slow := &slowFS{FS: mem, started: make(chan struct{}), release: make(chan struct{})}
	h := &Media{WC: wc, FS: slow}

	type res struct {
		e  []indexEntry
		ok bool
	}
	first := make(chan res, 1)
	go func() { e, ok := h.recordingIndex(context.Background()); first <- res{e, ok} }()
	<-slow.started
	second := make(chan res, 1)
	go func() { e, ok := h.recordingIndex(context.Background()); second <- res{e, ok} }()
	select {
	case <-second:
		t.Fatal("second caller returned before the first build finished")
	case <-time.After(100 * time.Millisecond):
	}
	close(slow.release)
	for i, ch := range []chan res{first, second} {
		r := <-ch
		if !r.ok || len(r.e) != 1 {
			t.Fatalf("caller %d: ok=%v entries=%d", i, r.ok, len(r.e))
		}
	}
}

// Each box has its own index: one box's recordings never show up in
// another's search (docs/MULTIDEVICE_PLAN.md, M1).
func TestRecordingIndexIsPerBox(t *testing.T) {
	h := &Media{}
	a, b := h.index(box.With(context.Background(), "main")), h.index(box.With(context.Background(), "bedroom"))
	if a == b {
		t.Fatal("two boxes share one index")
	}
	if again := h.index(box.With(context.Background(), "main")); again != a {
		t.Error("a box's index must be stable")
	}
	if h.index(context.Background()) != a {
		t.Error("a context without a box means the first box")
	}
}

// A recording whose short text names no year gets the first line of the .eit's
// extended text ("(Drama, DEU 2022)") into the index, so the library can read
// the year from it; one whose short text has a year is not looked up.
func TestIndexReadsThePlotHeadFromTheEit(t *testing.T) {
	eitBytes, err := os.ReadFile("../../testdata/fixtures/mias_mantel.eit")
	if err != nil {
		t.Fatal(err)
	}
	mem := recfs.NewMem(map[string]string{
		"/media/hdd/movie/mias.ts":      "x",
		"/media/hdd/movie/mias.ts.meta": "1:0:0:0:0:0:0:0:0:0:\nMias Mantel\nDrama\n1767387780\n",
		"/media/hdd/movie/mias.eit":     string(eitBytes),
		"/media/hdd/movie/dated.ts":      "x",
		"/media/hdd/movie/dated.ts.meta": "1:0:0:0:0:0:0:0:0:0:\nDated\nDrama, USA 2011\n1767387780\n",
		"/media/hdd/movie/dated.eit":     string(eitBytes),
	})
	got := map[string]string{}
	for _, e := range walkRecordings(mem, []string{"/media/hdd/movie/"}) {
		got[e.Title] = e.More
	}
	if got["Mias Mantel"] != "(Drama, DEU 2022)" {
		t.Errorf("Mias Mantel: %q", got["Mias Mantel"])
	}
	if got["Dated"] != "" {
		t.Errorf("a short text with a year needs no .eit, got %q", got["Dated"])
	}
}

// W13: a recording found by search opens its details in its folder, not just the folder.
func TestMediaRecordingPathOpensTheRecording(t *testing.T) {
	got := mediaRecordingPath("/media/hdd/movie/", "/media/hdd/movie/Nebel über dem Hafen.ts")
	u, err := url.Parse(got)
	if err != nil || u.Path != "/media" {
		t.Fatalf("%q: %v", got, err)
	}
	if q := u.Query(); q.Get("dir") != "/media/hdd/movie/" || q.Get("open") != "/media/hdd/movie/Nebel über dem Hafen.ts" {
		t.Errorf("query %v", q)
	}
	if q, _ := url.Parse(mediaRecordingPath("", "/m/a.ts")); q.Query().Has("dir") {
		t.Error("an unknown folder must not send an empty dir")
	}
}
