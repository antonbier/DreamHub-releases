package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
)

// A marker's seasons, channels and recording rules (docs/PLAN_TIMERS_UX.md,
// T3 and T4). "Make a marker" can set seasons and channels at once; the
// series page edits all of them later. markersettings replaces every column,
// so a change always reads the whole set, changes the named keys and sends
// the whole set back, then reads it again and compares.

// CodeLibraryMarkerPartial: the marker was made but a later step failed. The
// details carry what is needed to offer "Delete marker".
const CodeLibraryMarkerPartial = "library_marker_partial"

// CodeLibraryMarkerRulesRestored: a rules change did not stick and the old
// rules were written back.
const CodeLibraryMarkerRulesRestored = "library_marker_rules_restored"

// markerChannelNames is what the plugin offers as channel names.
func (h *LibraryHub) markerChannelNames(ctx context.Context) ([]string, error) {
	cs, err := h.SR.ActiveChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.WebChannel)
	}
	sort.Strings(out)
	return out, nil
}

// markerChannels answers GET /api/v1/library/markers/channels.
func (h *LibraryHub) markerChannels(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"available": false, "channels": []string{}}
	if h.SR == nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	names, err := h.markerChannelNames(ctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["available"], res["channels"] = true, names
	httpx.WriteJSON(w, http.StatusOK, res)
}

type seasonView struct {
	serienrecorder.SeasonChoice
	// Seasons is the list of a hand-made choice.
	Seasons []int `json:"seasons,omitempty"`
}

// markerRules answers GET /api/v1/library/markers/{fsid}/rules.
func (h *LibraryHub) markerRules(w http.ResponseWriter, r *http.Request) {
	if h.SR == nil {
		h.markerError(w, r, serienrecorder.ErrNotInstalled)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	m, st, ss, err := h.readRules(ctx, r.PathValue("fsid"))
	if err != nil {
		h.markerError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"writable": serienrecorder.CheckWritable(ctx, h.SR) == nil,
		"marker":   map[string]any{"id": m.ID, "name": m.Name, "fsid": m.FSID, "active": m.Active, "info": m.Info},
		"settings": st,
		"seasons":  seasonView{SeasonChoice: serienrecorder.ChoiceOf(ss), Seasons: ss.MarkerSeasons},
		"channels": serienrecorder.ChannelNames(m.Channels),
	})
}

func (h *LibraryHub) readRules(ctx context.Context, fsid string) (serienrecorder.Marker, serienrecorder.MarkerSettings, serienrecorder.SeasonSettings, error) {
	ms, err := h.SR.Markers(ctx)
	if err != nil {
		return serienrecorder.Marker{}, nil, serienrecorder.SeasonSettings{}, err
	}
	m, ok := serienrecorder.FindMarker(ms, fsid)
	if !ok {
		return m, nil, serienrecorder.SeasonSettings{}, serienrecorder.ErrUnknownMarker
	}
	st, err := h.SR.MarkerSettings(ctx, m.ID)
	if err != nil {
		return m, nil, serienrecorder.SeasonSettings{}, err
	}
	ss, err := h.SR.MarkerSeasons(ctx, fsid)
	return m, st, ss, err
}

// ruleKeys are the settings a person may change; allTags is the plugin's
// list of known tags and stays as it is.
var ruleKeys = map[string]bool{
	"recordDir": true, "seasonDir": true, "epgSeriesName": true, "timerSeriesName": true, "leadTime": true,
	"followupTime": true, "numberOfRecordings": true, "recordFromTime": true, "recordToTime": true,
	"preferredChannel": true, "useAlternativeChannel": true, "vps": true, "excludedWeekdays": true, "tags": true,
	"addToDatabase": true, "updateFromEPG": true, "kindOfTimer": true, "skipSeriesServer": true, "autoAdjust": true,
	"forceRecording": true,
}

// patchSettings returns a copy of cur with the keys of patch laid over it: an
// object value is merged key by key (so "global" and "available", which the
// plugin only reads, stay), anything else replaces.
func patchSettings(cur serienrecorder.MarkerSettings, patch map[string]any) (serienrecorder.MarkerSettings, error) {
	raw, _ := json.Marshal(cur)
	var out serienrecorder.MarkerSettings
	_ = json.Unmarshal(raw, &out)
	for k, v := range patch {
		if !ruleKeys[k] {
			return nil, fmt.Errorf("unknown rule %q", k)
		}
		old, isMap := out[k].(map[string]any)
		nv, newMap := v.(map[string]any)
		switch {
		case isMap && newMap:
			for kk, vv := range nv {
				if kk == "global" || kk == "available" {
					continue
				}
				old[kk] = vv
			}
		case isMap != newMap:
			return nil, fmt.Errorf("rule %q has the wrong shape", k)
		default:
			out[k] = v
		}
	}
	return out, nil
}

// equalJSON compares two values the way the plugin treats them: it gives
// back a lead time of "7" as 7, so numbers and numeric text are the same.
func equalJSON(a, b any) bool {
	return reflect.DeepEqual(looseForm(a), looseForm(b))
}

