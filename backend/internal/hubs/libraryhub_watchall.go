package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Watched on every server (docs/PLAN_LIBRARY.md, decision 6 and the risk
// "Watched on all, one server offline"): a film or a whole series that is one
// merged entry is marked on every server that has it, in one preview. The
// preview names every server; one that is offline, that has not answered yet
// or whose kind the profile may not use is *skipped* and said so — never
// silent, never queued. One direction only: the person's confirmation is the
// origin, nothing is written back from a server's own change.

// Why a server is left out of a preview.
const (
	skipOffline = "offline"
	skipNoRight = "no_right"
	skipError   = "error"
)

// CodeLibraryPartlyDone is the answer when some servers took the change and
// others did not.
const CodeLibraryPartlyDone = "library_partly_done"

// watchTarget is one server of the merged entry the change is made on.
type watchTarget struct {
	inst   instances.Instance
	d      library.Driver
	c      library.Conn
	root   library.Item
	leaves []library.Item
}

// allowed says whether the user may use a server of this kind.
func (h *LibraryHub) allowed(user store.User, kind string) bool {
	if h.MayUse != nil {
		return h.MayUse(user, kind)
	}
	return perm.For(user).Has(kindRight(kind))
}

func (h *LibraryHub) planWatchedAll(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	var body libWatchedBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"watched": true|false}`)
		return
	}
	user, _ := httpx.User(r.Context())
	rows, err := h.Index.Members(r.Context(), i.ID, r.PathValue("ref"), nil)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if len(rows) == 0 {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return
	}
	var (
		targets []watchTarget
		changes []plan.Change
		skipped []plan.Change
	)
	skip := func(name, reason string) {
		skipped = append(skipped, plan.Change{Type: "library.watched.skipped", Before: map[string]any{"server": name, "reason": reason}})
	}
	for _, row := range rows {
		if index.IsBox(row.Instance) {
			continue // a recording of the box has no watched flag of a server
		}
		in, found, _ := h.Instances.ByID(r.Context(), row.Instance)
		if !found {
			continue
		}
		switch {
		case in.Pending || !h.Instances.WorthTrying(in.Slot):
			skip(in.Name, skipOffline)
			continue
		case !h.allowed(user, in.Kind):
			skip(in.Name, skipNoRight)
			continue
		}
		d, c, err := h.conn(r.Context(), in)
		if err != nil {
			skip(in.Name, skipError)
			continue
		}
		t := watchTarget{inst: in, d: d, c: c}
		err = h.call(r.Context(), in, 60*time.Second, func(ctx context.Context) (err error) {
			if t.root, err = d.Item(ctx, c, row.Ref); err != nil {
				return err
			}
			t.leaves, err = h.leaves(ctx, d, c, t.root)
			return err
		})
		if err != nil {
			if errors.Is(err, library.ErrUnreachable) {
				skip(in.Name, skipOffline)
			} else {
				skip(in.Name, skipError)
			}
			continue
		}
		n := 0
		for _, ep := range t.leaves {
			if ep.Watched() == body.Watched {
				continue
			}
			n++
			changes = append(changes, plan.Change{Type: "library.watched",
				Before: map[string]any{"title": libDisplayTitle(ep), "server": in.Name, "watched": !body.Watched},
				After:  map[string]any{"title": libDisplayTitle(ep), "server": in.Name, "watched": body.Watched}})
		}
		if n > 0 {
			targets = append(targets, t)
		}
	}
	if len(changes) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNothingToChange, "nothing to change on the servers that answered")
		return
	}
	fingerprint := func(ctx context.Context) (string, error) {
		var parts []string
		for _, t := range targets {
			fresh, err := t.d.Item(ctx, t.c, t.root.Ref)
			if err != nil {
				return "", err
			}
			parts = append(parts, t.inst.ID+":"+strconv.Itoa(fresh.ViewedLeafCount)+"/"+strconv.Itoa(fresh.ViewCount))
		}
		return strings.Join(parts, ","), nil
	}
	fp, _ := fingerprint(r.Context())
	names := make([]string, len(targets))
	for k, t := range targets {
		names[k] = t.inst.Name
	}
	what := "Marked as not watched on "
	if body.Watched {
		what = "Marked as watched on "
	}
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.watched",
		Changes:     append(changes, skipped...),
		Summary:     fmt.Sprintf("%s%s: %s (%d items)", what, strings.Join(names, ", "), libDisplayTitle(targets[0].root), len(changes)),
		Detail:      map[string]any{"servers": len(targets), "skipped": len(skipped)},
		Fingerprint: fp,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			var failed []string
			for _, t := range targets {
				err := h.call(ctx, t.inst, 30*time.Second, func(c2 context.Context) error {
					return t.d.SetWatched(c2, t.c, t.root.Ref, body.Watched)
				})
				if err != nil {
					failed = append(failed, t.inst.Name)
					continue
				}
				h.refreshAfterWatched(context.WithoutCancel(ctx), t.inst, t.d, t.c, t.root)
			}
			switch {
			case len(failed) == len(targets):
				return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryOffline, Message: "no media server answered; nothing was changed"}
			case len(failed) > 0:
				return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryPartlyDone, Message: "not changed on " + strings.Join(failed, ", ") + "; the other servers were"}
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// --- one Continue --------------------------------------------------------

// libAlso is the position of the same title on another server: the one
// *Continue* entry keeps the newest, and says where the others are so the
// person can pick (the play position is per source, never a silent jump).
type libAlso struct {
	Instance     string `json:"instance"`
	Ref          string `json:"ref"`
	ViewOffset   int64  `json:"viewOffset,omitempty"`
	LastViewedAt int64  `json:"lastViewedAt,omitempty"`
}

// continueKey names the title and place of a continue entry the same way on
// every server: the merge key of the film or series, plus season and episode.
// "" means it cannot be matched (no sure key): the entry stays on its own.
func (h *LibraryHub) continueKey(ctx context.Context, v libItemView) string {
	ref := v.Ref
	if v.Type == "episode" {
		ref = v.ShowRef
	}
	if ref == "" {
		return ""
	}
	row, ok, err := h.Index.Get(ctx, v.Instance, ref)
	if err != nil || !ok || row.TitleKey == "" || strings.HasPrefix(row.TitleKey, "local:") {
		return ""
	}
	if v.Type == "episode" {
		return fmt.Sprintf("%s|%d|%d", row.TitleKey, v.ParentIndex, v.Index)
	}
	return row.TitleKey
}

// mergeContinue folds the same film or episode on several servers into one
// entry (the list is sorted, newest first, so the newest copy stays).
func (h *LibraryHub) mergeContinue(ctx context.Context, in []libItemView) []libItemView {
	at := map[string]int{}
	var out []libItemView
	for _, v := range in {
		k := h.continueKey(ctx, v)
		if k == "" {
			out = append(out, v)
			continue
		}
		if j, dup := at[k]; dup {
			out[j].Also = append(out[j].Also, libAlso{Instance: v.Instance, Ref: v.Ref, ViewOffset: v.ViewOffset, LastViewedAt: v.LastViewedAt})
			continue
		}
		at[k] = len(out)
		out = append(out, v)
	}
	return out
}
