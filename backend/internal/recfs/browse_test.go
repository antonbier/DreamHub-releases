package recfs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"testing"
)

func TestListFolder_OneLevelNoRecursion(t *testing.T) {
	m := NewMem(map[string]string{
		"/media/hdd/movie/a.ts":              "x",
		"/media/hdd/movie/b.MP4":             "x",
		"/media/hdd/movie/c.mkv":             "x",
		"/media/hdd/movie/d.ts.trash":        "x",
		"/media/hdd/movie/e.ts.meta":         "x",
		"/media/hdd/movie/f.jpg":             "x",
		"/media/hdd/movie/.hidden.ts":        "x",
		"/media/hdd/movie/Serie/ep1.ts":      "x",
		"/media/hdd/movie/Serie/Deep/ep2.ts": "x",
		"/media/hdd/movie/.Trash/g.ts":       "x",
	})
	l, err := ListFolder(m, "/media/hdd/movie", "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(l.Dirs, []string{"Serie"}) {
		t.Errorf("dirs %v", l.Dirs)
	}
	got := map[string]string{}
	for _, f := range l.Files {
		got[f.Name] = f.Kind
	}
	want := map[string]string{"a.ts": "rec", "b.MP4": "video", "c.mkv": "video"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	l, err = ListFolder(m, "/media/hdd/movie", "Serie")
	if err != nil || len(l.Files) != 1 || !reflect.DeepEqual(l.Dirs, []string{"Deep"}) {
		t.Errorf("sub folder: %+v %v", l, err)
	}
}

func TestListFolder_RefusesBadPaths(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/S/a.ts": "x", "/media/hdd/movie/.h/a.ts": "x"})
	for _, rel := range []string{"..", "../x", "S/../..", "/etc", ".h", "S//x", "S/./x", "a\x00b", "S/.."} {
		if _, err := ListFolder(m, "/media/hdd/movie", rel); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("%q: want ErrOutsideFolders, got %v", rel, err)
		}
	}
	if _, err := ListFolder(m, "/media/hdd/movie", "Nope"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing folder is ErrNotExist, got %v", err)
	}
}

func TestListFolder_LinksAreNeitherListedNorFollowed(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "movie")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{root, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(outside, "secret.ts"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "real.ts"), []byte("x"), 0o644)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("no symlinks:", err)
	}
	os.Symlink(filepath.Join(outside, "secret.ts"), filepath.Join(root, "l.ts"))
	l, err := ListFolder(OS{}, root, "")
	if err != nil || len(l.Dirs) != 0 || len(l.Files) != 1 || l.Files[0].Name != "real.ts" {
		t.Fatalf("links must not be listed: %+v %v", l, err)
	}
	if _, err := ListFolder(OS{}, root, "link"); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("a linked folder must be refused, got %v", err)
	}
}

// linkFS makes chosen paths look like symbolic links.
type linkFS struct {
	FS
	links map[string]bool
}

type linkInfo struct{ fs.FileInfo }

func (linkInfo) Mode() fs.FileMode { return fs.ModeSymlink | 0o777 }
func (linkInfo) IsDir() bool       { return false }

func (l linkFS) Lstat(name string) (fs.FileInfo, error) {
	fi, err := l.FS.Lstat(name)
	if err == nil && l.links[name] {
		return linkInfo{fi}, nil
	}
	return fi, err
}

