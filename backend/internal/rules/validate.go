package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// Catalog is what validation needs from the capability registry.
type Catalog interface {
	Get(id string) (capability.Entry, bool)
}

// Issue is one problem, with the exact path in the rule ("$" is the rule).
type Issue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError lists every problem found, in document order (at most
// maxIssues).
type ValidationError struct{ Issues []Issue }

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		parts[i] = is.Path + ": " + is.Message
	}
	return "invalid rule: " + strings.Join(parts, "; ")
}

const maxIssues = 20

var (
	timeRe   = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	refRe    = regexp.MustCompile(`^\$trigger\.([A-Za-z][A-Za-z0-9_]*)$`)
	refInRe  = regexp.MustCompile(`\$trigger\.([A-Za-z][A-Za-z0-9_]*)`)
	nestedKw = map[string]bool{"all": true, "any": true, "and": true, "or": true, "not": true, "conditions": true, "if": true}
)

type validator struct {
	cat    Catalog
	perms  perm.Set // nil: permissions are not checked
	issues []Issue
	// params are the trigger event's parameters, nil without an event.
	params map[string]*capability.Schema
}

func (v *validator) add(path, format string, a ...any) {
	if len(v.issues) < maxIssues {
		v.issues = append(v.issues, Issue{path, fmt.Sprintf(format, a...)})
	}
}

// Parse validates raw against the catalog and returns the rule in canonical
// form (defaults filled in). perms, when not nil, are the owner's: a rule
// may not name a capability its owner could not use. Nothing is looked up
// that is not in the catalog, so an unknown capability, a missing limit or a
// nested condition is refused with its exact path.
func Parse(raw []byte, cat Catalog, perms perm.Set) (Rule, error) {
	if len(raw) > MaxRuleBytes {
		return Rule{}, &ValidationError{[]Issue{{"$", fmt.Sprintf("rule is larger than %d bytes", MaxRuleBytes)}}}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return Rule{}, &ValidationError{[]Issue{{"$", "not valid JSON: " + err.Error()}}}
	}
	if dec.More() {
		return Rule{}, &ValidationError{[]Issue{{"$", "trailing data after the rule"}}}
	}
	v := &validator{cat: cat, perms: perms}
	r := v.rule(doc)
	if len(v.issues) > 0 {
		return Rule{}, &ValidationError{v.issues}
	}
	return r, nil
}

// object checks x is an object with only the allowed keys.
func (v *validator) object(path string, x any, allowed ...string) (map[string]any, bool) {
	m, ok := x.(map[string]any)
	if !ok {
		v.add(path, "expected an object")
		return nil, false
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(allowed, k) {
			if nestedKw[k] {
				v.add(path+"."+k, "nested conditions are not allowed; list every condition flat — all of them must hold")
			} else {
				v.add(path+"."+k, "unknown field")
			}
		}
	}
	return m, true
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (v *validator) rule(doc any) Rule {
	var r Rule
	m, ok := v.object("$", doc, "name", "trigger", "conditions", "actions", "stage", "limits")
	if !ok {
		return r
	}

	if s, ok := m["name"].(string); !ok {
		v.add("$.name", "required: a name (text)")
	} else {
		n := utf8.RuneCountInString(s)
		if strings.TrimSpace(s) == "" || n > MaxNameRunes || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			v.add("$.name", "must be 1-%d characters without control characters", MaxNameRunes)
		}
		r.Name = s
	}

	if t, ok := m["trigger"]; !ok {
		v.add("$.trigger", "required")
	} else {
		r.Trigger = v.trigger("$.trigger", t)
	}

	r.Conditions = []Condition{}
	if c, ok := m["conditions"]; ok {
		l, ok := c.([]any)
		switch {
		case !ok:
			v.add("$.conditions", "expected a list")
		case len(l) > MaxConditions:
			v.add("$.conditions", "at most %d conditions", MaxConditions)
		default:
			for i, x := range l {
				r.Conditions = append(r.Conditions, v.condition(fmt.Sprintf("$.conditions[%d]", i), x))
			}
		}
	}

	if a, ok := m["actions"]; !ok {
		v.add("$.actions", "required: one to %d actions", MaxActions)
	} else if l, ok := a.([]any); !ok {
		v.add("$.actions", "expected a list")
	} else if len(l) < 1 || len(l) > MaxActions {
		v.add("$.actions", "one to %d actions", MaxActions)
	} else {
		wait := 0
		for i, x := range l {
			act := v.action(fmt.Sprintf("$.actions[%d]", i), x)
			wait += act.Wait
			r.Actions = append(r.Actions, act)
		}
		if wait > MaxWaitTotal {
			v.add("$.actions", "waits add up to %d seconds; at most %d", wait, MaxWaitTotal)
		}
	}

	r.Stage = Propose
	if s, ok := m["stage"]; ok {
		st, _ := s.(string)
		switch Stage(st) {
		case Notify, Propose, Run:
			r.Stage = Stage(st)
		default:
			v.add("$.stage", "must be notify, propose or run")
		}
	}

	if l, ok := m["limits"]; !ok {
		v.add("$.limits", "required: every rule needs perDay and maxChanges")
	} else {
		r.Limits = v.limits("$.limits", l)
	}
	return r
}

