package hubs

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// The Library's folder view reads the recording locations one folder at a time (docs/PLAN_TV_LIBRARY_FOLDERS.md, B1).
// A directory read cannot be stopped once it blocks on a sleeping share, so every read of a location runs under its
// own guard with a single slot: a stalled location answers "offline" for a while, never blocks the local ones and
// never piles up reads when the TV retries.

// folderState is the outcome of looking at one location.
type folderState int

const (
	folderOK      folderState = iota
	folderOffline             // the read did not finish in time, or failed
	folderGone                // the location is there, the folder inside it is not (any more)
	folderBad                 // the path is not one that may be read
	folderNoRoot              // the location itself does not exist here (not the box, or a mock)
)

// folderGuard: one read per location, a short limit; separate from the cover guard so covers and folders do not
// starve each other.
var folderGuard = &fsGuard{slots: 1}

// cleanRoot is the one spelling of a location ("/movie/" and "/movie" are the same place, so they share a guard slot).
func cleanRoot(r string) string { return path.Clean("/" + strings.TrimLeft(r, "/")) }

func folderKey(ctx context.Context, root string) string { return box.Key(ctx) + "|" + cleanRoot(root) }

// cleanRoots normalizes the locations and drops equivalent ones (the first spelling's place is kept).
func cleanRoots(roots []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range roots {
		c := cleanRoot(r)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// containingRoot is the most specific of the (clean) locations that p lies in, "" when none does: nested locations
// always resolve to the same one, whatever their order.
func containingRoot(roots []string, p string) string {
	best, clean := "", cleanRoot(p)
	for _, r := range roots {
		c := cleanRoot(r)
		if strings.HasPrefix(clean, c+"/") && len(c) > len(best) {
			best = c
		}
	}
	return best
}

// workerRoot is the location whose worker slot a read of dir takes: the most specific configured location that
// contains dir or is dir itself, so /movie/nas has one slot however it is reached (as a location, as a folder of
// /movie, or by a file in it). Without a match, or when the locations are unknown, the location asked for.
func (h *Media) workerRoot(ctx context.Context, fallback, dir string) string {
	roots, err := h.rootsFast(ctx)
	if err != nil {
		return fallback
	}
	best, clean := "", cleanRoot(dir)
	for _, r := range cleanRoots(roots) {
		if (clean == r || strings.HasPrefix(clean, r+"/")) && len(r) > len(best) {
			best = r
		}
	}
	if best == "" {
		return fallback
	}
	return best
}

// FolderRoots are the box's recording locations when this process can read them at all (on the box itself).
func (h *Media) FolderRoots(ctx context.Context) ([]string, bool) {
	if h.FS == nil || box.Remote(ctx) {
		return nil, false
	}
	roots, err := h.rootsFast(ctx)
	if err != nil || len(roots) == 0 {
		return nil, false
	}
	return cleanRoots(roots), true
}

// FolderDown says that the location did not answer a moment ago (no new read is started for it meanwhile).
func (h *Media) FolderDown(ctx context.Context, root string) bool {
	return folderGuard.isDown(folderKey(ctx, root))
}

// FolderProbe looks at the location only (one stat per component of its path, top down), not into it.
func (h *Media) FolderProbe(ctx context.Context, root string) folderState {
	root = cleanRoot(root) // an OS follows a link behind a trailing slash
	if h.FolderDown(ctx, root) {
		return folderOffline
	}
	st, ok := guarded(folderGuard, ctx, folderKey(ctx, root), func() folderState {
		// every component from the top down, like a listing: a location below a linked parent is not fine
		switch err := recfs.RealChain(h.FS, root); {
		case err == nil:
			return folderOK
		case errors.Is(err, recfs.ErrOutsideFolders):
			return folderBad // a linked location (or one below a link) is not read
		case errors.Is(err, fs.ErrNotExist):
			return folderNoRoot
		}
		return folderOffline
	})
	if !ok {
		return folderOffline
	}
	return st
}

// FolderRead reads one folder of a location (rel relative to it, "" = the top).
func (h *Media) FolderRead(ctx context.Context, root, rel string) (recfs.Listing, folderState) {
	root = cleanRoot(root)
	type res struct {
		l   recfs.Listing
		err error
	}
	key := h.workerRoot(ctx, root, path.Join(root, rel))
	if h.FolderDown(ctx, key) {
		return recfs.Listing{}, folderOffline
	}
	r, ok := guarded(folderGuard, ctx, folderKey(ctx, key), func() res {
		l, err := recfs.ListFolder(h.FS, root, rel)
		return res{l, err}
	})
	switch {
	case !ok:
		return recfs.Listing{}, folderOffline
	case r.err == nil:
		return r.l, folderOK
	case errors.Is(r.err, recfs.ErrOutsideFolders):
		return recfs.Listing{}, folderBad
	case errors.Is(r.err, fs.ErrNotExist):
		if rel == "" {
			return recfs.Listing{}, folderNoRoot
		}
		return recfs.Listing{}, folderGone
	}
	return recfs.Listing{}, folderOffline
}

// FolderFile checks one file of a location when it is used (play, mark, trash): see recfs.ResolveFile. The read runs
// under the guard of the location the path is in, so a sleeping share answers "offline" and nothing piles up.
func (h *Media) FolderFile(ctx context.Context, p string) (string, string, folderState) {
	if h.FS == nil || box.Remote(ctx) {
		return "", "", folderNoRoot
	}
	// The current locations, not the 30-second cache: a location removed in WebControl authorizes no new action.
	locs, err := h.roots(ctx)
	if err != nil || len(locs) == 0 {
		return "", "", folderNoRoot
	}
	roots := cleanRoots(locs)
	rootsMu.Lock()
	rootsCache[box.Key(ctx)] = rootsEntry{at: time.Now(), roots: locs}
	rootsMu.Unlock()
	root := containingRoot(roots, p)
	if root == "" || !strings.HasPrefix(p, "/") {
		return "", "", folderBad
	}
	root = h.workerRoot(ctx, root, path.Dir(p))
	if h.FolderDown(ctx, root) {
		return "", "", folderOffline
	}
	type res struct {
		clean, kind string
		err         error
	}
	r, ok := guarded(folderGuard, ctx, folderKey(ctx, root), func() res {
		c, k, err := recfs.ResolveFile(h.FS, p, roots)
		return res{c, k, err}
	})
	switch {
	case !ok:
		return "", "", folderOffline
	case r.err == nil:
		return r.clean, r.kind, folderOK
	case errors.Is(r.err, fs.ErrNotExist):
		return "", "", folderGone
	case errors.Is(r.err, recfs.ErrOutsideFolders):
		return "", "", folderBad
	}
	return "", "", folderOffline
}
