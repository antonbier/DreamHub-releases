package hubs

import (
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// The page of a box entry (U1, docs/archive/PLAN_LIBRARY_UX2.md): a recognised
// recording opens a page of the library, not the recordings folder. The page
// lists the entry's recordings (a film: its copies; a series: seasons and
// episodes as far as the guide text names them, the rest as loose
// recordings), says which servers have the same title, and links to the
// folder under Recordings. Nothing here changes anything.

type boxPageServer struct {
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
}

func (h *LibraryHub) boxPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inst := h.boxScope(ctx)
	if inst == "" {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return
	}
	ref := r.PathValue("ref")
	row, ok, err := h.Index.Get(ctx, inst, ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return
	}
	recs, err := h.Index.BoxRecs(ctx, inst, ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if h.Store != nil {
		if seen, err := h.Store.BoxSeen(ctx, inst); err == nil {
			for i := range recs {
				recs[i].Seen, recs[i].Started = boxState(recs[i], seen)
			}
		}
	}
	rows, _ := h.Index.Members(ctx, inst, ref, []string{inst})
	also := []boxPageServer{}
	for _, m := range rows {
		if index.IsBox(m.Instance) {
			continue
		}
		s := boxPageServer{Instance: m.Instance, Ref: m.Ref, Kind: m.Kind}
		if in, found, _ := h.Instances.ByID(ctx, m.Instance); found {
			s.Name = in.Name
		}
		also = append(also, s)
	}
	info := []index.Row{row}
	_ = h.Index.FillBox(ctx, info)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"item": info[0], "recordings": recs, "also": also, "box": box.Key(ctx),
	})
}

// boxLeft lists the recordings that are in no library entry, with the reason
// (U2): unknown (no sign of a film or series), film_open (a film without a
// year that TMDB could not settle), stub (a short copy next to a longer one),
// no_title. Reads only.
func (h *LibraryHub) boxLeft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inst := h.boxScope(ctx)
	if inst == "" {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": []index.BoxLeft{}, "total": 0})
		return
	}
	h.refreshBox(ctx)
	items, err := h.Index.BoxLefts(ctx, inst, r.URL.Query().Get("reason"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	st, _ := h.Index.BoxState(ctx, box.Key(ctx))
	// Counted but not listed: the box was read before the list was kept (an
	// update). Read it again now instead of answering with an empty list, but
	// only when no other read of the box's locations runs (the same admission
	// as every other caller); otherwise the snapshot there is is the answer.
	if len(items) == 0 && st.Unmatched > 0 && r.URL.Query().Get("reason") == "" && h.admitRefresh(box.Key(ctx)) {
		func() {
			defer h.releaseRefresh(box.Key(ctx))
			h.syncBox(ctx, box.Key(ctx))
		}()
		items, _ = h.Index.BoxLefts(ctx, inst, "")
		st, _ = h.Index.BoxState(ctx, box.Key(ctx))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": st.Unmatched, "shown": len(items)})
}

// boxSeen marks a recording of the box as seen, or takes the mark away (the
// household's own note, kept by DreamHub: nothing on the box changes, so
// there is no preview). Body {path, seen}; the path must be one of the
// recordings the library knows.
func (h *LibraryHub) boxSeen(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inst := h.boxScope(ctx)
	var body struct {
		Path string `json:"path"`
		Seen *bool  `json:"seen"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Path == "" || body.Seen == nil || len(body.Path) > 600 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"path", "seen": true|false}`)
		return
	}
	if inst == "" || h.Store == nil || !h.Index.BoxHasRec(ctx, inst, body.Path) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording in the library")
		return
	}
	if err := h.Store.SetBoxSeen(ctx, inst, body.Path, *body.Seen, h.now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the mark")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"path": body.Path, "seen": *body.Seen})
}

// boxState is what to say of one recording: the person's mark first (seen or
// not seen), else what the box's own player kept — stopped near the end counts
// as seen (the same rule as *Continue watching*), stopped earlier as started
// (seconds in). A recording never played, or whose length is unknown, is
// neither.
func boxState(rec index.BoxRec, marks map[string]bool) (seen bool, started int64) {
	if m, ok := marks[rec.Path]; ok {
		return m, 0
	}
	if rec.Resume <= 0 {
		return false, 0
	}
	if rec.Length <= 0 {
		return false, rec.Resume
	}
	if worthOffering(float64(rec.Resume), float64(rec.Length)) {
		return false, rec.Resume
	}
	return true, 0
}
