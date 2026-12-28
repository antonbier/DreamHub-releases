package hubs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg" // the cover files are read for their size
	_ "image/png"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// The cover file next to a recording ("<base>.jpg", put there by another plugin or by "Save
// covers") as a picture of the TV Library (docs/PLAN_METADATA_SOURCES.md, S1). The library asks
// for it by the recording's path from its own index; every time the path is checked against the
// box's recording folders again (links, a stem another video shares, a file that was replaced).

// maxCoverPixels (a variable for the test) bounds a cover before it is decoded: a bogus file must not cost the box its memory.
var maxCoverPixels = 24_000_000

// rootsTTL is how long a box's recording folders are kept: the TV asks for a page of covers at once.
const rootsTTL = 30 * time.Second

type rootsEntry struct {
	at    time.Time
	roots []string
}

var (
	rootsMu    sync.Mutex
	rootsCache = map[string]rootsEntry{}
)

// rootsFast is roots with a short memory per box.
func (h *Media) rootsFast(ctx context.Context) ([]string, error) {
	key := box.Key(ctx)
	rootsMu.Lock()
	e, ok := rootsCache[key]
	rootsMu.Unlock()
	if ok && time.Since(e.at) < rootsTTL {
		return e.roots, nil
	}
	roots, err := h.roots(ctx)
	if err != nil {
		return nil, err
	}
	rootsMu.Lock()
	rootsCache[key] = rootsEntry{at: time.Now(), roots: roots}
	rootsMu.Unlock()
	return roots, nil
}

// localCoverFile is the picture file next to the recording at recPath, or "": only on the box DreamHub
// runs on, only a recording (.ts) below the recording folders, only a regular file of a sane size.
func (h *Media) localCoverFile(ctx context.Context, recPath string) string {
	if h.FS == nil {
		return ""
	}
	roots, err := h.rootsFast(ctx)
	if err != nil || len(roots) == 0 || !onBox(ctx, h.FS, roots) {
		return ""
	}
	p, err := recfs.CleanIn(h.FS, recPath, roots)
	if err != nil || !strings.HasSuffix(p, ".ts") {
		return ""
	}
	file := recfs.OwnCover(h.FS, p)
	if file == "" {
		return ""
	}
	if fi, err := h.FS.Lstat(file); err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxCoverBytes {
		return ""
	}
	return file
}

// HasLocalCover reports whether the recording has a cover file of its own (a look at the file system, no read).
func (h *Media) HasLocalCover(ctx context.Context, recPath string) bool {
	ok, _ := guarded(coverGuard, ctx, box.Key(ctx), func() bool { return h.localCoverFile(ctx, recPath) != "" })
	return ok
}

// LocalCover reads the cover file of the recording, bounded in bytes and in pixels, and says which version of it
// this is (size and time: a replaced file is another picture). false when there is none or it is no picture.
func (h *Media) LocalCover(ctx context.Context, recPath string) ([]byte, string, bool) {
	type res struct {
		b       []byte
		version string
		ok      bool
	}
	r, ok := guarded(coverGuard, ctx, box.Key(ctx), func() res {
		b, v, ok := h.localCover(ctx, recPath)
		return res{b, v, ok}
	})
	if !ok {
		return nil, "", false
	}
	return r.b, r.version, r.ok
}

func (h *Media) localCover(ctx context.Context, recPath string) ([]byte, string, bool) {
	file := h.localCoverFile(ctx, recPath)
	if file == "" {
		return nil, "", false
	}
	fi, err := h.FS.Lstat(file)
	if err != nil {
		return nil, "", false
	}
	var b []byte
	if o, ok := h.FS.(recfs.Opener); ok {
		f, err := o.Open(file)
		if err != nil {
			return nil, "", false
		}
		defer f.Close()
		if b, err = io.ReadAll(io.LimitReader(f, maxCoverBytes+1)); err != nil {
			return nil, "", false
		}
	} else if b, err = h.FS.ReadFile(file); err != nil {
		return nil, "", false
	}
	if len(b) == 0 || len(b) > maxCoverBytes {
		return nil, "", false
	}
	// Only real pictures, by content, and of a size that is decoded safely.
	if ct := detectPicture(b); ct == "" {
		return nil, "", false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxCoverPixels {
		return nil, "", false
	}
	return b, fmt.Sprintf("%d|%d", fi.Size(), fi.ModTime().UnixNano()), true
}

// detectPicture is "image/jpeg" or "image/png" for the bytes, else "".
func detectPicture(b []byte) string {
	switch ct := http.DetectContentType(b); ct {
	case "image/jpeg", "image/png":
		return ct
	}
	return ""
}

// LocalCoverPaths says, for a list of recordings, which of them have a cover file of their own: the folders are
// read once each (a list of the TV's Recordings page is up to 300 recordings in a few folders), no file is opened.
func (h *Media) LocalCoverPaths(ctx context.Context, recPaths []string) map[string]bool {
	out, ok := guarded(coverGuard, ctx, box.Key(ctx), func() map[string]bool { return h.localCoverPaths(ctx, recPaths) })
	if !ok || out == nil {
		return map[string]bool{}
	}
	return out
}

func (h *Media) localCoverPaths(ctx context.Context, recPaths []string) map[string]bool {
	out := map[string]bool{}
	if h.FS == nil || len(recPaths) == 0 {
		return out
	}
	roots, err := h.rootsFast(ctx)
	if err != nil || len(roots) == 0 || !onBox(ctx, h.FS, roots) {
		return out
	}
	byDir := map[string][]string{}
	clean := map[string]string{}
	for _, p := range recPaths {
		c, err := recfs.CleanIn(h.FS, p, roots)
		if err != nil || !strings.HasSuffix(c, ".ts") {
			continue
		}
		clean[p] = c
		byDir[path.Dir(c)] = append(byDir[path.Dir(c)], p)
	}
	for dir, ps := range byDir {
		files := recfs.CoverFiles(h.FS, dir)
		for _, p := range ps {
			if _, ok := files[recfs.Base(clean[p])]; ok {
				out[p] = true
			}
		}
	}
	return out
}
