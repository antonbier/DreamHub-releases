package hubs

import (
	"context"
	"math"
	"net/http"
	"sort"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// What a person decided about each source (docs/IPTV_REWORK.md §5, "Manage
// sources"): its place in the navigation, whether it shows there and which
// profiles see it. Enforced here, in the backend, like the adult filter: a
// source that is hidden or not for a profile is not listed, not read, not
// searched. Hiding deletes nothing and does not touch a bouquet made from the
// source; it is a setting of the page, so no preview — like a favourite it
// changes nothing on the box and is undone by the same switch.

type sourceSettingView struct {
	Ref      string  `json:"ref"`
	Hidden   bool    `json:"hidden,omitempty"`
	Profiles []int64 `json:"profiles,omitempty"` // empty: every profile
}

type sourceSettingsEntry struct {
	NetcastSourceView
	Hidden   bool    `json:"hidden,omitempty"`
	Profiles []int64 `json:"profiles,omitempty"`
}

// sourceSettings reads the settings of the box of ctx; without a store there are none.
func (h *Channels) sourceSettings(ctx context.Context) map[string]store.IPTVSourceSetting {
	if h.Store == nil {
		return nil
	}
	set, err := h.Store.IPTVSourceSettings(ctx)
	if err != nil {
		return nil
	}
	return set
}

// sourceShown: the source (by ref, "p:<id>" or "netcast:<id>") may be listed,
// read and searched for this profile.
func (h *Channels) sourceShown(ctx context.Context, user store.User, ref string) bool {
	set := h.sourceSettings(ctx)
	c, ok := set[ref]
	return !ok || c.SeenBy(user.ID)
}

// applySourceSettings drops the sources the profile does not see and puts the
// rest in the order that was chosen; those without a choice keep their order, last.
func applySourceSettings(list []NetcastSourceView, set map[string]store.IPTVSourceSetting, user store.User) []NetcastSourceView {
	out := make([]NetcastSourceView, 0, len(list))
	for _, s := range list {
		if c, ok := set[s.Ref]; ok && !c.SeenBy(user.ID) {
			continue
		}
		out = append(out, s)
	}
	pos := func(s NetcastSourceView) int {
		if c, ok := set[s.Ref]; ok {
			return c.Position
		}
		return math.MaxInt
	}
	sort.SliceStable(out, func(i, j int) bool { return pos(out[i]) < pos(out[j]) })
	return out
}

// allSourceViews is every source of the box, as the page would list them
// without the settings (for Manage sources).
func (h *Netcast) allSourceViews(r *http.Request) ([]NetcastSourceView, error) {
	_, list, err := h.sourceViews(r.Context())
	if err != nil && err != errNoBoxFiles {
		return nil, err
	}
	return append(list, h.storedProviderViews(r)...), nil
}

func (h *Netcast) sourceSettingsGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.allSourceViews(r)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	set := h.Channels.sourceSettings(ctx)
	sort.SliceStable(list, func(i, j int) bool {
		pi, pj := math.MaxInt, math.MaxInt
		if c, ok := set[list[i].Ref]; ok {
			pi = c.Position
		}
		if c, ok := set[list[j].Ref]; ok {
			pj = c.Position
		}
		return pi < pj
	})
	out := make([]sourceSettingsEntry, 0, len(list))
	for _, s := range list {
		c := set[s.Ref]
		out = append(out, sourceSettingsEntry{NetcastSourceView: s, Hidden: c.Hidden, Profiles: c.Profiles})
	}
	type profile struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	profiles := []profile{}
	if h.Channels.Store != nil {
		if users, err := h.Channels.Store.Users(ctx); err == nil {
			for _, u := range users {
				profiles = append(profiles, profile{ID: u.ID, Name: u.Name})
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": out, "profiles": profiles})
}

// sourceSettingsPut takes the sources in the order they should have, each
// with its own switches; positions follow the order sent.
func (h *Netcast) sourceSettingsPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sources []sourceSettingView `json:"sources"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Sources) == 0 || len(body.Sources) > 200 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"sources": [{"ref", "hidden", "profiles"}]}`)
		return
	}
	ctx := r.Context()
	if h.Channels.Store == nil {
		httpx.WriteError(w, r, http.StatusConflict, "no_profile", "settings need a profile")
		return
	}
	known := map[string]bool{}
	list, err := h.allSourceViews(r)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	for _, s := range list {
		known[s.Ref] = true
	}
	users, err := h.Channels.Store.Users(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the profiles")
		return
	}
	valid := map[int64]bool{}
	for _, u := range users {
		valid[u.ID] = true
	}
	put := make([]store.IPTVSourceSetting, 0, len(body.Sources))
	seen := map[string]bool{}
	for i, s := range body.Sources {
		if !known[s.Ref] || seen[s.Ref] {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was changed", map[string]httpx.FieldError{"sources": {Code: "invalid"}})
			return
		}
		seen[s.Ref] = true
		ids := []int64{}
		for _, id := range s.Profiles {
			if !valid[id] {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was changed", map[string]httpx.FieldError{"profiles": {Code: "invalid"}})
				return
			}
			ids = append(ids, id)
		}
		put = append(put, store.IPTVSourceSetting{Ref: s.Ref, Position: i + 1, Hidden: s.Hidden, Profiles: ids})
	}
	if err := h.Channels.Store.PutIPTVSourceSettings(ctx, put); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not keep the settings")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
