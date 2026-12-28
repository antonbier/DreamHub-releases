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
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// SerienRecorder's marker for a series on the library page
// (docs/PLAN_LIBRARY.md, stage 5; ARCHITECTURE.md, "SerienRecorder marker
// write routes"). The plugin's own web API is the only way in, and only for
// the API version the routes were read from. Every change is a preview first
// (the plan service); applying reads the markers again, toggles only when the
// state differs and verifies afterwards (serienrecorder.SetActive).

// Error codes of the marker routes.
const (
	CodeLibraryMarkerUnavailable = "library_marker_unavailable" // no plugin on the box, or not answering
	CodeLibraryMarkerUnsupported = "library_marker_unsupported" // plugin API version not known
	CodeLibraryMarkerUnknown     = "library_marker_unknown"     // no marker for this series
	CodeLibraryMarkerExists      = "library_marker_exists"      // create: there is one
	CodeLibraryMarkerRefused     = "library_marker_refused"     // the plugin said no
	CodeLibraryMarkerUnverified  = "library_marker_unverified"  // the plugin said done, nothing changed
)

type markerView struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	FSID     string `json:"fsid"`
	Active   bool   `json:"active"`
	Channels string `json:"channels,omitempty"`
	Seasons  string `json:"seasons,omitempty"`
	Records  int    `json:"numberOfRecords"`
}

func viewMarker(m serienrecorder.Marker) *markerView {
	return &markerView{ID: m.ID, Name: m.Name, FSID: m.FSID, Active: m.Active, Channels: m.Channels, Seasons: m.Seasons, Records: m.NumberOfRecords}
}

// markerFor is the marker that records this series: by title, as the matching
// of box recordings does (a marker has no TVDB or TMDB id).
func markerFor(ms []serienrecorder.Marker, title string) (serienrecorder.Marker, bool) {
	for _, m := range ms {
		if titles.Matches(m.Name, title) {
			return m, true
		}
	}
	return serienrecorder.Marker{}, false
}

// marker answers whether SerienRecorder is on the box, whether its API is the
// version the writes are known for, and the series' marker.
func (h *LibraryHub) marker(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	res := map[string]any{"available": false, "writable": false, "marker": nil}
	if h.SR == nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ms, err := h.SR.Markers(ctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["available"] = true
	res["writable"] = serienrecorder.CheckWritable(ctx, h.SR) == nil
	if m, found := markerFor(ms, row.Title); found {
		res["marker"] = viewMarker(m)
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

type libMarkerBody struct {
	// Action: pause, resume, create or remove.
	Action string `json:"action"`
	// RemoveTimer (remove): also delete the marker's timers.
	RemoveTimer bool `json:"removeTimer"`
	// For create: the plugin's own ids and texts (fsid is required; the name
	// defaults to the series' title).
	FSID string `json:"fsid"`
	WLID string `json:"wlid"`
	Name string `json:"name"`
	Info string `json:"info"`
	// For create from the TimerHub: which seasons (default all) and which
	// of the plugin's channels (default all).
	Seasons  *serienrecorder.SeasonChoice `json:"seasons"`
	Channels []string                     `json:"channels"`
}

func (h *LibraryHub) markerError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, serienrecorder.ErrUnsupportedAPI):
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryMarkerUnsupported, "this SerienRecorder version is not one DreamHub knows how to change; nothing was changed")
	case errors.Is(err, serienrecorder.ErrUnknownMarker):
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryMarkerUnknown, "SerienRecorder has no marker for this series")
	case errors.Is(err, serienrecorder.ErrRefused):
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryMarkerRefused, "SerienRecorder did not accept the change; nothing was changed")
	case errors.Is(err, serienrecorder.ErrNotVerified):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryMarkerUnverified, "SerienRecorder said done, but the marker did not change")
	default:
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryMarkerUnavailable, "SerienRecorder does not answer; nothing was changed")
	}
}

