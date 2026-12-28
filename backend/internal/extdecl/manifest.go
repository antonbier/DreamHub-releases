// Package extdecl holds declarative extensions: a manifest that DreamHub
// itself interprets, so no foreign code runs (docs/assistant/
// DECLARATIVE_EXTENSIONS_PLAN.md). This file is the canonical model; Parse
// (validate.go) turns untrusted JSON into it, Service (service.go) stores it.
//
// Nothing here touches the network. The host policy (X2) decides at connect
// time what a source or action may reach; validation only refuses what is
// wrong on its face.
package extdecl

import "encoding/json"

// SchemaVersion is the manifest format this build understands ("manifest": 1).
const SchemaVersion = 1

// Limits (the plan's boundaries: this must not become Home Assistant).
const (
	MaxManifestBytes = 32 * 1024
	MaxHosts         = 8
	MaxSecrets       = 8
	MaxSources       = 8
	MaxWidgets       = 16
	MaxActions       = 6
	MaxEvents        = 8
	MaxSteps         = 5
	MaxPick          = 12
	MinEvery         = 10    // seconds between two polls of a source
	MaxEvery         = 86400 // one day
	MaxWait          = 60    // seconds, one wait step
	MaxTotalWait     = 120   // seconds, all waits of one action
	MaxBodyBytes     = 2048
	MaxURLBytes      = 500
	MaxHeaders       = 6
	MaxNameRunes     = 100
	MaxLabelRunes    = 60
	MaxTextRunes     = 300
	MaxRegexBytes    = 200
	MaxPathDepth     = 8
	MaxIssues        = 20
	MaxDebounce      = 3600
)

