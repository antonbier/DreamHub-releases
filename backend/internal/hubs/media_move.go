package hubs

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"slices"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Moving recordings into another folder, a new one made on the way. Every file of a recording moves along under the same
// name; preview and confirm like the batch rename, all or nothing, and the
// move can be undone for a day through the same undo (media_undo.go).

// ActionMove is the plan action (and change-log action) of a move.
const ActionMove = "media.move"

// Folder walk bounds for GET /media/folders.
const (
	maxFolderDepth = 6
	maxFolders     = 3000
)

type moveRequest struct {
	Paths []string `json:"paths"`
	// Dir is the folder to move into, absolute: a recording folder or a
	// folder below one. Folders on the way that don't exist yet are made
	// on apply.
	Dir string `json:"dir"`
}

// Move item states.
const (
	MoveMove      = "move"
	MoveUnchanged = "unchanged" // already in that folder
	MoveSkipped   = "skipped"   // see Reason
)

type moveItem struct {
	Path   string `json:"path"`
	Name   string `json:"name"` // base name, without .ts (a video file: its whole name)
	Status string `json:"status"`
	// Reason for a skip: an error code under error.media (target_exists,
	// duplicate_target, media_in_use, not_a_recording, outside_folders,
	// other_filesystem).
	Reason string `json:"reason,omitempty"`
	Files  int    `json:"files,omitempty"`
}

// folders: GET /media/folders → {roots, folders}: every folder of the
// recording folders, to choose where recordings go. Reads the disk only.
func (h *Media) folders(w http.ResponseWriter, r *http.Request) {
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	clean := make([]string, 0, len(roots))
	for _, root := range roots {
		clean = append(clean, path.Clean("/"+root))
	}
	list := recfs.Folders(h.FS, roots, maxFolderDepth, maxFolders)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"roots": clean, "folders": list, "complete": len(list) < maxFolders})
}

// planMove: POST /media/move/plan {paths, dir} → {items, folders, plan}.
// No plan when nothing would move (every row unchanged or skipped).
func (h *Media) planMove(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req moveRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Paths) == 0 || len(req.Paths) > maxPathsPerPlan || req.Dir == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"paths": [...] (1–%d), "dir"}`, maxPathsPerPlan))
		return
	}
	out, _, err := h.buildMove(ctx, user, req)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// buildMove is the move preview shared by the route and the plan capability:
// the rows, and the plan (nil when nothing would move).
func (h *Media) buildMove(ctx context.Context, user store.User, req moveRequest) (map[string]any, *plan.Plan, error) {
	roots, err := h.fileOpsRoots(ctx)
	if err != nil {
		return nil, nil, err
	}
	target, err := recfs.TargetDir(h.FS, req.Dir, roots)
	if err != nil {
		return nil, nil, recfsPlanError(err)
	}
	inUse, err := h.inUseChecker(ctx)
	if err != nil {
		return nil, nil, newPlanError(http.StatusBadGateway, "webcontrol_unavailable", "could not check whether the recordings are in use")
	}

	items := make([]moveItem, 0, len(req.Paths))
	var moves []recfs.Move
	var moved []string
	var changes []plan.Change
	taken := map[string]bool{} // target names this plan uses already
	for _, raw := range req.Paths {
		it := moveItem{Path: raw, Name: recfs.Base(raw)}
		p, err := recfs.CleanIn(h.FS, raw, roots)
		if err != nil {
			it.Status, it.Reason = MoveSkipped, recfsCode(err)
			items = append(items, it)
			continue
		}
		it.Path = p
		switch {
		case path.Dir(p) == target:
			it.Status = MoveUnchanged
		case taken[recfs.Base(p)]:
			it.Status, it.Reason = MoveSkipped, "duplicate_target"
		case inUse(p) != "":
			it.Status, it.Reason = MoveSkipped, CodeMediaInUse
		case recfs.CheckSameFS(h.FS, p, target) != nil:
			// another disk or a NAS share: a rename cannot get there (EXDEV only at apply)
			it.Status, it.Reason = MoveSkipped, recfs.ErrOtherFilesystem.Error()
		default:
			var ms []recfs.Move
			if recfs.IsVideoFile(p) {
				ms, err = recfs.PlanMoveVideo(h.FS, p, target) // an ordinary video: the file alone
			} else {
				ms, err = recfs.PlanRenameTo(h.FS, p, target, recfs.Base(p))
			}
			if err != nil {
				it.Status, it.Reason = MoveSkipped, recfsCode(err)
				break
			}
			taken[recfs.Base(p)] = true
			it.Status, it.Files = MoveMove, len(ms)
			moves = append(moves, ms...)
			moved = append(moved, p)
			changes = append(changes, plan.Change{Type: "recording.move", Before: p, After: ms[len(ms)-1].To})
		}
		items = append(items, it)
	}

	dirs, err := recfs.MissingDirs(h.FS, moves)
	if err != nil {
		return nil, nil, recfsPlanError(err)
	}
	out := map[string]any{"items": items, "dir": target}
	if len(moves) == 0 {
		return out, nil, nil
	}
	for _, d := range dirs {
		changes = append(changes, plan.Change{Type: "folder.create", After: d})
	}
	fp := h.movesFingerprint(moves)
	current, _ := fp(ctx)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      ActionMove,
		Changes:     changes,
		Summary:     fmt.Sprintf("Moved %d recording(s) to %s (%d files, %d new folders)", len(moved), target, len(moves), len(dirs)),
		Detail:      h.undoDetail(ctx, moves, dirs),
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			if err := h.inUseFailure(ctx, moved); err != nil {
				return err
			}
			defer h.refreshIndex(context.WithoutCancel(ctx))
			// A second look: a share may have gone away (or come) since the
			// preview; nothing is written into a bare mount point.
			if err := recfs.CheckMovesSameFS(h.FS, moves); err != nil {
				return recfsPlanError(err)
			}
			// All at once: a failure halfway moves every file back and
			// removes the folders made for them.
			now, err := recfs.MissingDirs(h.FS, moves)
			if err != nil {
				return err
			}
			if !slices.Equal(now, dirs) {
				// somebody made (or removed) a folder since the preview: the undo
				// would list the wrong folders to remove
				return plan.ErrStale
			}
			if err := recfs.ApplyInto(h.FS, dirs, moves); err != nil {
				return err
			}
			h.followMoves(ctx, moves)
			return nil
		},
	})
	out["folders"] = dirs
	out["plan"] = pl
	return out, &pl, nil
}