// planMarker previews pause, resume, create or remove of the series' marker.
func (h *LibraryHub) planMarker(w http.ResponseWriter, r *http.Request) {
	row, ok := h.followRow(w, r)
	if !ok {
		return
	}
	var body libMarkerBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"action": "pause"|"resume"|"create"|"remove"}`)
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
	m, found := markerFor(ms, row.Title)
	state := func(ms []serienrecorder.Marker) string {
		cur, ok := markerFor(ms, row.Title)
		switch {
		case !ok:
			return "none"
		case cur.Active:
			return "active"
		}
		return "paused"
	}
	var changes []plan.Change
	var exec func(ctx context.Context) error
	var summary string
	switch body.Action {
	case "pause", "resume":
		want := body.Action == "resume"
		if !found {
			h.markerError(w, r, serienrecorder.ErrUnknownMarker)
			return
		}
		if m.Active == want {
			httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNothingToChange, "the marker is already so")
			return
		}
		changes = []plan.Change{{Type: "library.marker",
			Before: map[string]any{"series": m.Name, "active": m.Active},
			After:  map[string]any{"series": m.Name, "active": want}}}
		summary = fmt.Sprintf("SerienRecorder marker %q: %s", m.Name, body.Action)
		fsid := m.FSID
		exec = func(ctx context.Context) error {
			_, err := serienrecorder.SetActive(ctx, h.SR, fsid, want)
			return err
		}
	case "create":
		if found {
			httpx.WriteError(w, r, http.StatusConflict, CodeLibraryMarkerExists, "SerienRecorder has a marker for this series already")
			return
		}
		if body.FSID == "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "create needs the plugin's fsid for the series")
			return
		}
		name := body.Name
		if name == "" {
			name = row.Title
		}
		nm := serienrecorder.NewMarker{WLID: body.WLID, Name: name, Info: body.Info, FSID: body.FSID}
		changes = []plan.Change{{Type: "library.marker", After: map[string]any{"series": name, "active": true}}}
		summary = fmt.Sprintf("SerienRecorder marker %q: create", name)
		exec = func(ctx context.Context) error { return serienrecorder.Create(ctx, h.SR, nm) }
	case "remove":
		if !found {
			h.markerError(w, r, serienrecorder.ErrUnknownMarker)
			return
		}
		dm := serienrecorder.DeleteMarker{FSID: m.FSID, Name: m.Name, Info: m.Info, RemoveTimer: body.RemoveTimer}
		changes = []plan.Change{{Type: "library.marker",
			Before: map[string]any{"series": m.Name, "active": m.Active},
			After:  map[string]any{"series": m.Name, "removed": true, "removeTimers": body.RemoveTimer}}}
		summary = fmt.Sprintf("SerienRecorder marker %q: remove", m.Name)
		exec = func(ctx context.Context) error { return serienrecorder.Remove(ctx, h.SR, dm) }
	default:
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `action must be "pause", "resume", "create" or "remove"`)
		return
	}
	fingerprint := func(ctx context.Context) (string, error) {
		cur, err := h.SR.Markers(ctx)
		if err != nil {
			return "", err
		}
		return state(cur), nil
	}
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.marker",
		Changes:     changes,
		Summary:     summary,
		Fingerprint: state(ms),
		Current:     fingerprint,
		Execute:     func(ctx context.Context) error { return markerFailure(exec(ctx)) },
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// markerFailure turns what the plugin client says into the plan's failure.
func markerFailure(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, serienrecorder.ErrUnsupportedAPI):
		return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryMarkerUnsupported, Message: "unknown SerienRecorder API version; nothing was changed", Err: err}
	case errors.Is(err, serienrecorder.ErrRefused):
		return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryMarkerRefused, Message: "SerienRecorder did not accept the change", Err: err}
	case errors.Is(err, serienrecorder.ErrNotVerified):
		return &plan.Failure{Status: http.StatusBadGateway, Code: CodeLibraryMarkerUnverified, Message: "SerienRecorder said done, but the marker did not change", Err: err}
	case errors.Is(err, serienrecorder.ErrUnknownMarker):
		return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryMarkerUnknown, Message: "the marker is gone", Err: err}
	}
	return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryMarkerUnavailable, Message: "SerienRecorder does not answer", Err: err}
}

// markerSearch answers GET /api/v1/library/markers/search?q=&start=: the
// plugin's series search (V2, "Make a marker" in the TimerHub). It asks the
// plugin's internet server inside enigma2, so it runs only for a typed search
// of two letters or more, a page at a time.
func (h *LibraryHub) markerSearch(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"available": false, "writable": false, "hits": []serienrecorder.SeriesHit{}, "next": 0}
	if h.SR == nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, err := h.SR.Markers(ctx); err != nil {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["available"] = true
	res["writable"] = serienrecorder.CheckWritable(ctx, h.SR) == nil
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	if start < 0 || start > 500 {
		start = 0
	}
	if len([]rune(q)) < 2 || len(q) > 80 {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	got, err := h.SR.SearchSeries(ctx, q, start)
	if err != nil {
		res["available"] = false
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["hits"], res["next"] = got.Hits, got.Next
	httpx.WriteJSON(w, http.StatusOK, res)
}

// planMarkerCreate previews a new marker for a series the plugin's search
// found (POST /api/v1/library/markers/plan): the body is the hit as it is
// (fsid, wlid, name, info). Applying creates it and reads the markers again.
func (h *LibraryHub) planMarkerCreate(w http.ResponseWriter, r *http.Request) {
	var body libMarkerBody
	if err := httpx.DecodeJSON(r, &body); err != nil || body.FSID == "" || strings.TrimSpace(body.Name) == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"fsid", "wlid", "name", "info"} of a search result`)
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
	if _, err := h.SR.Markers(ctx); err != nil {
		h.markerError(w, r, err)
		return
	}
	fingerprint := func(ctx context.Context) (string, error) {
		cur, err := h.SR.Markers(ctx)
		if err != nil {
			return "", err
		}
		if m, ok := serienrecorder.FindMarker(cur, body.FSID); ok {
			if m.Active {
				return "active", nil
			}
			return "paused", nil
		}
		return "none", nil
	}
	state, _ := fingerprint(ctx)
	if state != "none" {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryMarkerExists, "SerienRecorder has a marker for this series already")
		return
	}
	nm := serienrecorder.NewMarker{WLID: body.WLID, Name: strings.TrimSpace(body.Name), Info: body.Info, FSID: body.FSID}
	var seasons any = "all"
	if body.Seasons != nil {
		if _, err := body.Seasons.Write(nm.FSID, 1); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", err.Error())
			return
		}
		seasons = body.Seasons
	}
	var channels any = "all"
	if want := serienrecorder.ChannelNames(strings.Join(body.Channels, ",")); len(want) > 0 {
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
		channels = want
		body.Channels = want
	} else {
		body.Channels = nil
	}
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action: "library.marker",
		Changes: []plan.Change{{Type: "library.marker", After: map[string]any{
			"series": nm.Name, "info": nm.Info, "active": true, "seasons": seasons, "channels": channels, "newMarker": true,
		}}},
		Summary:     fmt.Sprintf("SerienRecorder marker %q: create", nm.Name),
		Fingerprint: state,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			if err := serienrecorder.Create(ctx, h.SR, nm); err != nil {
				return markerFailure(err)
			}
			if err := h.finishNewMarker(ctx, nm, body.Seasons, body.Channels); err != nil {
				return err
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}
