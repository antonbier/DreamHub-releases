package hubs

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// GET /api/v1/library/tv/folders: the TV's Aufnahmen tab reads the recording locations folder by folder
// (docs/PLAN_TV_LIBRARY_FOLDERS.md, B1). One directory read per request, no recursion; the library's index only
// enriches a file by its path (title, start, state, size, cover), it is never the list: a file the index does not
// know is listed all the same, without a date.

// tvFolderSource is what the route needs of the file side (Media implements it): the locations, and one
// bounded read per location. A box without file access leaves it out and the route answers 409.
type tvFolderSource interface {
	FolderRoots(ctx context.Context) ([]string, bool)
	FolderDown(ctx context.Context, root string) bool
	FolderProbe(ctx context.Context, root string) folderState
	FolderRead(ctx context.Context, root, rel string) (recfs.Listing, folderState)
	// FolderFile checks one file at the moment of use: the clean path and its kind, or why it is not allowed.
	FolderFile(ctx context.Context, p string) (clean, kind string, st folderState)
}

func (h *LibraryHub) folderSource() tvFolderSource {
	s, _ := h.Recordings.(tvFolderSource)
	return s
}

const (
	tvFolderPage    = 40
	tvFolderPageMax = 60
	// The limits of a request, checked before any work: a path is at most 2048 bytes and 32 folders deep, a
	// continuation (which carries a path) at most 4096 characters.
	tvFolderPathMax   = 2048
	tvFolderDepthMax  = 32
	tvFolderCursorMax = 4096
	// the part of a name or title the order compares
	tvFolderSortNameMax = 128
)

// tvFolderRootID is the stable id of a location: derived from its path, so reordering the locations changes nothing.
func tvFolderRootID(root string) string {
	sum := sha1.Sum([]byte(path.Clean("/" + strings.TrimLeft(root, "/"))))
	return "r" + hex.EncodeToString(sum[:])[:8]
}

func tvFolderID(rootID, rel string) string {
	sum := sha1.Sum([]byte(rootID + "/" + rel))
	return "f" + hex.EncodeToString(sum[:])[:10]
}

// tvFolderRootName is the friendly name of a location: its last folder name, with the one above it where two
// locations would otherwise look alike.
func tvFolderRootNames(roots []string) []string {
	names := make([]string, len(roots))
	count := map[string]int{}
	for _, r := range roots {
		count[path.Base(path.Clean(r))]++
	}
	for i, r := range roots {
		r = path.Clean(r)
		names[i] = path.Base(r)
		if count[names[i]] > 1 {
			names[i] = path.Base(path.Dir(r)) + " / " + names[i]
		}
	}
	return names
}

type tvFolderLoc struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // ok | offline
}

type tvFolderCrumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type tvFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Boundary: the route would refuse this folder's path (too long or too deep); the client lists it but does not open it.
	Boundary bool `json:"boundary,omitempty"`
}

// tvFolderItem is a recording line plus what kind of file it is: "rec" (a recording) or "video" (a plain MP4 / MKV).
type tvFolderItem struct {
	tvRecording
	Kind string `json:"kind"`
	// A says what the row can do: play, seen (the household's mark) and trash (a plan the person confirms). A row
	// never offers an action its routes would refuse.
	A []string `json:"a"`
	// Po is the address of the poster of the film or series entry this recording belongs to (the image route), only for a recording
	// the index matched. The cover file of the recording's own (I) comes first on the screen; this is the next picture. The route
	// answers 404 for an entry that has none, the screen then draws its own placeholder.
	Po string `json:"po,omitempty"`
}

// tvFileEntry is the entry part of the key of a file the index knows in no entry and in no list of leftovers: "<box>:~f#<path>".
// The path is checked against the configured locations every time the key is used.
const tvFileEntry = "~f"

// tvFolderActions: a file plays and is marked; a recording can also be planned for the trash, but only for a
// person with the right the trash plan route needs (recordings.manage) and for a file the planner moves (its main
// file ends in a lower-case ".ts"; "Clip.TS" and a plain video are refused by the plan).
func tvFolderActions(name, kind string, canTrash bool) []string {
	if kind == "rec" && canTrash && strings.HasSuffix(name, ".ts") {
		return []string{"play", "seen", "trash"}
	}
	return []string{"play", "seen"}
}