func (v *validator) limits(path string, x any) Limits {
	var l Limits
	m, ok := v.object(path, x, "perDay", "maxChanges", "maxItems")
	if !ok {
		return l
	}
	l.PerDay = v.intIn(path+".perDay", m, "perDay", 1, MaxPerDay, true)
	l.MaxChanges = v.intIn(path+".maxChanges", m, "maxChanges", 1, MaxChangesCap, true)
	l.MaxItems = v.intIn(path+".maxItems", m, "maxItems", 1, MaxChangesCap, false)
	if l.MaxItems == 0 {
		l.MaxItems = l.MaxChanges
	}
	return l
}

// intIn reads an integer in [lo, hi]; 0 and no issue if absent and optional.
func (v *validator) intIn(path string, m map[string]any, key string, lo, hi int64, required bool) int {
	x, ok := m[key]
	if !ok {
		if required {
			v.add(path, "required")
		}
		return 0
	}
	n, ok := asInt(x)
	if !ok || n < lo || n > hi {
		v.add(path, "must be a whole number from %d to %d", lo, hi)
		return 0
	}
	return int(n)
}

func asInt(x any) (int64, bool) {
	n, ok := x.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func (v *validator) allowed(path string, e capability.Entry) {
	if v.perms != nil && !v.perms.Has(e.Perm) {
		v.add(path, "the rule's owner may not use %s", e.ID)
	}
}

func (v *validator) trigger(path string, x any) Trigger {
	var t Trigger
	m, ok := v.object(path, x, "event", "where", "time", "webhook")
	if !ok {
		return t
	}
	kinds := 0
	for _, k := range []string{"event", "time", "webhook"} {
		if _, has := m[k]; has {
			kinds++
		}
	}
	if kinds != 1 {
		v.add(path, "exactly one of event, time or webhook")
		return t
	}
	if _, has := m["webhook"]; has {
		v.add(path+".webhook", "webhook triggers need a declarative extension, which is not available yet")
		return t
	}
	if _, has := m["time"]; has {
		if _, w := m["where"]; w {
			v.add(path+".where", "only an event trigger has a filter")
		}
		s, _ := m["time"].(string)
		if !timeRe.MatchString(s) {
			v.add(path+".time", "must be a time of day like 03:30 (24 hours)")
		}
		t.Time = s
		return t
	}

	id, _ := m["event"].(string)
	e, found := v.cat.Get(id)
	switch {
	case id == "" || !found:
		v.add(path+".event", "unknown event capability %q", id)
		return t
	case e.Kind != capability.Event:
		v.add(path+".event", "%s is a %s capability, not an event", id, e.Kind)
		return t
	}
	v.allowed(path+".event", e)
	t.Event = id
	v.params = map[string]*capability.Schema{}
	if e.Output != nil {
		for k, p := range e.Output.Properties {
			if !p.Secret {
				v.params[k] = p
			}
		}
	}
	if w, has := m["where"]; has {
		t.Where = v.where(path+".where", w)
	}
	return t
}

func (v *validator) where(path string, x any) map[string]Match {
	m, ok := x.(map[string]any)
	if !ok {
		v.add(path, "expected an object")
		return nil
	}
	if len(m) > MaxWhere {
		v.add(path, "at most %d filters", MaxWhere)
	}
	keys := sortedKeys(m)
	out := map[string]Match{}
	for _, k := range keys {
		p := v.params[k]
		kp := path + "." + k
		if p == nil {
			v.add(kp, "the event has no parameter %q (it has: %s)", k, v.paramNames())
			continue
		}
		if p.Type == capability.Object || p.Type == capability.Array {
			v.add(kp, "cannot filter on a %s parameter", p.Type)
			continue
		}
		out[k] = v.match(kp, m[k], p)
	}
	return out
}

func (v *validator) paramNames() string {
	n := sortedKeys(v.params)
	if len(n) == 0 {
		return "none"
	}
	return strings.Join(n, ", ")
}

func (v *validator) match(path string, x any, p *capability.Schema) Match {
	if o, ok := x.(map[string]any); ok {
		if len(o) != 1 {
			v.add(path, "use exactly one of in or contains")
			return Match{}
		}
		if l, ok := o["in"]; ok {
			list, ok := l.([]any)
			if !ok || len(list) < 1 || len(list) > MaxList {
				v.add(path+".in", "a list of 1 to %d values", MaxList)
				return Match{}
			}
			for i, e := range list {
				v.scalar(fmt.Sprintf("%s.in[%d]", path, i), e, p)
			}
			return Match{In: list}
		}
		if c, ok := o["contains"]; ok {
			s, isStr := c.(string)
			if p.Type != capability.String {
				v.add(path+".contains", "contains works on text parameters only")
			} else if !isStr || s == "" || utf8.RuneCountInString(s) > 100 {
				v.add(path+".contains", "text of 1 to 100 characters")
			}
			return Match{Contains: s}
		}
		v.add(path, "use exactly one of in or contains, or a plain value for equality")
		return Match{}
	}
	v.scalar(path, x, p)
	return Match{Eq: x}
}

// scalar checks x is a constant of the schema's type (and enum).
func (v *validator) scalar(path string, x any, p *capability.Schema) {
	switch p.Type {
	case capability.String:
		s, ok := x.(string)
		if !ok {
			v.add(path, "expected text")
			return
		}
		if len(p.Enum) > 0 && !contains(p.Enum, s) {
			v.add(path, "must be one of %s", strings.Join(p.Enum, ", "))
		}
		if utf8.RuneCountInString(s) > 500 {
			v.add(path, "too long")
		}
	case capability.Integer:
		if _, ok := asInt(x); !ok {
			v.add(path, "expected a whole number")
		}
	case capability.Number:
		if n, ok := x.(json.Number); !ok {
			v.add(path, "expected a number")
		} else if _, err := n.Float64(); err != nil {
			v.add(path, "expected a number")
		}
	case capability.Boolean:
		if _, ok := x.(bool); !ok {
			v.add(path, "expected true or false")
		}
	default:
		v.add(path, "unsupported type")
	}
}

func sortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

// fieldSchema finds the property a condition compares: a property of the
// output's data object or of its rows.
func fieldSchema(out *capability.Schema, field string) *capability.Schema {
	if out == nil {
		return nil
	}
	if d := out.Properties["data"]; d != nil && d.Type == capability.Object {
		if p := d.Properties[field]; p != nil {
			return p
		}
	}
	if r := out.Properties["rows"]; r != nil && r.Items != nil && r.Items.Type == capability.Object {
		if p := r.Items.Properties[field]; p != nil {
			return p
		}
	}
	return nil
}

func (v *validator) condition(path string, x any) Condition {
	var c Condition
	m, ok := v.object(path, x, "read", "input", "field", "op", "value", "unit")
	if !ok {
		return c
	}
	id, _ := m["read"].(string)
	e, found := v.cat.Get(id)
	switch {
	case id == "" || !found:
		v.add(path+".read", "unknown read capability %q", id)
		return c
	case e.Kind != capability.Read:
		v.add(path+".read", "%s is a %s capability, not a read", id, e.Kind)
		return c
	case e.Sensitive:
		v.add(path+".read", "%s is sensitive and cannot be used in a rule", id)
		return c
	}
	v.allowed(path+".read", e)
	c.Read = id

	in := e.Input
	if in == nil {
		in = &capability.Schema{Type: capability.Object}
	}
	args := map[string]any{}
	if i, has := m["input"]; has {
		a, ok := i.(map[string]any)
		if !ok {
			v.add(path+".input", "expected an object")
		} else {
			args = a
		}
	}
	if err := in.Validate(args); err != nil {
		v.add(path+".input", "%v", err)
	} else if len(args) > 0 {
		c.Input = args
	}

	field, _ := m["field"].(string)
	fs := fieldSchema(e.Output, field)
	if fs == nil {
		v.add(path+".field", "%s has no value called %q to compare", id, field)
		return c
	}
	if fs.Type == capability.Object || fs.Type == capability.Array {
		v.add(path+".field", "%q is not a single value", field)
		return c
	}
	c.Field = field

	op := Op(fmt.Sprint(m["op"]))
	if _, isStr := m["op"].(string); !isStr {
		op = ""
	}
	numeric := fs.Type == capability.Integer || fs.Type == capability.Number
	switch op {
	case OpEq, OpNe, OpIn:
	case OpGt, OpLt, OpGe, OpLe:
		if !numeric {
			v.add(path+".op", "%s works on numbers; %q is %s", op, field, fs.Type)
		}
	default:
		v.add(path+".op", "must be one of eq, ne, gt, lt, ge, le, in")
		return c
	}
	c.Op = op

	val, has := m["value"]
	switch {
	case !has:
		v.add(path+".value", "required")
	case op == OpIn:
		list, ok := val.([]any)
		if !ok || len(list) < 1 || len(list) > MaxList {
			v.add(path+".value", "a list of 1 to %d values", MaxList)
			break
		}
		for i, e := range list {
			v.scalar(fmt.Sprintf("%s.value[%d]", path, i), e, fs)
		}
		c.Value = list
	default:
		v.scalar(path+".value", val, fs)
		c.Value = val
	}

	if u, has := m["unit"]; has {
		s, ok := u.(string)
		if !ok || utf8.RuneCountInString(s) > 20 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			v.add(path+".unit", "short text, at most 20 characters")
		}
		c.Unit = s
	}
	return c
}

