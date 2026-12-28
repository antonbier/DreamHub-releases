package extdecl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Planner makes the plan that adds a manifest or, when its id exists, changes
// that extension. The REST route (X7) and the capability extension.propose
// (X8, so proposals and assistants) both use it, so they cannot disagree on
// what a person is asked to confirm.
type Planner struct {
	Service *Service
	Plans   *plan.Service
	// After runs once a plan has been applied (the app syncs the catalog's
	// action entries). May be nil.
	After func(context.Context)
}

// Digest hashes parts for a plan fingerprint.
func Digest(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// PlanFailure maps a service error raised while applying to a plan failure
// with a stable code.
func PlanFailure(err error) error {
	var ve *ValidationError
	switch {
	case errors.As(err, &ve):
		return &plan.Failure{Status: http.StatusUnprocessableEntity, Code: "invalid_extension", Message: "the extension is not valid", Details: map[string]any{"issues": ve.Issues}, Err: err}
	case errors.Is(err, ErrExists):
		return &plan.Failure{Status: http.StatusConflict, Code: "extension_exists", Message: "an extension with this id exists", Err: err}
	case errors.Is(err, ErrLimit):
		return &plan.Failure{Status: http.StatusConflict, Code: "too_many_extensions", Message: "the box has the maximum number of extensions", Err: err}
	case errors.Is(err, store.ErrNotFound):
		return plan.ErrStale
	}
	return err
}

// Existing returns the stored extension for id, or nil.
func (s *Service) Existing(ctx context.Context, p perm.Set, id string) (*Stored, error) {
	st, err := s.Get(ctx, p, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// Upsert validates raw and creates the pending plan for user. It applies
// nothing. Errors are the service's (ErrForbidden, *ValidationError, ...).
func (pl *Planner) Upsert(ctx context.Context, user store.User, raw []byte) (plan.Plan, error) {
	p := perm.For(user)
	if err := need(p); err != nil {
		return plan.Plan{}, err
	}
	m, body, err := pl.Service.Canonical(raw)
	if err != nil {
		return plan.Plan{}, err
	}
	old, err := pl.Service.Existing(ctx, p, m.ID)
	if err != nil {
		return plan.Plan{}, err
	}
	after := func(ctx context.Context) {
		if pl.After != nil {
			pl.After(ctx)
		}
	}
	draft := plan.Draft{Detail: map[string]any{"id": m.ID, "hosts": m.Hosts, "secrets": m.Secrets, "internet": m.Internet}}
	var warnings []status.Problem
	if old == nil {
		draft.Action = "extension.declarative.create"
		draft.Summary = "Add extension " + m.Name
		draft.Changes = []plan.Change{{Type: "extension.add", After: Describe(m)}}
		fp := Digest("new", body)
		draft.Fingerprint = fp
		draft.Current = func(ctx context.Context) (string, error) {
			cur, err := pl.Service.Existing(ctx, p, m.ID)
			if err != nil {
				return "", err
			}
			if cur != nil {
				return "exists", nil
			}
			return fp, nil
		}
		draft.Execute = func(ctx context.Context) error {
			if _, err := pl.Service.Create(ctx, user, perm.For(user), []byte(body)); err != nil {
				return PlanFailure(err)
			}
			after(ctx)
			return nil
		}
		for _, s := range m.Secrets {
			warnings = append(warnings, status.Problem{Code: "extension.secretMissing", Params: map[string]any{"extension": m.ID, "secret": s}})
		}
	} else {
		reach := Widening(old.Manifest, m)
		draft.Action = "extension.declarative.update"
		draft.Summary = "Change extension " + m.Name
		draft.Changes = []plan.Change{{Type: "extension.change", Before: Describe(old.Manifest), After: Describe(m)}}
		if !reach.None() {
			draft.Changes = append(draft.Changes, plan.Change{Type: "extension.reach", After: reach})
			warnings = append(warnings, status.Problem{Code: "extension.widensReach", Params: map[string]any{"extension": m.ID}})
		}
		for _, s := range reach.Secrets {
			warnings = append(warnings, status.Problem{Code: "extension.secretMissing", Params: map[string]any{"extension": m.ID, "secret": s}})
		}
		fp := Digest("change", fmt.Sprint(old.Revision), body)
		draft.Fingerprint = fp
		draft.Current = func(ctx context.Context) (string, error) {
			cur, err := pl.Service.Existing(ctx, p, m.ID)
			if err != nil {
				return "", err
			}
			if cur == nil {
				return "gone", nil
			}
			return Digest("change", fmt.Sprint(cur.Revision), body), nil
		}
		draft.Execute = func(ctx context.Context) error {
			if _, err := pl.Service.Update(ctx, user, perm.For(user), m.ID, []byte(body)); err != nil {
				return PlanFailure(err)
			}
			after(ctx)
			return nil
		}
	}
	draft.Warnings = warnings
	return pl.Plans.Create(ctx, user, draft), nil
}
