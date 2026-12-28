package hubs

import (
	"context"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The notes of a followed series (docs/PLAN_LIBRARY.md, decisions 9 and 10).
// A note is derived from what the index knows each time it is asked — nothing
// is stored, nothing is sent, nothing is changed — so it can never drift from
// the sources. Notes are for the levels *Tell me* and *Suggest*; *Remember*
// and a paused follow have none. (*Suggest* adds actions only with stage 5.)
//
// Times are Unix seconds in UTC; a day here is 24 hours, so "no recording for
// two days" does not depend on the time zone of the screen.

// Note codes. The API sends codes and facts, the screen turns them into words.
const (
	NoteUnwatched = "unwatched"   // N episodes on a server are not watched yet
	NoteBoxQuiet  = "box_quiet"   // a daily series with a SerienRecorder marker: no recording for N days
	NoteGone      = "source_gone" // the entry the follow was made on is no longer in the library
)

// boxQuietDays is how long a daily series may go without a recording while
// SerienRecorder is set to record it before DreamHub says so.
const boxQuietDays = 2

type followNote struct {
	Code string `json:"code"`
	N    int    `json:"n,omitempty"`
}

// followView is a follow with what the library knows of it now.
type followView struct {
	store.Follow
	Sources []index.Source `json:"sources"`
	Poster  string         `json:"poster,omitempty"`
	// Unwatched is how many episodes the first server that has the series has
	// not seen (0 when no server has it).
	Unwatched int          `json:"unwatched,omitempty"`
	OnBox     bool         `json:"onBox,omitempty"`
	Notes     []followNote `json:"notes"`
}

func (h *LibraryHub) followViews(ctx context.Context) ([]followView, error) {
	fs, err := h.Store.LibraryFollows(ctx)
	if err != nil {
		return nil, err
	}
	now := h.now().Unix()
	out := make([]followView, 0, len(fs))
	for _, f := range fs {
		rows, err := h.Index.Members(ctx, f.Instance, f.Ref, h.boxScopes(ctx))
		if err != nil {
			return nil, err
		}
		out = append(out, deriveFollow(f, rows, now))
	}
	return out, nil
}

// deriveFollow is pure: a follow, the index rows of its title and the time.
func deriveFollow(f store.Follow, rows []index.Row, now int64) followView {
	v := followView{Follow: f, Sources: []index.Source{}, Notes: []followNote{}}
	var boxRow *index.Row
	for k := range rows {
		r := &rows[k]
		if index.IsBox(r.Instance) {
			boxRow, v.OnBox = r, true
			continue
		}
		v.Sources = append(v.Sources, index.Source{Instance: r.Instance, Ref: r.Ref, Watched: r.Watched})
		if v.Poster == "" {
			v.Poster = r.Poster
		}
		if len(v.Sources) == 1 && r.LeafCount > r.ViewedLeafCount {
			v.Unwatched = r.LeafCount - r.ViewedLeafCount
		}
	}
	if f.Level == store.FollowRemember || f.Paused {
		return v
	}
	if len(rows) == 0 {
		v.Notes = append(v.Notes, followNote{Code: NoteGone})
		return v
	}
	if v.Unwatched > 0 {
		v.Notes = append(v.Notes, followNote{Code: NoteUnwatched, N: v.Unwatched})
	}
	// A daily series has no "missing" arithmetic; the useful note is that the
	// recorder is set to record it and nothing came for a while.
	if f.Daily && boxRow != nil && boxRow.Box != nil && boxRow.Box.Via == "marker" && boxRow.AddedAt > 0 {
		if days := int((now - boxRow.AddedAt) / 86400); days >= boxQuietDays {
			v.Notes = append(v.Notes, followNote{Code: NoteBoxQuiet, N: days})
		}
	}
	return v
}

func (h *LibraryHub) followList(w http.ResponseWriter, r *http.Request) {
	vs, err := h.followViews(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the follows")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"follows": vs})
}
