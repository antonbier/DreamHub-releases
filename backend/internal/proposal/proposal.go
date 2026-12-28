// Package proposal implements proposals (docs/assistant/CAPABILITIES_PLAN.md):
// what an assistant may do instead of applying a plan. A proposal is a saved
// intent — a plan capability and its input — not a saved plan. A person opens
// it in DiscoveryHub, which computes the plan afresh from the stored call, and
// then applies or discards it. Nothing in this package applies anything.
package proposal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Limits.
const (
	// TTL is how long a proposal waits for a person.
	TTL = 7 * 24 * time.Hour
	// MaxOpen is the number of open proposals one token may have.
	MaxOpen = 20
	// MaxReason bounds the reason an assistant gives, in characters.
	MaxReason = 500
	// NotifyKey is the inbox notification a new proposal raises.
	NotifyKey = "proposal.new"
)

// Errors.
var (
	ErrNotFound   = store.ErrNotFound
	ErrTooMany    = store.ErrProposalLimit
	ErrForbidden  = errors.New("proposal: this profile may not do what it proposes")
	ErrBadReason  = errors.New("proposal: the reason is too long")
	ErrNotAPlan   = errors.New("proposal: only plan capabilities can be proposed")
	ErrBoxDenied  = errors.New("proposal: this profile may not use that box")
	errNoMaker    = errors.New("proposal: no token")
	pinCapability = "recordings."
)

// RuleCapability is the capability name of a rule proposal: the input is the
// rule document, not a plan call. A person confirms it in the tab, which
// creates the rule (docs/assistant/RULES_PLAN.md, "Built R6").
const RuleCapability = "rule"

// Service creates, lists and settles proposals.
type Service struct {
	Store *store.Store
	Caps  *capability.Registry
	// CheckPin checks the reviewing profile's PIN (nil: not asked). A
	// proposal that touches recordings asks for it when it is opened.
	CheckPin func(u store.User, pin string) error
	// Publish raises the inbox notification of a new proposal (nil: none).
	Publish func(ctx context.Context, key string, params any)
	// CheckRule validates a proposed rule for the owner's permissions and the
	// token's allow-list and returns its canonical JSON (nil: rule proposals
	// are not available). It is a function so this package does not import
	// the rules package.
	CheckRule func(raw []byte, owner store.User, allowed func(id string) bool) (json.RawMessage, error)
	Logger    *slog.Logger
	Now       func() time.Time
}

// Maker is who proposes: a token (of kind mcp or agent) and its owner.
type Maker struct {
	TokenID int64
	Name    string
	Owner   store.User
	Allowed func(id string) bool // the token's allow-list
	Notify  bool                 // the token's notification switch
}

// Proposal is a proposal as shown to a client.
type Proposal struct {
	ID         int64           `json:"id"`
	Origin     string          `json:"origin"`
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	Reason     string          `json:"reason"`
	CreatedAt  time.Time       `json:"createdAt"`
	ExpiresAt  time.Time       `json:"expiresAt"`
}

func view(p store.Proposal) Proposal {
	in := json.RawMessage(p.Input)
	if !json.Valid(in) {
		in = json.RawMessage(`{}`)
	}
	return Proposal{ID: p.ID, Origin: p.Origin, Capability: p.Capability, Input: in, Reason: p.Reason, CreatedAt: p.CreatedAt, ExpiresAt: p.ExpiresAt}
}

func (s *Service) change(ctx context.Context, userID int64, action, summary string, detail any) {
	b, _ := json.Marshal(detail)
	if err := s.Store.AppendChange(ctx, store.ChangeEntry{UserID: userID, Action: action, Summary: summary, Detail: b}); err != nil && s.Logger != nil {
		s.Logger.Error("writing the change log failed", "action", action, "error", err)
	}
}

