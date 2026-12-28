package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Every box is a source of the library (docs/archive/PLAN_LIBRARY_UX4.md, X-D1 to
// X-D3): the recordings of each box a profile may use and the household has
// not switched off are listed with the servers' titles, not only those of the
// box a request is addressed to. A box that does not answer shows what was
// read last; a box switched off is neither read nor listed.

// BoxSources is the registry of the installation's boxes.
type BoxSources interface {
	List() []boxes.Entry
	Online(id string) bool
}

// settingBoxesHidden is the global setting that holds the ids of the boxes
// the household switched off in the library (a JSON list of strings).
const settingBoxesHidden = "library.boxesHidden"

// maxShownBoxes bounds how many boxes one answer lists and one round reads
// (small hardware; a household has two or three).
const maxShownBoxes = 8

// libBox is one box as the library sees it.
type libBox struct {
	ID       string
	Name     string
	Instance string
	Local    bool
	Online   bool
	Selected bool
}

func (h *LibraryHub) hiddenBoxes(ctx context.Context) []string {
	if h.Store == nil {
		return nil
	}
	raw, err := h.Store.Setting(ctx, store.GlobalScope, settingBoxesHidden)
	if err != nil {
		return nil
	}
	var ids []string
	_ = json.Unmarshal(raw, &ids)
	return ids
}

// shownBoxes lists the boxes whose recordings the request sees: the box the
// request is addressed to always, then every other box the profile may use
// that is not switched off. Without a registry it is the selected box alone.
func (h *LibraryHub) shownBoxes(ctx context.Context) []libBox {
	if h.Recordings == nil {
		return nil
	}
	sel := box.Key(ctx)
	if h.BoxSources == nil {
		return []libBox{{ID: sel, Instance: index.BoxInstance(sel), Online: true, Selected: true}}
	}
	user, _ := httpx.User(ctx)
	hidden := h.hiddenBoxes(ctx)
	var out []libBox
	for _, e := range h.BoxSources.List() {
		selected := e.ID == sel
		if !selected && (!user.MayUseBox(e.ID) || slices.Contains(hidden, e.ID)) {
			continue
		}
		if len(out) >= maxShownBoxes && !selected {
			continue
		}
		out = append(out, libBox{ID: e.ID, Name: e.Name, Instance: index.BoxInstance(e.ID), Local: e.Local, Online: h.BoxSources.Online(e.ID), Selected: selected})
	}
	if !slices.ContainsFunc(out, func(b libBox) bool { return b.Selected }) {
		out = append(out, libBox{ID: sel, Instance: index.BoxInstance(sel), Online: true, Selected: true})
	}
	return out
}

// boxScopes are the instance ids of the shown boxes: what the index may list.
func (h *LibraryHub) boxScopes(ctx context.Context) []string {
	shown := h.shownBoxes(ctx)
	if len(shown) == 0 {
		return nil
	}
	out := make([]string, len(shown))
	for i, b := range shown {
		out[i] = b.Instance
	}
	return out
}

// boxCtx addresses ctx to another box the way the API layer does.
func (h *LibraryHub) boxCtx(ctx context.Context, b libBox) context.Context {
	ctx = box.With(ctx, b.ID)
	if h.BoxSources != nil && !b.Local {
		ctx = box.WithRemote(ctx)
	}
	return ctx
}

// refreshBoxes brings every shown box up to date. The selected box is read
// before the answer the first time (as before); the others only in the
// background, one box at a time, and only while they answer: a box that is
// off keeps its last known entries.
func (h *LibraryHub) refreshBoxes(ctx context.Context) {
	for _, b := range h.shownBoxes(ctx) {
		if b.Selected {
			h.refreshBox(ctx)
			continue
		}
		if !b.Online {
			continue
		}
		h.refreshBoxLater(ctx, b)
	}
}

// refreshBoxLater starts a background read of a box that is not the selected
// one when its entries are missing or older than boxRefresh.
func (h *LibraryHub) refreshBoxLater(ctx context.Context, b libBox) {
	st, _ := h.Index.BoxState(ctx, b.ID)
	if st.SyncedAt != 0 && h.now().Sub(time.Unix(st.SyncedAt, 0)) < boxRefresh {
		return
	}
	h.boxes.mu.Lock()
	if h.boxes.running == nil {
		h.boxes.running = map[string]bool{}
	}
	if h.boxes.running[b.ID] {
		h.boxes.mu.Unlock()
		return
	}
	h.boxes.running[b.ID] = true
	h.boxes.mu.Unlock()
	bg := h.boxCtx(context.WithoutCancel(ctx), b)
	go func() {
		defer func() {
			h.boxes.mu.Lock()
			delete(h.boxes.running, b.ID)
			h.boxes.mu.Unlock()
		}()
		h.boxes.read.Lock() // one box read at a time
		defer h.boxes.read.Unlock()
		h.syncBox(bg, b.ID)
	}()
}

// boxWatchFirst and boxWatchEvery pace the timer that reads the other boxes
// without anyone opening the library.
const (
	boxWatchFirst = 90 * time.Second
	boxWatchEvery = boxRefresh
)

// WatchBoxes runs until ctx is done; meant for its own goroutine. Every few
// minutes it brings the entries of every box up to date that is not switched
// off and answers, one box at a time, so a box nobody opens the library for
// is not as old as the last visit (UXR-4 of the UX 4 run).
func (h *LibraryHub) WatchBoxes(ctx context.Context) {
	timer := time.NewTimer(boxWatchFirst)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			h.boxWatchStep(ctx)
			timer.Reset(boxWatchEvery)
		}
	}
}

