package rules

// The evaluator (R2): trigger matching, condition operators, `$trigger.x`
// references and the building of action inputs. It is pure where it can be —
// the functions here take values and return values — and reaches the box only
// through the capability registry (see dryrun.go), as the rule's owner.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Caps on text built from trigger values (RULES_PLAN.md, "Security"): a
// value is data from outside, so it is shortened and stripped of control
// characters before it lands in a message.
const (
	MaxRefRunes      = 100 // one substituted value
	MaxNotifyBuilt   = 500 // the finished message
	notifyEllipsis   = "…"
	numberEpsilonMin = 1e-9
)

// norm turns any scalar a rule, an event or a read can hold into one of
// string, bool or float64, so values from JSON, json.Number and Go numbers
// compare alike. Anything else is returned as nil (not comparable).
func norm(x any) any {
	switch v := x.(type) {
	case string, bool:
		return v
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	case uint:
		return float64(v)
	case uint32:
		return float64(v)
	case uint64:
		return float64(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
		return nil
	}
	return nil
}

func numEq(a, b float64) bool {
	return math.Abs(a-b) <= numberEpsilonMin*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// equal compares two normalised scalars; different kinds are never equal.
func equal(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && numEq(x, y)
	}
	return false
}

// Compare applies op to a value read from the box (got) and the rule's
// constant (want; a list for OpIn). It never panics and never coerces: a
// number is not equal to the text "5", and gt/lt/ge/le work on numbers only.
// A value that cannot be compared is an error, not "false", so a dry run can
// say why.
func Compare(op Op, got, want any) (bool, error) {
	g := norm(got)
	if g == nil {
		return false, fmt.Errorf("the value %v cannot be compared", got)
	}
	switch op {
	case OpIn:
		list, ok := want.([]any)
		if !ok {
			return false, errors.New("in needs a list")
		}
		for _, w := range list {
			if equal(g, norm(w)) {
				return true, nil
			}
		}
		return false, nil
	case OpEq:
		w := norm(want)
		if w == nil {
			return false, fmt.Errorf("the constant %v cannot be compared", want)
		}
		return equal(g, w), nil
	case OpNe:
		w := norm(want)
		if w == nil {
			return false, fmt.Errorf("the constant %v cannot be compared", want)
		}
		return !equal(g, w), nil
	case OpGt, OpLt, OpGe, OpLe:
		gf, ok1 := g.(float64)
		wf, ok2 := norm(want).(float64)
		if !ok1 || !ok2 {
			return false, fmt.Errorf("%s works on numbers", op)
		}
		switch op {
		case OpGt:
			return gf > wf && !numEq(gf, wf), nil
		case OpLt:
			return gf < wf && !numEq(gf, wf), nil
		case OpGe:
			return gf > wf || numEq(gf, wf), nil
		default:
			return gf < wf || numEq(gf, wf), nil
		}
	}
	return false, fmt.Errorf("unknown operator %q", op)
}

// MatchTrigger reports whether an event's parameters satisfy the trigger's
// where filters: all of them must. A parameter the event did not carry never
// matches (an absent channel is not "equal to" anything), except that a
// filter cannot be satisfied by absence — fail closed. A trigger without
// filters matches every occurrence.
func MatchTrigger(t Trigger, params map[string]any) bool {
	for name, m := range t.Where {
		v, ok := params[name]
		if !ok || v == nil {
			return false
		}
		switch {
		case m.In != nil:
			hit, err := Compare(OpIn, v, m.In)
			if err != nil || !hit {
				return false
			}
		case m.Contains != "":
			s, ok := v.(string)
			if !ok || !strings.Contains(strings.ToLower(s), strings.ToLower(m.Contains)) {
				return false
			}
		default:
			hit, err := Compare(OpEq, v, m.Eq)
			if err != nil || !hit {
				return false
			}
		}
	}
	return true
}

// ErrMissingParam: an action input names a trigger parameter the event did
// not carry this time.
var ErrMissingParam = errors.New("rules: the event did not carry a parameter the action needs")

// Step is one action with its references resolved.
type Step struct {
	Index int
	// Kind is "plan", "notify" or "wait".
	Kind  string
	Plan  string         // capability id
	Input map[string]any // plan input, references replaced
	Text  string         // notify text, references replaced, escaped, capped
	Wait  time.Duration
}

// Prepare resolves the rule's actions against one event's parameters. In a
// plan input a value "$trigger.x" is replaced by the parameter itself, with
// its type (the schema of the action checks it when the plan is built); in a
// notify text each `$trigger.x` is replaced by the parameter as text, with
// control characters removed and long values cut. A trigger value only ever
// fills a slot: nothing it contains is looked at again for references, and
// it can never choose the capability. A plan input that needs a parameter
// the event lacks is ErrMissingParam; in a notify text it becomes empty.
func Prepare(r Rule, params map[string]any) ([]Step, error) {
	steps := make([]Step, 0, len(r.Actions))
	for i, a := range r.Actions {
		switch {
		case a.Plan != "":
			in := make(map[string]any, len(a.Input))
			for k, v := range a.Input {
				if s, ok := v.(string); ok && strings.HasPrefix(s, "$trigger.") {
					m := refRe.FindStringSubmatch(s)
					if m == nil {
						return nil, fmt.Errorf("actions[%d].input.%s: a reference looks like $trigger.name", i, k)
					}
					p, ok := params[m[1]]
					if !ok || p == nil {
						return nil, fmt.Errorf("actions[%d].input.%s: %w (%s)", i, k, ErrMissingParam, m[1])
					}
					in[k] = p
					continue
				}
				in[k] = v
			}
			steps = append(steps, Step{Index: i, Kind: "plan", Plan: a.Plan, Input: in})
		case a.Notify != "":
			steps = append(steps, Step{Index: i, Kind: "notify", Text: expand(a.Notify, params)})
		case a.Wait > 0:
			steps = append(steps, Step{Index: i, Kind: "wait", Wait: time.Duration(a.Wait) * time.Second})
		default:
			return nil, fmt.Errorf("actions[%d]: empty action", i)
		}
	}
	return steps, nil
}

// expand replaces each $trigger.x in text in one pass; the replacements are
// not scanned again.
func expand(text string, params map[string]any) string {
	out := refInRe.ReplaceAllStringFunc(text, func(ref string) string {
		return Show(params[strings.TrimPrefix(ref, "$trigger.")])
	})
	return Clean(out, MaxNotifyBuilt)
}

// Show renders a parameter for a message: text cleaned and cut, numbers
// without exponent, absent as empty.
func Show(x any) string {
	switch v := norm(x).(type) {
	case string:
		return Clean(v, MaxRefRunes)
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// Clean replaces control characters (newlines included) by spaces, trims, and
// cuts the text to max runes with an ellipsis.
func Clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	rs := []rune(s)
	return strings.TrimSpace(string(rs[:max-1])) + notifyEllipsis
}

// NextTimes returns the next n instants (UTC) at which a daily "HH:MM"
// trigger fires in loc, after now. A wall-clock time that does not exist on a
// day because the clocks jump forward fires at the first instant after the
// gap (Go's time.Date rule); one that happens twice fires once, at the first.
func NextTimes(hhmm string, now time.Time, loc *time.Location, n int) []time.Time {
	if loc == nil {
		loc = time.UTC
	}
	h, errH := strconv.Atoi(hhmm[:min(2, len(hhmm))])
	m, errM := 0, error(nil)
	if len(hhmm) == 5 {
		m, errM = strconv.Atoi(hhmm[3:])
	}
	if errH != nil || errM != nil || len(hhmm) != 5 {
		return nil
	}
	local := now.In(loc)
	out := make([]time.Time, 0, n)
	// Walk calendar days, not 24-hour steps, so a day of 23 or 25 hours
	// still fires at the same wall-clock time.
	for d := -1; len(out) < n && d < n+3; d++ {
		c := time.Date(local.Year(), local.Month(), local.Day()+d, h, m, 0, 0, loc)
		// A wall-clock time that happens twice fires at the first.
		if e := c.Add(-time.Hour); e.In(loc).Hour() == h && e.In(loc).Minute() == m {
			c = e
		}
		if c.After(now) {
			out = append(out, c.UTC())
		}
	}
	return out
}
