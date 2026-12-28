package hubs

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// planError is a refused plan request with the status, stable code and
// English hint the REST route answers with. The plan builders return it so
// the REST handlers and the plan capabilities (internal/capability, K4)
// share one implementation and cannot disagree.
type planError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *planError) Error() string { return e.Code + ": " + e.Message }

func newPlanError(status int, code, message string) error {
	return &planError{Status: status, Code: code, Message: message}
}

func newPlanErrorDetails(status int, code, message string, details any) error {
	return &planError{Status: status, Code: code, Message: message, Details: details}
}

// writePlanError answers a REST request with err.
func writePlanError(w http.ResponseWriter, r *http.Request, err error) {
	var pe *planError
	if errors.As(err, &pe) {
		httpx.WriteErrorDetails(w, r, pe.Status, pe.Code, pe.Message, pe.Details)
		return
	}
	httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not prepare the plan")
}

// capabilityPlanError maps a builder error to the error a model sees: the
// hub's stable code and hint (no internals), under a capability code that
// says whether to fix the input or to try again later.
func capabilityPlanError(err error) error {
	var ce *capability.Error
	if errors.As(err, &ce) {
		return ce
	}
	var pe *planError
	if !errors.As(err, &pe) {
		return err // a context error or an unexpected failure: the registry handles it
	}
	msg := pe.Code + ": " + pe.Message
	if pe.Details != nil {
		if b, err := json.Marshal(pe.Details); err == nil && len(b) <= 400 {
			msg += " " + string(b)
		}
	}
	code := capability.CodeConflict
	switch {
	case pe.Status == http.StatusBadRequest:
		code = capability.CodeInvalid
	case pe.Status == http.StatusForbidden:
		code = capability.CodeForbidden
	case pe.Status >= 500:
		code = capability.CodeUnavailable
	}
	return &capability.Error{Code: code, Message: msg}
}
