package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Favourites (docs/SIMPLEVIEW_PLAN.md, E3): what a profile starred, per box.
// The simple view shows them first; nothing else reads them. A profile's own
// choice, so any profile may set its own — like its language.

func handleListFavourites(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Library items come in the old shape (kind plex / jellyfin, the
		// item's own key) unless ?shape=library asks for the stored rows
		// (kind library, key "<instance>/<ref>").
		read := d.Store.Favourites
		if r.URL.Query().Get("shape") == "library" {
			read = d.Store.FavouritesRaw
		}
		list, err := read(r.Context(), current(r).ID)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the favourites")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"favourites": list})
	}
}

// handleSetFavourite: {kind, key, title, favourite}.
func handleSetFavourite(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind      string `json:"kind"`
			Key       string `json:"key"`
			Title     string `json:"title"`
			Favourite *bool  `json:"favourite"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Favourite == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"kind": "recording"|"library"|"plex"|"jellyfin", "key", "title", "favourite": true|false}`)
			return
		}
		key, title := strings.TrimSpace(body.Key), strings.TrimSpace(body.Title)
		if (body.Kind != store.FavRecording && body.Kind != store.FavLibrary && body.Kind != store.FavPlex && body.Kind != store.FavJellyfin) || key == "" || utf8.RuneCountInString(key) > 200 || utf8.RuneCountInString(title) > 200 {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was saved", map[string]httpx.FieldError{"key": {Code: "invalid"}})
			return
		}
		if body.Kind == store.FavLibrary && !strings.Contains(key, "/") { // "<instance>/<ref>"
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was saved", map[string]httpx.FieldError{"key": {Code: "invalid"}})
			return
		}
		if title == "" {
			title = key
		}
		err := d.Store.SetFavourite(r.Context(), current(r).ID, store.Favourite{Kind: body.Kind, Key: key, Title: title}, *body.Favourite)
		if errors.Is(err, store.ErrTooManyFavourites) {
			httpx.WriteError(w, r, http.StatusConflict, "too_many_favourites", "too many favourites; remove one first")
			return
		}
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the favourite")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
