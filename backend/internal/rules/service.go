package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Errors a caller can tell apart.
var (
	// ErrForbidden: the profile lacks automation.manage, or the rule is
	// another profile's.
	ErrForbidden = errors.New("rules: not allowed")
	// ErrStageRun: a rule cannot be created or edited at the run stage; that
	// takes the separate confirmation of R4.
	ErrStageRun = errors.New("rules: the run stage needs its own confirmation")
	// ErrLimit: the profile has the maximum number of rules.
	ErrLimit = errors.New("rules: too many rules")
	// ErrDuplicate: the profile already has a rule with this trigger,
	// conditions, actions, stage and limits (under any name).
	ErrDuplicate = errors.New("rules: the same rule exists")
)

// Limits of the store.
const (
	MaxRulesPerUser = 50
	RunsKept        = 50
	RunsMaxAge      = 30 * 24 * time.Hour
	// PauseAfterFailures: this many failed runs in a row pause a rule.
	PauseAfterFailures = 3
)

// Stored is a rule as saved, with its state.
type Stored struct {
	ID           int64
	UserID       int64
	Rule         Rule
	Enabled      bool
	PausedReason string
	Failures     int
	// Envelope is the hash of what the person confirmed for the run stage
	// (R4); empty until then and after every edit.
	Envelope  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Service stores rules. It validates on the way in; the engine (R2, R3) and
// the UI read through it.
type Service struct {
	Store   *store.Store
	Catalog Catalog
}

// Create validates raw for the owner and stores the rule. A new rule never
// starts at the run stage.
func (s *Service) Create(ctx context.Context, owner store.User, perms perm.Set, raw []byte) (Stored, error) {
	if !perms.Has(perm.AutomationManage) {
		return Stored{}, ErrForbidden
	}
	r, body, err := s.check(raw, perms)
	if err != nil {
		return Stored{}, err
	}
	if err := s.refuseTwin(ctx, owner.ID, 0, body); err != nil {
		return Stored{}, err
	}
	saved, err := s.Store.CreateRule(ctx, store.Rule{UserID: owner.ID, Name: r.Name, Schema: SchemaVersion, Body: body}, MaxRulesPerUser)
	if errors.Is(err, store.ErrRuleLimit) {
		return Stored{}, ErrLimit
	}
	if err != nil {
		return Stored{}, err
	}
	return stored(saved)
}

// refuseTwin: two rules that differ only in their name fire together and
// propose or notify twice, so a second one is refused (skip is the rule
// being edited).
func (s *Service) refuseTwin(ctx context.Context, userID, skip int64, body string) error {
	rows, err := s.Store.Rules(ctx, userID)
	if err != nil {
		return err
	}
	want := withoutName(body)
	for _, r := range rows {
		if r.ID != skip && withoutName(r.Body) == want {
			return ErrDuplicate
		}
	}
	return nil
}

// withoutName is a rule's canonical JSON with the name emptied.
func withoutName(body string) string {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &m) != nil {
		return body
	}
	delete(m, "name")
	b, err := json.Marshal(m) // sorted keys: equal rules give equal text
	if err != nil {
		return body
	}
	return string(b)
}

// check validates raw and returns the rule and its canonical JSON.
func (s *Service) check(raw []byte, perms perm.Set) (Rule, string, error) {
	r, err := Parse(raw, s.Catalog, perms)
	if err != nil {
		return Rule{}, "", err
	}
	if r.Stage == Run {
		return Rule{}, "", ErrStageRun
	}
	b, err := json.Marshal(r)
	if err != nil {
		return Rule{}, "", err
	}
	return r, string(b), nil
}

// Update replaces a rule the profile owns (an admin with perm.Profiles may
// not edit another's rule: a rule acts as its owner). The confirmation is
// cleared; the pause state stays.
func (s *Service) Update(ctx context.Context, who store.User, perms perm.Set, id int64, raw []byte) (Stored, error) {
	cur, err := s.own(ctx, who, perms, id)
	if err != nil {
		return Stored{}, err
	}
	r, body, err := s.check(raw, perms)
	if err != nil {
		return Stored{}, err
	}
	if err := s.refuseTwin(ctx, cur.UserID, cur.ID, body); err != nil {
		return Stored{}, err
	}
	if err := s.Store.UpdateRule(ctx, cur.ID, r.Name, SchemaVersion, body); err != nil {
		return Stored{}, err
	}
	return s.Get(ctx, who, perms, id)
}

// Get returns a rule the profile owns.
func (s *Service) Get(ctx context.Context, who store.User, perms perm.Set, id int64) (Stored, error) {
	cur, err := s.own(ctx, who, perms, id)
	if err != nil {
		return Stored{}, err
	}
	return stored(cur)
}

