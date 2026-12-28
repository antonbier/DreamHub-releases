package hubs

import (
	"net/url"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// V2 N-02: what the route advertises (continuations, child paths) is usable at the limits it enforces.

func limitsFixture(t *testing.T, dirs string, names ...string) (*fixture, string) {
	f := newFolderFixture(t)
	files := map[string]string{}
	for _, n := range names {
		files[fixRoot+"/"+dirs+"/"+n] = "x"
	}
	f.fb.mem = recfs.NewMem(files)
	return f, tvFolderRootID(fixRoot)
}

func TestTVFoldersContinuationIsUsableAtThePathLimit(t *testing.T) {
	seg := strings.Repeat("d", 200)
	dirs := strings.Join([]string{seg, seg, seg, seg, seg, seg, seg, seg}, "/") // 1607 bytes
	f, loc := limitsFixture(t, dirs, "a.ts", "b.ts")
	q := url.Values{"loc": {loc}, "path": {dirs}, "n": {"1"}}
	code, p, body := f.call(t, q.Encode())
	if code != 200 || p.Next == "" {
		t.Fatalf("%d %.100s", code, body)
	}
	if len(p.Next) > tvFolderCursorMax {
		t.Fatalf("the continuation is %d characters, the route accepts %d", len(p.Next), tvFolderCursorMax)
	}
	q.Set("after", p.Next)
	if code, p2, body := f.call(t, q.Encode()); code != 200 || len(p2.Items) != 1 {
		t.Errorf("the continuation does not work: %d %.100s", code, body)
	}
}

// The worst case: the longest legal path and a file name of characters JSON escapes to six bytes.
func TestTVFoldersContinuationWorstCaseFits(t *testing.T) {
	seg := strings.Repeat("d", 250)
	dirs := strings.Join([]string{seg, seg, seg, seg, seg, seg, seg}, "/") // 1756 bytes
	hard := strings.Repeat("<", 250)
	f, loc := limitsFixture(t, dirs, hard+"1.ts", hard+"2.ts")
	q := url.Values{"loc": {loc}, "path": {dirs}, "n": {"1"}, "sort": {"az"}}
	code, p, body := f.call(t, q.Encode())
	if code != 200 || p.Next == "" {
		t.Fatalf("%d %.100s", code, body)
	}
	if len(p.Next) > tvFolderCursorMax {
		t.Fatalf("the continuation is %d characters", len(p.Next))
	}
	q.Set("after", p.Next)
	if code, _, body := f.call(t, q.Encode()); code != 200 {
		t.Errorf("%d %.100s", code, body)
	}
}

func TestTVFoldersAdvertisedChildrenAreOpenableOrMarked(t *testing.T) {
	// the deepest folder the route opens: 32 levels (31 slashes)
	deep := strings.TrimSuffix(strings.Repeat("x/", 32), "/")
	f, loc := limitsFixture(t, deep+"/y", "a.ts")
	code, p, body := f.call(t, url.Values{"loc": {loc}, "path": {deep}}.Encode())
	if code != 200 || len(p.Folders) != 1 {
		t.Fatalf("%d %.150s", code, body)
	}
	d := p.Folders[0]
	if !d.Boundary {
		t.Errorf("a child the route would refuse is not marked: %+v", d)
	}
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "path": {d.Path}}.Encode()); code == 200 && d.Boundary {
		t.Error("a marked boundary is openable")
	}
	// one level up the child can be opened and is not marked
	f2, loc2 := limitsFixture(t, strings.Repeat("x/", 30)+"x/y", "a.ts")
	_, p, _ = f2.call(t, url.Values{"loc": {loc2}, "path": {strings.TrimSuffix(strings.Repeat("x/", 31), "/")}}.Encode())
	if len(p.Folders) != 1 || p.Folders[0].Boundary {
		t.Fatalf("%+v", p.Folders)
	}
	if code, _, body := f2.call(t, url.Values{"loc": {loc2}, "path": {p.Folders[0].Path}}.Encode()); code != 200 {
		t.Errorf("an unmarked child is refused: %d %.100s", code, body)
	}
	// the byte limit as well
	seg := strings.Repeat("d", 250)
	long := strings.Join([]string{seg, seg, seg, seg, seg, seg, seg, seg}, "/") // 2023 bytes
	f3, loc3 := limitsFixture(t, long+"/"+strings.Repeat("e", 100), "a.ts")
	_, p, _ = f3.call(t, url.Values{"loc": {loc3}, "path": {long}}.Encode())
	if len(p.Folders) != 1 || !p.Folders[0].Boundary {
		t.Errorf("a child over the byte limit: %+v", p.Folders)
	}
}
