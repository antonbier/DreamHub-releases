package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Round F, F5: findings R2-04 to R2-07 of docs/REVIEW_TV_ROUND2.md.

func (f *fixture) callAs(user store.User, query string) (int, folderPage, string) {
	ctx := box.With(context.Background(), "main")
	r := httptest.NewRequest("GET", "/x?"+query, nil).WithContext(httpx.WithUser(ctx, user))
	w := httptest.NewRecorder()
	http.HandlerFunc(f.e.hub.tvFolders).ServeHTTP(w, r)
	var p folderPage
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w.Code, p, w.Body.String()
}

// blockedCoverBoxes is the fixture's file side plus a library whose listing of all roots never returns (a sleeping NAS)
// and a cover side that counts its calls: the folder view must need neither.
type blockedCoverBoxes struct {
	*folderBoxes
	release chan struct{}
	syncs   atomic.Int32
	covers  atomic.Int32
}

func (c *blockedCoverBoxes) LibraryRecordings(ctx context.Context) ([]boxmatch.Recording, bool) {
	c.syncs.Add(1)
	select {
	case <-c.release:
	case <-ctx.Done():
	}
	return nil, false
}
func (c *blockedCoverBoxes) HasLocalCover(context.Context, string) bool {
	c.covers.Add(1)
	return false
}
func (c *blockedCoverBoxes) LocalCover(context.Context, string) ([]byte, string, bool) {
	c.covers.Add(1)
	return nil, "", false
}
func (c *blockedCoverBoxes) LocalCoverPaths(context.Context, []string) map[string]bool {
	c.covers.Add(1)
	return map[string]bool{}
}

// R2-04: a cold index and a root that never answers must not hold the folder read, and the cover lookup must not
// touch the roots again.
func TestTVFoldersColdIndexAndBlockedRootDoNotHoldTheRead(t *testing.T) {
	f := newColdFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{
		fixRoot + "/Clip.ts":  "x",
		fixRoot + "/Clip.jpg": "x",
		fixRoot + "/Solo.ts":  "x",
	})
	cb := &blockedCoverBoxes{folderBoxes: f.fb, release: make(chan struct{})}
	defer close(cb.release)
	f.e.hub.Recordings = cb
	loc := tvFolderRootID(fixRoot)
	done := make(chan folderPage, 1)
	go func() {
		_, p, _ := f.call(t, "loc="+loc)
		done <- p
	}()
	var p folderPage
	select {
	case p = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the folder read waits for the library's refresh of every root")
	}
	if len(p.Items) != 2 {
		t.Fatalf("both files are listed without the index: %+v", p.Items)
	}
	for _, it := range p.Items {
		if strings.HasSuffix(it.K, "/Clip.ts") != (it.I != "") {
			t.Errorf("the cover follows the directory entries (Clip has one, Solo none): %s %q", it.K, it.I)
		}
	}
	if n := cb.covers.Load(); n != 0 {
		t.Errorf("%d cover lookups outside the bounded read", n)
	}
	// the cold request starts the refresh: exactly one, and it is still running (released only at the end)
	for i := 0; i < 200 && cb.syncs.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := cb.syncs.Load(); n != 1 {
		t.Fatalf("%d refreshes started by the first cold request, want exactly 1", n)
	}
	// repeated cold requests do not pile up refreshes
	for i := 0; i < 5; i++ {
		f.call(t, "loc="+loc)
	}
	time.Sleep(50 * time.Millisecond)
	if n := cb.syncs.Load(); n != 1 {
		t.Errorf("%d refreshes started by cold requests, want exactly one", n)
	}
}
