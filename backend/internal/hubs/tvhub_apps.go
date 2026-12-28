package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/extension"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/tv"
)

// Apps on the TV (E2, docs/PLAN_TV.md stage 8): an app is an extension that
// says so, a declarative one with a `tv` object in its manifest or a
// registered one that registered with `tv: true`. The plugin has no list of
// apps: it draws what `tv/pages` names (`ext-<id>`), and everything an app
// shows (its status line, its switches, its figures) is data from here, in
// one shape whatever the vendor.

// Error codes of an app's action.
const (
	CodeTVActionNotAllowed = "tv_action_not_allowed"
	CodeTVActionValue      = "tv_action_value"
)

type tvMeasure struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// tvSwitchItem is one switch of an app: the action the TV may run, whether it
// is on now (null: not known) and the figures that belong to it.
type tvSwitchItem struct {
	Action   string      `json:"action"`
	Label    string      `json:"label"`
	Kind     string      `json:"kind"`
	On       *bool       `json:"on"`
	Measures []tvMeasure `json:"measures"`
}

// tvApp is one app as the TV sees it.
type tvApp struct {
	id     string
	titles map[string]string
	icon   string
	block  string
	start  bool
	admin  bool
	decl   *extdecl.Manifest
	reg    *extension.Entry
}

func (a tvApp) page() tv.Page {
	icon := a.icon
	if icon == "" {
		icon = "extension"
	}
	rights := []string{string(perm.Watch)}
	if a.admin {
		rights = append(rights, string(perm.System))
	}
	return tv.Page{
		ID: "ext-" + a.id, Title: a.titles["en"], Titles: a.titles, Icon: icon, Block: a.block,
		Source: "/api/v1/tv/ext/" + a.id,
		Needs:  tv.Needs{V: 1, Blocks: []string{a.block, "states"}}, Rights: rights,
	}
}

// tvApps lists the apps: declarative ones (oldest first), then registered ones.
func (h *TVHub) tvApps(ctx context.Context) []tvApp {
	var out []tvApp
	if h.Ext != nil && h.Ext.Service != nil {
		if rows, err := h.Ext.Service.Store.DeclExts(ctx); err == nil {
			for _, e := range rows {
				if m, ok := h.tvExtManifest(ctx, e.ID); ok {
					m := m
					out = append(out, tvApp{id: e.ID, titles: m.TV.Title, icon: m.TV.Icon, block: m.TV.Block, start: m.TV.Start, decl: &m})
				}
			}
		}
	}
	if h.ExtRegistry != nil {
		for _, e := range h.ExtRegistry.List() {
			if !e.TV || e.SchemaVersion > extension.SchemaVersion {
				continue
			}
			e := e
			icon := e.Icon
			out = append(out, tvApp{id: e.ID, titles: map[string]string{"en": e.Name}, icon: icon, block: "switch", start: true, admin: e.Admin, reg: &e})
		}
	}
	return out
}

func (h *TVHub) tvApp(ctx context.Context, id string) (tvApp, bool) {
	for _, a := range h.tvApps(ctx) {
		if a.id == id {
			return a, true
		}
	}
	return tvApp{}, false
}

// --- widgets of a registered extension -----------------------------------

type regWidgets struct {
	at      time.Time
	widgets []extension.Widget
	err     error
}

type regCache struct {
	mu sync.Mutex
	m  map[string]regWidgets
}

const regWidgetsTTL = 5 * time.Second

