package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// The run stage's policy (RULES_PLAN.md, "Built R4"). Every number is a
// deliberately low default; they are part of the confirmed envelope, so
// changing one in a later release invalidates every confirmation (fail
// closed) and the person confirms again.
const (
	// RunMaxPerDay and RunMaxChanges cap what a rule may declare in its own
	// limits before it can be confirmed for the run stage.
	RunMaxPerDay  = 24
	RunMaxChanges = 10
	// RunPerHour: automatic runs of one rule per hour.
	RunPerHour = 4
	// RunMinInterval: the shortest gap between two automatic runs of a rule.
	// An event arriving sooner becomes a proposal. It is the damper for
	// loops that close outside DreamHub (rule -> device -> event -> rule).
	RunMinInterval = 5 * time.Minute
	// ExtPerHour and ExtPerDay cap the actions applied automatically for one
	// extension, over all rules together (a rolling hour / 24 hours).
	ExtPerHour = 6
	ExtPerDay  = 24
	// RunSettle is how long after an automatic run the events it may have
	// caused are treated as its effect (loop guard).
	RunSettle = 30 * time.Second

	envelopeVersion = 1
)

// Errors of the confirmation.
var (
	// ErrEnvelopeChanged: the envelope the person confirmed is not the one the
	// rule has now (the rule, a capability or an extension changed).
	ErrEnvelopeChanged = errors.New("rules: the rule's envelope changed since it was shown")
)

// runnable lists the core plans a rule may ever run on its own, with the
// change types each may produce. Everything not here stays at propose, even
// when its author flagged it SafeToAutomate: the flag is the author's, the
// list is DreamHub's (an assistant may have written the author's part).
var runnable = map[string][]string{
	"timer.create": {"timer.create"},
}

// extensionTypes are the change types of an extension action's plan.
var extensionTypes = []string{"extension.http", "extension.wol", "extension.wait", "extension.notify"}

// ExtensionOf returns the declarative extension a capability id belongs to
// ("ext.<id>.<action>" -> "ext.<id>"), "" for any other capability.
func ExtensionOf(capID string) string {
	if !strings.HasPrefix(capID, "ext.") {
		return ""
	}
	i := strings.LastIndex(capID, ".")
	if i <= len("ext.") {
		return ""
	}
	return capID[:i]
}

