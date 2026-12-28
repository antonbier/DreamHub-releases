package hubs

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

// The pages of declarative extensions on the TV (N10, docs/PLAN_TV.md stage
// 6): an enabled extension whose manifest has a `tv` object adds one entry to
// `tv/pages`, filled by `GET /tv/ext/{id}` from the source the manifest names.
// The page carries data only (the plugin draws it); every text of it comes
// from the feed or the manifest and is shown as plain text.

// CodeTVPageUnknown: no enabled extension with a TV page of that id.
const CodeTVPageUnknown = "tv_page_unknown"

// tvExtManifest is the manifest of an enabled extension with a TV page.
func (h *TVHub) tvExtManifest(ctx context.Context, id string) (extdecl.Manifest, bool) {
	if h.Ext == nil || h.Ext.Service == nil {
		return extdecl.Manifest{}, false
	}
	e, err := h.Ext.Service.Store.DeclExt(ctx, id)
	if err != nil || !e.Enabled {
		return extdecl.Manifest{}, false
	}
	var m extdecl.Manifest
	if json.Unmarshal([]byte(e.Body), &m) != nil || m.TV == nil {
		return extdecl.Manifest{}, false
	}
	return m, true
}

type tvExtEvent struct {
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	AllDay bool   `json:"allDay"`
	Title  string `json:"title"`
}

// tvExt answers `{v, id, block, title, titles, ok, code?, at, age, now, events[]}`.
// `ok` is false while the source cannot be read (`code` says why, the events
// are the last known ones or none). The first ask reads the source at once.
func (h *TVHub) tvExt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a, ok := h.tvApp(r.Context(), id); ok && a.block == "switch" {
		h.tvExtSwitch(w, r, a)
		return
	}
	m, ok := h.tvExtManifest(r.Context(), id)
	if !ok || (m.TV.Block != "month" && m.TV.Block != "list" && m.TV.Block != "values") {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPageUnknown, "no such page")
		return
	}
	view := func() (extdecl.SourceView, bool) {
		views, err := h.Ext.State(r.Context(), id)
		if err != nil {
			return extdecl.SourceView{}, false
		}
		for _, v := range views {
			if v.Source == m.TV.Source {
				return v, true
			}
		}
		return extdecl.SourceView{}, false
	}
	h.Ext.Watch(id)
	v, found := view()
	if found && v.At.IsZero() && v.Reachable {
		h.Ext.Tick(r.Context())
		v, found = view()
	}
	if !found {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPageUnknown, "no such page")
		return
	}
	events := []tvExtEvent{}
	if m.TV.Block == "month" {
		events = tvExtEvents(v.Fields)
	}
	rows := []tvExtRow{}
	if m.TV.Block == "list" {
		rows = tvExtRows(v.Fields)
	}
	out := map[string]any{
		"v": tv.Version, "id": id, "block": m.TV.Block, "title": m.TV.Title["en"], "titles": m.TV.Title,
		"ok": v.Reachable && !v.At.IsZero(), "age": v.Age, "now": h.now().Unix(),
	}
	switch m.TV.Block {
	case "month":
		out["events"] = events
	case "list":
		out["rows"] = rows
	case "values":
		views, _ := h.Ext.State(r.Context(), id)
		out["measures"] = declMeasures(m, views)
	}
	if !v.Reachable {
		out["code"] = v.Code
	} else if v.At.IsZero() {
		out["code"] = "pending"
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type tvExtRow struct {
	Title string `json:"title"`
	Line  string `json:"line,omitempty"`
}

// tvExtRows are the lines of a list source (plain text; the plugin shows them as such).
func tvExtRows(fields map[string]any) []tvExtRow {
	out := []tvExtRow{}
	list, _ := fields["rows"].([]any)
	for _, x := range list {
		if f, ok := x.(map[string]any); ok {
			r := tvExtRow{}
			r.Title, _ = f["title"].(string)
			r.Line, _ = f["line"].(string)
			if r.Title != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// tvExtEvents are the events of an ics source.
func tvExtEvents(fields map[string]any) []tvExtEvent {
	events := []tvExtEvent{}
	if list, _ := fields["events"].([]any); list != nil {
		for _, x := range list {
			if f, ok := x.(map[string]any); ok {
				e := tvExtEvent{AllDay: f["allDay"] == true}
				e.Start, _ = f["start"].(int64)
				e.End, _ = f["end"].(int64)
				e.Title, _ = f["title"].(string)
				events = append(events, e)
			}
		}
	}
	return events
}