// List returns the profile's rules.
func (s *Service) List(ctx context.Context, who store.User, perms perm.Set) ([]Stored, error) {
	if !perms.Has(perm.AutomationManage) {
		return nil, ErrForbidden
	}
	rows, err := s.Store.Rules(ctx, who.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Stored, 0, len(rows))
	for _, r := range rows {
		st, err := stored(r)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// SetEnabled pauses or resumes a rule. Resuming resets the failure count.
func (s *Service) SetEnabled(ctx context.Context, who store.User, perms perm.Set, id int64, enabled bool) error {
	cur, err := s.own(ctx, who, perms, id)
	if err != nil {
		return err
	}
	reason := ""
	if !enabled {
		reason = "paused by a person"
	}
	return s.Store.SetRuleEnabled(ctx, cur.ID, enabled, reason)
}

// SetStage lowers or raises a rule between notify and propose. Raising to
// run is not here: it needs the confirmation of R4. Changing the stage keeps
// the rule otherwise as it was, and clears the confirmation like any edit.
func (s *Service) SetStage(ctx context.Context, who store.User, perms perm.Set, id int64, stage Stage) (Stored, error) {
	if stage == Run {
		return Stored{}, ErrStageRun
	}
	cur, err := s.own(ctx, who, perms, id)
	if err != nil {
		return Stored{}, err
	}
	st, err := stored(cur)
	if err != nil {
		return Stored{}, err
	}
	st.Rule.Stage = stage
	raw, err := json.Marshal(st.Rule)
	if err != nil {
		return Stored{}, err
	}
	return s.Update(ctx, who, perms, id, raw)
}

// Delete removes a rule and its run history.
func (s *Service) Delete(ctx context.Context, who store.User, perms perm.Set, id int64) error {
	cur, err := s.own(ctx, who, perms, id)
	if err != nil {
		return err
	}
	return s.Store.DeleteRule(ctx, cur.ID)
}

// own loads a rule and checks it belongs to the profile, which also needs
// automation.manage. A missing rule and another profile's rule look the same.
func (s *Service) own(ctx context.Context, who store.User, perms perm.Set, id int64) (store.Rule, error) {
	if !perms.Has(perm.AutomationManage) {
		return store.Rule{}, ErrForbidden
	}
	r, err := s.Store.Rule(ctx, id)
	if err != nil {
		return store.Rule{}, err
	}
	if r.UserID != who.ID {
		return store.Rule{}, store.ErrNotFound
	}
	return r, nil
}

// stored decodes a saved rule. It does not validate again: the catalog may
// have changed since; the engine checks a rule against the catalog when it
// runs (R2).
func stored(r store.Rule) (Stored, error) {
	if r.Schema != SchemaVersion {
		return Stored{}, fmt.Errorf("rules: rule %d has format %d, this build reads %d", r.ID, r.Schema, SchemaVersion)
	}
	var rule Rule
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.UseNumber()
	if err := dec.Decode(&rule); err != nil {
		return Stored{}, fmt.Errorf("rules: rule %d: %w", r.ID, err)
	}
	return Stored{ID: r.ID, UserID: r.UserID, Rule: rule, Enabled: r.Enabled, PausedReason: r.PausedReason,
		Failures: r.Failures, Envelope: r.Envelope, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

// EnvelopeView is what a person is asked to confirm for the run stage: the
// envelope, its hash (the client sends it back so the confirmation is for
// exactly this), and why the rule cannot run on its own, if it cannot.
type EnvelopeView struct {
	Envelope Envelope `json:"envelope"`
	Hash     string   `json:"hash"`
	Issues   []Issue  `json:"issues,omitempty"`
	// Confirmed: the stored rule is at the run stage with exactly this hash.
	Confirmed bool `json:"confirmed"`
}

// runCandidate returns the rule as it would be stored at the run stage after
// validating it again (the catalog may have changed since it was saved).
func (s *Service) runCandidate(cur Stored, perms perm.Set) (Rule, Envelope, []Issue, error) {
	r := cur.Rule
	r.Stage = Run
	if r.Conditions == nil {
		r.Conditions = []Condition{}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return Rule{}, Envelope{}, nil, err
	}
	if _, err := Parse(raw, s.Catalog, perms); err != nil {
		return Rule{}, Envelope{}, nil, err
	}
	env, issues := BuildEnvelope(r, cur.UserID, s.Catalog)
	return r, env, issues, nil
}

// Envelope shows the envelope a rule would run under, for the confirmation
// view. It changes nothing.
func (s *Service) Envelope(ctx context.Context, who store.User, perms perm.Set, id int64) (EnvelopeView, error) {
	row, err := s.own(ctx, who, perms, id)
	if err != nil {
		return EnvelopeView{}, err
	}
	cur, err := stored(row)
	if err != nil {
		return EnvelopeView{}, err
	}
	_, env, issues, err := s.runCandidate(cur, perms)
	if err != nil {
		return EnvelopeView{}, err
	}
	v := EnvelopeView{Envelope: env, Hash: env.Hash(), Issues: issues}
	v.Confirmed = len(issues) == 0 && cur.Rule.Stage == Run && cur.Envelope == v.Hash
	return v, nil
}

// ConfirmRun raises a rule to the run stage. It is the only place that does:
// the caller must be the rule's owner (a person; the HTTP layer refuses
// tokens and asks for the PIN), the rule is validated again, the envelope is
// built from the catalog as it is now, and hash — the digest the person was
// shown — must equal it. The rule's body and the hash are stored together,
// and only while the rule is still the one that was shown.
func (s *Service) ConfirmRun(ctx context.Context, who store.User, perms perm.Set, id int64, hash string) (Stored, error) {
	row, err := s.own(ctx, who, perms, id)
	if err != nil {
		return Stored{}, err
	}
	cur, err := stored(row)
	if err != nil {
		return Stored{}, err
	}
	r, env, issues, err := s.runCandidate(cur, perms)
	if err != nil {
		return Stored{}, err
	}
	if len(issues) > 0 {
		return Stored{}, &ValidationError{Issues: issues}
	}
	if hash == "" || hash != env.Hash() {
		return Stored{}, ErrEnvelopeChanged
	}
	body, err := json.Marshal(r)
	if err != nil {
		return Stored{}, err
	}
	if err := s.Store.ConfirmRuleRun(ctx, cur.ID, row.Body, string(body), hash); err != nil {
		if errors.Is(err, store.ErrRuleChanged) {
			return Stored{}, ErrEnvelopeChanged
		}
		return Stored{}, err
	}
	return s.Get(ctx, who, perms, id)
}
