package recfs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// H3 (W2-01): a name that is not valid UTF-8 cannot travel through JSON, so it would share a key, a cursor position
// or an exact-file action with another name. Such names stay out of the folder view altogether.
func TestListFolder_LeavesOutNamesThatAreNotUTF8(t *testing.T) {
	root := t.TempDir()
	bad := "a\xff.ts"
	for _, n := range []string{"a\xff.ts", "a�.ts", "z.ts", "a\xff.mp4"} {
		if err := os.WriteFile(filepath.Join(root, n), []byte("x"), 0o644); err != nil {
			t.Skip("file system takes no raw names:", err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "d\xfe"), 0o755); err != nil {
		t.Skip(err)
	}
	os.Mkdir(filepath.Join(root, "ok"), 0o755)
	l, err := ListFolder(OS{}, root, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range l.Files {
		names = append(names, f.Name)
	}
	if len(names) != 2 || names[0] != "a�.ts" || names[1] != "z.ts" {
		t.Errorf("files %q", names)
	}
	if len(l.Dirs) != 1 || l.Dirs[0] != "ok" {
		t.Errorf("dirs %q", l.Dirs)
	}
	// and no action reaches the raw file through its look-alike
	if _, _, err := ResolveFile(OS{}, filepath.Join(root, bad), []string{root}); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("a name that is not UTF-8 resolves: %v", err)
	}
	if c, _, err := ResolveFile(OS{}, filepath.Join(root, "a�.ts"), []string{root}); err != nil || c != filepath.Join(root, "a�.ts") {
		t.Errorf("the valid look-alike: %q %v", c, err)
	}
}

// H7 (X2-01): a relative path that is not valid UTF-8 is refused before anything is listed or resolved, so "d\xff" never
// reaches the valid sibling "d�" (Codex's two requests, on a real directory).
func TestListFolder_RefusesPathThatIsNotUTF8(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"d\xff", "d�"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Skip("file system takes no raw names:", err)
		}
		os.WriteFile(filepath.Join(root, d, "x.ts"), []byte("x"), 0o644)
	}
	if _, err := ListFolder(OS{}, root, "d\xff"); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("raw path listed: %v", err)
	}
	if l, err := ListFolder(OS{}, root, "d�"); err != nil || len(l.Files) != 1 {
		t.Errorf("the valid sibling: %v %v", l, err)
	}
	if _, _, err := ResolveFile(OS{}, filepath.Join(root, "d\xff", "x.ts"), []string{root}); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("raw file resolves: %v", err)
	}
	if _, _, err := ResolveFile(OS{}, filepath.Join(root, "d�", "x.ts"), []string{root}); err != nil {
		t.Errorf("valid sibling: %v", err)
	}
}
