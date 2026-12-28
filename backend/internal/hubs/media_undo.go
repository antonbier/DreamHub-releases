package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Undo of a batch rename (docs/RENAME_PLAN.md, R3). The moves of an applied
// "media.batchRename" are in the change log; for a day after, the person can
// undo them. Undoing is a plan like any other — a preview of every recording
// going back, then a yes — and it is refused as a whole when a file has
// changed since: a recording missing, grown or replaced, the old name taken
// by something else, or the recording in use.

const (
	ActionBatchRename = "media.batchRename"
	ActionBatchUndo   = "media.batchRename.undo"

	// UndoWindow is how long after a batch rename it can be undone.
	UndoWindow = 24 * time.Hour

	CodeUndoNotFound = "undo_not_found" // no such batch rename (or not on this box)
	CodeUndoExpired  = "undo_expired"
	CodeUndoDone     = "undo_done"
	CodeUndoChanged  = "undo_changed" // Details: {problems: [{path, reason}]}
)

// Reasons a recording cannot go back (undoProblem.Reason).
const (
	UndoMissing   = "missing"    // not where the rename put it
	UndoChanged   = "changed"    // another size or date than the rename left it with
	UndoNameTaken = "name_taken" // something is at the old name
	UndoInUse     = CodeMediaInUse
)

// stamp is what the main file looked like when the rename was planned; a
// rename keeps size and date, so a later difference means it was written to.
type stamp struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"` // Unix nanoseconds
}

// undoDetail is the change log detail of a batch rename: the moves, the
// folders made for them and what the main files looked like, for undo.
func (h *Media) undoDetail(ctx context.Context, moves []recfs.Move, dirs []string) map[string]any {
	stamps := map[string]stamp{}
	for _, m := range moves {
		if !recfs.IsMainFile(m.To) {
			continue
		}
		if fi, err := h.FS.Lstat(m.From); err == nil {
			stamps[m.To] = stamp{Size: fi.Size(), Mtime: fi.ModTime().UnixNano()}
		}
	}
	return map[string]any{"moves": moves, "dirs": dirs, "stamps": stamps, "box": box.ID(ctx)}
}

// batchDetail is undoDetail read back from the change log.
type batchDetail struct {
	PlanID string `json:"planId"`
	Detail struct {
		Moves  []recfs.Move     `json:"moves"`
		Dirs   []string         `json:"dirs"`
		Stamps map[string]stamp `json:"stamps"`
		Box    string           `json:"box"`
		Undoes int64            `json:"undoes"`
	} `json:"detail"`
}

func parseBatch(e store.ChangeEntry) (batchDetail, bool) {
	var d batchDetail
	if err := json.Unmarshal(e.Detail, &d); err != nil {
		return d, false
	}
	return d, true
}

// undoable are the batch renames of this box from the last day that nothing
// undid yet, newest first.
func (h *Media) undoable(ctx context.Context) ([]store.ChangeEntry, error) {
	if h.Store == nil {
		return nil, nil
	}
	since := h.now().Add(-UndoWindow)
	entries, err := h.Store.ChangesOf(ctx, since, 200, ActionBatchRename, ActionMove, ActionBatchUndo)
	if err != nil {
		return nil, err
	}
	undone := map[int64]bool{}
	var out []store.ChangeEntry
	for _, e := range entries { // newest first: an undo comes before what it undoes
		d, ok := parseBatch(e)
		if !ok || d.Detail.Box != box.ID(ctx) {
			continue
		}
		if e.Action == ActionBatchUndo {
			undone[d.Detail.Undoes] = true
		} else if !undone[e.ID] {
			out = append(out, e)
		}
	}
	return out, nil
}

// undoRecording is one recording going back: the main file before and after
// the undo, as base names for display.
type undoRecording struct {
	From   string `json:"from"`   // the path now
	To     string `json:"to"`     // the path it goes back to
	Before string `json:"before"` // base names
	After  string `json:"after"`
	Files  int    `json:"files"`
}

type undoBatch struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Recordings int       `json:"recordings"`
	Files      int       `json:"files"`
	// Kind is "rename" (a batch rename) or "move" (recordings moved into
	// another folder, media_move.go): both are undone the same way.
	Kind string `json:"kind"`
}