// regWidgets reads a registered extension's widgets, at most once in 5 s (the
// pages and the start page both ask).
func (h *TVHub) regWidgets(ctx context.Context, e extension.Entry) ([]extension.Widget, error) {
	h.reg.mu.Lock()
	defer h.reg.mu.Unlock()
	if c, ok := h.reg.m[e.ID]; ok && h.now().Sub(c.at) < regWidgetsTTL {
		return c.widgets, c.err
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	w, err := e.Client.Widgets(cctx)
	if h.reg.m == nil {
		h.reg.m = map[string]regWidgets{}
	}
	h.reg.m[e.ID] = regWidgets{at: h.now(), widgets: w, err: err}
	return w, err
}

// regSwitches turns the widgets of a registered extension into switches: a
// status or toggle widget with a known `checked` and an action (the toggle's
// own, or the action widget with the same label) is one switch; list widgets
// whose label starts with the device's name are its figures.
func regSwitches(widgets []extension.Widget) []tvSwitchItem {
	out := []tvSwitchItem{}
	for _, w := range widgets {
		if (w.Type != extension.WidgetStatus && w.Type != extension.WidgetToggle) || w.Checked == nil {
			continue
		}
		action := ""
		if w.Type == extension.WidgetToggle {
			action = w.ActionID
		}
		if action == "" {
			for _, x := range widgets {
				if x.Type == extension.WidgetAction && x.Label == w.Label && x.ActionID != "" {
					action = x.ActionID
					break
				}
			}
		}
		if action == "" {
			continue
		}
		on := *w.Checked
		it := tvSwitchItem{Action: action, Label: w.Label, Kind: extdecl.ValueSwitch, On: &on, Measures: []tvMeasure{}}
		for _, x := range widgets {
			if x.Type == extension.WidgetList && strings.HasPrefix(x.Label, w.Label+" ") {
				for _, r := range x.Rows {
					it.Measures = append(it.Measures, tvMeasure{Label: r.Label, Value: r.Value})
				}
			}
		}
		out = append(out, it)
	}
	return out
}

// --- the data of a declarative app ---------------------------------------

// declField reads "source.field" from the extension's last known state.
func declField(views []extdecl.SourceView, ref string) (any, extdecl.SourceView, bool) {
	i := strings.IndexByte(ref, '.')
	if i < 0 {
		return nil, extdecl.SourceView{}, false
	}
	for _, v := range views {
		if v.Source == ref[:i] {
			x, ok := v.Fields[ref[i+1:]]
			return x, v, ok
		}
	}
	return nil, extdecl.SourceView{}, false
}

// asOn reads a state a feed gave as a switch: true/false, "on"/"off",
// "true"/"false", 1/0.
func asOn(x any) (bool, bool) {
	switch t := x.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "on", "true", "1":
			return true, true
		case "off", "false", "0":
			return false, true
		}
	case float64:
		return t != 0, t == 0 || t == 1
	case int64:
		return t != 0, t == 0 || t == 1
	case int:
		return t != 0, t == 0 || t == 1
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f != 0, f == 0 || f == 1
		}
	}
	return false, false
}

// plainValue writes a feed's value as short text (two decimals at most).
func plainValue(x any) string {
	switch t := x.(type) {
	case string:
		return strings.TrimSpace(t)
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(math.Round(t*100)/100, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
		}
	case nil:
		return ""
	}
	return fmt.Sprint(x)
}

// declMeasures are the figures an app's manifest names, those that have a value.
func declMeasures(m extdecl.Manifest, views []extdecl.SourceView) []tvMeasure {
	out := []tvMeasure{}
	for _, me := range m.TV.Measures {
		x, _, ok := declField(views, me.Source)
		if !ok {
			continue
		}
		v := plainValue(x)
		if v == "" {
			continue
		}
		if me.Unit != "" {
			v += " " + me.Unit
		}
		out = append(out, tvMeasure{Label: me.Label, Value: v})
	}
	return out
}

// declSwitches is the one switch of a declarative app.
func declSwitches(m extdecl.Manifest, views []extdecl.SourceView) []tvSwitchItem {
	if m.TV.Switch == nil {
		return []tvSwitchItem{}
	}
	it := tvSwitchItem{Action: m.TV.Switch.Action, Label: m.TV.Title["en"], Kind: extdecl.ValueSwitch, Measures: declMeasures(m, views)}
	if x, _, ok := declField(views, m.TV.Switch.State); ok {
		if on, known := asOn(x); known {
			it.On = &on
		}
	}
	return []tvSwitchItem{it}
}

// nextEvent is the first event that has not ended, from the ics source's events.
func nextEvent(fields map[string]any, now int64) (title string, start int64, ok bool) {
	list, _ := fields["events"].([]any)
	best := int64(math.MaxInt64)
	for _, x := range list {
		f, isMap := x.(map[string]any)
		if !isMap {
			continue
		}
		s, _ := f["start"].(int64)
		e, _ := f["end"].(int64)
		if e == 0 {
			e = s
		}
		if e < now || s >= best {
			continue
		}
		best, title, ok = s, "", true
		title, _ = f["title"].(string)
	}
	return title, best, ok
}

func switchStatus(items []tvSwitchItem) tv.AppStatus {
	known, on := 0, 0
	for _, it := range items {
		if it.On != nil {
			known++
			if *it.On {
				on++
			}
		}
	}
	switch {
	case len(items) == 0 || known == 0:
		return tv.AppStatus{Code: tv.AppUnknown}
	case len(items) == 1:
		code := tv.AppOff
		st := tv.AppStatus{Code: code}
		if on == 1 {
			st.Code = tv.AppOn
			if len(items[0].Measures) > 0 {
				st.Text = items[0].Measures[0].Value
			}
		}
		return st
	default:
		return tv.AppStatus{Code: tv.AppCount, Text: fmt.Sprintf("%d/%d", on, len(items))}
	}
}