// folderFile is the validated resolver of an exact file of the folder view: this box, a configured location,
// contained, no link, there, of a listed kind. Used by play, seen and trash, so a file the index does not know works
// and a path that is not one of the locations never does.
func (h *LibraryHub) folderFile(ctx context.Context, p string) (clean, kind string, status int, msg string) {
	src := h.folderSource()
	if src == nil || p == "" || !utf8.ValidString(p) { // a path that is not UTF-8 resolves to nothing
		return "", "", http.StatusNotFound, "no such recording"
	}
	clean, kind, st := src.FolderFile(ctx, p)
	switch st {
	case folderOK:
		return clean, kind, 0, ""
	case folderOffline:
		return "", "", http.StatusServiceUnavailable, "the location does not answer"
	case folderNoRoot:
		return "", "", http.StatusConflict, "the recording locations can only be read on the box itself"
	}
	return "", "", http.StatusNotFound, "no such recording"
}

// folderKey orders the lines of one folder: folders first, then dated files, then undated ones. Used for the
// sort and as the continuation (the full comparison tuple, not an offset).
type tvFolderKey struct {
	C int    `json:"c"` // 0 folder, 1 file (dated), 2 file without a start (only with the date sorts)
	T int64  `json:"t"` // start (UTC seconds)
	N string `json:"n"` // lower-cased name or title
	P string `json:"p"` // base name in the folder: the final tie-breaker (a continuation never repeats the folder's path)
}

func (k tvFolderKey) before(o tvFolderKey, sortBy string) bool {
	if k.C != o.C {
		return k.C < o.C
	}
	switch {
	case k.C == 1 && (sortBy == "new" || sortBy == "old"):
		if k.T != o.T {
			if sortBy == "new" {
				return k.T > o.T
			}
			return k.T < o.T
		}
	default:
		if k.N != o.N {
			if k.C == 1 && sortBy == "za" {
				return k.N > o.N
			}
			return k.N < o.N
		}
	}
	return k.P < o.P
}

type tvFolderCursor struct {
	Box  string `json:"b"`
	Root string `json:"r"`
	// Folder is the fixed-size id of the parent folder (tvFolderID), not its path: the cursor stays small however deep
	// the folder is.
	Folder string      `json:"f"`
	Sort   string      `json:"s"`
	Key    tvFolderKey `json:"k"`
	// The sort basis of the chain (V2 N-01). Cold: the chain began while the library's index was empty, so every file
	// is ordered by its file name for the whole chain, whatever the index learns meanwhile. Otherwise Gen is the index
	// snapshot the chain began on and Dig the digest of the ordering keys of the files of this folder at that moment.
	Cold bool   `json:"c,omitempty"`
	Gen  int64  `json:"g,omitempty"`
	Dig  string `json:"d,omitempty"`
}

func encodeFolderCursor(c tvFolderCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeFolderCursor(s string) (tvFolderCursor, bool) {
	var c tvFolderCursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &c) != nil {
		return c, false
	}
	return c, true
}

// tvFolderRow is one line before it is cut to the page.
type tvFolderRow struct {
	key    tvFolderKey
	folder *tvFolder
	file   *tvFolderItem
	path   string // full path of the file, for the cover and the index
}

// folderIndexInfo is what the index knows of a file, by its full path.
type folderIndexInfo struct {
	ref string
	rec tvRecording
}

