package hubs

import (
	"bytes"
	"crypto/sha256"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// PiconLinkRoots are the places a picon that is itself a symbolic link may point into (besides its own picon folder).
// Many picon packs make every logo a link into one pool, and the Merlin image's picon folder is a link too (reported by a
// Merlin user, see ARCHITECTURE.md). Only a real PNG of at most maxPiconBytes is ever served, whatever the link says.
var PiconLinkRoots = []string{"/data", "/usr/share/enigma2", "/media"}

const maxPiconBytes = 1 << 20

// piconFile is the file to read for the candidate path `p` in the picon folder `dir`: p itself when it is a regular file, or the
// real file behind a link when that is a regular file inside the folder (as the folder really is) or under a link root. It
// never follows a link out of those places and never accepts a dangling link, a loop, a folder or a device.
func piconFile(dir, p string) (string, bool) {
	fi, err := os.Lstat(p)
	if err != nil {
		return "", false
	}
	if fi.Mode().IsRegular() {
		return p, fi.Size() <= maxPiconBytes
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	real, err := filepath.EvalSymlinks(p) // every link of the chain, `..` included, is resolved before anything is compared
	if err != nil {
		return "", false
	}
	if !piconLinkAllowed(dir, real) {
		return "", false
	}
	rfi, err := os.Stat(real)
	if err != nil || !rfi.Mode().IsRegular() || rfi.Size() > maxPiconBytes {
		return "", false
	}
	return real, true
}

func piconLinkAllowed(dir, real string) bool {
	if d, err := filepath.EvalSymlinks(dir); err == nil && within(d, real) {
		return true
	}
	for _, root := range PiconLinkRoots {
		if r, err := filepath.EvalSymlinks(root); err == nil && within(r, real) {
			return true
		}
	}
	return false
}

// within: path lies inside root (both already free of links).
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// openPiconFile opens the file piconFile found, for reading and for counting alike: never through a link in the last place
// (O_NOFOLLOW) and never blocking (O_NONBLOCK, a pipe swapped in cannot hold the request). The open file must be a regular
// one of at most maxPiconBytes; when the candidate was a link, the open file itself is asked where it really is
// (/proc/self/fd) and must still be inside the allowed places, so a folder or link swapped in after the check gets nothing
// out. Without /proc nothing is served.
func openPiconFile(dir, p string) (*os.File, bool, bool) {
	path, ok := piconFile(dir, p)
	if !ok {
		return nil, false, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false, false
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxPiconBytes {
		f.Close()
		return nil, false, false
	}
	// where the open file really is: a plain candidate must be in its own folder (as the folder is now) or a link root, so a
	// subfolder swapped for a link after it was found gets nothing out; a linked one likewise
	now, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
	if err != nil || !piconLinkAllowed(dir, now) {
		f.Close()
		return nil, false, false
	}
	return f, path != p, true
}

// readPiconFile reads a picon: a real PNG of at most maxPiconBytes; a linked one must also decode completely and be small.
func readPiconFile(dir, p string) ([]byte, bool) {
	f, linked, ok := openPiconFile(dir, p)
	if !ok {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPiconBytes+1))
	if err != nil || len(b) > maxPiconBytes || http.DetectContentType(b) != "image/png" {
		return nil, false
	}
	if linked && !linkedPNGValid(b) {
		return nil, false
	}
	return b, true
}

// maxPiconSide: the longest side a linked picon may declare (the pictures of a picon pack are at most a few hundred pixels).
const maxPiconSide = 4000

// maxPiconPixels bounds what a linked picon may take to decode (a few hundred pixels a side is what picon packs have).
const maxPiconPixels = 1 << 20

// hasPiconFile: whether a picon is there to read (for counting many at once); a linked one passes the same test as serving.
func hasPiconFile(dir, p string) bool {
	f, linked, ok := openPiconFile(dir, p)
	if !ok {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return false
	}
	if !linked {
		return true
	}
	b, err := io.ReadAll(io.LimitReader(f, maxPiconBytes+1)) // the same test as serving, remembered per file so a bulk count reads each file once
	if err != nil || len(b) > maxPiconBytes {
		return false
	}
	return linkedPNGValid(b)
}

// linkedPNGValid: a linked picon must be a PNG that decodes completely and is small (a few hundred pixels a side is what picon
// packs have). The verdict is remembered per content (SHA-256 of the bytes), so a bulk count does not decode a file twice.
func linkedPNGValid(b []byte) bool {
	key := sha256.Sum256(b) // the bytes themselves decide, not the file's name, size or time
	linkedPNGMu.Lock()
	ok, seen := linkedPNGVerdict[key]
	linkedPNGMu.Unlock()
	if seen {
		return ok
	}
	ok = http.DetectContentType(b) == "image/png"
	if ok {
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		ok = err == nil && cfg.Width >= 1 && cfg.Height >= 1 && cfg.Width <= maxPiconSide && cfg.Height <= maxPiconSide && cfg.Width*cfg.Height <= maxPiconPixels
	}
	if ok {
		_, err := png.Decode(bytes.NewReader(b)) // a truncated or broken picture is no logo: the next candidate is tried
		ok = err == nil
	}
	linkedPNGMu.Lock()
	if len(linkedPNGVerdict) > 20000 {
		linkedPNGVerdict = map[[32]byte]bool{}
	}
	linkedPNGVerdict[key] = ok
	linkedPNGMu.Unlock()
	return ok
}

var (
	linkedPNGMu      sync.Mutex
	linkedPNGVerdict = map[[32]byte]bool{}
)