func TestResolveFile(t *testing.T) {
	roots := []string{"/media/hdd/movie", "/mnt/nas/movie/"}
	m := NewMem(map[string]string{
		"/media/hdd/movie/a.ts":         "x",
		"/media/hdd/movie/S/b.mkv":      "x",
		"/mnt/nas/movie/c.MP4":          "x",
		"/media/hdd/movie/note.txt":     "x",
		"/media/hdd/movie/.h/d.ts":      "x",
		"/media/hdd/movie/.hid.ts":      "x",
		"/media/hdd/movie/link/e.ts":    "x",
		"/media/hdd/movie/real.ts":      "x",
		"/etc/passwd.ts":                "x",
		"/media/hdd/movie2/outside.ts":  "x",
		"/media/hdd/movie/Dir.ts/f.txt": "x",
	})
	fsys := linkFS{FS: m, links: map[string]bool{"/media/hdd/movie/link": true, "/media/hdd/movie/real.ts": true}}
	for _, c := range []struct{ p, kind string }{
		{"/media/hdd/movie/a.ts", "rec"},
		{"/media/hdd/movie/S/b.mkv", "video"},
		{"/mnt/nas/movie/c.MP4", "video"},
		{"/media/hdd/movie//S/../a.ts", "rec"},
	} {
		got, kind, err := ResolveFile(fsys, c.p, roots)
		if err != nil || kind != c.kind || got != path.Clean(c.p) {
			t.Errorf("%s: %q %q %v", c.p, got, kind, err)
		}
	}
	for _, p := range []string{
		"/media/hdd/movie/note.txt",       // not a video
		"/media/hdd/movie/.h/d.ts",        // hidden folder
		"/media/hdd/movie/.hid.ts",        // hidden file
		"/media/hdd/movie/link/e.ts",      // through a link
		"/media/hdd/movie/real.ts",        // the file itself is a link
		"/etc/passwd.ts",                  // outside every location
		"/media/hdd/movie2/outside.ts",    // a sibling of a location
		"/media/hdd/movie/../../etc/x.ts", // traversal
		"/media/hdd/movie/Dir.ts",         // a folder with a file's name
		"/media/hdd/movie",                // the location itself
	} {
		if got, _, err := ResolveFile(fsys, p, roots); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("%s: %q %v, want ErrOutsideFolders", p, got, err)
		}
	}
	if _, _, err := ResolveFile(fsys, "/media/hdd/movie/gone.ts", roots); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
}

// R2-01: the location itself must be a real folder, for reads and for exact-file actions.

func TestListFolder_RefusesALinkedRoot(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/x.ts": "x", "/media/hdd/movie/S/y.ts": "x"})
	fsys := linkFS{FS: m, links: map[string]bool{"/media/hdd/movie": true}}
	for _, root := range []string{"/media/hdd/movie", "/media/hdd/movie/"} {
		for _, rel := range []string{"", "S"} {
			if _, err := ListFolder(fsys, root, rel); !errors.Is(err, ErrOutsideFolders) {
				t.Errorf("root %q rel %q: want ErrOutsideFolders, got %v", root, rel, err)
			}
		}
	}
}

func TestListFolder_RefusesALinkedRootOnDisk(t *testing.T) {
	tmp := t.TempDir()
	real, sibling := filepath.Join(tmp, "real"), filepath.Join(tmp, "sibling")
	os.MkdirAll(real, 0o755)
	os.MkdirAll(sibling, 0o755)
	os.WriteFile(filepath.Join(sibling, "x.ts"), []byte("x"), 0o644)
	root := filepath.Join(tmp, "movie")
	if err := os.Symlink(sibling, root); err != nil {
		t.Skip("no symlinks:", err)
	}
	for _, r := range []string{root, root + "/"} {
		if _, err := ListFolder(OS{}, r, ""); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("root %q: want ErrOutsideFolders, got %v", r, err)
		}
		if _, _, err := ResolveFile(OS{}, filepath.Join(root, "x.ts"), []string{r}); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("resolve under root %q: want ErrOutsideFolders, got %v", r, err)
		}
	}
}

func TestResolveFile_RefusesALinkedRoot(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/x.ts": "x"})
	fsys := linkFS{FS: m, links: map[string]bool{"/media/hdd/movie": true}}
	for _, root := range []string{"/media/hdd/movie", "/media/hdd/movie/"} {
		if _, _, err := ResolveFile(fsys, "/media/hdd/movie/x.ts", []string{root}); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("root %q: want ErrOutsideFolders, got %v", root, err)
		}
	}
}

// swapFS turns the root into a link once the directory read has started: a swap after the checks.
type swapFS struct {
	FS
	root    string
	swapped bool
}

func (s *swapFS) ReadDir(name string) ([]fs.DirEntry, error) {
	e, err := s.FS.ReadDir(name)
	s.swapped = true
	return e, err
}

func (s *swapFS) Lstat(name string) (fs.FileInfo, error) {
	fi, err := s.FS.Lstat(name)
	if err == nil && s.swapped && name == s.root {
		return linkInfo{fi}, nil
	}
	return fi, err
}

