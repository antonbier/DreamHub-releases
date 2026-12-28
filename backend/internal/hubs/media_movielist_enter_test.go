package hubs

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// movielistRecorder is the mock WebControl that records every /web/movielist the code under test sends.
type movielistRecorder struct {
	*mock.Client
	mu   sync.Mutex
	list int // movielist without a dirname
	locs int
	dirs []string // dirname values sent
}

func (r *movielistRecorder) MovieList(ctx context.Context) ([]webcontrol.Movie, error) {
	r.mu.Lock()
	r.list++
	r.mu.Unlock()
	return r.Client.MovieList(ctx)
}

func (r *movielistRecorder) MovieDir(ctx context.Context, dir string) (webcontrol.MovieFolder, error) {
	r.mu.Lock()
	r.dirs = append(r.dirs, dir)
	r.mu.Unlock()
	return r.Client.MovieDir(ctx, dir)
}

// D7: the library's read of a box on which DreamHub runs reads the folders itself. It never sends WebControl a
// /web/movielist without a dirname (enigma2 prints a getMovieSubdirs traceback for it and lists every recording) and
// never a dirname without a trailing slash.
func TestLibraryRecordingsOnTheBoxSendsNoMovielist(t *testing.T) {
	wc := &movielistRecorder{Client: mock.New()}
	h := &Media{WC: wc, FS: wc.FS}
	ctx := box.With(context.Background(), "main")
	for i := 0; i < 3; i++ {
		if _, ok := h.LibraryRecordings(ctx); !ok {
			t.Fatal("the recordings were not read")
		}
	}
	if wc.list != 0 {
		t.Errorf("%d /web/movielist without dirname sent while the folders can be read locally", wc.list)
	}
	for _, d := range wc.dirs {
		if !strings.HasPrefix(d, "/") || !strings.HasSuffix(d, "/") {
			t.Errorf("malformed dirname %q", d)
		}
	}
}

// D7: entering folders in the TV view (the folder page, the details route, the library's background refresh) sends
// WebControl no /web/movielist at all: the folders are read from the disk.
func TestTVFolderEnterSendsNoMovielist(t *testing.T) {
	f := newColdFolderFixture(t)
	wc := &movielistRecorder{Client: mock.New()}
	f.e.hub.Recordings = &Media{WC: wc, FS: wc.FS}
	for i := 0; i < 4; i++ {
		code, p, body := f.call(t, "")
		if code != 200 {
			t.Fatalf("%d %.200s", code, body)
		}
		for _, l := range p.Locations {
			f.call(t, "loc="+l.ID)
			f.call(t, "loc="+l.ID+"&path=Serien")
		}
	}
	f.waitRefreshDone(t)
	f.call(t, "")
	wc.mu.Lock()
	defer wc.mu.Unlock()
	t.Logf("locations calls: %d", wc.locs)
	if wc.list != 0 || len(wc.dirs) != 0 {
		t.Errorf("a folder enter sent %d movielist without dirname and dirnames %q", wc.list, wc.dirs)
	}
}

func (r *movielistRecorder) Locations(ctx context.Context) ([]string, error) {
	r.mu.Lock()
	r.locs++
	r.mu.Unlock()
	return r.Client.Locations(ctx)
}
