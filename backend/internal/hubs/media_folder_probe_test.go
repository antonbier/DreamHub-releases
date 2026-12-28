package hubs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// H3 (W2-02): the probe of a location checks every component from the top down, like a listing does: a location
// below a linked parent is not "ok" when choosing it would be refused.
func TestFolderProbe_RefusesALocationBelowALinkedParent(t *testing.T) {
	resetFolderGuard(t, time.Second)
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real", "movie")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(filepath.Join(tmp, "real"), link); err != nil {
		t.Skip("no symlinks:", err)
	}
	h := &Media{WC: &locWC{locs: []string{real, filepath.Join(link, "movie")}}, FS: recfs.OS{}}
	ctx := box.With(context.Background(), "main")
	if st := h.FolderProbe(ctx, real); st != folderOK {
		t.Errorf("the real location: %v", st)
	}
	if st := h.FolderProbe(ctx, filepath.Join(link, "movie")); st != folderBad {
		t.Errorf("a location below a linked parent probes %v, want folderBad", st)
	}
	if st := h.FolderProbe(ctx, filepath.Join(tmp, "missing")); st != folderNoRoot {
		t.Errorf("a missing location: %v", st)
	}
}
