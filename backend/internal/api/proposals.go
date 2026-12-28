package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// maker is the assistant token behind the request, or false when the request
// did not come with an mcp/agent/api token.
func maker(d Deps, r *http.Request) (proposal.Maker, bool) {
	id := httpx.TokenID(r.Context())
	if id == 0 {
		return proposal.Maker{}, false
	}
	u := current(r)
	tokens, err := d.Tokens.List(r.Context(), u)
	if err != nil {
		return proposal.Maker{}, false
	}
	for _, t := range tokens {
		if t.ID == id {
			return proposal.Maker{TokenID: id, Name: t.Name, Owner: u, Allowed: t.AllowedFunc(), Notify: t.NotifyProposals}, true
		}
	}
	return proposal.Maker{}, false
}

func proposalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
		return 0, false
	}
	return id, true
}

// writeProposalError maps the errors of the proposal service.
func writeProposalError(d Deps, w http.ResponseWriter, r *http.Request, err error) {
	var ce *capability.Error
	var locked *profile.LockedError
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "proposal_not_found", "no such proposal, or it expired")
	case errors.Is(err, proposal.ErrForbidden), errors.Is(err, proposal.ErrBoxDenied):
		httpx.WriteError(w, r, http.StatusForbidden, "proposal_forbidden", "this profile may not handle this proposal")
	case errors.Is(err, proposal.ErrTooMany):
		httpx.WriteError(w, r, http.StatusTooManyRequests, "too_many_proposals", "this token has too many open proposals; a person has to settle some first")
	case errors.Is(err, proposal.ErrBadReason):
		httpx.WriteError(w, r, http.StatusBadRequest, "validation_failed", "the reason is too long")
	case errors.Is(err, proposal.ErrNotAPlan):
		httpx.WriteError(w, r, http.StatusBadRequest, "not_a_plan_capability", "only plan capabilities can be proposed")
	case errors.Is(err, profile.ErrPinRequired):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_required", "the PIN is needed to open this proposal")
	case errors.Is(err, profile.ErrWrongPin):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
		httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; try again later")
	case errors.As(err, &ce):
		status := map[string]int{
			capability.CodeUnknown: http.StatusNotFound, capability.CodeForbidden: http.StatusForbidden,
			capability.CodeUnavailable: http.StatusServiceUnavailable, capability.CodeInvalid: http.StatusBadRequest,
			capability.CodeConflict: http.StatusConflict, capability.CodeRateLimited: http.StatusTooManyRequests,
			capability.CodeTimeout: http.StatusGatewayTimeout, capability.CodeNotCallable: http.StatusBadRequest,
		}[ce.Code]
		if status == 0 {
			status = http.StatusBadGateway
		}
		if ce.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(ce.RetryAfter.Seconds())+1))
		}
		httpx.WriteError(w, r, status, ce.Code, ce.Message)
	default:
		d.Logger.Error("proposal request failed", "requestId", httpx.RequestID(r.Context()), "error", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not handle the proposal")
	}
}

// handleListProposals: a person sees every open proposal they may handle; an
// assistant token sees its own.
func handleListProposals(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var tokenID int64
		if httpx.TokenKind(r.Context()) != "" && apitoken.Kind(httpx.TokenKind(r.Context())) != apitoken.KindAPI {
			tokenID = httpx.TokenID(r.Context())
		}
		list, err := d.Proposals.List(r.Context(), current(r), tokenID)
		if err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"proposals": list})
	}
}

// handleCreateProposal saves an assistant's intent and returns it with a
// preview computed right now.
func handleCreateProposal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := maker(d, r)
		if !ok {
			httpx.WriteError(w, r, http.StatusForbidden, "proposal_needs_token", "proposals are made with an assistant token")
			return
		}
		var body struct {
			Capability string          `json:"capability"`
			Input      json.RawMessage `json:"input"`
			Reason     string          `json:"reason"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Capability == "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"capability": "timer.create", "input": {...}, "reason": "..."}`)
			return
		}
		p, preview, err := d.Proposals.Create(r.Context(), m, body.Capability, body.Input, body.Reason)
		if err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, map[string]any{"proposal": p, "preview": preview})
	}
}

// handleWithdrawProposal: a token takes back its own proposal.
func handleWithdrawProposal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		m, ok := maker(d, r)
		if !ok {
			httpx.WriteError(w, r, http.StatusForbidden, "proposal_needs_token", "only the token that made a proposal can withdraw it")
			return
		}
		if err := d.Proposals.Withdraw(r.Context(), m, id); err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleOpenProposal recomputes the proposal's plan for the person asking.
// It is a POST because it creates a plan and, for recordings, wants a PIN.
func handleOpenProposal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		var body struct {
			Pin string `json:"pin"`
		}
		if r.ContentLength != 0 {
			if err := httpx.DecodeJSON(r, &body); err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"pin": "..."} or no body`)
				return
			}
		}
		rev, err := d.Proposals.Open(r.Context(), current(r), id, body.Pin)
		if err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		if rev.Proposal.Capability == proposal.RuleCapability {
			d.openRuleProposal(w, r, rev)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, rev)
	}
}

// ruleReview is what opening a rule proposal shows: the rule as proposed
// (assistant-written text, to be shown as plain text only) and its dry run,
// or the problem that stops it from being confirmed. Nothing is stored.
type ruleReview struct {
	Proposal proposal.Proposal `json:"proposal"`
	Rule     *rules.Rule       `json:"rule,omitempty"`
	DryRun   *rules.DryRun     `json:"dryRun,omitempty"`
	Problem  *proposal.Problem `json:"problem,omitempty"`
}

// parseRuleProposal validates the stored rule again for the person (the
// catalog or their permissions may have changed since it was proposed). A
// proposed rule never starts at run.
func (d Deps) parseRuleProposal(r *http.Request, p proposal.Proposal) (rules.Rule, []byte, error) {
	return rules.PrepareProposal(d.Capabilities, p.Input, perms(r), nil)
}

func (d Deps) openRuleProposal(w http.ResponseWriter, r *http.Request, rev proposal.Review) {
	out := ruleReview{Proposal: rev.Proposal}
	rule, _, err := d.parseRuleProposal(r, rev.Proposal)
	if err != nil {
		var ve *rules.ValidationError
		msg := "the proposed rule can no longer be used"
		if errors.As(err, &ve) {
			msg = "the proposed rule is no longer valid: " + ve.Error()
		}
		out.Problem = &proposal.Problem{Code: "invalid_rule", Message: msg}
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	dry, err := d.computeDryRun(r.Context(), current(r), perms(r), rule, 0)
	if err != nil {
		writeRuleError(d, w, r, err)
		return
	}
	out.Rule, out.DryRun = &rule, &dry
	httpx.WriteJSON(w, http.StatusOK, out)
}

// handleConfirmRuleProposal is the person's confirmation of a rule an
// assistant proposed: the rule is validated again under their permissions
// and only then created, owned by them, at the stage it was proposed with
// (never run). The proposal is settled. Assistant tokens cannot reach it.
func handleConfirmRuleProposal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		u := current(r)
		p, err := d.Proposals.RuleProposal(r.Context(), u, id)
		if err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		_, canon, err := d.parseRuleProposal(r, p)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		st, err := d.Rules.Create(r.Context(), u, perms(r), canon)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.Proposals.RuleConfirmed(r.Context(), u, p, st.ID)
		d.saved(w, r, http.StatusCreated, st)
	}
}

// handleDiscardProposal: a person throws a proposal away.
func handleDiscardProposal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		if err := d.Proposals.Discard(r.Context(), current(r), id); err != nil {
			writeProposalError(d, w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
