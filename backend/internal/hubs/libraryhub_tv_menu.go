package hubs

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The TV's own context menu (RC100 step 5): mark a box recording as seen or
// not seen, take a title out of Continue watching, move this box's recordings
// to the trash (with a preview), and list the recordings no film or series
// could be matched to. Titles of a media server are never deleted from here.

// tvContinueSpare is how many extra titles the continue row reads, so the row
// is still full after hidden ones are left out.
const tvContinueSpare = 20

// tvUnmatchedEntry is the entry part of the key of a recording that is in no
// library entry: "<box>:~#<path>".
const tvUnmatchedEntry = "~"

// withoutHidden drops what the person took out of Continue watching; a title
// watched after that comes back.
func (h *LibraryHub) withoutHidden(ctx context.Context, items []libItemView) []libItemView {
	if h.Store == nil || len(items) == 0 {
		return items
	}
	hidden, err := h.Store.HiddenContinue(ctx)
	if err != nil || len(hidden) == 0 {
		return items
	}
	out := items[:0:0]
	for _, it := range items {
		if at, ok := hidden[it.Instance+"\x00"+it.Ref]; ok && it.LastViewedAt <= at {
			continue
		}
		out = append(out, it)
	}
	return out
}

func (h *LibraryHub) tvHideContinue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"key": "<card key>"}`)
		return
	}
	instance, ref, ok := splitKey(body.Key)
	if !ok || h.Store == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	if err := h.Store.HideContinue(r.Context(), instance, ref, h.now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the note")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion})
}

// tvBoxTarget is one recording a TV key points at.
type tvBoxTarget struct{ Path, Title string }

// tvBoxTargets resolves the keys of this box's recordings: a recording
// ("…#<path>"), a film entry (its recording, the one left part-way first), a
// recording in no entry ("~#<path>"). A series entry is refused: it is never
// handled as a whole from the TV. msg is "" when all went well.
func (h *LibraryHub) tvBoxTargets(ctx context.Context, keys []string) (out []tvBoxTarget, status int, msg string) {
	scope := h.boxScope(ctx)
	if scope == "" {
		return nil, http.StatusConflict, "no box"
	}
	seen := map[string]bool{}
	add := func(p, title string) {
		if p != "" && !seen[p] {
			seen[p] = true
			if title == "" {
				title = strings.TrimSuffix(path.Base(p), ".ts")
			}
			out = append(out, tvBoxTarget{p, title})
		}
	}
	for _, k := range keys {
		inst, ref, ok := splitKey(k)
		if !ok || inst != scope {
			return nil, http.StatusNotFound, "only this box's recordings"
		}
		entry, recPath := splitBoxRef(ref)
		if entry == tvFileEntry {
			clean, _, status, msg := h.folderFile(ctx, recPath)
			if status != 0 {
				return nil, status, msg
			}
			add(clean, strings.TrimSuffix(path.Base(clean), path.Ext(clean)))
			continue
		}
		if entry == tvUnmatchedEntry {
			lefts, err := h.Index.BoxLefts(ctx, scope, "")
			if err != nil {
				return nil, http.StatusInternalServerError, "could not read the index"
			}
			found := false
			for _, l := range lefts {
				if l.Path == recPath {
					add(l.Path, l.Title)
					found = true
				}
			}
			if !found {
				return nil, http.StatusNotFound, "no such recording"
			}
			continue
		}
		row, ok, err := h.Index.Get(ctx, inst, entry)
		if err != nil {
			return nil, http.StatusInternalServerError, "could not read the index"
		}
		if !ok {
			return nil, http.StatusNotFound, "no such title"
		}
		recs, marks, err := h.tvBoxRecs(ctx, inst, entry)
		if err != nil || len(recs) == 0 {
			return nil, http.StatusNotFound, "no such title"
		}
		if recPath == "" {
			if row.Kind == "series" {
				return nil, http.StatusConflict, "choose single episodes, not a whole series"
			}
			rec := pickRec(recs, marks)
			add(rec.Path, rec.Title)
			continue
		}
		found := false
		for _, rec := range recs {
			if rec.Path == recPath {
				add(rec.Path, rec.Title)
				found = true
			}
		}
		if !found {
			return nil, http.StatusNotFound, "no such recording"
		}
	}
	if len(out) == 0 {
		return nil, http.StatusBadRequest, "nothing chosen"
	}
	return out, 0, ""
}

type tvKeysBody struct {
	Key  string   `json:"key"`
	Keys []string `json:"keys"`
	Seen *bool    `json:"seen"`
}

func (b tvKeysBody) all() []string {
	if b.Key != "" {
		return append([]string{b.Key}, b.Keys...)
	}
	return b.Keys
}

// tvSeen marks this box's recordings as seen or not seen: the household's own
// note, nothing on the box changes, so there is no preview.
func (h *LibraryHub) tvSeen(w http.ResponseWriter, r *http.Request) {
	var body tvKeysBody
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Seen == nil || len(body.all()) == 0 || len(body.all()) > 50 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"keys": [...], "seen": true|false}`)
		return
	}
	ctx := r.Context()
	targets, status, msg := h.tvBoxTargets(ctx, body.all())
	if status != 0 || h.Store == nil {
		if status == 0 {
			status, msg = http.StatusInternalServerError, "could not save the mark"
		}
		httpx.WriteError(w, r, status, CodeLibraryNotFound, msg)
		return
	}
	scope := h.boxScope(ctx)
	for _, t := range targets {
		if err := h.Store.SetBoxSeen(ctx, scope, t.Path, *body.Seen, h.now().Unix()); err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the mark")
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "n": len(targets)})
}

