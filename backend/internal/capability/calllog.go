package capability

import (
	"errors"
	"time"
)

// Results of a logged call.
const (
	ResultOK      = "ok"
	ResultRefused = "refused" // not allowed, unknown, bad input, unavailable, conflict
	ResultLimited = "limited" // a rate, daily or concurrency limit
	ResultError   = "error"   // failed or timed out
)

// CallRecord is one call by a token. It never holds the input or the output:
// what an assistant asked and was told can contain viewing history.
type CallRecord struct {
	At         time.Time
	TokenID    int64
	TokenName  string
	Capability string
	Kind       Kind
	Result     string
	Code       string // the error code, empty when ok
	Duration   time.Duration
}

func resultOf(err error) (result, code string) {
	if err == nil {
		return ResultOK, ""
	}
	var ce *Error
	if !errors.As(err, &ce) {
		return ResultError, CodeFailed
	}
	switch ce.Code {
	case CodeRateLimited:
		return ResultLimited, ce.Code
	case CodeFailed, CodeTimeout:
		return ResultError, ce.Code
	}
	return ResultRefused, ce.Code
}

// enter applies the guard to a token's call. Callers without a token (the
// person's own review of a proposal, later rules) are not limited here.
func (r *Registry) enter(c Caller) (func(), *Error) {
	if c.TokenID == 0 || r.Guard == nil {
		return func() {}, nil
	}
	return r.Guard.Acquire(c.Key)
}

// record logs a call made through a token.
func (r *Registry) record(c Caller, id string, kind Kind, start time.Time, err error) {
	if c.TokenID == 0 || r.Log == nil {
		return
	}
	res, code := resultOf(err)
	r.Log(CallRecord{At: start, TokenID: c.TokenID, TokenName: c.TokenName, Capability: id, Kind: kind, Result: res, Code: code, Duration: r.now().Sub(start)})
}

// Metered runs fn under a token's limits and writes it to the call log, for
// work that is not a catalog entry (the assistant tools that only concern the
// token's own proposals). A caller without a token runs unlimited. A limit
// hit is returned as the *Error without running fn.
func (r *Registry) Metered(c Caller, id string, kind Kind, fn func() error) error {
	start := r.now()
	release, lerr := r.enter(c)
	if lerr != nil {
		r.record(c, id, kind, start, lerr)
		return lerr
	}
	defer release()
	err := fn()
	r.record(c, id, kind, start, err)
	return err
}
