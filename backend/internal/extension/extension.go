// Package extension is Extension Hub's contract (docs/archive/EXTENSIONHUB_PLAN.md,
// E1, #46): how a separate, optional process (an extension) describes a
// small UI to DreamHub's core without shipping any frontend code of its
// own. An extension registers once (Registration, over a loopback-only
// handshake — see hubs.Extensions.Register) and from then on answers two
// calls the core makes of it (Client): "what do you look like right now"
// (Widgets) and "do this" (PlanAction/Apply, through the same plan →
// apply flow every other change in DreamHub goes through).
//
// Versioned additively: SchemaVersion only ever grows when a new,
// optional widget type or field is added; an extension written against
// an older version keeps working forever against a newer core, because it
// simply never sends the newer fields. An extension the running core
// doesn't understand yet (a SchemaVersion ahead of what's known here)
// doesn't break anything — it shows up unavailable with a reason, the
// same as any hub whose connector is missing (CONCEPT.md).
package extension

import (
	"context"
	"errors"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/status"
)

// SchemaVersion is the widget schema this core understands. Bump only when
// adding a new, optional widget type or field — see the package doc.
const SchemaVersion = 4

// WidgetType names one of the fixed shapes an extension can ask for
// (docs/archive/EXTENSIONHUB_PLAN.md, "Extensions never ship frontend code").
type WidgetType string

const (
	WidgetStatus WidgetType = "status"
	WidgetMeter  WidgetType = "meter"
	WidgetList   WidgetType = "list"
	WidgetAction WidgetType = "action"

	// Schema 4 (declarative extensions, docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md).
	WidgetValue    WidgetType = "value"
	WidgetToggle   WidgetType = "toggle"
	WidgetButtons  WidgetType = "buttons"
	WidgetTable    WidgetType = "table"
	WidgetChips    WidgetType = "chips"
	WidgetText     WidgetType = "text"
	WidgetQR       WidgetType = "qr"
	WidgetTimeline WidgetType = "timeline"
)

// Tone is a status widget's at-a-glance color.
type Tone string

const (
	ToneGood Tone = "good"
	ToneWarn Tone = "warn"
	ToneBad  Tone = "bad"
)

// Widget is one row of an extension's card. Exactly the fields its Type
// uses are set; the renderer ignores the rest, and a future WidgetType
// this core doesn't know yet is skipped rather than shown broken (the
// additive-versioning rule above).
type Widget struct {
	Type  WidgetType `json:"type"`
	Label string     `json:"label"`

	// status
	Value string `json:"value,omitempty"`
	Tone  Tone   `json:"tone,omitempty"`

	// meter
	Current float64 `json:"current,omitempty"`
	Max     float64 `json:"max,omitempty"`
	Unit    string  `json:"unit,omitempty"`

	// list
	Rows []ListRow `json:"rows,omitempty"`

	// action: a button that previews and confirms a change through
	// plan.Service, exactly like a built-in hub's own actions
	// (PlanPreview.vue). ActionID is passed back to PlanAction/Apply.
	ActionID    string `json:"actionId,omitempty"`
	ButtonLabel string `json:"buttonLabel,omitempty"`

	// Tile (schema 3) also shows this widget on the start page, in the
	// "Extensions" tile. The extension chooses what is worth a glance;
	// an extension that flags nothing has nothing there. Action widgets
	// are never shown on the start page.
	Tile bool `json:"tile,omitempty"`

	// Schema 4. Every text below is shown as plain text (never HTML, never a
	// link), whatever a device or webhook put into it.

	// Section groups widgets under a small heading.
	Section string `json:"section,omitempty"`
	// Stale: the value is the last known one and its source cannot be read
	// now; Age is how many seconds old it is.
	Stale bool `json:"stale,omitempty"`
	Age   int  `json:"age,omitempty"`
	// meter: the lower end (default 0).
	Min float64 `json:"min,omitempty"`
	// value: Value and Unit; Trend is "up", "down" or "flat" when the
	// extension knows it.
	Trend string `json:"trend,omitempty"`
	// toggle: Checked is nil while the state is unknown. Pressing it runs
	// ActionID through the usual preview. A status widget may carry Checked
	// too (the web ignores it there): it is the machine-readable state of a
	// device whose action widget has the same Label, which is how the TV
	// finds a switch.
	Checked *bool `json:"checked,omitempty"`
	// buttons: one preview-and-confirm button per action.
	Buttons []Button `json:"buttons,omitempty"`
	// table: column headings and rows of text.
	Head []string   `json:"head,omitempty"`
	Body [][]string `json:"body,omitempty"`
	// chips: small labelled marks.
	Chips []Chip `json:"chips,omitempty"`
	// text, qr: the paragraph, or the text the code is made from.
	Text string `json:"text,omitempty"`
	// timeline: newest first.
	Entries []TimelineEntry `json:"entries,omitempty"`
}

// Button is one action of a "buttons" widget.
type Button struct {
	ActionID string `json:"actionId"`
	Label    string `json:"label"`
}

// Chip is one mark of a "chips" widget.
type Chip struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  Tone   `json:"tone,omitempty"`
}

// TimelineEntry is one past event of a "timeline" widget.
type TimelineEntry struct {
	At    time.Time `json:"at"`
	Label string    `json:"label"`
	Value string    `json:"value,omitempty"`
}