// tvTrashPlanner is what the media hub gives for moving recordings to the trash.
type tvTrashPlanner interface {
	PlanTrashPaths(ctx context.Context, user store.User, paths []string) (plan.Plan, error)
}

// tvTrashPlan prepares moving this box's recordings to the trash: the answer
// names the recordings, and the plan is applied through plans/{token}/apply
// like every other change. A recording that is being recorded or played is
// refused by the plan itself.
func (h *LibraryHub) tvTrashPlan(w http.ResponseWriter, r *http.Request) {
	var body tvKeysBody
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.all()) == 0 || len(body.all()) > 50 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"keys": [...]} with 1–50 keys`)
		return
	}
	ctx := r.Context()
	planner, ok := h.Recordings.(tvTrashPlanner)
	if !ok {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryPlayUnavailable, "deleting needs DreamHub on the box")
		return
	}
	targets, status, msg := h.tvBoxTargets(ctx, body.all())
	if status != 0 {
		httpx.WriteError(w, r, status, CodeLibraryNotFound, msg)
		return
	}
	paths := make([]string, 0, len(targets))
	for _, t := range targets {
		paths = append(paths, t.Path)
	}
	user, _ := httpx.User(ctx)
	pl, err := planner.PlanTrashPaths(ctx, user, paths)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	lines := []string{fmt.Sprintf("Moved %d recording(s) to the trash", len(targets))}
	for _, t := range targets { // every title: the TV preview scrolls (at most 50)
		lines = append(lines, t.Title)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "token": pl.ID, "lines": lines, "n": len(targets), "box": h.tvBoxName(ctx)})
}

// tvUnmatched lists the recordings of this box that are in no film or series,
// as cards (kind tiles without a picture) the menu can play, mark and trash.
func (h *LibraryHub) tvUnmatched(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := h.boxScope(ctx)
	cards := []tvCard{}
	if scope != "" {
		h.refreshBox(ctx)
		lefts, err := h.Index.BoxLefts(ctx, scope, "")
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		var marks map[string]bool
		if h.Store != nil {
			marks, _ = h.Store.BoxSeen(ctx, scope)
		}
		for _, l := range lefts {
			title := strings.TrimSpace(l.Title)
			if title == "" {
				title = strings.TrimSuffix(path.Base(l.Path), ".ts")
			}
			c := tvCard{K: scope + ":" + tvUnmatchedEntry + "#" + l.Path, T: title, S: "B"}
			if marks[l.Path] {
				c.W = 2
			}
			cards = append(cards, c)
			if len(cards) >= 200 {
				break
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "items": cards})
}

// unmatchedRecs is the recording of a "~#<path>" key as the player needs it
// (nil when the box's list does not hold the path).
func (h *LibraryHub) unmatchedRecs(ctx context.Context, inst, recPath string) []index.BoxRec {
	lefts, err := h.Index.BoxLefts(ctx, inst, "")
	if err != nil {
		return nil
	}
	for _, l := range lefts {
		if l.Path == recPath {
			return []index.BoxRec{{Path: l.Path, Title: l.Title, Time: l.Time}}
		}
	}
	return nil
}

// tvRecording is one line of the recordings list: a recording of this box, matched or not.
type tvRecording struct {
	K string `json:"k"`
	T string `json:"t"`
	// Ts is the start of the recording (Unix seconds, UTC), from the index, never from the file name.
	Ts int64 `json:"ts"`
	// W: 0 unseen, 1 started, 2 seen. P: percent when started.
	W int `json:"w"`
	P int `json:"p,omitempty"`
	// Sz is the size of the file in bytes (0 when the index does not know it).
	Sz int64 `json:"sz,omitempty"`
	// G is the title of the film or series entry the recording belongs to (the grouping of the list); empty for a recording in no entry.
	G string `json:"g,omitempty"`
	// E: the episode label ("S2E5") of a recording in a series entry.
	E string `json:"e,omitempty"`
	// U: the recording is in no film or series.
	U bool `json:"u,omitempty"`
	// I: the address of the recording's own cover file as a picture (the image route, rc=); only when there is one.
	I string `json:"i,omitempty"`
}

// tvRecordings lists all recordings of this box, newest first, matched or not,
// so the TV can show a plain list with date and state (no posters needed).
func (h *LibraryHub) tvRecordings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := h.boxScope(ctx)
	items := []tvRecording{}
	total := 0
	if scope != "" {
		h.refreshBox(ctx)
		recs, err := h.Index.BoxAllRecs(ctx, scope)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		lefts, err := h.Index.BoxLefts(ctx, scope, "")
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		var marks map[string]bool
		if h.Store != nil {
			marks, _ = h.Store.BoxSeen(ctx, scope)
		}
		pathOf := map[string]string{}     // the recording's path by its key, for the cover files
		entryTitle := map[string]string{} // the title of the film or series each recording belongs to
		for _, rc := range recs {
			if _, done := entryTitle[rc.Ref]; !done {
				if row, ok, err := h.Index.GetStored(ctx, scope, rc.Ref); err == nil && ok {
					entryTitle[rc.Ref] = strings.TrimSpace(row.Title)
				} else {
					entryTitle[rc.Ref] = ""
				}
			}
			title := strings.TrimSpace(rc.Title)
			if title == "" {
				title = strings.TrimSuffix(path.Base(rc.Path), ".ts")
			}
			state, pct := tvBoxState(rc.BoxRec, marks)
			k := tvBoxKey(scope, rc.Ref, rc.Path)
			pathOf[k] = rc.Path
			items = append(items, tvRecording{K: k, T: title, Ts: rc.Time, W: state, P: pct, E: tvBoxEpisodeLabel(rc.BoxRec), Sz: rc.Size, G: entryTitle[rc.Ref]})
		}
		for _, l := range lefts {
			title := strings.TrimSpace(l.Title)
			if title == "" {
				title = strings.TrimSuffix(path.Base(l.Path), ".ts")
			}
			c := tvRecording{K: tvBoxKey(scope, tvUnmatchedEntry, l.Path), T: title, Ts: l.Time, U: true}
			pathOf[c.K] = l.Path
			if marks[l.Path] {
				c.W = 2
			}
			items = append(items, c)
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].Ts > items[j].Ts })
		// total counts matched and unmatched recordings of this box before the cut (A5).
		total = len(items)
		if len(items) > 300 {
			items = items[:300]
		}
		h.tvRecordingCovers(ctx, scope, items, pathOf)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "box": h.tvBoxName(ctx), "items": items, "total": total})
}

// tvRecordingCovers gives each recording of the page that has a cover file of its own the address of that picture
// (docs/PLAN_METADATA_SOURCES.md, S1): the folders are read once, no file is opened, nothing is asked of the outside.
func (h *LibraryHub) tvRecordingCovers(ctx context.Context, scope string, items []tvRecording, pathOf map[string]string) {
	lc := h.covers()
	if lc == nil || scope != h.boxScope(ctx) {
		return
	}
	paths := make([]string, 0, len(items))
	for _, it := range items {
		if p := pathOf[it.K]; p != "" {
			paths = append(paths, p)
		}
	}
	have := lc.LocalCoverPaths(ctx, paths)
	for i := range items {
		if p := pathOf[items[i].K]; p != "" && have[p] {
			items[i].I = recordingCoverURL(p)
		}
	}
}
