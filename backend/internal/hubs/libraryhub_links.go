package hubs

import (
	"context"
	"errors"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/plan"
)

// The merge of stage 3 (docs/PLAN_LIBRARY.md, decision 4): the same title on
// several servers is one entry. The index joins on a sure id; this file is
// the person's correction of a wrong or missing join. A correction is a
// preview first and is kept through a resync and through a server removed
// and added back (library_link).

// CodeLibraryBadLink is the answer to a correction the index cannot make.
const CodeLibraryBadLink = "library_bad_link"

// sources lists every server the title of an item is on, itself first, and
// whether the person has corrected the item.
func (h *LibraryHub) sources(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	rows, err := h.Index.Members(r.Context(), i.ID, r.PathValue("ref"), h.boxScopes(r.Context()))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if len(rows) == 0 {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return
	}
	corrected, _ := h.Index.Corrected(r.Context(), i.ID, r.PathValue("ref"))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": rows, "corrected": corrected})
}

type libLinkBody struct {
	Op       string `json:"op"` // link | split | reset
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
	Target   *struct {
		Instance string `json:"instance"`
		Ref      string `json:"ref"`
	} `json:"target,omitempty"`
}

// planLink previews a correction: which entries become one, or which one is
// taken apart, or that the person's correction is dropped.
func (h *LibraryHub) planLink(w http.ResponseWriter, r *http.Request) {
	var body libLinkBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"op":"link|split|reset","instance","ref","target"}`)
		return
	}
	item := index.Ref{Instance: body.Instance, Ref: body.Ref}
	var target *index.Ref
	if body.Target != nil {
		target = &index.Ref{Instance: body.Target.Instance, Ref: body.Target.Ref}
	}
	lc, err := h.Index.PlanLink(r.Context(), body.Op, item, target)
	if err != nil {
		if errors.Is(err, index.ErrLink) {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadLink, "this correction can't be made: "+err.Error())
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	describe := func(ref index.Ref) map[string]any {
		row, _, _ := h.Index.Get(r.Context(), ref.Instance, ref.Ref)
		name := ref.Instance
		if in, ok, _ := h.Instances.ByID(r.Context(), ref.Instance); ok {
			name = in.Name
		} else if index.IsBox(ref.Instance) {
			name = "Box" // a recording of the box, not a server
		}
		return map[string]any{"instance": ref.Instance, "server": name, "ref": ref.Ref, "title": row.Title, "year": row.Year, "kind": row.Kind}
	}
	var changes []plan.Change
	for _, m := range lc.Moves {
		changes = append(changes, plan.Change{Type: "library.link." + lc.Op, Before: describe(m), After: map[string]any{"key": lc.Key}})
	}
	if lc.Target != nil && len(lc.Moves) == 1 {
		// The target keeps its title; shown so the person sees both ends.
		changes = append(changes, plan.Change{Type: "library.link.with", After: describe(*lc.Target)})
	}
	fingerprint := func(ctx context.Context) (string, error) {
		a, _, _ := h.Index.Get(ctx, item.Instance, item.Ref)
		s := a.TitleKey
		if target != nil {
			b, _, _ := h.Index.Get(ctx, target.Instance, target.Ref)
			s += "|" + b.TitleKey
		}
		return s, nil
	}
	fp, _ := fingerprint(r.Context())
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.link." + lc.Op,
		Changes:     changes,
		Summary:     "Corrected the match of a library title (" + lc.Op + ")",
		Detail:      map[string]any{"op": lc.Op, "items": len(lc.Moves)},
		Fingerprint: fp,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			return h.Index.ApplyLink(ctx, lc)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}
