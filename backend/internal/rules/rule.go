// Package rules is the model and the store of DreamHub's rules
// (docs/assistant/RULES_PLAN.md). A person or an AI writes a rule, a person
// confirms it once, and it then runs without any AI. A rule is data from a
// finite vocabulary — the capability catalog — never code: it can only name
// capabilities that exist, compare a value with a constant, and fill an
// action's input from the trigger's parameters.
//
// This file holds the types and their JSON form; validate.go refuses
// anything outside the vocabulary with the exact path of the problem;
// service.go is the store.
package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// SchemaVersion is the format version stored with every rule.
const SchemaVersion = 1

// Stage is how far a rule may act (RULES_PLAN.md, "Stages").
type Stage string

const (
	// Notify only tells the person that the rule would run now.
	Notify Stage = "notify"
	// Propose creates a proposal a person applies. The default.
	Propose Stage = "propose"
	// Run executes without asking; it needs the extra confirmation of R4.
	Run Stage = "run"
)

// Op compares a read value with a constant.
type Op string

const (
	OpEq Op = "eq"
	OpNe Op = "ne"
	OpGt Op = "gt"
	OpLt Op = "lt"
	OpGe Op = "ge"
	OpLe Op = "le"
	OpIn Op = "in"
)

// Rule is a validated rule. Values are strings, bools or json.Number.
type Rule struct {
	Name       string      `json:"name"`
	Trigger    Trigger     `json:"trigger"`
	Conditions []Condition `json:"conditions"`
	Actions    []Action    `json:"actions"`
	Stage      Stage       `json:"stage"`
	Limits     Limits      `json:"limits"`
}

// Trigger is exactly one of Event or Time (Webhook arrives with declarative
// extensions and is refused until then).
type Trigger struct {
	// Event is an Event capability id.
	Event string `json:"event,omitempty"`
	// Where filters the event's parameters; all entries must match.
	Where map[string]Match `json:"where,omitempty"`
	// Time is a daily wall-clock time "HH:MM" in the owner's time zone.
	// Turning it into UTC instants is the dispatcher's job (R3), because it
	// depends on the zone and on the day (DST).
	Time string `json:"time,omitempty"`
}

// Match is one filter on an event parameter: equality (Eq), one of a list
// (In) or a substring (Contains). Exactly one is set.
type Match struct {
	Eq       any
	In       []any
	Contains string
}

// MarshalJSON writes the compact form: a scalar, {"in":[...]} or
// {"contains":"..."}.
func (m Match) MarshalJSON() ([]byte, error) {
	switch {
	case m.In != nil:
		return json.Marshal(map[string]any{"in": m.In})
	case m.Contains != "":
		return json.Marshal(map[string]any{"contains": m.Contains})
	default:
		return json.Marshal(m.Eq)
	}
}

// UnmarshalJSON reads the form MarshalJSON writes.
func (m *Match) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*m = Match{}
	if o, ok := v.(map[string]any); ok {
		if in, ok := o["in"].([]any); ok {
			m.In = in
			return nil
		}
		if c, ok := o["contains"].(string); ok {
			m.Contains = c
			return nil
		}
		return fmt.Errorf("rules: bad match")
	}
	m.Eq = v
	return nil
}

// Condition compares one value of a Read capability with a constant. Field
// names the property of the capability's output (a row's property for
// capabilities that return rows; R2 defines how rows combine).
type Condition struct {
	Read  string         `json:"read"`
	Input map[string]any `json:"input,omitempty"`
	Field string         `json:"field"`
	Op    Op             `json:"op"`
	Value any            `json:"value"`
	// Unit is informational (shown in the sentence), never converted.
	Unit string `json:"unit,omitempty"`
}

// Action is exactly one of Plan, Notify or Wait.
type Action struct {
	// Plan is a Plan capability id; Input fills its input. A string value
	// "$trigger.x" takes the trigger's parameter x — the only reference
	// there is.
	Plan  string         `json:"plan,omitempty"`
	Input map[string]any `json:"input,omitempty"`
	// Notify is a message text; "$trigger.x" inside it is replaced by the
	// parameter's value (escaped and length-capped by the runner).
	Notify string `json:"notify,omitempty"`
	// Wait is seconds to wait before the next action.
	Wait int `json:"wait,omitempty"`
}

// Limits are mandatory: a rule without them does not validate.
type Limits struct {
	PerDay     int `json:"perDay"`     // runs per day
	MaxChanges int `json:"maxChanges"` // changes one run may plan
	MaxItems   int `json:"maxItems"`   // items one action may touch
}

// Bounds of the vocabulary.
const (
	MaxNameRunes   = 100
	MaxConditions  = 10
	MaxActions     = 5
	MaxWhere       = 5
	MaxList        = 20
	MaxNotifyRunes = 200
	MaxWaitTotal   = 120 // seconds, over all wait actions
	MaxPerDay      = 1000
	MaxChangesCap  = 50
	MaxRuleBytes   = 16 * 1024
)