func (v *validator) action(path string, x any) Action {
	var a Action
	m, ok := v.object(path, x, "plan", "input", "notify", "wait")
	if !ok {
		return a
	}
	kinds := 0
	for _, k := range []string{"plan", "notify", "wait"} {
		if _, has := m[k]; has {
			kinds++
		}
	}
	if kinds != 1 {
		v.add(path, "exactly one of plan, notify or wait")
		return a
	}
	if _, has := m["input"]; has && m["plan"] == nil {
		v.add(path+".input", "only a plan action has an input")
	}

	switch {
	case m["notify"] != nil:
		s, ok := m["notify"].(string)
		if !ok || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxNotifyRunes {
			v.add(path+".notify", "text of 1 to %d characters", MaxNotifyRunes)
			return a
		}
		for _, ref := range refInRe.FindAllStringSubmatch(s, -1) {
			v.ref(path+".notify", ref[1])
		}
		a.Notify = s
	case m["wait"] != nil:
		n, ok := asInt(m["wait"])
		if !ok || n < 1 || n > MaxWaitTotal {
			v.add(path+".wait", "seconds, 1 to %d", MaxWaitTotal)
			return a
		}
		a.Wait = int(n)
	default:
		a = v.planAction(path, m)
	}
	return a
}

// ref checks a reference to a trigger parameter.
func (v *validator) ref(path, name string) *capability.Schema {
	if v.params == nil {
		v.add(path, "$trigger.%s needs an event trigger", name)
		return nil
	}
	p := v.params[name]
	if p == nil {
		v.add(path, "$trigger.%s: the event has no parameter %q (it has: %s)", name, name, v.paramNames())
	}
	return p
}

