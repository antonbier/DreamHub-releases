package recfs

import (
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// FolderFile is one playable file in a folder: a recording ("rec", a .ts) or a plain video ("video", .mp4 / .mkv).
type FolderFile struct {
	Name string
	Kind string
}

// Listing is what ONE folder holds, one level: its sub-folders (sorted) and its playable files. No sizes, no times:
// those come from the index, or stay unknown (a stat of every file of a big share would be the cost of the read again).
type Listing struct {
	Dirs  []string
	Files []FolderFile
	// Covers is the base name (without ".ts") of every recording of this folder that surely has a cover picture of
	// its own, derived from the very entries the read returned: no second read, no other root touched.
	Covers map[string]bool
}

// VideoKind says what a file name is for the Library's folder view: "rec" for a recording, "video" for a plain
// MP4 / MKV, "" for everything else (sidecars, covers, the trash, hidden files).
func VideoKind(name string) string {
	if strings.HasPrefix(name, ".") {
		return ""
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".ts":
		return "rec"
	case ".mp4", ".mkv":
		return "video"
	}
	return ""
}

// realFolder says whether dir (a clean path) is a real folder, not a link: the location itself is checked this way,
// CleanIn and the segment walk only look at what is below it. A missing folder is the Lstat error (fs.ErrNotExist).
func realFolder(fsys FS, dir string) error {
	fi, err := fsys.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return ErrOutsideFolders
	}
	return nil
}

// realChain checks every component of dir (a clean absolute path) from the top down, the parents of a configured
// location included: none may be a link and all must be folders. Lstat sees only the last component of a name, so
// each one is looked at on its own. This narrows the window for a concurrent writer; it does not close it.
func realChain(fsys FS, dir string) error {
	var comps []string
	for d := dir; d != "/" && d != "."; d = path.Dir(d) {
		comps = append(comps, d)
	}
	for i := len(comps) - 1; i >= 0; i-- {
		if err := realFolder(fsys, comps[i]); err != nil {
			return err
		}
	}
	return nil
}

// RealChain is realChain for the probe of a location: every component of dir from the top down is a real folder.
// A missing one is fs.ErrNotExist, a link or a file ErrOutsideFolders.
func RealChain(fsys FS, dir string) error { return realChain(fsys, path.Clean(dir)) }

// ListFolder reads the folder rel (names relative to root, "" = the root itself) with one directory read: no
// recursion, nothing hidden, links neither listed nor followed. rel must be clean (no empty, "." or ".." segment, no
// hidden folder) and every folder on the way a real one: otherwise ErrOutsideFolders. A folder that is not there is
// fs.ErrNotExist.
func ListFolder(fsys FS, root, rel string) (Listing, error) {
	root = path.Clean("/" + strings.TrimLeft(root, "/"))
	dir := root
	if rel != "" {
		if strings.ContainsRune(rel, 0) || !utf8.ValidString(rel) { // raw bytes would meet a look-alike name
			return Listing{}, ErrOutsideFolders
		}
		for _, seg := range strings.Split(rel, "/") {
			if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
				return Listing{}, ErrOutsideFolders
			}
			dir = path.Join(dir, seg)
		}
	}
	if err := realChain(fsys, dir); err != nil {
		return Listing{}, err
	}
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return Listing{}, err
	}
	// The FS offers no directory-relative no-follow read, so look again after it: a component that was swapped for
	// a link while the read ran is refused, the entries are dropped.
	if err := realChain(fsys, dir); err != nil {
		return Listing{}, err
	}
	var l Listing
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") || !utf8.ValidString(n) {
			continue // hidden, or a name JSON cannot carry (it would share a key with another name)
		}
		if e.IsDir() { // false for a link
			l.Dirs = append(l.Dirs, n)
			continue
		}
		if !e.Type().IsRegular() {
			continue // links, devices, pipes
		}
		if k := VideoKind(n); k != "" {
			l.Files = append(l.Files, FolderFile{Name: n, Kind: k})
		}
	}
	for base := range coverFilesOf(dir, entries) {
		if l.Covers == nil {
			l.Covers = map[string]bool{}
		}
		l.Covers[base] = true
	}
	sort.Strings(l.Dirs)
	sort.Slice(l.Files, func(i, j int) bool { return l.Files[i].Name < l.Files[j].Name })
	return l, nil
}

// ResolveFile checks one file of the Library's folder view at the moment it is used: inside a configured location
// (after cleaning), no hidden segment, every folder on the way a real one, the file itself a regular file (never a
// link) of a kind the folder view lists. It returns the clean path and the kind ("rec" or "video"). A missing file is
// fs.ErrNotExist, anything else not allowed is ErrOutsideFolders.
func ResolveFile(fsys FS, p string, roots []string) (clean, kind string, err error) {
	clean, err = CleanIn(fsys, p, roots)
	if err != nil {
		return "", "", err
	}
	for _, r := range roots {
		root := path.Clean("/" + strings.TrimLeft(r, "/"))
		if !strings.HasPrefix(clean, root+"/") {
			continue
		}
		if err := realChain(fsys, path.Dir(clean)); err != nil {
			return "", "", err
		}
		for _, seg := range strings.Split(strings.TrimPrefix(clean, root+"/"), "/") {
			if strings.HasPrefix(seg, ".") {
				return "", "", ErrOutsideFolders
			}
		}
	}
	if !utf8.ValidString(clean) {
		return "", "", ErrOutsideFolders
	}
	kind = VideoKind(path.Base(clean))
	if kind == "" {
		return "", "", ErrOutsideFolders
	}
	fi, err := fsys.Lstat(clean)
	if err != nil {
		return "", "", err
	}
	if !fi.Mode().IsRegular() {
		return "", "", ErrOutsideFolders
	}
	// Again after the file was looked at: no component may have turned into a link meanwhile.
	if err := realChain(fsys, path.Dir(clean)); err != nil {
		return "", "", err
	}
	return clean, kind, nil
}