// ListRow is one row of a "list" widget.
type ListRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Icon  string `json:"icon,omitempty"`
}

// Registration is what an extension declares about itself over the
// handshake (POST /api/v1/extensions/register, loopback only — see
// hubs.Extensions.Register).
type Registration struct {
	// ID is stable and unique across extensions, e.g. "ewelink".
	ID string `json:"id"`
	// Name is the extension's fixed name, shown next to its widgets —
	// an extension owns none of DreamHub's own locale files, so unlike a
	// built-in hub's Label this is literal text the extension provides
	// itself, not an i18n key.
	Name string `json:"name"`
	// Icon matches one of the frontend's known icon names
	// (frontend/src/components/Icon.vue); an unrecognized name falls back
	// to a generic extension icon there, same as an unset one.
	Icon string `json:"icon"`
	// Admin requires the system permission to see this extension's card —
	// the same binary choice a built-in hub's Perm makes, deliberately
	// not the full internal/perm vocabulary (an extension has no business
	// asking for e.g. channels.manage).
	Admin         bool `json:"admin"`
	SchemaVersion int  `json:"schemaVersion"`
	// Settings (schema 2) says the extension answers GET/PUT /settings,
	// so its card offers a Settings form (SettingsClient).
	Settings bool `json:"settings,omitempty"`
	// TV (additive, no schema bump): the extension is an app on the TV's Apps
	// page. DreamHub reads its switches and figures from its widgets
	// (docs/TV_CONTRACT.md, "Apps"); the extension needs no TV code.
	TV bool `json:"tv,omitempty"`
}

// ActionPreview is what PlanAction returns: the same shape a built-in
// hub's own plan.Draft needs, just sourced from the extension's process
// instead of computed locally.
type ActionPreview struct {
	Summary     string           `json:"summary"`
	Warnings    []status.Problem `json:"warnings,omitempty"`
	Fingerprint string           `json:"fingerprint"`
}

// Client is how the core calls a registered extension. HTTPClient (in
// ./http_client.go) is the real implementation, reaching the extension's
// own process over localhost; ./mock is a demo one with no process at all.
type Client interface {
	// Widgets answers "what do you look like right now" — called fresh on
	// every GET /api/v1/extensions, no caching: an extension's own state
	// (a socket on/off, a disk filling up) can change at any time.
	Widgets(ctx context.Context) ([]Widget, error)
	// PlanAction previews one of the extension's own action widgets —
	// read-only, computes nothing yet. actionID is a Widget.ActionID the
	// extension itself handed out via Widgets.
	PlanAction(ctx context.Context, actionID string) (ActionPreview, error)
	// Apply performs the action PlanAction just previewed. fingerprint is
	// the one PlanAction returned; the extension itself decides whether
	// its state has since moved on and the apply should be refused as
	// stale, the same contract plan.Draft.Current/Execute already has
	// with every other hub.
	Apply(ctx context.Context, actionID, fingerprint string) error
}

// SettingType is the kind of input a setting is entered with.
type SettingType string

const (
	SettingText   SettingType = "text"
	SettingSecret SettingType = "secret" // never sent back to the browser
	SettingBool   SettingType = "bool"
	SettingSelect SettingType = "select"
	// SettingInfo (schema 3) is a sentence shown in the form, nothing to
	// enter: its Value is the text.
	SettingInfo SettingType = "info"
	// SettingLink (schema 3) is an address to open in a new tab (a login
	// page), shown with its Label; its Value is the URL. Never sent back.
	SettingLink SettingType = "link"
)

// SettingField is one input of an extension's settings form (schema 2).
// The extension declares the fields and keeps the values itself — the
// core only renders, forwards and never stores them. The list may change
// between calls (one field per device found, say).
type SettingField struct {
	Key   string      `json:"key"`
	Label string      `json:"label"`
	Type  SettingType `json:"type"`
	// Help is one plain sentence under the input: where to get the value.
	Help string `json:"help,omitempty"`
	// Value is the current value ("true"/"false" for a bool). Left out
	// for a secret, whose Set says only that one is stored.
	Value   string          `json:"value,omitempty"`
	Set     bool            `json:"set,omitempty"`
	Options []SettingOption `json:"options,omitempty"`
}

// SettingOption is one choice of a select setting.
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SettingsClient is implemented by an extension that registered with
// Settings: true. Schema 2 is additive, so an extension without settings
// simply doesn't have it.
type SettingsClient interface {
	// Settings answers GET /settings: {"fields": [...]}.
	Settings(ctx context.Context) ([]SettingField, error)
	// SaveSettings answers PUT /settings {"values": {key: value}} with
	// only the keys the person changed. A secret left empty is never sent.
	// A *SettingsError is a rejected value (400 {"error": "..."}), shown
	// to the person as is.
	SaveSettings(ctx context.Context, values map[string]string) error
}

// ErrUnknownAction means the extension has no action of that name (it
// answered the plan call with 404).
var ErrUnknownAction = errors.New("extension: unknown action")

// SettingsError is an extension refusing a value, with its own words.
type SettingsError struct{ Message string }

func (e *SettingsError) Error() string { return e.Message }
