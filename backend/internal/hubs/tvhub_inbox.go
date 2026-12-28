package hubs

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

// What a small notification on the TV may say (N3, docs/PLAN_TV.md): a short
// list of events, each as a code with the few params its sentence needs. The
// plugin writes the words (gettext); nothing here is a sentence. Every entry
// has an id, so the TV shows it once (POST tv/inbox/seen).

// tvInboxKeys maps an event to the params the TV may carry (a name, a count;
// never a path or an address).
var tvInboxKeys = map[string][]string{
	events.RecordingFinished:       {"name", "service"},
	events.TimerConflict:           {"name", "service", "begin"},
	events.DiskAboveLimit:          {"percent"},
	events.LibraryRequestAvailable: {"title", "kind"},
}

const (
	tvInboxMax = 5
	tvInboxAge = 24 * time.Hour
)

type tvNote struct {
	ID int64 `json:"id"`
	// Code is "tv.note.<event key>"; At is Unix seconds (UTC).
	Code string         `json:"code"`
	At   int64          `json:"at"`
	P    map[string]any `json:"p,omitempty"`
}

func (h *TVHub) inbox(w http.ResponseWriter, r *http.Request) {
	u, ok := httpx.User(r.Context())
	if !ok || h.Store == nil {
		httpx.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "sign in first")
		return
	}
	keys := make([]string, 0, len(tvInboxKeys))
	for k := range tvInboxKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	list, err := h.Store.TVInbox(r.Context(), u.ID, keys, h.now().Add(-tvInboxAge), tvInboxMax)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the notes")
		return
	}
	notes := make([]tvNote, 0, len(list))
	for _, n := range list {
		var all map[string]any
		_ = json.Unmarshal(n.Params, &all)
		p := map[string]any{}
		for _, k := range tvInboxKeys[n.Key] {
			switch v := all[k].(type) {
			case string:
				if v != "" && len(v) <= 120 {
					p[k] = v
				}
			case float64:
				p[k] = v
			}
		}
		notes = append(notes, tvNote{ID: n.ID, Code: "tv.note." + n.Key, At: n.At.Unix(), P: p})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "notes": notes})
}

// inboxSeen records that the TV showed these ids to the profile.
func (h *TVHub) inboxSeen(w http.ResponseWriter, r *http.Request) {
	u, ok := httpx.User(r.Context())
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !ok || h.Store == nil || len(body.IDs) == 0 || len(body.IDs) > 50 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"ids": [1, 2]} (at most 50)`)
		return
	}
	if err := h.Store.MarkTVInboxSeen(r.Context(), u.ID, body.IDs); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "ok": true})
}

// tvChange is one line of the preview of a settings change.
type tvChange struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// patchSettings changes the sofa settings. Two steps like everything that
// changes something: without "confirm" it answers what would change and saves
// nothing; with `"confirm": true` it saves. Only tv.SofaKeys are accepted
// (403 tv_setting_not_allowed for any other key); values are checked by the
// settings registry (400 with the fields). Body: {"values": {key: value}, "confirm": bool}.
func (h *TVHub) patchSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values  map[string]json.RawMessage `json:"values"`
		Confirm bool                       `json:"confirm"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Values) == 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"values": {"tv.nextEpisode": false}, "confirm": true|false}`)
		return
	}
	for k := range body.Values {
		if !tv.IsSofaKey(k) {
			httpx.WriteError(w, r, http.StatusForbidden, CodeTVSettingNotAllowed, "this setting is changed in the web, not from the TV")
			return
		}
	}
	ctx := r.Context()
	if err := h.Settings.Check(ctx, h.SettingsUser, body.Values); err != nil {
		if ve, ok := settings.IsValidation(err); ok {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid_settings", "message": "a value is not allowed"}, "fields": ve.Fields})
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not check the settings")
		return
	}
	before, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	keys := make([]string, 0, len(body.Values))
	for k := range body.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	changes := []tvChange{}
	for _, k := range keys {
		var to any
		_ = json.Unmarshal(body.Values[k], &to)
		if f, ok := to.(float64); ok {
			to = int64(f)
		}
		from := before[k]
		if from == to {
			continue
		}
		changes = append(changes, tvChange{Key: k, Label: "tv.setting." + strings.TrimPrefix(k, "tv."), From: from, To: to})
	}
	if body.Confirm && len(changes) > 0 {
		if err := h.Settings.Update(ctx, h.SettingsUser, body.Values); err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the settings")
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "changes": changes, "applied": body.Confirm && len(changes) > 0})
}
