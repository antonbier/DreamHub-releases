package hubs

import (
	"context"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"net/url"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// H7 (X2-01): a relative path that is not valid UTF-8 is refused with 404 before listing, so "d\xff" never lists the
// valid sibling "d�" (Codex's two requests).
func TestTVFoldersPathNotUTF8Is404(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{
		fixRoot + "/d\xff/x.ts": "x",
		fixRoot + "/d�/x.ts":    "x",
		fixRoot + "/d�/y.ts":    "x",
	})
	loc := tvFolderRootID(fixRoot)
	for _, p := range []string{"d\xff", "d�/\xff", "\xff"} {
		code, _, body := f.call(t, url.Values{"loc": {loc}, "path": {p}}.Encode())
		if code != 404 {
			t.Errorf("path %q: %d %.120s", p, code, body)
		}
	}
	if code, p, _ := f.call(t, url.Values{"loc": {loc}, "path": {"d�"}}.Encode()); code != 200 || len(p.Items) != 2 {
		t.Errorf("the valid sibling: %d %d", code, len(p.Items))
	}
}

// H7 (X2-01): an exact-file key path that is not valid UTF-8 is refused with 404 before resolution.
func TestFolderFileNotUTF8Is404(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{
		fixRoot + "/d\xff/x.ts": "x",
		fixRoot + "/d�/x.ts":    "x",
	})
	if _, _, st, _ := f.e.hub.folderFile(box.With(context.Background(), "main"), fixRoot+"/d\xff/x.ts"); st != 404 {
		t.Errorf("raw: %d", st)
	}
	if _, _, st, _ := f.e.hub.folderFile(box.With(context.Background(), "main"), fixRoot+"/d�/x.ts"); st != 0 {
		t.Errorf("valid: %d", st)
	}
}

// H7 (X2-02): the wire knows the location states "ok" and "offline" only; a location that does not exist is left out.
func TestTVFoldersMissingLocationIsOmitted(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.roots = []string{fixRoot, "/mnt/missing/movie", "/mnt/nas/movie"}
	f.fb.offline = map[string]bool{"/mnt/nas/movie": true}
	code, p, body := f.call(t, "")
	if code != 200 || len(p.Locations) != 2 {
		t.Fatalf("%d %.300s", code, body)
	}
	for _, l := range p.Locations {
		if l.State != "ok" && l.State != "offline" {
			t.Errorf("state %q", l.State)
		}
		if l.ID == tvFolderRootID("/mnt/missing/movie") {
			t.Errorf("the missing location is listed")
		}
	}
}