func (h *LibraryHub) tvFolders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	src := h.folderSource()
	if src == nil {
		httpx.WriteError(w, r, http.StatusConflict, "file_ops_unavailable", "the recording locations can only be read on the box itself")
		return
	}
	q := r.URL.Query()
	sortBy := q.Get("sort")
	switch sortBy {
	case "":
		sortBy = "new"
	case "new", "old", "az", "za":
	default:
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "sort must be new, old, az or za")
		return
	}
	n := tvFolderPage
	if v := q.Get("n"); v != "" {
		x := 0
		for _, c := range v {
			if c < '0' || c > '9' || x > 1000 {
				x = -1
				break
			}
			x = x*10 + int(c-'0')
		}
		if x < 1 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "n must be a number")
			return
		}
		n = min(x, tvFolderPageMax)
	}
	rel := q.Get("path")
	if !tvFolderPathOK(rel) || !tvFolderPathClean(rel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_path", "the path is too long or too deep")
		return
	}
	if !utf8.ValidString(rel) {
		// raw bytes cannot be told from a look-alike name: nothing is listed
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such folder")
		return
	}
	var after *tvFolderCursor
	if a := q.Get("after"); a != "" {
		var c tvFolderCursor
		ok := len(a) <= tvFolderCursorMax // the length first: nothing is decoded that is over the limit
		if ok {
			c, ok = decodeFolderCursor(a)
		}
		if !ok || c.Folder == "" || c.Root == "" || c.Sort == "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_cursor", "the continuation does not belong to this folder and sort")
			return
		}
		after = &c
	}

	roots, ok := src.FolderRoots(ctx)
	if !ok {
		httpx.WriteError(w, r, http.StatusConflict, "file_ops_unavailable", "the recording locations can only be read on the box itself")
		return
	}
	scope := h.boxScope(ctx)
	ids := make([]string, len(roots))
	for i, root := range roots {
		ids[i] = tvFolderRootID(root)
	}
	names := tvFolderRootNames(roots)
	loc := q.Get("loc")
	idx := -1
	for i, id := range ids {
		if id == loc {
			idx = i
		}
	}
	if loc == "" && len(roots) == 1 {
		idx = 0
	}
	if loc != "" && idx < 0 {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such location")
		return
	}
	if idx < 0 && (rel != "" || q.Get("after") != "") {
		// A path or a continuation belongs to one location: several locations and none chosen cannot hold it.
		if q.Get("after") != "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_cursor", "the continuation does not belong to this folder and sort")
		} else {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_path", "a path needs a location")
		}
		return
	}
	top := rel == "" && q.Get("after") == ""
	out := map[string]any{"v": tvVersion, "box": h.tvBoxName(ctx), "sort": sortBy}

	if top {
		states := make([]folderState, len(roots))
		var wg sync.WaitGroup
		for i, root := range roots {
			wg.Add(1)
			go func() {
				defer wg.Done()
				states[i] = src.FolderProbe(ctx, root)
			}()
		}
		wg.Wait()
		any := false
		locs := make([]tvFolderLoc, 0, len(roots))
		for i := range roots {
			if states[i] == folderNoRoot {
				continue // a missing location is left out, never listed
			}
			any = true
			st := "ok"
			if states[i] != folderOK {
				st = "offline"
			}
			locs = append(locs, tvFolderLoc{ID: ids[i], Name: names[i], State: st})
		}
		if !any {
			httpx.WriteError(w, r, http.StatusConflict, "file_ops_unavailable", "the recording locations can only be read on the box itself")
			return
		}
		out["locations"] = locs
	}
	if idx < 0 {
		// Several locations and none chosen: the list of locations is the answer.
		out["items"], out["folders"], out["crumbs"], out["total"] = []tvFolderItem{}, []tvFolder{}, []tvFolderCrumb{}, 0
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	root := roots[idx]
	out["loc"] = ids[idx]
	out["path"] = rel
	if after != nil && (after.Box != scope || after.Root != ids[idx] || after.Folder != tvFolderID(ids[idx], rel) || after.Sort != sortBy) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_cursor", "the continuation does not belong to this folder and sort")
		return
	}

	crumbs := []tvFolderCrumb{{Name: names[idx], Path: ""}}
	if rel != "" {
		acc := ""
		for _, seg := range strings.Split(rel, "/") {
			acc = path.Join(acc, seg)
			crumbs = append(crumbs, tvFolderCrumb{Name: seg, Path: acc})
		}
	}
	out["crumbs"] = crumbs

	listing, st := src.FolderRead(ctx, root, rel)
	switch st {
	case folderBad:
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_path", "not a folder of this location")
		return
	case folderGone:
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "the folder is not there any more")
		return
	case folderNoRoot:
		httpx.WriteError(w, r, http.StatusConflict, "file_ops_unavailable", "the recording locations can only be read on the box itself")
		return
	case folderOffline:
		out["state"] = "offline"
		out["items"], out["folders"], out["total"] = []tvFolderItem{}, []tvFolder{}, 0
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}

	known, marks, gen := h.folderIndex(ctx, scope)
	cold := gen == 0 // the index has never been read: no metadata to order by
	if after != nil {
		cold = after.Cold
	}
	canTrash := false
	if u, ok := httpx.User(ctx); ok {
		canTrash = perm.For(u).Has(perm.RecordingsManage)
	}
	cleanRoot := path.Clean("/" + strings.TrimLeft(root, "/"))
	rows := make([]tvFolderRow, 0, len(listing.Dirs)+len(listing.Files))
	for _, d := range listing.Dirs {
		p := path.Join(rel, d)
		rows = append(rows, tvFolderRow{
			key:    tvFolderKey{C: 0, N: tvFolderSortName(d), P: d},
			folder: &tvFolder{ID: tvFolderID(ids[idx], p), Name: d, Path: p, Boundary: !tvFolderPathOK(p)},
		})
	}
	dateSort := sortBy == "new" || sortBy == "old"
	for _, f := range listing.Files {
		full := path.Join(cleanRoot, rel, f.Name)
		it := tvFolderItem{Kind: f.Kind}
		ref := tvFileEntry
		if k, ok := known[full]; ok {
			it.tvRecording, ref = k.rec, k.ref
		} else {
			it.T = strings.TrimSuffix(f.Name, path.Ext(f.Name))
			it.U = true
		}
		it.K = tvBoxKey(scope, ref, full)
		it.Po = tvFolderPoster(scope, ref)
		it.A = tvFolderActions(f.Name, f.Kind, canTrash)
		if f.Kind == "rec" && listing.Covers[strings.TrimSuffix(f.Name, ".ts")] {
			it.I = recordingCoverURL(full)
		}
		if marks[full] {
			it.W = 2
		}
		key := tvFolderKey{C: 1, T: it.Ts, N: tvFolderSortName(it.T), P: f.Name}
		if cold {
			// the file name only, as the cold first page listed it
			key.T, key.N = 0, tvFolderSortName(strings.TrimSuffix(f.Name, path.Ext(f.Name)))
			if dateSort {
				key.C, key.N = 2, tvFolderSortName(f.Name)
			}
		} else if dateSort && it.Ts == 0 {
			key.C, key.N = 2, tvFolderSortName(f.Name)
		}
		rows = append(rows, tvFolderRow{key: key, file: &it, path: full})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].key.before(rows[j].key, sortBy) })
	dig := ""
	if !cold {
		dig = tvFolderDigest(rows)
		if after != nil && after.Gen != gen && after.Dig != dig {
			// The index changed what orders this folder since the chain began: the position of the continuation no
			// longer means the same lines. The answer starts the folder again and says so (reset).
			after = nil
			out["reset"] = true
		}
	}

	start := 0
	if after != nil {
		start = sort.Search(len(rows), func(i int) bool { return after.Key.before(rows[i].key, sortBy) })
	}
	end := min(start+n, len(rows))
	page := rows[start:end]
	folders := []tvFolder{}
	items := []tvFolderItem{}
	for _, row := range page {
		if row.folder != nil {
			folders = append(folders, *row.folder)
			continue
		}
		items = append(items, *row.file)
	}
	out["folders"], out["items"], out["total"] = folders, items, len(rows)
	if end < len(rows) {
		last := page[len(page)-1].key
		nc := tvFolderCursor{Box: scope, Root: ids[idx], Folder: tvFolderID(ids[idx], rel), Sort: sortBy, Key: last, Cold: cold}
		if !cold {
			nc.Gen, nc.Dig = gen, dig
			if after != nil {
				nc.Gen, nc.Dig = after.Gen, after.Dig // one basis for the chain
			}
		}
		out["next"] = encodeFolderCursor(nc)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// folderIndex is what the library's index knows of this box's recordings by full path, and the person's seen marks.
func (h *LibraryHub) folderIndex(ctx context.Context, scope string) (map[string]folderIndexInfo, map[string]bool, int64) {
	known := map[string]folderIndexInfo{}
	if scope == "" || h.Index == nil {
		return known, nil, 0
	}
	h.refreshBoxInBackground(ctx)
	// The snapshot generation is read before the entries: an entry set newer than its generation only makes the digest
	// differ, never hides a change.
	st, _ := h.Index.BoxState(ctx, box.Key(ctx))
	gen := st.SyncedAt
	var marks map[string]bool
	if h.Store != nil {
		marks, _ = h.Store.BoxSeen(ctx, scope)
	}
	if recs, err := h.Index.BoxAllRecs(ctx, scope); err == nil {
		for _, rc := range recs {
			title := strings.TrimSpace(rc.Title)
			if title == "" {
				title = strings.TrimSuffix(path.Base(rc.Path), ".ts")
			}
			state, pct := tvBoxState(rc.BoxRec, marks)
			known[rc.Path] = folderIndexInfo{ref: rc.Ref, rec: tvRecording{T: title, Ts: rc.Time, W: state, P: pct, E: tvBoxEpisodeLabel(rc.BoxRec), Sz: rc.Size}}
		}
	}
	if lefts, err := h.Index.BoxLefts(ctx, scope, ""); err == nil {
		for _, l := range lefts {
			title := strings.TrimSpace(l.Title)
			if title == "" {
				title = strings.TrimSuffix(path.Base(l.Path), ".ts")
			}
			known[l.Path] = folderIndexInfo{ref: tvUnmatchedEntry, rec: tvRecording{T: title, Ts: l.Time, U: true}}
		}
	}
	return known, marks, gen
}

// refreshBoxInBackground starts the library's refresh of this box in the background when its entries are missing or old and
// answers at once: the folder read never waits for the library's walk of every location (one of them may sleep), and
// what the index does not know yet is listed without metadata. One refresh per box runs at a time.
func (h *LibraryHub) refreshBoxInBackground(ctx context.Context) {
	if h.Recordings == nil {
		return
	}
	id := box.Key(ctx)
	st, _ := h.Index.BoxState(ctx, id)
	if st.SyncedAt != 0 && h.now().Sub(time.Unix(st.SyncedAt, 0)) < boxRefresh {
		return
	}
	h.refreshInBackground(ctx, id)
}

// tvFolderDigest identifies what orders the files of one folder: their keys.
func tvFolderDigest(rows []tvFolderRow) string {
	h := sha1.New()
	for _, r := range rows {
		if r.file != nil {
			fmt.Fprintf(h, "%d|%d|%s|%s\n", r.key.C, r.key.T, r.key.N, r.key.P)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// tvFolderPathOK says whether the route accepts this folder path (also: whether a child can be opened).
func tvFolderPathOK(rel string) bool {
	return len(rel) <= tvFolderPathMax && strings.Count(rel, "/") < tvFolderDepthMax
}

// tvFolderSortName is the lower-cased name or title the order compares, cut to a fixed size on a character boundary, so a
// continuation (which carries it) stays small whatever a title says. Both the order and the cursor use the cut value.
func tvFolderSortName(s string) string {
	s = strings.ToLower(s)
	if len(s) <= tvFolderSortNameMax {
		return s
	}
	n := tvFolderSortNameMax
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// tvFolderPathClean says whether rel is a clean relative folder path of the folder view: no empty, "." or ".." segment,
// no hidden folder, no NUL. The same rule recfs.ListFolder applies, checked before any location is looked up.
func tvFolderPathClean(rel string) bool {
	if rel == "" {
		return true
	}
	if strings.ContainsRune(rel, 0) {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// tvFolderPoster is the poster address of the entry a recording was matched to; none for a file in no entry (`~`, `~f`).
func tvFolderPoster(scope, ref string) string {
	if ref == "" || ref == tvFileEntry || ref == tvUnmatchedEntry {
		return ""
	}
	return "/api/v1/library/image?k=" + url.QueryEscape(scope+":"+ref) + "&w=240&fit=cover"
}