// Create saves a proposal from a token. The input is checked and previewed
// right away (so the assistant can tell the person what to expect, and a
// nonsensical call is refused now), but only the call is stored.
func (s *Service) Create(ctx context.Context, m Maker, capID string, input json.RawMessage, reason string) (Proposal, plan.Plan, error) {
	if m.TokenID == 0 {
		return Proposal{}, plan.Plan{}, errNoMaker
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > MaxReason {
		return Proposal{}, plan.Plan{}, ErrBadReason
	}
	e, ok := s.Caps.Get(capID)
	if !ok {
		return Proposal{}, plan.Plan{}, &capability.Error{Code: capability.CodeUnknown, Message: fmt.Sprintf("no capability %q", capID)}
	}
	if e.Kind != capability.Plan {
		return Proposal{}, plan.Plan{}, ErrNotAPlan
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	caller := capability.Caller{
		Key: fmt.Sprintf("token:%d", m.TokenID), TokenID: m.TokenID, TokenName: m.Name, User: m.Owner, Perms: perm.For(m.Owner),
		Allowed: m.Allowed, Sensitive: true, // the allow-list is the opt-in
	}
	preview, err := s.Caps.Plan(ctx, caller, capID, input)
	if err != nil {
		return Proposal{}, plan.Plan{}, err
	}
	p, err := s.Store.CreateProposal(ctx, store.Proposal{
		TokenID: m.TokenID, UserID: m.Owner.ID, BoxID: box.ID(ctx), Origin: m.Name,
		Capability: capID, Input: string(input), Reason: reason,
	}, TTL, MaxOpen)
	if err != nil {
		return Proposal{}, plan.Plan{}, err
	}
	s.change(ctx, m.Owner.ID, "proposal.create", fmt.Sprintf("Proposal #%d from %q: %s", p.ID, m.Name, e.Title),
		map[string]any{"proposal": p.ID, "origin": m.Name, "capability": capID})
	if m.Notify && s.Publish != nil {
		s.Publish(ctx, NotifyKey, map[string]any{"id": p.ID, "origin": m.Name, "capability": capID})
	}
	return view(p), preview, nil
}

// CreateRule saves a rule an assistant proposes. The rule is validated now
// (CheckRule), and again when a person confirms it; only the canonical
// document is stored, as plain data. Nothing runs and no rule exists until
// the confirmation.
func (s *Service) CreateRule(ctx context.Context, m Maker, raw []byte, reason string) (Proposal, json.RawMessage, error) {
	if m.TokenID == 0 {
		return Proposal{}, nil, errNoMaker
	}
	if s.CheckRule == nil {
		return Proposal{}, nil, ErrNotAPlan
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > MaxReason {
		return Proposal{}, nil, ErrBadReason
	}
	canon, err := s.CheckRule(raw, m.Owner, m.Allowed)
	if err != nil {
		return Proposal{}, nil, err
	}
	p, err := s.Store.CreateProposal(ctx, store.Proposal{
		TokenID: m.TokenID, UserID: m.Owner.ID, BoxID: box.ID(ctx), Origin: m.Name,
		Capability: RuleCapability, Input: string(canon), Reason: reason,
	}, TTL, MaxOpen)
	if err != nil {
		return Proposal{}, nil, err
	}
	s.change(ctx, m.Owner.ID, "proposal.create", fmt.Sprintf("Proposal #%d from %q: an automation", p.ID, m.Name),
		map[string]any{"proposal": p.ID, "origin": m.Name, "capability": RuleCapability})
	if m.Notify && s.Publish != nil {
		s.Publish(ctx, NotifyKey, map[string]any{"id": p.ID, "origin": m.Name, "capability": RuleCapability})
	}
	return view(p), canon, nil
}

// RuleProposal returns the open rule proposal id for the person u, who must
// be the profile it was made for and may manage automations.
func (s *Service) RuleProposal(ctx context.Context, u store.User, id int64) (Proposal, error) {
	p, err := s.Store.Proposal(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if p.Capability != RuleCapability {
		return Proposal{}, ErrNotAPlan
	}
	if !s.mayHandle(u, p) {
		return Proposal{}, ErrForbidden
	}
	return view(p), nil
}

// RuleConfirmed settles a rule proposal after the person's confirmation
// created the rule: the proposal is deleted and the change log says where
// the rule came from.
func (s *Service) RuleConfirmed(ctx context.Context, u store.User, p Proposal, ruleID int64) {
	if err := s.Store.DeleteProposal(ctx, p.ID); err != nil {
		return
	}
	s.change(ctx, u.ID, "proposal.apply", fmt.Sprintf("Confirmed proposal #%d from %q: automation #%d", p.ID, p.Origin, ruleID),
		map[string]any{"proposal": p.ID, "origin": p.Origin, "capability": RuleCapability, "source": fmt.Sprintf("proposal:%d", p.ID), "rule": ruleID})
}

// FromRule saves a proposal a rule made for its owner (the propose stage,
// docs/assistant/RULES_PLAN.md). The rule's run already checked the call by
// building its plan, so nothing is planned here; the person reviewing opens
// it and gets a fresh plan under their own name like any other proposal.
// The origin is "rule:<id>". Rule proposals are not limited per token (they
// have none); the rule's own per-day limit bounds them.
func (s *Service) FromRule(ctx context.Context, owner store.User, ruleID int64, capID string, input json.RawMessage, reason string) (Proposal, error) {
	e, ok := s.Caps.Get(capID)
	if !ok {
		return Proposal{}, &capability.Error{Code: capability.CodeUnknown, Message: fmt.Sprintf("no capability %q", capID)}
	}
	if e.Kind != capability.Plan {
		return Proposal{}, ErrNotAPlan
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if utf8.RuneCountInString(reason) > MaxReason {
		reason = string([]rune(reason)[:MaxReason])
	}
	origin := fmt.Sprintf("rule:%d", ruleID)
	p, err := s.Store.CreateProposal(ctx, store.Proposal{
		UserID: owner.ID, BoxID: box.ID(ctx), Origin: origin, Capability: capID, Input: string(input), Reason: reason,
	}, TTL, MaxOpen)
	if err != nil {
		return Proposal{}, err
	}
	s.change(ctx, owner.ID, "proposal.create", fmt.Sprintf("Proposal #%d from %s: %s", p.ID, origin, e.Title),
		map[string]any{"proposal": p.ID, "origin": origin, "capability": capID})
	return view(p), nil
}

// mayHandle reports whether u may see and settle a proposal: they need the
// permission of the capability, which is also the permission needed to have
// planned it.
func (s *Service) mayHandle(u store.User, p store.Proposal) bool {
	if p.Capability == RuleCapability {
		// A rule acts as its owner: only the profile it was proposed for,
		// with the permission to manage automations, handles it.
		return u.ID == p.UserID && perm.For(u).Has(perm.AutomationManage)
	}
	e, ok := s.Caps.Get(p.Capability)
	return ok && perm.For(u).Has(e.Perm)
}

// List returns the open proposals u may handle, newest first. tokenID, when
// not 0, narrows it to one token's (what an assistant sees of its own).
func (s *Service) List(ctx context.Context, u store.User, tokenID int64) ([]Proposal, error) {
	all, err := s.Store.Proposals(ctx, tokenID)
	if err != nil {
		return nil, err
	}
	out := []Proposal{}
	for _, p := range all {
		if tokenID != 0 || s.mayHandle(u, p) {
			out = append(out, view(p))
		}
	}
	return out, nil
}

// Review is the result of opening a proposal: the proposal and either a
// fresh plan or the reason there is none any more. A rule proposal has
// neither: the API adds the rule and its dry run.
type Review struct {
	Proposal Proposal   `json:"proposal"`
	Plan     *plan.Plan `json:"plan"`
	// Problem is set when the saved call no longer makes sense (the
	// programme moved, the timer exists already): the person can discard.
	Problem *Problem `json:"problem,omitempty"`
}

// Problem is why a proposal cannot be previewed now.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func needsPin(capID string) bool { return strings.HasPrefix(capID, pinCapability) }

// Open recomputes the plan of a proposal for the person u: the capability's
// plan builder runs again against the box as it is now, owned by u, so only
// u can apply it, with u's permissions. A proposal that touches recordings
// asks for u's PIN here. A saved call that no longer fits is reported as a
// Problem, not as an error.
func (s *Service) Open(ctx context.Context, u store.User, id int64, pin string) (Review, error) {
	p, err := s.Store.Proposal(ctx, id)
	if err != nil {
		return Review{}, err
	}
	if !s.mayHandle(u, p) {
		return Review{}, ErrForbidden
	}
	if p.Capability == RuleCapability {
		return Review{Proposal: view(p)}, nil // no plan: the confirmation creates the rule
	}
	if p.BoxID != "" {
		if !u.MayUseBox(p.BoxID) {
			return Review{}, ErrBoxDenied
		}
		ctx = box.With(ctx, p.BoxID)
	}
	if needsPin(p.Capability) && s.CheckPin != nil {
		if err := s.CheckPin(u, pin); err != nil {
			return Review{}, err
		}
	}
	caller := capability.Caller{Key: fmt.Sprintf("review:%d", u.ID), User: u, Perms: perm.For(u), Sensitive: true}
	pl, err := s.Caps.Plan(ctx, caller, p.Capability, json.RawMessage(p.Input))
	if err != nil {
		var ce *capability.Error
		if errors.As(err, &ce) {
			switch ce.Code {
			case capability.CodeInvalid, capability.CodeConflict, capability.CodeUnavailable, capability.CodeUnknown, capability.CodeNothingToDo:
				return Review{Proposal: view(p), Problem: &Problem{Code: ce.Code, Message: ce.Message}}, nil
			}
		}
		return Review{}, err
	}
	if err := s.Store.SetProposalPlan(ctx, p.ID, pl.ID); err != nil {
		return Review{}, err
	}
	return Review{Proposal: view(p), Plan: &pl}, nil
}

// Discard removes a proposal on a person's say-so.
func (s *Service) Discard(ctx context.Context, u store.User, id int64) error {
	p, err := s.Store.Proposal(ctx, id)
	if err != nil {
		return err
	}
	if !s.mayHandle(u, p) {
		return ErrForbidden
	}
	if err := s.Store.DeleteProposal(ctx, id); err != nil {
		return err
	}
	s.change(ctx, u.ID, "proposal.discard", fmt.Sprintf("Discarded proposal #%d from %q", p.ID, p.Origin),
		map[string]any{"proposal": p.ID, "origin": p.Origin, "capability": p.Capability})
	return nil
}

// Withdraw lets a token take back its own proposal.
func (s *Service) Withdraw(ctx context.Context, m Maker, id int64) error {
	p, err := s.Store.Proposal(ctx, id)
	if err != nil {
		return err
	}
	if m.TokenID == 0 || p.TokenID != m.TokenID {
		return ErrNotFound // never reveal another token's proposals
	}
	if err := s.Store.DeleteProposal(ctx, id); err != nil {
		return err
	}
	s.change(ctx, m.Owner.ID, "proposal.withdraw", fmt.Sprintf("Proposal #%d withdrawn by %q", p.ID, p.Origin),
		map[string]any{"proposal": p.ID, "origin": p.Origin, "capability": p.Capability})
	return nil
}

// Applied is called after a plan was applied: when it came from a proposal's
// review, the proposal is done and the change log says where it came from.
func (s *Service) Applied(ctx context.Context, u store.User, planID string) {
	p, err := s.Store.ProposalByPlan(ctx, planID)
	if err != nil {
		return
	}
	if err := s.Store.DeleteProposal(ctx, p.ID); err != nil {
		return
	}
	s.change(ctx, u.ID, "proposal.apply", fmt.Sprintf("Applied proposal #%d from %q", p.ID, p.Origin),
		map[string]any{"proposal": p.ID, "origin": p.Origin, "capability": p.Capability, "source": fmt.Sprintf("proposal:%d", p.ID), "planId": planID})
}

// Sweep removes expired proposals.
func (s *Service) Sweep(ctx context.Context) {
	if _, err := s.Store.DeleteExpiredProposals(ctx); err != nil && s.Logger != nil {
		s.Logger.Error("removing expired proposals failed", "error", err)
	}
}

// Run sweeps hourly until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	s.Sweep(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}