func (v *validator) planAction(path string, m map[string]any) Action {
	var a Action
	id, _ := m["plan"].(string)
	e, found := v.cat.Get(id)
	switch {
	case id == "" || !found:
		v.add(path+".plan", "unknown plan capability %q", id)
		return a
	case e.Kind != capability.Plan:
		v.add(path+".plan", "%s is a %s capability, not a plan", id, e.Kind)
		return a
	}
	v.allowed(path+".plan", e)
	a.Plan = id

	in := e.Input
	if in == nil {
		in = &capability.Schema{Type: capability.Object}
	}
	args := map[string]any{}
	if i, has := m["input"]; has {
		o, ok := i.(map[string]any)
		if !ok {
			v.add(path+".input", "expected an object")
			return a
		}
		args = o
	}
	for _, k := range sortedKeys(args) {
		kp := path + ".input." + k
		slot := in.Properties[k]
		if slot == nil {
			v.add(kp, "%s has no input %q", id, k)
			continue
		}
		if s, ok := args[k].(string); ok && strings.HasPrefix(s, "$trigger.") {
			v.slotRef(kp, s, slot)
			continue
		}
		if err := slot.Validate(args[k]); err != nil {
			v.add(kp, "%v", err)
		}
	}
	for _, r := range in.Required {
		if _, has := args[r]; !has {
			v.add(path+".input."+r, "required by %s", id)
		}
	}
	if len(args) > 0 {
		a.Input = args
	}
	return a
}

// slotRef checks that a reference fills a slot it fits: same kind of value,
// and a parameter that cannot be longer than the slot allows. A reference
// can fill a slot, never choose among a fixed set (enum).
func (v *validator) slotRef(path, s string, slot *capability.Schema) {
	m := refRe.FindStringSubmatch(s)
	if m == nil {
		v.add(path, "a reference looks like $trigger.name")
		return
	}
	p := v.ref(path, m[1])
	if p == nil {
		return
	}
	switch {
	case slot.Type == capability.String && p.Type == capability.String:
		if len(slot.Enum) > 0 {
			v.add(path, "an input with a fixed set of values cannot be filled from the trigger")
		}
		if slot.MaxLength > 0 && (p.MaxLength == 0 || p.MaxLength > slot.MaxLength) {
			v.add(path, "$trigger.%s may be longer than this input allows (%d)", m[1], slot.MaxLength)
		}
	case slot.Type == capability.Integer && p.Type == capability.Integer:
	case slot.Type == capability.Number && (p.Type == capability.Integer || p.Type == capability.Number):
	case slot.Type == capability.Boolean && p.Type == capability.Boolean:
	default:
		v.add(path, "$trigger.%s is %s but this input is %s", m[1], p.Type, slot.Type)
	}
}