// status is the app's one line. It reads what is already known: nothing here
// starts a request to the device except a registered extension's widgets.
func (h *TVHub) appStatus(ctx context.Context, a tvApp) tv.AppStatus {
	if a.reg != nil {
		w, err := h.regWidgets(ctx, *a.reg)
		if err != nil {
			return tv.AppStatus{Code: tv.AppOffline}
		}
		return switchStatus(regSwitches(w))
	}
	h.Ext.Watch(a.id)
	views, err := h.Ext.State(ctx, a.id)
	if err != nil {
		return tv.AppStatus{Code: tv.AppOffline}
	}
	var src extdecl.SourceView
	for _, v := range views {
		if v.Source == a.decl.TV.Source {
			src = v
		}
	}
	if src.At.IsZero() {
		if !src.Reachable {
			return tv.AppStatus{Code: tv.AppOffline}
		}
		return tv.AppStatus{Code: tv.AppPending}
	}
	if st := a.decl.TV.Status; st != "" {
		if x, _, ok := declField(views, st); ok {
			if t := plainValue(x); t != "" {
				return tv.AppStatus{Code: tv.AppText, Text: t}
			}
		}
	}
	switch a.decl.TV.Block {
	case "month":
		if t, at, ok := nextEvent(src.Fields, h.now().Unix()); ok {
			return tv.AppStatus{Code: tv.AppNext, Text: t, At: at}
		}
		return tv.AppStatus{Code: tv.AppNone}
	case "switch":
		return switchStatus(declSwitches(*a.decl, views))
	case "list":
		if rows, _ := src.Fields["rows"].([]any); len(rows) > 0 {
			if f, ok := rows[0].(map[string]any); ok {
				if t, _ := f["title"].(string); t != "" {
					return tv.AppStatus{Code: tv.AppText, Text: t}
				}
			}
		}
		return tv.AppStatus{Code: tv.AppNone}
	case "values":
		if ms := declMeasures(*a.decl, views); len(ms) > 0 {
			return tv.AppStatus{Code: tv.AppText, Text: ms[0].Label + " " + ms[0].Value}
		}
		return tv.AppStatus{Code: tv.AppNone}
	}
	return tv.AppStatus{Code: tv.AppUnknown}
}

// appPages are the menu entries of the apps with their tile lines.
func (h *TVHub) appPages(ctx context.Context) []tv.Page {
	var out []tv.Page
	for _, a := range h.tvApps(ctx) {
		p := a.page()
		p.App = &tv.App{Status: h.appStatus(ctx, a), Start: a.start}
		out = append(out, p)
	}
	return out
}

