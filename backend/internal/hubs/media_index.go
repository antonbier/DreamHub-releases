package hubs

import (
	"context"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"io/fs"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/eit"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// The recording index: every recording below the recording folders, for
// MediaHub's search and the recordings view source — not just the top
// folder /web/movielist answers for. Walking every folder through
// WebControl takes ~40 s on the reference box and blocks enigma2 meanwhile
// (ARCHITECTURE.md), so the index reads the file system directly instead,
// which is only possible when DreamHub runs on the box itself
// (recfs.Available — the same condition as file operations). Off the box,
// callers fall back to the top folder. A configured location that does not
// exist is left out of the index (indexRoots); file operations still want all.
//
// Built in the background and kept for indexMaxAge; a file operation marks
// it stale, so a rename shows up in search right away.

const (
	indexMaxAge   = 10 * time.Minute
	indexMaxDepth = 6     // SerienRecorder's per-series folders are 1-2 deep
	indexMaxItems = 20000 // a runaway guard, far above any real disk
)

type indexEntry struct {
	Path   string // the .ts file
	Folder string // its folder, with a trailing slash
	Title  string
	Desc   string // .ts.meta line 3, cut to metaDescMax: what the library guesses a kind and a year from
	// More is the first line of the extended text in the recording's .eit
	// ("(Komödie, DEU 2023)": genre, country and year), only read when the
	// short text names no year; "" otherwise.
	More string
	// Short is the .eit's short text, read only for a recording whose .ts.meta has no guide text (an import): the
	// library takes a film's genre, country and year from it as a last look (boxmatch, S1c). Cut like Desc.
	Short string
	Time  int64 // from .ts.meta line 4 — never from the file name
	Size  int64
}

// metaDescMax bounds what the index holds of each recording's description.
const metaDescMax = 400

type recIndex struct {
	mu       sync.Mutex
	entries  []indexEntry
	built    time.Time
	building bool
	// again: a file operation happened while a build ran — that build may
	// have read the old state, so build once more when it's done.
	again bool
	// first is closed once the very first build finished; callers that
	// arrive while it runs wait on it instead of seeing no index.
	first chan struct{}
	// roots is the set of locations the entries were (or are being) built
	// from; when the usable set changes, the entries are dropped.
	roots []string
	// gen counts reads of the usable set; a background refresh that started before a newer read must not
	// overwrite what that read saw, even when its locations were unchanged.
	gen uint64
}

// indexRoots is what the index reads: the box's own locations that exist.
// A configured location that is not there (ENOENT: an unmounted share whose
// mount point was never made) is skipped, so it does not switch the whole
// index off. Only the index input is filtered — recfs.Available and every
// file-operation guard still want all locations. Any other error (a link, a
// stale share, no permission), a remote box, or no usable location left:
// ok=false, the caller falls back to WebControl's top folder as before.
func (h *Media) indexRoots(ctx context.Context, roots []string) ([]string, bool) {
	if h.FS == nil || box.Remote(ctx) || len(roots) == 0 {
		return nil, false
	}
	var use []string
	for _, r := range roots {
		switch err := recfs.RealChain(h.FS, r); {
		case err == nil:
			use = append(use, r)
		case errors.Is(err, fs.ErrNotExist):
		default:
			return nil, false
		}
	}
	return use, len(use) > 0
}

func sameRoots(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// recordingIndex returns the index's entries, or ok=false when the file
// system isn't available (off the box). The very first call builds it
// synchronously — reading local directories and small .meta files is fast
// — later calls return the current entries and rebuild in the background
// once they're older than indexMaxAge.
// index returns the box's own recording index.
func (h *Media) index(ctx context.Context) *recIndex {
	h.indexMu.Lock()
	defer h.indexMu.Unlock()
	if h.indexes == nil {
		h.indexes = map[string]*recIndex{}
	}
	id := box.Key(ctx)
	x := h.indexes[id]
	if x == nil {
		x = &recIndex{}
		h.indexes[id] = x
	}
	return x
}

func (h *Media) recordingIndex(ctx context.Context) ([]indexEntry, bool) {
	for {
		all, err := h.roots(ctx)
		if err != nil {
			return nil, false
		}
		roots, ok := h.indexRoots(ctx, all)
		x := h.index(ctx)
		if !ok {
			// No usable location: whatever was built from earlier ones must not come back when a location returns.
			x.invalidate()
			return nil, false
		}
		x.mu.Lock()
		x.gen++
		if !sameRoots(x.roots, roots) {
			// The usable set changed: nothing built from the old one may be served.
			x.roots, x.entries = roots, nil
			if x.building && x.first == nil {
				x.first = make(chan struct{})
			}
		}
		if x.entries == nil && !x.building {
			x.building = true
			x.first = make(chan struct{})
			x.mu.Unlock()
			built := h.buildIndex(x, roots)
			return built, built != nil
		}
		if x.entries == nil && x.first != nil {
			first := x.first
			x.mu.Unlock()
			select {
			case <-first:
			case <-ctx.Done():
				return nil, false
			}
			// The build finished or was given up: look at the state again.
			continue
		}
		entries := x.entries
		if time.Since(x.built) >= indexMaxAge && !x.building {
			x.building = true
			go h.buildIndex(x, roots)
		}
		x.mu.Unlock()
		return entries, entries != nil
	}
}

// invalidate drops what the index holds and marks the usable set as empty, so a build still running for older
// locations does not store its result.
func (x *recIndex) invalidate() {
	x.mu.Lock()
	x.roots, x.entries = []string{}, nil
	x.gen++
	x.mu.Unlock()
}

// WarmIndex builds the default box's recording index once at start, so the
// first search after a restart already has the recordings (BX-13). Off the
// box, or when the folders cannot be read, there is nothing to build.
func (h *Media) WarmIndex(ctx context.Context) {
	if h.FS == nil {
		return
	}
	h.recordingIndex(ctx)
}

// finish ends a build that stored nothing: waiters are woken (they look at the state again) and a later call may
// build. x.mu is held.
func (x *recIndex) finish() {
	x.building, x.again = false, false
	if x.first != nil {
		close(x.first)
		x.first = nil
	}
}

func (h *Media) buildIndex(x *recIndex, roots []string) []indexEntry {
	for {
		built := walkRecordings(h.FS, roots)
		x.mu.Lock()
		if !sameRoots(roots, x.roots) {
			if len(x.roots) == 0 {
				// No usable location is left: nothing built here may be kept.
				x.finish()
				x.mu.Unlock()
				return nil
			}
			// The set of usable locations changed while this ran: read again.
			roots = x.roots
			x.mu.Unlock()
			continue
		}
		x.entries, x.built = built, time.Now()
		if x.first != nil {
			close(x.first)
			x.first = nil
		}
		if !x.again {
			x.building = false
			x.mu.Unlock()
			return built
		}
		x.again = false
		x.mu.Unlock()
	}
}

// refreshIndex rebuilds the index in the background after a file
// operation, so search and views show the change right away. Nothing to do
// before the first use built one.
func (h *Media) refreshIndex(ctx context.Context) {
	x := h.index(ctx)
	x.mu.Lock()
	if x.building {
		x.again = true
		x.mu.Unlock()
		return
	}
	if x.entries == nil {
		x.mu.Unlock()
		return
	}
	x.building = true
	x.mu.Unlock()
	// One lookup per refresh, however busy the readers are: a reader that ran meanwhile has already validated
	// the locations it saw, and that wins.
	x.mu.Lock()
	gen := x.gen
	x.mu.Unlock()
	all, err := h.roots(ctx)
	failed := err != nil
	var roots []string
	ok := false
	if !failed {
		roots, ok = h.indexRoots(ctx, all)
	}
	x.mu.Lock()
	if x.gen != gen {
		roots, ok, failed = x.roots, len(x.roots) > 0, false
	}
	if !ok {
		// The refresh gave up: wake readers that wait on it so they retry or fall back.
		if failed {
			// The change cannot be checked now: what is cached may be stale, so the next read builds again.
			x.entries = nil
		} else {
			x.roots, x.entries = []string{}, nil
		}
		x.finish()
		x.mu.Unlock()
		return
	}
	if !sameRoots(x.roots, roots) {
		// Register the validated locations, so the build never walks a removed one again.
		x.roots, x.entries = roots, nil
		if x.first == nil {
			x.first = make(chan struct{})
		}
	}
	x.mu.Unlock()
	go h.buildIndex(x, roots)
}

// readRegular reads a file only if it's a regular file, not a link to
// something outside the recording folders.
func readRegular(fsys recfs.FS, name string) ([]byte, error) {
	fi, err := fsys.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, recfs.ErrOutsideFolders
	}
	return fsys.ReadFile(name)
}

func walkRecordings(fsys recfs.FS, roots []string) []indexEntry {
	found := recfs.Walk(fsys, roots, indexMaxDepth, indexMaxItems)
	out := make([]indexEntry, len(found))
	for i, e := range found {
		out[i] = indexEntry{Path: e.Path, Folder: e.Folder, Title: e.Title, Desc: cutDesc(e.Description), Time: e.Time, Size: e.Size}
		if !yearLike.MatchString(e.Description) {
			out[i].More = plotHeadOf(fsys, e.Path)
		}
		if strings.TrimSpace(e.Description) == "" {
			out[i].Short = eitShortOf(fsys, e.Path)
		}
	}
	return out
}

// yearLike finds a four-digit year in a short text; a recording whose short
// text has one needs no look at the .eit.
var yearLike = regexp.MustCompile(`\b(19|20)\d\d\b`)

// plotHeadOf reads the first line of the extended text from the .eit next to
// a recording ("" when there is none or it cannot be read).
func plotHeadOf(fsys recfs.FS, tsPath string) string {
	if !strings.HasSuffix(tsPath, ".ts") {
		return ""
	}
	b, err := readRegular(fsys, strings.TrimSuffix(tsPath, ".ts")+".eit")
	if err != nil {
		return ""
	}
	t, err := eit.ParseText(b)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(t.Extended, "\u008a")
	line, _, _ = strings.Cut(line, "\n")
	return cutDesc(strings.TrimSpace(line))
}

// eitShortOf reads the short text from the .eit next to a recording ("" when there is none or it cannot be read).
func eitShortOf(fsys recfs.FS, tsPath string) string {
	if !strings.HasSuffix(tsPath, ".ts") {
		return ""
	}
	b, err := readRegular(fsys, strings.TrimSuffix(tsPath, ".ts")+".eit")
	if err != nil {
		return ""
	}
	t, err := eit.ParseText(b)
	if err != nil {
		return ""
	}
	return cutDesc(strings.TrimSpace(t.Short))
}

func cutDesc(s string) string {
	if len(s) <= metaDescMax {
		return s
	}
	s = s[:metaDescMax]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
