package recfs

import (
	"errors"
	"path"
)

// Moving a recording is a rename, and a rename cannot cross file systems: a
// NAS share mounted below a recording folder (or listed as one) answers EXDEV
// only when the move is applied, after a preview that looked fine. So a move checks first that both ends are on the same mount.
// Copying across file systems is a later, separate step (ROADMAP.md).

// ErrOtherFilesystem: the target folder is on another file system (or mount)
// than the recording, so it cannot be moved there by renaming.
var ErrOtherFilesystem = errors.New("other_filesystem")

// Devicer is an FS that can tell which mount a path is on. Two paths with the
// same key are on the same mount; OS and Mem have it. An FS without it is
// taken as one file system.
type Devicer interface {
	MountKey(name string) (string, error)
}

// nearestExisting returns dir itself or its closest parent that exists (a
// move may make the folders on the way).
func nearestExisting(fsys FS, dir string) string {
	for {
		if fi, err := fsys.Lstat(dir); err == nil && fi.IsDir() {
			return dir
		}
		parent := path.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// CheckSameFS returns ErrOtherFilesystem when a file at from cannot be renamed
// into dir (which may not exist yet) because the two are on different mounts.
// A mount that cannot be read is treated as different: a share that went away
// leaves a bare mount point, and nothing should be written there.
func CheckSameFS(fsys FS, from, dir string) error {
	d, ok := fsys.(Devicer)
	if !ok {
		return nil
	}
	a, err := d.MountKey(path.Dir(from))
	if err != nil {
		return ErrOtherFilesystem
	}
	b, err := d.MountKey(nearestExisting(fsys, dir))
	if err != nil || a != b {
		return ErrOtherFilesystem
	}
	return nil
}

// CheckMovesSameFS checks every move of a plan (CheckSameFS on each), for the
// second look just before a move is applied.
func CheckMovesSameFS(fsys FS, moves []Move) error {
	for _, m := range moves {
		if err := CheckSameFS(fsys, m.From, path.Dir(m.To)); err != nil {
			return err
		}
	}
	return nil
}

// RealPather is an FS that can resolve links (OS); Mem has no links.
type RealPather interface {
	RealPath(name string) (string, error)
}

// Identity names where a folder really is: its mount and its resolved path,
// taken at the nearest folder that exists (a move may make the rest). A plan
// keeps it for both ends of every move and compares it again at apply, so a
// share that was unmounted, a mount that appeared, or a folder that became a
// link in between makes the plan stale instead of landing somewhere else.
// A folder that cannot be read gets an identity of its own ("unreadable"),
// which never equals a readable one.
func Identity(fsys FS, dir string) string {
	near := nearestExisting(fsys, dir)
	mount := "-"
	if d, ok := fsys.(Devicer); ok {
		k, err := d.MountKey(near)
		if err != nil {
			return "unreadable"
		}
		mount = k
	}
	real := near
	if r, ok := fsys.(RealPather); ok {
		p, err := r.RealPath(near)
		if err != nil {
			return "unreadable"
		}
		real = p
	}
	return mount + "|" + real
}