// EnvCap is one capability inside an envelope, as the person confirmed it.
type EnvCap struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Extension is the extension a capability belongs to, "" for the core.
	Extension string `json:"extension,omitempty"`
	// Types are the change types a plan of it may contain; anything else
	// leaves the envelope.
	Types []string `json:"types"`
	// Perm is the permission the capability needs.
	Perm string `json:"perm"`
	// Inputs hashes the capability's input schema; Fingerprint is its
	// definition beyond that (an extension action's steps and hosts).
	Inputs      string `json:"inputs"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Ceilings are the policy numbers that bind every run of the rule.
type Ceilings struct {
	PerDay      int  `json:"perDay"`
	MaxChanges  int  `json:"maxChanges"`
	MaxItems    int  `json:"maxItems"`
	PerHour     int  `json:"perHour"`
	MinSeconds  int  `json:"minIntervalSeconds"`
	ExtPerHour  int  `json:"extensionPerHour"`
	ExtPerDay   int  `json:"extensionPerDay"`
	SettleSecs  int  `json:"settleSeconds"`
	PausesFirst bool `json:"pausesOnFirstFailure"`
}

// Envelope is everything a person confirms for the run stage: the rule as it
// will run (trigger, conditions, actions, limits), the capabilities it may
// use with what they may change, the caps and the owner. Its hash is stored
// at confirmation; a run checks it again and only then acts.
type Envelope struct {
	Version  int      `json:"version"`
	Owner    int64    `json:"owner"`
	Rule     Rule     `json:"rule"`
	Caps     []EnvCap `json:"capabilities"`
	Ceilings Ceilings `json:"ceilings"`
}

// BuildEnvelope assembles the envelope of a rule for its owner at the run
// stage from the catalog as it is now. A rule that can never run on its own
// returns issues (and the envelope built so far).
func BuildEnvelope(r Rule, owner int64, cat Catalog) (Envelope, []Issue) {
	r.Stage = Run
	if r.Conditions == nil {
		r.Conditions = []Condition{}
	}
	if r.Limits.MaxItems == 0 {
		r.Limits.MaxItems = r.Limits.MaxChanges
	}
	env := Envelope{Version: envelopeVersion, Owner: owner, Rule: r, Ceilings: Ceilings{
		PerDay: r.Limits.PerDay, MaxChanges: r.Limits.MaxChanges, MaxItems: r.Limits.MaxItems,
		PerHour: RunPerHour, MinSeconds: int(RunMinInterval / time.Second),
		ExtPerHour: ExtPerHour, ExtPerDay: ExtPerDay, SettleSecs: int(RunSettle / time.Second), PausesFirst: true,
	}}
	var issues []Issue
	add := func(path, msg string) { issues = append(issues, Issue{Path: path, Message: msg}) }

	if r.Limits.PerDay > RunMaxPerDay {
		add("$.limits.perDay", fmt.Sprintf("a rule that runs on its own may run at most %d times a day", RunMaxPerDay))
	}
	if r.Limits.MaxChanges > RunMaxChanges {
		add("$.limits.maxChanges", fmt.Sprintf("a rule that runs on its own may change at most %d things per run", RunMaxChanges))
	}
	if r.Limits.MaxItems > r.Limits.MaxChanges {
		add("$.limits.maxItems", "maxItems cannot exceed maxChanges")
	}
	seen := map[string]bool{}
	for i, a := range r.Actions {
		if a.Plan == "" {
			continue
		}
		path := fmt.Sprintf("$.actions[%d]", i)
		e, ok := cat.Get(a.Plan)
		if !ok || e.Kind != capability.Plan {
			add(path, a.Plan+" is not a plan capability")
			continue
		}
		types, ext, why := runTypes(e)
		if why != "" {
			add(path, why)
			continue
		}
		if ext != "" && len(a.Input) > 0 {
			add(path, "an extension action that runs on its own takes no input")
		}
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		env.Caps = append(env.Caps, EnvCap{
			ID: e.ID, Title: e.Title, Extension: ext, Types: types, Perm: string(e.Perm),
			Inputs: schemaHash(e.Input), Fingerprint: e.Fingerprint,
		})
	}
	if len(seen) == 0 && len(issues) == 0 {
		add("$.actions", "a rule that runs on its own needs at least one plan action; use notify to only be told")
	}
	sort.Slice(env.Caps, func(i, j int) bool { return env.Caps[i].ID < env.Caps[j].ID })
	return env, issues
}

// runTypes decides whether a plan capability may ever run on its own and
// which change types it may produce. Two independent gates: the author's
// SafeToAutomate flag AND DreamHub's own list (the core) or the extension
// rules (an action that needs the system permission is never automatic).
func runTypes(e capability.Entry) (types []string, ext string, why string) {
	if !e.SafeToAutomate {
		return nil, "", e.ID + " is not marked safe to run on its own"
	}
	if t, ok := runnable[e.ID]; ok {
		return t, "", ""
	}
	if x := ExtensionOf(e.ID); x != "" && e.Hub == "extensions" {
		if e.Perm == perm.System {
			return nil, "", e.ID + " needs the system permission and can never run on its own"
		}
		return extensionTypes, x, ""
	}
	return nil, "", e.ID + " can never run on its own; it stays a proposal"
}

func schemaHash(s *capability.Schema) string {
	if s == nil {
		return ""
	}
	b, _ := json.Marshal(s.JSON())
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// Hash is the digest stored at confirmation. encoding/json writes map keys
// in sorted order and struct fields in declaration order, so the same
// envelope always has the same bytes.
func (e Envelope) Hash() string {
	b, _ := json.Marshal(e)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Allows reports whether a change of the given type from the capability is
// inside the envelope.
func (e Envelope) Allows(capID, changeType string) bool {
	for _, c := range e.Caps {
		if c.ID != capID {
			continue
		}
		for _, t := range c.Types {
			if t == changeType {
				return true
			}
		}
	}
	return false
}

// EnvelopeOK reports whether a stored rule's confirmed hash still matches the
// envelope built from the rule and the catalog as they are now. An empty
// stored hash never matches.
func EnvelopeOK(st Stored, cat Catalog) bool {
	if st.Envelope == "" || st.Rule.Stage != Run {
		return false
	}
	env, issues := BuildEnvelope(st.Rule, st.UserID, cat)
	return len(issues) == 0 && env.Hash() == st.Envelope
}