// Manifest is a validated declarative extension in canonical form.
type Manifest struct {
	Manifest    int      `json:"manifest"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Hosts       []string `json:"hosts"`
	// Internet: the extension may reach public addresses (only the listed
	// hosts). Without it every host must be a private LAN one.
	Internet bool `json:"internet,omitempty"`
	// AcceptSelfSigned: HTTPS to these hosts is not verified against the
	// system roots.
	AcceptSelfSigned bool     `json:"acceptSelfSigned,omitempty"`
	Secrets          []string `json:"secrets,omitempty"`
	Sources          []Source `json:"sources,omitempty"`
	Events           []Event  `json:"events,omitempty"`
	Actions          []Action `json:"actions,omitempty"`
	Webhook          *Webhook `json:"webhook,omitempty"`
	Widgets          []Widget `json:"widgets,omitempty"`
	Layout           *Layout  `json:"layout,omitempty"`
	// TV is the optional page this extension adds to the native TV screens.
	TV *TVPage `json:"tv,omitempty"`
}

// TVPage is a page on the TV (docs/PLAN_TV.md, stage 6): a block the plugin
// can draw and the source that fills it. Title has one text per language
// (two lowercase letters), always with "en". It carries no layout.
type TVPage struct {
	Title  map[string]string `json:"title"`
	Icon   string            `json:"icon,omitempty"`
	Block  string            `json:"block"`
	Source string            `json:"source"`
	// Status is the app tile's one line: a text field "source.field". Without
	// it the month block's line is the next event and a switch's line is its
	// state.
	Status string `json:"status,omitempty"`
	// Start: the app also offers a tile on the start page.
	Start bool `json:"start,omitempty"`
	// Switch (block "switch"): the action the TV runs and the field that says
	// whether it is on.
	Switch *TVSwitch `json:"switch,omitempty"`
	// Measures are read-only figures shown under the switch.
	Measures []TVMeasure `json:"measures,omitempty"`
}

// TVSwitch binds the switch block to an action of value kind "switch" and to
// a source field ("source.field") that is true, false, "on" or "off".
type TVSwitch struct {
	Action string `json:"action"`
	State  string `json:"state"`
}

// TVMeasure is one figure of an app: a number field with its unit.
type TVMeasure struct {
	Label  string `json:"label"`
	Source string `json:"source"`
	Unit   string `json:"unit,omitempty"`
}

// Source is something to read: an HTTP request or a catalog read.
type Source struct {
	ID         string          `json:"id"`
	HTTP       *HTTPRequest    `json:"http,omitempty"`
	Capability *CapabilityRead `json:"capability,omitempty"`
	Format     string          `json:"format,omitempty"` // json (default), text or ics; HTTP only
	Every      int             `json:"every"`
	// Pick maps a field name to a path ("$.a.b[0]") for json and capability
	// sources, or to a regex with exactly one capture group for text.
	// An ics source has none: its events are the one field "events".
	Pick map[string]string `json:"pick,omitempty"`
	// Rows (json and capability sources) turns an array of the answer into
	// the one field "rows": the list block's lines.
	Rows *RowsSpec `json:"rows,omitempty"`
}

// MaxRows is how many rows a list source keeps.
const MaxRows = 40

// RowsSpec names the array ("$.results") and, relative to each element, the
// path of the title ("$.title") and of the optional second line.
type RowsSpec struct {
	Items string `json:"items"`
	Title string `json:"title"`
	Line  string `json:"line,omitempty"`
}

// CapabilityRead reads a catalog capability as the extension's owner.
type CapabilityRead struct {
	ID    string          `json:"id"`
	Input json.RawMessage `json:"input,omitempty"`
}

// HTTPRequest is one request. Secrets appear only as {secret:name} in header
// values and the body.
type HTTPRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// Event is edge-triggered on a source field.
type Event struct {
	ID       string    `json:"id"`
	When     EventWhen `json:"when"`
	Debounce int       `json:"debounce,omitempty"`
}

// EventWhen: exactly one of Becomes, Above, Below is set.
type EventWhen struct {
	Source  string   `json:"source"`
	Field   string   `json:"field"`
	Becomes any      `json:"becomes,omitempty"`
	Above   *float64 `json:"above,omitempty"`
	Below   *float64 `json:"below,omitempty"`
}

// Action is one to five steps run through plan -> apply.
type Action struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Steps []Step `json:"steps"`
	// Permission is what pressing it needs: control (default) or system.
	Permission     string `json:"permission,omitempty"`
	SafeToAutomate bool   `json:"safeToAutomate,omitempty"`
	// Preview is a plain sentence shown with the preview of the plan ("{value}"
	// is the chosen value). Optional.
	Preview string `json:"preview,omitempty"`
	// Params are fixed parameters, referenced as {param:name} in a step's URL
	// path or query, header values and body. Characters are limited to
	// letters, digits and ._:- so a parameter can never change a host.
	Params map[string]string `json:"params,omitempty"`
	// Value says the action takes one value (the TV's switch sends it). {value}
	// in a step is the value as text: "on" or "off" for a switch.
	Value *ActionValue `json:"value,omitempty"`
}

// Value kinds of an action. Only a switch is run today; number and choice are
// part of the schema so a manifest written for them stays valid, but the
// backend refuses to run them (docs/TV_CONTRACT.md).
const (
	ValueSwitch = "switch"
	ValueNumber = "number"
	ValueChoice = "choice"
)

// ActionValue is the one value an action takes.
type ActionValue struct {
	Kind    string   `json:"kind"`
	Min     *float64 `json:"min,omitempty"`     // number
	Max     *float64 `json:"max,omitempty"`     // number
	Step    *float64 `json:"step,omitempty"`    // number
	Unit    string   `json:"unit,omitempty"`    // number
	Choices []string `json:"choices,omitempty"` // choice
}

// Step: exactly one of HTTP, WOL, Wait, Notify is set.
type Step struct {
	HTTP   *HTTPRequest `json:"http,omitempty"`
	WOL    *WOL         `json:"wol,omitempty"`
	Wait   int          `json:"wait,omitempty"`
	Notify string       `json:"notify,omitempty"`
}

// WOL is a Wake-on-LAN magic packet. Broadcast, when set, must be a listed
// host; otherwise X4 uses the local network's broadcast address.
type WOL struct {
	MAC       string `json:"mac"`
	Broadcast string `json:"broadcast,omitempty"`
}

// Webhook declares the inbound endpoint (X5): the event it raises and the
// parameter names it takes from the JSON body.
type Webhook struct {
	Event  string   `json:"event"`
	Params []string `json:"params,omitempty"`
}

// Widget is one element of the extension's card. Which fields apply depends
// on Type (see validate.go).
type Widget struct {
	Type    string   `json:"type"`
	Label   string   `json:"label,omitempty"`
	Source  string   `json:"source,omitempty"` // "source.field"
	Unit    string   `json:"unit,omitempty"`
	On      string   `json:"on,omitempty"`      // toggle: action id for switching on (or toggling)
	Off     string   `json:"off,omitempty"`     // toggle: optional action id for switching off
	Actions []string `json:"actions,omitempty"` // buttons / action: action ids
	Items   []Item   `json:"items,omitempty"`   // table columns, chips
	Text    string   `json:"text,omitempty"`    // text / qr literal
	Min     *float64 `json:"min,omitempty"`     // meter
	Max     *float64 `json:"max,omitempty"`     // meter
	Events  []string `json:"events,omitempty"`  // timeline: event ids (default all)
	Tile    bool     `json:"tile,omitempty"`
	Section string   `json:"section,omitempty"`
	ShowIf  *ShowIf  `json:"showIf,omitempty"`
}

// Item is a labelled source field (a table column or a chip).
type Item struct {
	Label  string `json:"label"`
	Source string `json:"source"`
}

// ShowIf hides a widget unless a source field compares true with a constant.
type ShowIf struct {
	Source string `json:"source"`
	Op     string `json:"op"` // eq, ne, gt, lt
	Value  any    `json:"value"`
}

// Layout: optional grid for the card.
type Layout struct {
	Columns int `json:"columns"` // 1-3
}
