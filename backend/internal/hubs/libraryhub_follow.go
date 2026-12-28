package hubs

import (
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Following a series (docs/PLAN_LIBRARY.md, decisions 9–12). A follow is the
// person's intent, kept for the whole installation and keyed by the title, so
// it is the same follow whichever server the page was opened on. It changes
// nothing on a server or a box (so it is written directly, and undone by
// *Stop following*); the levels that would act — *Do it myself* — need a
// confirmed rule and arrive with stage 5, so the API refuses that level now.

// CodeLibraryBadFollow is the answer to a follow the hub cannot store.
const CodeLibraryBadFollow = "library_bad_follow"

type libFollowBody struct {
	Level     string `json:"level"`
	Daily     bool   `json:"daily"`
	Paused    bool   `json:"paused"`
	RecordBox string `json:"recordBox"`
}

// followRow finds the series entry the path names.
func (h *LibraryHub) followRow(w http.ResponseWriter, r *http.Request) (index.Row, bool) {
	row, ok, err := h.Index.Get(r.Context(), r.PathValue("id"), r.PathValue("ref"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return row, false
	}
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return row, false
	}
	if row.Kind != "series" {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadFollow, "only a series can be followed")
		return row, false
	}
	return row, true
}

func (h *LibraryHub) followState(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	f, found, err := h.Store.LibraryFollow(r.Context(), row.TitleKey)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the follow")
		return
	}
	var out any
	if found {
		out = f
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"follow": out, "levels": []string{store.FollowRemember, store.FollowTell, store.FollowSuggest}})
}

func (h *LibraryHub) followSet(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	var body libFollowBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"level","daily","paused"}`)
		return
	}
	switch body.Level {
	case "":
		body.Level = store.FollowTell // the default level
	case store.FollowRemember, store.FollowTell, store.FollowSuggest:
	default:
		httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadFollow, "this level is not available yet")
		return
	}
	prev, had, err := h.Store.LibraryFollow(r.Context(), row.TitleKey)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the follow")
		return
	}
	f := store.Follow{TitleKey: row.TitleKey, Instance: row.Instance, Ref: row.Ref, Title: row.Title, Level: body.Level, Daily: body.Daily, Paused: body.Paused, RecordBoxID: body.RecordBox}
	switch {
	case f.RecordBoxID != "":
	case had:
		f.RecordBoxID = prev.RecordBoxID // never "whatever box is selected now"
	default:
		f.RecordBoxID = box.Key(r.Context())
	}
	if had {
		f.Instance, f.Ref = prev.Instance, prev.Ref
	}
	if err := h.Store.SaveLibraryFollow(r.Context(), f, h.now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the follow")
		return
	}
	// A followed series is remembered implicitly (D2): one heart, no second
	// button. Following again changes nothing about an entry already there.
	_, _ = h.Store.AddLibraryWatch(r.Context(), store.Watch{TitleKey: row.TitleKey, Kind: row.Kind, Title: row.Title, Year: row.Year, IDs: row.IDs, Source: "follow"}, h.now().Unix())
	got, _, _ := h.Store.LibraryFollow(r.Context(), row.TitleKey)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"follow": got})
}

func (h *LibraryHub) followStop(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteLibraryFollow(r.Context(), row.TitleKey); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not stop following")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"follow": nil})
}