// undoList: GET /media/rename/undo → {batch}, the latest batch rename that
// can still be undone, or null. Reads the change log only.
func (h *Media) undoList(w http.ResponseWriter, r *http.Request) {
	entries, err := h.undoable(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the change log")
		return
	}
	out := map[string]any{"batch": nil}
	if len(entries) > 0 {
		e := entries[0]
		d, _ := parseBatch(e)
		recs := 0
		for _, m := range d.Detail.Moves {
			if recfs.IsMainFile(m.To) {
				recs++
			}
		}
		kind := "rename"
		if e.Action == ActionMove {
			kind = "move"
		}
		out["batch"] = undoBatch{ID: e.ID, At: e.At, ExpiresAt: e.At.Add(UndoWindow), Recordings: recs, Files: len(d.Detail.Moves), Kind: kind}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type undoRequest struct {
	ID int64 `json:"id"`
}

type undoProblem struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// undoPlan: POST /media/rename/undo/plan {id} → {items, folders, plan}. The
// plan moves every file back and removes the folders the rename made, when
// they are empty by then. Refused (409 undo_changed, with the problems) when
// any file has changed since.
func (h *Media) undoPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req undoRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.ID <= 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"id"}`)
		return
	}
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	entries, err := h.Store.ChangesOf(ctx, time.Time{}, 500, ActionBatchRename, ActionMove, ActionBatchUndo)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the change log")
		return
	}
	var target *store.ChangeEntry
	var det batchDetail
	for i, e := range entries {
		d, ok := parseBatch(e)
		if !ok || d.Detail.Box != box.ID(ctx) {
			continue
		}
		if e.Action == ActionBatchUndo && d.Detail.Undoes == req.ID {
			httpx.WriteError(w, r, http.StatusConflict, CodeUndoDone, "this rename was undone already")
			return
		}
		if e.Action != ActionBatchUndo && e.ID == req.ID {
			target, det = &entries[i], d
		}
	}
	if target == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeUndoNotFound, "no such batch rename on this box")
		return
	}
	if h.now().After(target.At.Add(UndoWindow)) {
		httpx.WriteError(w, r, http.StatusConflict, CodeUndoExpired, "a batch rename can be undone for a day")
		return
	}

	inUse, err := h.inUseChecker(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not check whether the recordings are in use")
		return
	}
	// Every file back where it came from, last move first.
	var back []recfs.Move
	var problems []undoProblem
	var items []undoRecording
	var mains []string
	for i := len(det.Detail.Moves) - 1; i >= 0; i-- {
		m := det.Detail.Moves[i]
		bad := func(reason string) { problems = append(problems, undoProblem{Path: m.To, Reason: reason}) }
		if _, err := recfs.Clean(m.To, roots); err != nil {
			bad(UndoMissing)
			continue
		}
		if _, err := recfs.Clean(m.From, roots); err != nil {
			bad(UndoMissing)
			continue
		}
		fi, err := h.FS.Lstat(m.To)
		switch {
		case err != nil || fi.Mode()&fs.ModeSymlink != 0 || fi.IsDir():
			bad(UndoMissing)
			continue
		}
		if _, err := h.FS.Lstat(m.From); err == nil {
			bad(UndoNameTaken)
			continue
		}
		if st, ok := det.Detail.Stamps[m.To]; ok && (fi.Size() != st.Size || fi.ModTime().UnixNano() != st.Mtime) {
			bad(UndoChanged)
			continue
		}
		if recfs.IsMainFile(m.To) {
			if why := inUse(m.To); why != "" {
				bad(UndoInUse)
				continue
			}
			mains = append(mains, m.To)
			items = append(items, undoRecording{From: m.To, To: m.From, Before: recfs.Base(m.To), After: recfs.Base(m.From)})
		}
		back = append(back, recfs.Move{From: m.To, To: m.From})
	}
	// Files the recording got since the rename go back with it: a cut list
	// the box wrote while it was watched, Kodi's files (R6). Left under the
	// new name they would belong to no recording.
	recorded := map[string]bool{}
	for _, m := range det.Detail.Moves {
		recorded[m.To] = true
	}
	for _, it := range items {
		files, err := recfs.Files(h.FS, it.From)
		if err != nil {
			continue
		}
		now, old := recfs.Base(it.From), recfs.Base(it.To)
		for _, f := range files[1:] {
			if recorded[f] {
				continue
			}
			to := path.Join(path.Dir(it.To), old+strings.TrimPrefix(path.Base(f), now))
			if _, err := h.FS.Lstat(to); err == nil {
				problems = append(problems, undoProblem{Path: f, Reason: UndoNameTaken})
				continue
			}
			back = append(back, recfs.Move{From: f, To: to})
		}
	}
	if len(problems) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeUndoChanged, "files changed since the rename; nothing can be undone",
			map[string]any{"problems": problems})
		return
	}
	// Folders the old names need again exist or are made (a recording moved
	// out of a folder the person removed since); the ones the rename made
	// go when empty.
	mk, err := recfs.MissingDirs(h.FS, back)
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	var gone []string
	for i := len(det.Detail.Dirs) - 1; i >= 0; i-- {
		if d := det.Detail.Dirs[i]; d != "" {
			gone = append(gone, d)
		}
	}
	changes := make([]plan.Change, 0, len(items)+len(gone)+len(mk))
	for i := range items {
		if recfs.IsVideoFile(items[i].From) {
			items[i].Files = 1 // an ordinary video file moves alone
		} else if fl, err := recfs.Files(h.FS, items[i].From); err == nil {
			items[i].Files = len(fl)
		}
		changes = append(changes, plan.Change{Type: "recording.rename", Before: items[i].From, After: items[i].To})
	}
	for _, d := range mk {
		changes = append(changes, plan.Change{Type: "folder.create", After: d})
	}
	for _, d := range gone {
		changes = append(changes, plan.Change{Type: "folder.remove", Before: d})
	}

	// The files go back where they came from: a replacement of the same size is told
	// from the original by its time as well, and the folders by their identity.
	movesFP := h.movesFingerprint(back)
	// Everything but what the box rewrites while a recording is watched (cut list, access
	// points): a cover or nfo replaced by another file of the same size makes the undo stale.
	var undoFiles []string
	for _, m := range back {
		if !boxRewritten(m.From) {
			undoFiles = append(undoFiles, m.From, m.To)
		}
	}
	fp := func(ctx context.Context) (string, error) {
		f, err := movesFP(ctx)
		return f + "|" + h.filesIdentity(undoFiles), err
	}
	current, _ := fp(ctx)
	p := h.Plans.Create(ctx, user, plan.Draft{
		Action:      ActionBatchUndo,
		Changes:     changes,
		Summary:     fmt.Sprintf("Undid the batch rename of %d recording(s) (%d files)", len(items), len(back)),
		Detail:      map[string]any{"moves": back, "undoes": target.ID, "box": box.ID(ctx)},
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			if err := h.inUseFailure(ctx, mains); err != nil {
				return err
			}
			defer h.refreshIndex(context.WithoutCancel(ctx))
			dirs, err := recfs.MissingDirs(h.FS, back)
			if err != nil {
				return err
			}
			if err := recfs.ApplyInto(h.FS, dirs, back); err != nil {
				return err
			}
			h.followMoves(ctx, back)
			for _, d := range gone {
				removeIfEmpty(h.FS, d)
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "folders": gone, "plan": p})
}

// removeIfEmpty removes the folder dir when nothing is in it; anything else
// in it (a file put there since) keeps it.
func removeIfEmpty(fsys recfs.FS, dir string) {
	// A real folder only: a link put there since (even one to an empty folder) is not removed.
	if fi, err := fsys.Lstat(dir); err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return
	}
	if entries, err := fsys.ReadDir(dir); err == nil && len(entries) == 0 {
		_ = fsys.Remove(dir)
	}
}

// boxRewritten reports a file the box itself rewrites while a recording is watched.
func boxRewritten(name string) bool {
	for _, suf := range []string{".cuts", ".ap", ".sc"} {
		if strings.HasSuffix(name, suf) {
			return true
		}
	}
	return false
}
