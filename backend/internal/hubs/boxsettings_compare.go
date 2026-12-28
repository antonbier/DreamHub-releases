package hubs

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxsettings"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// Copy between boxes (docs/BOXSETTINGS_PLAN.md, E4): the everyday list of
// another box against this one's. Only the settings of the curated list that
// both boxes have, and only where the values differ; the person ticks what to
// take over and the web UI hands those to the usual plan (preview, PIN for a
// risky one, read-back, undo), so this route changes nothing.

// compareRow is one setting that differs.
type compareRow struct {
	ID         string           `json:"id"`
	Category   string           `json:"category"`
	SectionKey string           `json:"sectionKey"`
	Item       boxsettings.Item `json:"item"`
	From       any              `json:"from"`
	FromText   string           `json:"fromText"`
}

// everydayCompare: GET /boxsettings/everyday/compare?from=<box id> →
// {available, rows[{id, category, sectionKey, item (this box's), from (the other box's value)}], same}.
// `same` counts the settings both have with equal values.
func (h *BoxSettings) everydayCompare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from := r.URL.Query().Get("from")
	known := false
	if h.Boxes != nil {
		for _, id := range h.Boxes() {
			known = known || id == from
		}
	}
	if !known {
		httpx.WriteError(w, r, http.StatusNotFound, "box_not_found", "no such box")
		return
	}
	user, _ := httpx.User(ctx)
	if !user.MayUseBox(from) {
		httpx.WriteError(w, r, http.StatusForbidden, "box_forbidden", "this profile may not use that box")
		return
	}
	if from == box.ID(ctx) {
		httpx.WriteError(w, r, http.StatusConflict, "same_box", "that is this box")
		return
	}
	mine, ok := h.load(w, r, func(reason string) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "reason": reason, "rows": []compareRow{}})
	})
	if !ok {
		return
	}
	theirs, err := h.catalog(box.With(ctx, from), false)
	if err != nil {
		if errors.Is(err, errBoxSettingsUnsupported) || errors.Is(err, errBoxSettingsNeedsPlugin) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "reason": "other", "rows": []compareRow{}})
			return
		}
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach the other box")
		return
	}
	other := map[string]boxsettings.EverydayItem{}
	for _, g := range theirs.Everyday() {
		for _, it := range g.Items {
			other[it.ID] = it
		}
	}
	rows := []compareRow{}
	same := 0
	for _, g := range mine.Everyday() {
		for _, it := range g.Items {
			o, has := other[it.ID]
			if !has || it.Item.Secret || o.Item.Secret {
				continue
			}
			a, _ := json.Marshal(it.Item.Value)
			b, _ := json.Marshal(o.Item.Value)
			if string(a) == string(b) {
				same++
				continue
			}
			rows = append(rows, compareRow{ID: it.ID, Category: g.Category, SectionKey: it.SectionKey, Item: it.Item, From: o.Item.Value, FromText: boxsettings.ValueText(o.Item)})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": true, "rows": rows, "same": same})
}
