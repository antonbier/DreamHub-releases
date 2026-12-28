package hubs

import (
	"context"
	"net/url"
	"sync/atomic"
	"testing"
)

// countingRoots counts how often the locations are looked up.
type countingRoots struct {
	*folderBoxes
	lookups atomic.Int32
}

func (c *countingRoots) FolderRoots(ctx context.Context) ([]string, bool) {
	c.lookups.Add(1)
	return c.folderBoxes.FolderRoots(ctx)
}

// R2-05 residual: a request that is wrong in itself is refused before the locations are looked up (the lookup may ask
// WebControl).
func TestTVFoldersSyntaxIsCheckedBeforeTheLocationLookup(t *testing.T) {
	f := newFolderFixture(t)
	c := &countingRoots{folderBoxes: f.fb}
	f.e.hub.Recordings = c
	loc := tvFolderRootID(fixRoot)
	for name, q := range map[string]url.Values{
		"dotdot":      {"loc": {loc}, "path": {"../bad"}},
		"dot":         {"loc": {loc}, "path": {"a/./b"}},
		"empty seg":   {"loc": {loc}, "path": {"a//b"}},
		"slash start": {"loc": {loc}, "path": {"/a"}},
		"slash end":   {"loc": {loc}, "path": {"a/"}},
		"hidden":      {"loc": {loc}, "path": {"a/.h"}},
		"nul":         {"loc": {loc}, "path": {"a\x00b"}},
		"sort":        {"loc": {loc}, "sort": {"sideways"}},
		"n":           {"loc": {loc}, "n": {"zero"}},
		"cursor":      {"loc": {loc}, "after": {"!!not base64!!"}},
		"cursor json": {"loc": {loc}, "after": {"e30"}}, // {} : decodes, but binds to nothing
	} {
		before := c.lookups.Load()
		code, _, body := f.call(t, q.Encode())
		if code != 400 {
			t.Errorf("%s: %d %.80s, want 400", name, code, body)
		}
		if n := c.lookups.Load() - before; n != 0 {
			t.Errorf("%s: %d location lookups for a request that is wrong in itself", name, n)
		}
	}
	// a clean request still works and does look the locations up
	if code, _, _ := f.call(t, url.Values{"loc": {loc}}.Encode()); code != 200 {
		t.Errorf("clean request: %d", code)
	}
}
