package hubs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/mediainfo"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// A prober that counts its calls and can be held, to see what the endpoint does
// with a queue of requests for one file.
type countingProber struct {
	calls   atomic.Int32
	release chan struct{}
}

func (p *countingProber) Probe(ctx context.Context, path string) (mediainfo.Info, error) {
	p.calls.Add(1)
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return mediainfo.Info{}, ctx.Err()
		}
	}
	return mediainfo.Info{Duration: 60, Streams: []mediainfo.Stream{}}, nil
}

func infoReq(h *Media, file string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.info(rec, httptest.NewRequest("GET", "/api/v1/media/info?path="+url.QueryEscape(file), nil))
	return rec
}

func TestInfo_OneProbePerFileEvenWithAQueue(t *testing.T) {
	wc := mock.New()
	wc.FS.Put(mock.Root+"Film.mp4", "video")
	p := &countingProber{release: make(chan struct{})}
	h := &Media{WC: wc, FS: wc.FS, Info: p}
	file := "/" + mock.Root + "Film.mp4"

	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = infoReq(h, file).Code
		}()
	}
	// The first request holds the slot; let it finish: the waiting ones find the answer.
	for p.calls.Load() == 0 {
	}
	close(p.release)
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Errorf("request %d: %d", i, c)
		}
	}
	if n := p.calls.Load(); n != 1 {
		t.Errorf("the file was probed %d times for 5 requests", n)
	}
	// Later again: the cache.
	infoReq(h, file)
	if n := p.calls.Load(); n != 1 {
		t.Errorf("a later request probed again: %d", n)
	}
	// A changed file (another size) is read again.
	wc.FS.Put(mock.Root+"Film.mp4", "a longer video")
	infoReq(h, file)
	if n := p.calls.Load(); n != 2 {
		t.Errorf("a changed file must be read again: %d", n)
	}
}