func looseForm(v any) any {
	raw, _ := json.Marshal(v)
	var x any
	_ = json.Unmarshal(raw, &x)
	return loosen(x)
}

func loosen(x any) any {
	switch v := x.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = loosen(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = loosen(e)
		}
		return out
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return x
}

// ruleSubset is the part of s named by patch's keys (and, for objects, patch's inner keys).
func ruleSubset(s serienrecorder.MarkerSettings, patch map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range patch {
		cur := s[k]
		if cm, ok := cur.(map[string]any); ok {
			if vm, ok := v.(map[string]any); ok {
				sub := map[string]any{}
				for kk := range vm {
					if kk != "global" && kk != "available" {
						sub[kk] = cm[kk]
					}
				}
				cur = sub
			}
		}
		out[k] = cur
	}
	return out
}

type rulesRequest struct {
	Settings map[string]any               `json:"settings"`
	Seasons  *serienrecorder.SeasonChoice `json:"seasons"`
	Channels *[]string                    `json:"channels"`
	Active   *bool                        `json:"active"`
}

func fingerprintJSON(parts ...any) string {
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// planMarkerRules previews changing a marker's rules, seasons, channels or
// pausing it (POST /api/v1/library/markers/{fsid}/rules/plan).
func (h *LibraryHub) planMarkerRules(w http.ResponseWriter, r *http.Request) {
	fsid := r.PathValue("fsid")
	var req rulesRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"settings"?, "seasons"?, "channels"?, "active"?}`)
		return
	}
	if h.SR == nil {
		h.markerError(w, r, serienrecorder.ErrNotInstalled)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := serienrecorder.CheckWritable(ctx, h.SR); err != nil {
		h.markerError(w, r, err)
		return
	}
	m, st, ss, err := h.readRules(ctx, fsid)
	if err != nil {
		h.markerError(w, r, err)
		return
	}

	before, after := map[string]any{}, map[string]any{}
	var newSettings serienrecorder.MarkerSettings
	if len(req.Settings) > 0 {
		ns, err := patchSettings(st, req.Settings)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", err.Error())
			return
		}
		if b, a := ruleSubset(st, req.Settings), ruleSubset(ns, req.Settings); !equalJSON(b, a) {
			newSettings = ns
			before["settings"], after["settings"] = b, a
		}
	}
	if req.Seasons != nil {
		if _, err := req.Seasons.Write(fsid, m.ID); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", err.Error())
			return
		}
		if !req.Seasons.Matches(ss) {
			before["seasons"], after["seasons"] = serienrecorder.ChoiceOf(ss), req.Seasons
		}
	}
	if req.Channels != nil {
		want := serienrecorder.ChannelNames(strings.Join(*req.Channels, ","))
		known, err := h.markerChannelNames(ctx)
		if err != nil {
			h.markerError(w, r, err)
			return
		}
		for _, n := range want {
			if !hasName(known, n) {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown channel "+n)
				return
			}
		}
		if !serienrecorder.SameNames(want, serienrecorder.ChannelNames(m.Channels)) {
			before["channels"], after["channels"] = serienrecorder.ChannelNames(m.Channels), want
		}
	}
	if req.Active != nil && m.Active != *req.Active {
		before["active"], after["active"] = m.Active, *req.Active
	}
	if len(after) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNothingToChange, "nothing changes")
		return
	}
	before["series"], after["series"] = m.Name, m.Name

	state := func(ctx context.Context) (string, error) {
		m2, st2, ss2, err := h.readRules(ctx, fsid)
		if err != nil {
			return "", err
		}
		return fingerprintJSON(m2, st2, ss2), nil
	}
	fp, _ := state(ctx)
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.markerRules",
		Changes:     []plan.Change{{Type: "library.markerRules", Before: before, After: after}},
		Summary:     fmt.Sprintf("SerienRecorder marker %q: change rules", m.Name),
		Fingerprint: fp,
		Current:     state,
		Execute: func(ctx context.Context) error {
			return markerFailure(h.applyRules(ctx, fsid, req, newSettings != nil))
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

func hasName(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// applyRules is the apply step: read again, change, verify. The settings are
// written back as they were if they did not stick.
func (h *LibraryHub) applyRules(ctx context.Context, fsid string, req rulesRequest, settings bool) error {
	m, st, _, err := h.readRules(ctx, fsid)
	if err != nil {
		return err
	}
	if settings {
		ns, err := patchSettings(st, req.Settings)
		if err != nil {
			return serienrecorder.ErrRefused
		}
		werr := h.SR.SetMarkerSettings(ctx, m.ID, ns)
		back, rerr := h.SR.MarkerSettings(ctx, m.ID)
		if werr != nil || rerr != nil || !equalJSON(ruleSubset(back, req.Settings), ruleSubset(ns, req.Settings)) {
			_ = h.SR.SetMarkerSettings(ctx, m.ID, st) // put the old rules back
			if werr != nil {
				return werr
			}
			return serienrecorder.ErrNotVerified
		}
	}
	if req.Seasons != nil {
		w, _ := req.Seasons.Write(fsid, m.ID)
		if err := h.SR.SetMarkerSeasons(ctx, w); err != nil {
			return err
		}
		ss, err := h.SR.MarkerSeasons(ctx, fsid)
		if err != nil {
			return err
		}
		if !req.Seasons.Matches(ss) {
			return serienrecorder.ErrNotVerified
		}
	}
	if req.Channels != nil {
		if err := h.SR.SetMarkerChannels(ctx, fsid, *req.Channels); err != nil {
			return err
		}
		ms, err := h.SR.Markers(ctx)
		if err != nil {
			return err
		}
		if got, ok := serienrecorder.FindMarker(ms, fsid); !ok || !serienrecorder.SameNames(serienrecorder.ChannelNames(got.Channels), serienrecorder.ChannelNames(strings.Join(*req.Channels, ","))) {
			return serienrecorder.ErrNotVerified
		}
	}
	if req.Active != nil {
		if _, err := serienrecorder.SetActive(ctx, h.SR, fsid, *req.Active); err != nil {
			return err
		}
	}
	return nil
}

// finishNewMarker sets seasons and channels on a marker that was just made
// and checks them; a failure is reported as a half-made marker.
func (h *LibraryHub) finishNewMarker(ctx context.Context, nm serienrecorder.NewMarker, seasons *serienrecorder.SeasonChoice, channels []string) error {
	partial := func(cause error) error {
		return &plan.Failure{Status: http.StatusBadGateway, Code: CodeLibraryMarkerPartial,
			Message: "the marker was made, but its seasons or channels could not be set",
			Details: map[string]any{"fsid": nm.FSID, "name": nm.Name, "info": nm.Info}, Err: cause}
	}
	if (seasons == nil || seasons.Mode == "all") && len(channels) == 0 {
		return nil
	}
	ms, err := h.SR.Markers(ctx)
	if err != nil {
		return partial(err)
	}
	m, ok := serienrecorder.FindMarker(ms, nm.FSID)
	if !ok {
		return partial(serienrecorder.ErrNotVerified)
	}
	if seasons != nil && seasons.Mode != "all" {
		w, _ := seasons.Write(nm.FSID, m.ID)
		if err := h.SR.SetMarkerSeasons(ctx, w); err != nil {
			return partial(err)
		}
		ss, err := h.SR.MarkerSeasons(ctx, nm.FSID)
		if err != nil || !seasons.Matches(ss) {
			return partial(serienrecorder.ErrNotVerified)
		}
	}
	if len(channels) > 0 {
		if err := h.SR.SetMarkerChannels(ctx, nm.FSID, channels); err != nil {
			return partial(err)
		}
		after, err := h.SR.Markers(ctx)
		if err != nil {
			return partial(err)
		}
		if got, ok := serienrecorder.FindMarker(after, nm.FSID); !ok || !serienrecorder.SameNames(serienrecorder.ChannelNames(got.Channels), serienrecorder.ChannelNames(strings.Join(channels, ","))) {
			return partial(serienrecorder.ErrNotVerified)
		}
	}
	return nil
}

// planMarkerRemove previews deleting a marker by its fsid
// (POST /api/v1/library/markers/remove/plan) — also for one made only half.
func (h *LibraryHub) planMarkerRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FSID        string `json:"fsid"`
		RemoveTimer bool   `json:"removeTimer"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.FSID == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"fsid", "removeTimer"?}`)
		return
	}
	if h.SR == nil {
		h.markerError(w, r, serienrecorder.ErrNotInstalled)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := serienrecorder.CheckWritable(ctx, h.SR); err != nil {
		h.markerError(w, r, err)
		return
	}
	ms, err := h.SR.Markers(ctx)
	if err != nil {
		h.markerError(w, r, err)
		return
	}
	m, ok := serienrecorder.FindMarker(ms, body.FSID)
	if !ok {
		h.markerError(w, r, serienrecorder.ErrUnknownMarker)
		return
	}
	dm := serienrecorder.DeleteMarker{FSID: m.FSID, Name: m.Name, Info: m.Info, RemoveTimer: body.RemoveTimer}
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action: "library.marker",
		Changes: []plan.Change{{Type: "library.marker",
			Before: map[string]any{"series": m.Name, "active": m.Active},
			After:  map[string]any{"series": m.Name, "removed": true, "removeTimers": body.RemoveTimer}}},
		Summary:     fmt.Sprintf("SerienRecorder marker %q: remove", m.Name),
		Fingerprint: "present",
		Current: func(ctx context.Context) (string, error) {
			cur, err := h.SR.Markers(ctx)
			if err != nil {
				return "", err
			}
			if _, ok := serienrecorder.FindMarker(cur, body.FSID); ok {
				return "present", nil
			}
			return "gone", nil
		},
		Execute: func(ctx context.Context) error { return markerFailure(serienrecorder.Remove(ctx, h.SR, dm)) },
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}
