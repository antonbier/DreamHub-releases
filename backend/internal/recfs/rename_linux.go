//go:build linux

package recfs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to and fails with ErrTargetExists when anything
// is there: the check and the rename are one step in the kernel (RENAME_NOREPLACE),
// so a file that appears at the last instant (another client of a share) is not
// overwritten. A file system that does not know the flag (some network and FAT
// systems answer EINVAL, an old kernel ENOSYS) falls back to a look first.
func renameNoReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST):
		return ErrTargetExists
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.ENOTSUP):
		return renameAfterLook(from, to)
	}
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
