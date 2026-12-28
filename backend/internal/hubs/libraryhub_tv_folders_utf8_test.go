package hubs

import (
	"net/url"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// H3 (W2-01): names that are not valid UTF-8 are left out of rows, totals, child folders and cursors, so two files
// never share a key or a cursor position (Codex's two cases: 61 ff 2e 74 73 beside z.ts, and a\xff.ts beside a�.ts).
func TestTVFoldersLeaveOutNamesThatAreNotUTF8(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{
		fixRoot + "/T/a\xff.ts":   "x",
		fixRoot + "/T/z.ts":       "x",
		fixRoot + "/T/b�.ts":      "x",
		fixRoot + "/T/b\xff.ts":   "x",
		fixRoot + "/T/d\xfe/k.ts": "x",
		fixRoot + "/T/ok/k.ts":    "x",
	})
	loc := tvFolderRootID(fixRoot)
	seen := map[string]bool{}
	var dirs []string
	after := ""
	for i := 0; i < 10; i++ {
		q := url.Values{"loc": {loc}, "path": {"T"}, "n": {"1"}, "sort": {"az"}}
		if after != "" {
			q.Set("after", after)
		}
		code, p, body := f.call(t, q.Encode())
		if code != 200 {
			t.Fatalf("%d %.200s", code, body)
		}
		for _, it := range p.Items {
			if seen[it.K] {
				t.Errorf("twice: %q", it.K)
			}
			seen[it.K] = true
		}
		for _, d := range p.Folders {
			dirs = append(dirs, d.Name)
		}
		if p.Next == "" {
			break
		}
		after = p.Next
	}
	if len(seen) != 2 {
		t.Errorf("walked %v", seen)
	}
	for _, bad := range []string{fixRoot + "/T/a\xff.ts", fixRoot + "/T/b\xff.ts"} {
		if _, _, err := recfs.ResolveFile(f.fb.mem, bad, []string{fixRoot}); err == nil {
			t.Errorf("%q resolves", bad)
		}
	}
}
