package recfs

import (
	"errors"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Folders lists every folder below roots (the roots themselves first, then
// their folders sorted), for choosing where recordings go. Like Walk it
// follows no links and skips hidden folders; maxDepth and maxItems guard
// against runaway trees.
func Folders(fsys FS, roots []string, maxDepth, maxItems int) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > maxDepth || len(out) >= maxItems || seen[dir] {
			return
		}
		seen[dir] = true
		out = append(out, dir)
		entries, err := fsys.ReadDir(dir)
		if err != nil {
			return
		}
		var subs []string
		for _, e := range entries {
			// DirEntry.IsDir is false for a symlink: links aren't followed.
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				subs = append(subs, e.Name())
			}
		}
		sort.Slice(subs, func(i, j int) bool { return strings.ToLower(subs[i]) < strings.ToLower(subs[j]) })
		for _, s := range subs {
			walk(path.Join(dir, s), depth+1)
		}
	}
	for _, r := range roots {
		walk(path.Clean("/"+strings.TrimLeft(r, "/")), 0)
	}
	return out
}

// TargetDir checks a folder recordings are to be moved into and returns it
// cleaned: a recording folder itself or a folder below one. The part that
// exists must be real folders (no link, no file, nothing hidden); the part
// that does not exist yet is made on apply (MissingDirs), so each new name
// must be a valid name.
func TargetDir(fsys FS, dir string, roots []string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", ErrOutsideFolders
	}
	d := path.Clean("/" + strings.TrimLeft(dir, "/"))
	for _, r := range roots {
		root := path.Clean("/" + strings.TrimLeft(r, "/"))
		if d != root && !strings.HasPrefix(d, root+"/") {
			continue
		}
		if fi, err := fsys.Lstat(root); err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return "", ErrOutsideFolders
		}
		cur, missing := root, false
		for _, seg := range strings.Split(strings.TrimPrefix(strings.TrimPrefix(d, root), "/"), "/") {
			if seg == "" {
				continue
			}
			if strings.HasPrefix(seg, ".") {
				return "", ErrOutsideFolders
			}
			cur = path.Join(cur, seg)
			if !missing {
				fi, err := fsys.Lstat(cur)
				if err == nil {
					if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
						return "", ErrOutsideFolders
					}
					continue
				}
				missing = true
			}
			if v, err := ValidName(seg); err != nil || v != seg {
				return "", ErrInvalidName
			}
		}
		return d, nil
	}
	return "", ErrOutsideFolders
}

// ErrTooMany: a folder holds more than the limit Tree reads.
var ErrTooMany = errors.New("folder_too_big")

// File is one file found below a folder.
type File struct {
	Path string
	Size int64
}

// Tree lists everything below dir: its files (sorted by path) and its
// sub-folders deepest first, so removing in that order empties each folder
// before it is removed. Links are listed as files (removing one removes the
// link, never what it points at) and never followed. More than maxItems
// entries gives ErrTooMany.
func Tree(fsys FS, dir string, maxItems int) (files []File, dirs []string, err error) {
	var walk func(d string) error
	walk = func(d string) error {
		entries, err := fsys.ReadDir(d)
		if err != nil {
			return err
		}
		for _, e := range entries {
			full := path.Join(d, e.Name())
			if len(files)+len(dirs) >= maxItems {
				return ErrTooMany
			}
			if e.IsDir() { // false for a link
				if err := walk(full); err != nil {
					return err
				}
				dirs = append(dirs, full)
				continue
			}
			var size int64
			if fi, err := fsys.Lstat(full); err == nil {
				size = fi.Size()
			}
			files = append(files, File{Path: full, Size: size})
		}
		return nil
	}
	if err := walk(path.Clean(dir)); err != nil {
		return nil, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, dirs, nil
}

// RealDir is Clean for a folder of the recordings: below a recording folder
// (never one itself), and a real folder, not a link, at every step.
func RealDir(fsys FS, p string, roots []string) (string, error) {
	d, err := CleanIn(fsys, p, roots)
	if err != nil {
		return "", err
	}
	fi, err := fsys.Lstat(d)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return "", ErrOutsideFolders
	}
	return d, nil
}
