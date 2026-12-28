package hubs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// R2-04 residual: refreshBox (the library routes) and the folder view's background refresh share one admission per box.
func TestRefreshAdmissionIsSharedBetweenRefreshBoxAndTheFolderView(t *testing.T) {
	f := newColdFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{fixRoot + "/Clip.ts": "x"})
	cb := &blockedCoverBoxes{folderBoxes: f.fb, release: make(chan struct{})}
	f.e.hub.Recordings = cb
	ctx := box.With(context.Background(), "main")
	var wg sync.WaitGroup
	done := make(chan int, 3)
	for i := 0; i < 2; i++ { // two cold library requests
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.e.hub.refreshBox(ctx)
			done <- i
		}()
	}
	time.Sleep(100 * time.Millisecond)
	f.call(t, "loc="+tvFolderRootID(fixRoot)) // and the folder view
	f.call(t, "loc="+tvFolderRootID(fixRoot))
	time.Sleep(100 * time.Millisecond)
	if n := cb.syncs.Load(); n != 1 {
		t.Errorf("%d reads of the locations started for one box, want 1", n)
	}
	// a second caller does not wait for the first one's read: it uses the snapshot there is
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("a caller waits for a refresh another caller runs")
	}
	close(cb.release)
	wg.Wait()
	if n := cb.syncs.Load(); n != 1 {
		t.Errorf("%d reads after the release, want 1", n)
	}
}