// boxWatchStep is one round of the watch. It works without a profile, so it
// follows the household's switch and the limit, not a profile's rights (the
// rights apply when the library is read).
func (h *LibraryHub) boxWatchStep(ctx context.Context) {
	if h.Recordings == nil || h.BoxSources == nil || h.Index == nil {
		return
	}
	hidden := h.hiddenBoxes(ctx)
	n := 0
	for _, e := range h.BoxSources.List() {
		if slices.Contains(hidden, e.ID) {
			continue
		}
		if n++; n > maxShownBoxes {
			break
		}
		if ctx.Err() != nil {
			return
		}
		if !h.BoxSources.Online(e.ID) {
			continue
		}
		st, _ := h.Index.BoxState(ctx, e.ID)
		if st.SyncedAt != 0 && h.now().Sub(time.Unix(st.SyncedAt, 0)) < boxRefresh {
			continue
		}
		h.boxes.mu.Lock()
		if h.boxes.running == nil {
			h.boxes.running = map[string]bool{}
		}
		busy := h.boxes.running[e.ID]
		h.boxes.running[e.ID] = true
		h.boxes.mu.Unlock()
		if busy {
			continue
		}
		h.boxes.read.Lock() // one box read at a time
		h.syncBox(h.boxCtx(ctx, libBox{ID: e.ID, Local: e.Local}), e.ID)
		h.boxes.read.Unlock()
		h.boxes.mu.Lock()
		delete(h.boxes.running, e.ID)
		h.boxes.mu.Unlock()
	}
}

// --- the boxes as the library lists them, and the switch ---------------

type libBoxView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Instance string `json:"instance"`
	// Full says DreamHub runs on the box; a Basic box is read through its
	// web interface and may lack fields (sizes, play position).
	Full     bool `json:"full"`
	Selected bool `json:"selected"`
	// Shown is the household's switch; the selected box is always shown.
	Shown bool `json:"shown"`
	// Online: the box answered its latest poll. Only boxes the profile may
	// use are listed.
	Online bool `json:"online"`
	// SyncedAt is when the box was read last (0 = never): the "as of" of an
	// offline box.
	SyncedAt   int64 `json:"syncedAt,omitempty"`
	Entries    int   `json:"entries"`
	Recordings int   `json:"recordings"`
	Unmatched  int   `json:"unmatched"`
	// Stale: shown, but not reachable now, so what is listed is the last
	// known state.
	Stale bool `json:"stale,omitempty"`
	// Capped: switched on, but past the limit of boxes one answer lists and
	// one round reads, so it is not in the library until another is off.
	Capped bool `json:"capped,omitempty"`
}

// boxList answers GET /api/v1/library/boxes: every box the profile may use,
// with its switch, its state and when it was read last.
func (h *LibraryHub) boxList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := []libBoxView{}
	if h.Recordings != nil && h.BoxSources != nil {
		sel := box.Key(ctx)
		user, _ := httpx.User(ctx)
		hidden := h.hiddenBoxes(ctx)
		listed := map[string]bool{}
		for _, b := range h.shownBoxes(ctx) {
			listed[b.ID] = true
		}
		for _, e := range h.BoxSources.List() {
			if !user.MayUseBox(e.ID) {
				continue
			}
			st, _ := h.Index.BoxState(ctx, e.ID)
			v := libBoxView{ID: e.ID, Name: e.Name, Instance: st.Instance, Full: e.Local, Selected: e.ID == sel,
				Shown: e.ID == sel || !slices.Contains(hidden, e.ID), Online: h.BoxSources.Online(e.ID),
				SyncedAt: st.SyncedAt, Entries: st.Entries, Recordings: st.Recordings, Unmatched: st.Unmatched}
			v.Stale = v.Shown && !v.Online && v.SyncedAt != 0
			v.Capped = v.Shown && !listed[e.ID]
			out = append(out, v)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"boxes": out})
}

// boxShow answers POST /api/v1/library/boxes/{id}/show with {"show": bool}:
// the household's switch *Show in the library*. It changes what the library
// lists, nothing on a box, so there is no preview; switching a box off keeps
// what was read (switching it on again shows it at once). The selected box
// cannot be switched off.
func (h *LibraryHub) boxShow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	var body struct {
		Show *bool `json:"show"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Show == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"show": true|false}`)
		return
	}
	if h.BoxSources == nil || h.Store == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such box")
		return
	}
	known := false
	for _, e := range h.BoxSources.List() {
		known = known || e.ID == id
	}
	if !known {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such box")
		return
	}
	if !*body.Show && id == box.Key(ctx) {
		httpx.WriteError(w, r, http.StatusConflict, "box_selected", "the selected box is always shown")
		return
	}
	hidden := slices.DeleteFunc(slices.Clone(h.hiddenBoxes(ctx)), func(s string) bool { return s == id })
	if !*body.Show {
		hidden = append(hidden, id)
	}
	slices.Sort(hidden)
	var val json.RawMessage
	if len(hidden) > 0 {
		val, _ = json.Marshal(hidden)
	}
	if err := h.Store.WriteSettings(ctx, []store.SettingWrite{{UserID: store.GlobalScope, Key: settingBoxesHidden, Value: val}}, store.ChangeEntry{}); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the switch")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "show": *body.Show})
}
