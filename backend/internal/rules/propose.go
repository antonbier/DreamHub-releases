package rules

import (
	"encoding/json"
	"fmt"

	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// Uses lists the capabilities a rule names: the read capabilities of its
// conditions and the plan capabilities of its actions. The trigger's event is
// not listed: an event is a trigger, not something a token can be granted.
func (r Rule) Uses() []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, c := range r.Conditions {
		add(c.Read)
	}
	for _, a := range r.Actions {
		add(a.Plan)
	}
	return out
}

// PrepareProposal checks a rule an assistant wants to propose and returns its
// canonical JSON. On top of Parse (the owner's permissions and the catalog)
// it refuses the run stage — a proposed rule never starts there — and any
// capability the assistant's token is not allowed to use (allowed nil: no
// token list), so a rule cannot read for the assistant what the token could
// not read itself. Nothing is stored; the person's confirmation creates the
// rule, and validates it again.
func PrepareProposal(cat Catalog, raw []byte, perms perm.Set, allowed func(id string) bool) (Rule, []byte, error) {
	if !perms.Has(perm.AutomationManage) {
		return Rule{}, nil, ErrForbidden
	}
	r, err := Parse(raw, cat, perms)
	if err != nil {
		return Rule{}, nil, err
	}
	if r.Stage == Run {
		return Rule{}, nil, &ValidationError{[]Issue{{"$.stage", "a proposed rule starts at notify or propose; a person can raise it later"}}}
	}
	if allowed != nil {
		var issues []Issue
		for _, id := range r.Uses() {
			if !allowed(id) {
				issues = append(issues, Issue{"$", fmt.Sprintf("the token may not use %q, so the rule may not either", id)})
			}
		}
		if len(issues) > 0 {
			return Rule{}, nil, &ValidationError{issues}
		}
	}
	if r.Conditions == nil {
		r.Conditions = []Condition{}
	}
	b, err := json.Marshal(r)
	return r, b, err
}