// tvExtSwitch answers the switch block: `switches[]` in one shape for every
// app. For a declarative app the source is read at once when it never was.
func (h *TVHub) tvExtSwitch(w http.ResponseWriter, r *http.Request, a tvApp) {
	ctx := r.Context()
	out := map[string]any{"v": tv.Version, "id": a.id, "block": "switch", "title": a.titles["en"], "titles": a.titles, "now": h.now().Unix()}
	switch {
	case a.reg != nil:
		widgets, err := h.regWidgets(ctx, *a.reg)
		out["ok"] = err == nil
		out["age"] = 0
		out["switches"] = regSwitches(widgets)
		if err != nil {
			out["code"] = "offline"
		}
	default:
		m := *a.decl
		h.Ext.Watch(a.id)
		views, err := h.Ext.State(ctx, a.id)
		if err == nil && h.neverRead(views, m.TV.Source) {
			h.Ext.Tick(ctx)
			views, err = h.Ext.State(ctx, a.id)
		}
		var src extdecl.SourceView
		for _, v := range views {
			if v.Source == m.TV.Source {
				src = v
			}
		}
		out["ok"] = err == nil && src.Reachable && !src.At.IsZero()
		out["age"] = src.Age
		out["switches"] = declSwitches(m, views)
		switch {
		case err != nil || !src.Reachable:
			out["code"] = "offline"
		case src.At.IsZero():
			out["code"] = "pending"
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *TVHub) neverRead(views []extdecl.SourceView, source string) bool {
	for _, v := range views {
		if v.Source == source {
			return v.At.IsZero() && v.Reachable
		}
	}
	return false
}

// tvExtAction runs one action of an app's switch. Two steps like everything
// that changes something: the answer is a plan (its preview is the
// extension's own sentence), and the TV applies it through the usual
// /plans/{token}/apply. `noop` is true when the switch already is in the
// wanted state. Only the action the app's own page names can be run: no free
// command, no other action of the extension, no value the action does not take.
//
// Body: {"action": "<id>", "value": "on" | "off"}.
func (h *TVHub) tvExtAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
		Value  string `json:"value"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Action == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"action": "<id>", "value": "on"|"off"}`)
		return
	}
	ctx := r.Context()
	a, ok := h.tvApp(ctx, r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPageUnknown, "no such app")
		return
	}
	if body.Value != "on" && body.Value != "off" {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeTVActionValue, `a switch takes "on" or "off"`)
		return
	}
	var items []tvSwitchItem
	if a.reg != nil {
		widgets, err := h.regWidgets(ctx, *a.reg)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "extension_unavailable", "could not reach the extension")
			return
		}
		items = regSwitches(widgets)
	} else {
		views, _ := h.Ext.State(ctx, a.id)
		items = declSwitches(*a.decl, views)
	}
	var item *tvSwitchItem
	for i := range items {
		if items[i].Action == body.Action {
			item = &items[i]
		}
	}
	if item == nil {
		httpx.WriteError(w, r, http.StatusForbidden, CodeTVActionNotAllowed, "the TV may only run the switch its page shows")
		return
	}
	if item.On != nil && *item.On == (body.Value == "on") {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "noop": true})
		return
	}
	user, _ := httpx.User(ctx)
	if a.reg != nil {
		if h.ExtHub == nil {
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "extension_unavailable", "extensions are not available")
			return
		}
		pl, pe := h.ExtHub.PlanRegistered(ctx, user, *a.reg, body.Action)
		if pe != nil {
			httpx.WriteError(w, r, pe.Status, pe.Code, pe.Message)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "noop": false, "plan": pl})
		return
	}
	if h.Catalog == nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "extension_unavailable", "extensions are not available")
		return
	}
	c := capability.Caller{Key: "user:" + strconv.FormatInt(user.ID, 10), User: user, Perms: perm.For(user)}
	raw, _ := json.Marshal(map[string]string{"value": body.Value})
	pl, err := h.Catalog.Plan(ctx, c, extdecl.ActionID(a.id, body.Action), raw)
	if err != nil {
		st, code, msg := capabilityFailure(err)
		httpx.WriteError(w, r, st, code, msg)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "noop": false, "plan": pl})
}

// startTiles are what start page B shows besides the built-in tiles: one per
// app that offers one, in the order of the setting.
func (h *TVHub) appStartTiles(ctx context.Context) []tvStartTile {
	out := []tvStartTile{}
	for _, a := range h.tvApps(ctx) {
		if !a.start {
			continue
		}
		st := h.appStatus(ctx, a)
		out = append(out, tvStartTile{ID: "app-" + a.id, Kind: "app", Page: "ext-" + a.id, Icon: a.page().Icon, Titles: a.titles, Status: st, Target: &tvTileTarget{Page: "ext-" + a.id}, Fact: &tvTileFact{Kind: "status", Status: &st}})
	}
	return out
}

// startTileChoices answers `GET /tv/start-tiles`: every tile start page B can
// show, for the web's choice list (no status lines: nothing is read from a device).
func (h *TVHub) startTileChoices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _ := httpx.User(ctx)
	rec := tv.RecordingTarget
	out := []map[string]any{
		{"id": "recording", "kind": "recording", "icon": rec.Icon, "title": rec.Title, "target": tvTileTarget{Page: rec.Page}, "available": true},
		{"id": "evening", "kind": "evening", "icon": "tonight", "title": "tv.page.tonight", "target": tvTileTarget{Page: "tonight"}, "available": true, "alias": "tonight"},
	}
	for _, a := range h.tvApps(ctx) {
		if a.start {
			out = append(out, map[string]any{"id": "app-" + a.id, "kind": "app", "titles": a.titles, "icon": a.page().Icon, "target": tvTileTarget{Page: "ext-" + a.id}, "available": true})
		}
	}
	// the shortcuts (D2): a page of the menu or a Mediathek tab; `available` false = the page is not in this
	// box's menu (no other box, no photo server, ...), the web may still show it, greyed
	for _, t := range tv.Targets {
		if t.ID == "tonight" { // `evening` above is the same tile
			continue
		}
		out = append(out, map[string]any{"id": t.ID, "kind": "target", "icon": t.Icon, "title": t.Title,
			"target": tvTileTarget{Page: t.Page, Tab: t.Tab}, "available": h.targetAvailable(ctx, u, t.ID)})
	}
	out = append(out, map[string]any{"id": "phone", "kind": "phone", "optional": true}) // the last tile; off by default (the TV leaves it out of the default list, BLUE reaches the same dialog)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "tiles": out, "max": tvStartTilesMax})
}