func TestListFolder_RootSwappedDuringTheReadIsRefused(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/x.ts": "x"})
	if _, err := ListFolder(&swapFS{FS: m, root: "/media/hdd/movie"}, "/media/hdd/movie", ""); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("a root linked during the read: want ErrOutsideFolders, got %v", err)
	}
}

// G2e (R2-01 residual): every traversed component is checked, not only the root and the last folder.

// hookFS runs fn once, right before the first ReadDir of name.
type hookFS struct {
	FS
	name string
	fn   func()
	done bool
}

func (h *hookFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == h.name && !h.done {
		h.done = true
		h.fn()
	}
	return h.FS.ReadDir(name)
}

func TestListFolder_MiddleComponentSwappedBeforeTheReadIsRefused(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "movie")
	os.MkdirAll(filepath.Join(root, "a", "b"), 0o755)
	os.MkdirAll(filepath.Join(tmp, "other", "b"), 0o755)
	os.WriteFile(filepath.Join(tmp, "other", "b", "outside.ts"), []byte("x"), 0o644)
	h := &hookFS{FS: OS{}, name: filepath.Join(root, "a", "b"), fn: func() {
		os.Rename(filepath.Join(root, "a"), filepath.Join(root, "a.old"))
		os.Symlink(filepath.Join(tmp, "other"), filepath.Join(root, "a"))
	}}
	l, err := ListFolder(h, root, "a/b")
	if !h.done {
		t.Fatal("the hook did not run")
	}
	if !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("a middle component linked during the read: want ErrOutsideFolders, got %v (%v)", err, l.Files)
	}
}

func TestListFolder_LinkedParentOfTheRootIsRefusedOnDisk(t *testing.T) {
	tmp := t.TempDir()
	os.MkdirAll(filepath.Join(tmp, "real", "b"), 0o755)
	os.WriteFile(filepath.Join(tmp, "real", "b", "x.ts"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(tmp, "movie"), 0o755)
	if err := os.Symlink(filepath.Join(tmp, "real"), filepath.Join(tmp, "movie", "a")); err != nil {
		t.Skip("no symlinks:", err)
	}
	root := filepath.Join(tmp, "movie", "a", "b")
	if _, err := ListFolder(OS{}, root, ""); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("list under a root with a linked parent: want ErrOutsideFolders, got %v", err)
	}
	if _, _, err := ResolveFile(OS{}, filepath.Join(root, "x.ts"), []string{root}); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("resolve under a root with a linked parent: want ErrOutsideFolders, got %v", err)
	}
}

func TestResolveFile_MiddleComponentLinkedIsRefused(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/a/b/x.ts": "x"})
	for _, link := range []string{"/media/hdd", "/media/hdd/movie/a", "/media/hdd/movie/a/b"} {
		fsys := linkFS{FS: m, links: map[string]bool{link: true}}
		if _, _, err := ResolveFile(fsys, "/media/hdd/movie/a/b/x.ts", []string{"/media/hdd/movie"}); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("link at %s: want ErrOutsideFolders, got %v", link, err)
		}
		if _, err := ListFolder(fsys, "/media/hdd/movie", "a/b"); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("list, link at %s: want ErrOutsideFolders, got %v", link, err)
		}
	}
}

// A component swapped after the file was looked at: the files's path is looked at again.
type lateSwapFS struct {
	FS
	file, link string
	seen       bool
}

func (s *lateSwapFS) Lstat(name string) (fs.FileInfo, error) {
	fi, err := s.FS.Lstat(name)
	if name == s.file {
		s.seen = true
	}
	if err == nil && s.seen && name == s.link {
		return linkInfo{fi}, nil
	}
	return fi, err
}

func TestResolveFile_ComponentSwappedAfterTheFileCheckIsRefused(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/a/x.ts": "x"})
	fsys := &lateSwapFS{FS: m, file: "/media/hdd/movie/a/x.ts", link: "/media/hdd/movie/a"}
	if _, _, err := ResolveFile(fsys, "/media/hdd/movie/a/x.ts", []string{"/media/hdd/movie"}); !errors.Is(err, ErrOutsideFolders) {
		t.Errorf("want ErrOutsideFolders, got %v", err)
	}
}
