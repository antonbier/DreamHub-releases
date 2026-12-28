package hubs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Folders of the recordings: make an empty one, rename one, delete some
// (together with "moving into a folder", media_move.go). Preview and confirm like every file operation. Unlike a
// move or a rename of recordings these have no undo: deleting a folder
// deletes what is in it for good, and the preview lists all of it.

const (
	ActionFolderCreate = "media.folder.create"
	ActionFolderRename = "media.folder.rename"
	ActionFolderDelete = "media.folder.delete"

	// maxFolderTree bounds what one folder operation reads below a folder.
	maxFolderTree = 20000
	// maxDeleteNames is how many recordings of a folder the preview names.
	maxDeleteNames = 60
)

// folderCreate: POST /media/folders/create/plan {parent, name}.
func (h *Media) planFolderCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Parent == "" || req.Name == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"parent", "name"}`)
		return
	}
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	name, err := recfs.ValidName(req.Name)
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	parent, err := recfs.TargetDir(h.FS, req.Parent, roots)
	if err == nil {
		if fi, e := h.FS.Lstat(parent); e != nil || !fi.IsDir() {
			err = recfs.ErrOutsideFolders // the parent has to exist
		}
	}
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	dir := path.Join(parent, name)
	if _, err := h.FS.Lstat(dir); err == nil {
		writeRecfsError(w, r, recfs.ErrTargetExists)
		return
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      ActionFolderCreate,
		Changes:     []plan.Change{{Type: "folder.create", After: dir}},
		Summary:     "Made the folder " + dir,
		Fingerprint: dir,
		Current: func(context.Context) (string, error) {
			if _, err := h.FS.Lstat(dir); err == nil {
				return dir + "|exists", nil
			}
			return dir, nil
		},
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			return h.FS.Mkdir(dir)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl, "dir": dir})
}

// folderRename: POST /media/folders/rename/plan {dir, newName}. Everything
// in the folder comes along; the recordings keep their names.
func (h *Media) planFolderRename(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req struct {
		Dir     string `json:"dir"`
		NewName string `json:"newName"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Dir == "" || req.NewName == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"dir", "newName"}`)
		return
	}
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	dir, err := recfs.RealDir(h.FS, req.Dir, roots)
	var name string
	if err == nil {
		name, err = recfs.ValidName(req.NewName)
	}
	if err == nil && name == path.Base(dir) {
		err = recfs.ErrSameName
	}
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	to := path.Join(path.Dir(dir), name)
	if _, err := h.FS.Lstat(to); err == nil {
		writeRecfsError(w, r, recfs.ErrTargetExists)
		return
	}
	files, _, err := recfs.Tree(h.FS, dir, maxFolderTree)
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	inUse, err := h.inUseChecker(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not check whether the recordings are in use")
		return
	}
	var moves []recfs.Move
	var recs []string
	for _, f := range files {
		moves = append(moves, recfs.Move{From: f.Path, To: to + strings.TrimPrefix(f.Path, dir)})
		if recfs.IsMainFile(f.Path) { // a recording or an ordinary video file: both can be played
			recs = append(recs, f.Path)
			if inUse(f.Path) != "" {
				writePlanError(w, r, newPlanErrorDetails(http.StatusConflict, CodeMediaInUse, "a recording in the folder is being recorded or played right now", map[string]any{"path": f.Path}))
				return
			}
		}
	}
	fp := func(ctx context.Context) (string, error) {
		cur, _, err := recfs.Tree(h.FS, dir, maxFolderTree)
		return h.treeFingerprint(cur) + "|" + to, err
	}
	current, _ := fp(ctx)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      ActionFolderRename,
		Changes:     []plan.Change{{Type: "folder.rename", Before: dir, After: to}},
		Summary:     fmt.Sprintf("Renamed the folder %s → %s (%d files, %d recordings)", path.Base(dir), name, len(files), len(recs)),
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			if err := h.inUseFailure(ctx, recs); err != nil {
				return err
			}
			defer h.refreshIndex(context.WithoutCancel(ctx))
			if _, err := h.FS.Lstat(to); err == nil {
				return recfs.ErrTargetExists
			}
			if err := h.FS.Rename(dir, to); err != nil {
				return err
			}
			h.followMoves(ctx, moves)
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl, "dir": to, "files": len(files), "recordings": len(recs)})
}

// treeFingerprint identifies the files below a folder (names and sizes).
func (h *Media) treeFingerprint(files []recfs.File) string {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, fmt.Sprintf("%s:%d", f.Path, f.Size))
	}
	return h.filesFingerprint(paths)
}

// folderContents is what a folder to delete holds: the preview's list.
type folderContents struct {
	Path       string   `json:"path"`
	Name       string   `json:"name"`
	Recordings []string `json:"recordings"` // base names, at most maxDeleteNames
	// RecordingCount is every recording below the folder; Files all files
	// (a recording is several), Folders the sub-folders, Bytes the size.
	RecordingCount int   `json:"recordingCount"`
	Files          int   `json:"files"`
	Folders        int   `json:"folders"`
	Bytes          int64 `json:"bytes"`
}

// folderDelete: POST /media/folders/delete/plan {dirs}. Deletes each folder
// and everything below it for good (not to the trash); the preview names
// what goes. A recording being recorded or played refuses it.
func (h *Media) planFolderDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req struct {
		Dirs []string `json:"dirs"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Dirs) == 0 || len(req.Dirs) > maxPathsPerPlan {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"dirs": [...] (1–%d)}`, maxPathsPerPlan))
		return
	}
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	inUse, err := h.inUseChecker(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not check whether the recordings are in use")
		return
	}
	var dirs []string
	seen := map[string]bool{}
	for _, raw := range req.Dirs {
		d, err := recfs.RealDir(h.FS, raw, roots)
		if err != nil {
			writeRecfsError(w, r, err)
			return
		}
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	// A folder inside another selected one goes with it: listed once.
	var top []string
	for _, d := range dirs {
		if len(top) > 0 && strings.HasPrefix(d, top[len(top)-1]+"/") {
			continue
		}
		top = append(top, d)
	}
	var out []folderContents
	var all []recfs.File
	var allSubs []string
	var changes []plan.Change
	var recs []string
	for _, d := range top {
		files, subs, err := recfs.Tree(h.FS, d, maxFolderTree)
		if err != nil {
			writeRecfsError(w, r, err)
			return
		}
		allSubs = append(allSubs, subs...)
		c := folderContents{Path: d, Name: path.Base(d), Files: len(files), Folders: len(subs)}
		for _, f := range files {
			c.Bytes += f.Size
			if recfs.IsPlayable(f.Path) {
				recs = append(recs, f.Path)
				if inUse(f.Path) != "" {
					writePlanError(w, r, newPlanErrorDetails(http.StatusConflict, CodeMediaInUse, "a recording in the folder is being recorded or played right now", map[string]any{"path": f.Path}))
					return
				}
			}
			if strings.HasSuffix(f.Path, ".ts") {
				c.RecordingCount++
				if len(c.Recordings) < maxDeleteNames {
					c.Recordings = append(c.Recordings, strings.TrimPrefix(f.Path, d+"/"))
				}
			}
		}
		all = append(all, files...)
		out = append(out, c)
		changes = append(changes, plan.Change{Type: "folder.delete", Before: d})
	}
	// Deleting cannot be taken back: the files are told apart by their time as well as
	// their size, and the sub-folders count (an empty one that arrived is a change).
	fp := func(ctx context.Context) (string, error) {
		var paths, folders []string
		for _, d := range top {
			part, subs, err := recfs.Tree(h.FS, d, maxFolderTree)
			if err != nil {
				return "", err
			}
			for _, f := range part {
				paths = append(paths, f.Path)
			}
			folders = append(folders, subs...)
		}
		sort.Strings(folders)
		return h.filesIdentity(paths) + "|" + strings.Join(folders, "\n"), nil
	}
	// What each file was at the preview (size and time): the deletion removes a file only while it
	// still is that file.
	previewed := make(map[string]string, len(all))
	identityOf := func(p string) string {
		fi, err := h.FS.Lstat(p)
		if err != nil {
			return ""
		}
		return fmt.Sprintf("%d|%d", fi.Size(), fi.ModTime().UnixNano())
	}
	for _, f := range all {
		previewed[f.Path] = identityOf(f.Path)
	}
	previewedSubs := map[string]bool{}
	for _, d := range top {
		previewedSubs[d] = true
	}
	for _, s := range allSubs {
		previewedSubs[s] = true
	}
	current, _ := fp(ctx)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      ActionFolderDelete,
		Changes:     changes,
		Summary:     fmt.Sprintf("Deleted %d folder(s) with %d recording(s) and %d files for good", len(top), len(recs), len(all)),
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			if err := h.inUseFailure(ctx, recs); err != nil {
				return err
			}
			defer h.refreshIndex(context.WithoutCancel(ctx))
			// Everything is checked against the preview before anything is deleted: a file or a
			// folder that arrived since (a video that may be playing) stops the whole plan, so a
			// second folder cannot fail after the first one is gone.
			type tree struct {
				files []recfs.File
				subs  []string
			}
			trees := make([]tree, len(top))
			for i, d := range top {
				// The folder itself must still be a real folder: a link put there since would lead
				// the deletion into another place.
				if fi, err := h.FS.Lstat(d); err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
					return plan.ErrStale
				}
				files, subs, err := recfs.Tree(h.FS, d, maxFolderTree)
				if err != nil {
					return err
				}
				for _, f := range files {
					if _, ok := previewed[f.Path]; !ok {
						return plan.ErrStale
					}
				}
				for _, s := range subs {
					if !previewedSubs[s] {
						return plan.ErrStale
					}
				}
				trees[i] = tree{files, subs}
			}
			var removed []string // the folders that are gone completely
			partial := func(failedAt string, err error) error {
				return &plan.Failure{Status: http.StatusInternalServerError, Code: "media_folder_delete_partial",
					Message: "the deletion stopped: " + err.Error(),
					Details: map[string]any{"removed": removed, "stoppedAt": failedAt}}
			}
			for i, d := range top {
				files, subs := trees[i].files, trees[i].subs
				var gone []string
				for _, f := range files {
					// Still the file the preview showed: one replaced since is left alone.
					if identityOf(f.Path) != previewed[f.Path] {
						h.forgetResults(ctx, gone)
						return partial(f.Path, plan.ErrStale)
					}
					if err := h.FS.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
						h.forgetResults(ctx, gone)
						return partial(f.Path, err)
					}
					gone = append(gone, f.Path)
				}
				h.forgetResults(ctx, gone)
				for _, s := range append(subs, d) { // deepest first, the folder last
					if err := h.FS.Remove(s); err != nil && !errors.Is(err, fs.ErrNotExist) {
						return partial(s, err)
					}
				}
				removed = append(removed, d)
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl, "folders": out})
}
