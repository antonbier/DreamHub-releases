package hubs

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
)

// V2 N-01: a continuation chain keeps one sort basis, whatever the library's refresh does between two pages.

// gatedBoxes is the fixture's file side whose library read waits until the test lets it through.
type gatedBoxes struct {
	*folderBoxes
	release chan struct{}
}

func (g *gatedBoxes) LibraryRecordings(ctx context.Context) ([]boxmatch.Recording, bool) {
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, false
	}
	return g.folderBoxes.LibraryRecordings(ctx)
}

func (f *fixture) waitRefreshDone(t *testing.T) {
	t.Helper()
	for i := 0; i < 500; i++ {
		f.e.hub.boxes.mu.Lock()
		n := len(f.e.hub.boxes.running)
		f.e.hub.boxes.mu.Unlock()
		st, _ := f.e.hub.Index.BoxState(box.With(context.Background(), "main"), "main")
		if n == 0 && st.SyncedAt != 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the background refresh did not finish")
}

func TestTVFoldersRefreshBetweenPagesLosesNothing(t *testing.T) {
	for _, sortBy := range []string{"new", "old", "az", "za"} {
		t.Run(sortBy, func(t *testing.T) {
			f := newColdFolderFixture(t)
			g := &gatedBoxes{folderBoxes: f.fb, release: make(chan struct{})}
			f.e.hub.Recordings = g
			loc := tvFolderRootID(fixRoot)
			seen := map[string]int{}
			q := url.Values{"loc": {loc}, "path": {"Big"}, "sort": {sortBy}, "n": {"40"}}
			code, p, body := f.call(t, q.Encode())
			if code != 200 || p.Next == "" {
				t.Fatalf("first page: %d %.100s", code, body)
			}
			for _, it := range p.Items {
				seen[pathOfKey(it.K)]++
			}
			close(g.release)
			f.waitRefreshDone(t)
			for p.Next != "" {
				q.Set("after", p.Next)
				code, p, body = f.call(t, q.Encode())
				if code != 200 {
					t.Fatalf("%d %.100s", code, body)
				}
				for _, it := range p.Items {
					seen[pathOfKey(it.K)]++
				}
			}
			if len(seen) != 320 {
				t.Errorf("%d distinct recordings reached, want 320", len(seen))
			}
			for k, n := range seen {
				if n != 1 {
					t.Errorf("%s listed %d times", k, n)
				}
			}
		})
	}
}

// pathOfKey is the file path of a key "<box>:<ref>#<path>": the ref changes when the index learns a file.
func pathOfKey(k string) string {
	_, p, _ := strings.Cut(k, "#")
	return p
}

// A warm chain whose index snapshot changed what orders the folder is restarted (reset), not continued at a
// position that no longer means the same lines.
func TestTVFoldersWarmChainRestartsWhenTheIndexReorders(t *testing.T) {
	f := newFolderFixture(t)
	loc := tvFolderRootID(fixRoot)
	q := url.Values{"loc": {loc}, "path": {"Big"}, "sort": {"new"}, "n": {"40"}}
	_, p, _ := f.call(t, q.Encode())
	if p.Next == "" {
		t.Fatal("no second page")
	}
	next := p.Next
	// the library learns other dates for the folder
	ctx := box.With(context.Background(), "main")
	recs := f.fb.recs["main"]
	for i := range recs {
		if strings.HasPrefix(recs[i].Path, fixRoot+"/Big/") {
			recs[i].Time = 90000 - recs[i].Time
		}
	}
	f.e.setNow(time.Date(2026, 11, 17, 13, 0, 0, 0, time.UTC))
	f.e.hub.syncBox(ctx, "main")
	q.Set("after", next)
	code, p, body := f.call(t, q.Encode())
	if code != 200 || !strings.Contains(body, `"reset":true`) {
		t.Fatalf("the chain is not restarted: %d %.200s", code, body)
	}
	if p.Next == "" || len(p.Items) != 40 {
		t.Errorf("a restart answers the first page of the folder: %d items", len(p.Items))
	}
	// an unchanged index continues normally
	q.Set("after", p.Next)
	if _, p2, body := f.call(t, q.Encode()); strings.Contains(body, "reset") || len(p2.Items) != 40 {
		t.Errorf("continuation after the restart: %.200s", body)
	}
}
