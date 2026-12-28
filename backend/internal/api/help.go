package api

import (
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/help"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// handleHelp serves the user guide for the Help panel: the same text the MCP
// server offers as a resource, in the asked language (German or English; any
// other gets English and the answer says so), cut into chapters and sections.
// It describes the program, not the box, so every signed-in profile may read it.
func handleHelp(Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, help.For(r.URL.Query().Get("lang")))
	}
}
