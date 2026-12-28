package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// ProfileHeader carries a device's profile session token
// (docs/archive/PROFILES_PLAN.md: a header like everything else the frontend
// sends — no cookies, so no new CSRF surface).
const ProfileHeader = "X-DreamHub-Profile"

// Who a request is, after the door (internal/auth) let it in.
var (
	errProfileRequired = errors.New("profile required")
	errProfileSession  = errors.New("profile session invalid")
)

// resolveUser decides whose request this is: an API token's owner, the
// device's chosen profile, or — while the household has a single profile
// without a PIN — that profile.
func resolveUser(d Deps, r *http.Request) (store.User, error) {
	u, _, err := resolveIdentity(d, r)
	return u, err
}

// resolveIdentity is resolveUser that also reports the token kind when a
// bearer token authenticated the request ("" otherwise).
func resolveIdentity(d Deps, r *http.Request) (store.User, apitoken.Token, error) {
	ctx := r.Context()
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") && d.Tokens != nil {
		if t, id, ok := d.Tokens.Lookup(ctx, strings.TrimPrefix(a, "Bearer ")); ok {
			u, err := d.Store.User(ctx, id)
			return u, t, err
		}
	}
	u, err := resolveSession(d, r)
	return u, apitoken.Token{}, err
}

func resolveSession(d Deps, r *http.Request) (store.User, error) {
	ctx := r.Context()
	if token := r.Header.Get(ProfileHeader); token != "" {
		u, err := d.Profiles.Resolve(ctx, token)
		if err != nil {
			return store.User{}, errProfileSession
		}
		return u, nil
	}
	u, ok, err := d.Profiles.Single(ctx)
	if err != nil {
		return store.User{}, err
	}
	if !ok {
		return store.User{}, errProfileRequired
	}
	return u, nil
}

// identify puts the request's profile into its context, or answers 401
// with a code the frontend turns into the profile picker.
func identify(d Deps, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, err := resolveIdentity(d, r)
		kind := tok.Kind
		switch {
		case errors.Is(err, errProfileRequired):
			httpx.WriteError(w, r, http.StatusUnauthorized, "profile_required", "choose a profile first")
		case errors.Is(err, errProfileSession):
			httpx.WriteError(w, r, http.StatusUnauthorized, "profile_session_invalid", "this device's profile session ended; choose a profile again")
		case err != nil:
			d.Logger.Error("identifying the profile failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not identify the profile")
		default:
			ctx := httpx.WithUser(r.Context(), u)
			if kind != "" {
				ctx = httpx.WithTokenKind(httpx.WithTokenID(ctx, tok.ID), string(kind))
				if kind != apitoken.KindAPI && (refuseAssistantRoute(w, r) || refuseAssistantWrite(w, r)) {
					return
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		}
	})
}

// Codes for a request that a non-api token may not make.
const (
	codeTokenNotForREST  = "token_not_for_rest"
	codeTokenCannotApply = "token_cannot_apply"
	codeTokenReadOnly    = "token_read_only"
	// codeTokenCannotConfirm: letting a rule run on its own is a person's step.
	codeTokenCannotConfirm = "token_cannot_confirm"
)

// assistantReadable lists the GET routes a token of kind mcp or agent may
// use. An assistant reads box data through its capabilities (/mcp, where the
// token's allow-list applies); the plain REST API would let it around that
// list, so everything else is refused — the allow-list is the boundary of
// what a leaked assistant token can read.
var assistantReadable = map[string]bool{
	"GET /api/v1/whoami":       true,
	"GET /api/v1/capabilities": true, // the catalog is public documentation
	"GET /api/v1/proposals":    true, // the token's own, filtered by the handler
}

// refuseAssistantRoute answers 403 for a request outside the few routes an
// assistant token may use, and reports whether it did. Routes it may write
// to are decided by refuseAssistantWrite.
func refuseAssistantRoute(w http.ResponseWriter, r *http.Request) bool {
	if mutatingMethod(r.Method) || assistantReadable[r.Method+" "+r.URL.Path] {
		return false
	}
	httpx.WriteError(w, r, http.StatusForbidden, codeTokenNotForREST, "this token is for the assistant endpoint (/mcp); it cannot use the rest of the API")
	return true
}

// assistantWritable lists the mutating routes a token of kind mcp or agent
// may use: making a proposal, and withdrawing one of their own. Everything
// else that changes something — opening, discarding and applying included —
// stays with a person (CAPABILITIES_PLAN.md).
var assistantWritable = map[string]bool{"POST /api/v1/proposals": true}

// isWithdrawPath reports whether path is POST /api/v1/proposals/{id}/withdraw.
func isWithdrawPath(method, path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/proposals/")
	return ok && method == http.MethodPost && strings.HasSuffix(rest, "/withdraw")
}

// isApplyPath reports whether path is plan apply (POST /api/v1/plans/{id}/apply).
func isApplyPath(path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/plans/")
	return ok && strings.HasSuffix(rest, "/apply")
}

// refuseAssistantWrite answers 403 for a mutating request made with a token
// of kind mcp or agent, and reports whether it did. It holds here, where
// requests are authenticated, so a stolen assistant token is no more than a
// reader and proposer even against the plain REST API.
func refuseAssistantWrite(w http.ResponseWriter, r *http.Request) bool {
	if !mutatingMethod(r.Method) || assistantWritable[r.Method+" "+r.URL.Path] || isWithdrawPath(r.Method, r.URL.Path) {
		return false
	}
	if isApplyPath(r.URL.Path) {
		httpx.WriteError(w, r, http.StatusForbidden, codeTokenCannotApply, "this token cannot apply a plan; a person applies it in DreamHub")
		return true
	}
	httpx.WriteError(w, r, http.StatusForbidden, codeTokenReadOnly, "this token can read and propose, not change anything")
	return true
}

func mutatingMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// current returns the request's profile; identify guarantees there is one
// on every protected route.
func current(r *http.Request) store.User {
	u, _ := httpx.User(r.Context())
	return u
}

// perms returns the request's profile's permissions.
func perms(r *http.Request) perm.Set { return perm.For(current(r)) }

// requirePerm answers 403 unless the request's profile has every need.
func requirePerm(next http.Handler, needs ...perm.Perm) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		have := perms(r)
		for _, p := range needs {
			if !have.Has(p) {
				httpx.WriteErrorDetails(w, r, http.StatusForbidden, "forbidden", "this profile may not do this",
					map[string]httpx.FieldError{"permission": {Code: string(p)}})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Route is one registered route and the permissions it needs.
type Route struct {
	Pattern string
	Needs   []perm.Perm
	// Declared: the route's permission was stated, not defaulted.
	Declared bool
}

// guardMux registers routes behind their permission check: the hub's own
// permission, plus the route's declared one. A route that changes
// something and declares nothing is admin-only (perm.System) — so a new
// hub can't accidentally hand viewers a delete button.
type guardMux struct {
	mux    *http.ServeMux
	hub    perm.Perm
	routes map[string]perm.Perm
	seen   *[]Route
}

func (g guardMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	g.Handle(pattern, http.HandlerFunc(h))
}

func (g guardMux) Handle(pattern string, h http.Handler) {
	needs := []perm.Perm{g.hub}
	p, declared := g.routes[pattern]
	switch {
	case declared:
		needs = append(needs, p)
	case mutatingPattern(pattern):
		needs = append(needs, perm.System)
	}
	*g.seen = append(*g.seen, Route{Pattern: pattern, Needs: needs, Declared: declared})
	g.mux.Handle(pattern, requirePerm(h, needs...))
}

// mutatingPattern reports whether a pattern's method changes something.
func mutatingPattern(pattern string) bool {
	method, _, ok := strings.Cut(pattern, " ")
	if !ok {
		return true // any method
	}
	return method != http.MethodGet && method != http.MethodHead
}

// checkDeclared panics on a declared permission for a route that was never
// registered — a typo would otherwise silently fall back to the default.
func checkDeclared(declared map[string]perm.Perm, seen []Route) {
	for pattern := range declared {
		found := false
		for _, r := range seen {
			if r.Pattern == pattern {
				found = true
			}
		}
		if !found {
			panic("api: permission declared for unregistered route " + pattern)
		}
	}
}

// --- profiles ---------------------------------------------------------------

// handleListProfiles is the picker: every profile (no PIN hashes), which
// one this device uses if any, and whether a picker is needed at all.
// Behind the door but not behind a profile.
func handleListProfiles(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Profiles.List(r.Context())
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not list profiles")
			return
		}
		_, single, _ := d.Profiles.Single(r.Context())
		var currentID int64
		if u, err := resolveUser(d, r); err == nil {
			currentID = u.ID
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"profiles": list, "pickerNeeded": !single, "current": currentID, "colors": profile.Colors,
		})
	}
}

// handleStartSession picks a profile on this device.
func handleStartSession(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
			return
		}
		var body struct {
			Pin string `json:"pin"`
		}
		if r.ContentLength > 0 {
			if err := httpx.DecodeJSON(r, &body); err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"pin": "..."}`)
				return
			}
		}
		token, u, err := d.Profiles.StartSession(r.Context(), id, body.Pin)
		var locked *profile.LockedError
		switch {
		case errors.As(err, &locked):
			w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
			httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
		case errors.Is(err, profile.ErrWrongPin):
			httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
		case errors.Is(err, profile.ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "profile_not_found", "no such profile")
		case err != nil:
			d.Logger.Error("starting a profile session failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not start the session")
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"token": token, "profile": profile.View(u)})
		}
	}
}

// handleEndSession signs this device out of its profile.
func handleEndSession(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token := r.Header.Get(ProfileHeader); token != "" {
			_ = d.Profiles.EndSession(r.Context(), token)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleCreateProfile(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in profile.Input
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name", "role", "color", "pin", "overrides"}`)
			return
		}
		p, err := d.Profiles.Create(r.Context(), current(r), in)
		if writeProfileError(w, r, err) {
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, p)
	}
}

func handleUpdateProfile(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
			return
		}
		var in profile.Input
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name", "role", "color", "pin", "overrides"}`)
			return
		}
		p, err := d.Profiles.Update(r.Context(), current(r), id, in)
		if writeProfileError(w, r, err) {
			return
		}
		httpx.WriteJSON(w, http.StatusOK, p)
	}
}

func handleDeleteProfile(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
			return
		}
		if writeProfileError(w, r, d.Profiles.Delete(r.Context(), current(r), id)) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleUpdateMySimple lets every profile switch its own simple view
// (docs/SIMPLEVIEW_PLAN.md) on or off.
func handleUpdateMySimple(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Simple *bool `json:"simple"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Simple == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"simple": true|false}`)
			return
		}
		p, err := d.Profiles.SetOwnSimple(r.Context(), current(r), *body.Simple)
		if writeProfileError(w, r, err) {
			return
		}
		httpx.WriteJSON(w, http.StatusOK, p)
	}
}

// handleUpdateMyPin lets every profile change or remove its own PIN —
// the one profile change that isn't the admin's.
func handleUpdateMyPin(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			CurrentPin string  `json:"currentPin"`
			Pin        *string `json:"pin"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Pin == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"pin": "...", "currentPin": "..." (needed when the profile has a PIN)}`)
			return
		}
		p, err := d.Profiles.ChangeOwnPin(r.Context(), current(r), body.CurrentPin, *body.Pin, r.Header.Get(ProfileHeader))
		var locked *profile.LockedError
		switch {
		case errors.As(err, &locked):
			w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
			httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
		case errors.Is(err, profile.ErrPinRequired):
			httpx.WriteError(w, r, http.StatusForbidden, "pin_required", "the current PIN is needed to change the PIN")
		case errors.Is(err, profile.ErrWrongPin):
			httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
		case writeProfileError(w, r, err):
		case r.Header.Get(ProfileHeader) == "" && httpx.TokenKind(r.Context()) == "" && *body.Pin != "":
			// The household's single profile, used without a session until
			// now: with a PIN that no longer works, so this device would be
			// signed out on the spot. It gets a session of its own instead
			// (the page promises "this one stays"). Not for a bearer token: a
			// session would outlive the token being revoked.
			token, _, serr := d.Profiles.StartSession(r.Context(), p.ID, *body.Pin)
			if serr != nil {
				d.Logger.Error("starting a session after the first PIN failed", "requestId", httpx.RequestID(r.Context()), "error", serr)
				httpx.WriteJSON(w, http.StatusOK, p)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, struct {
				profile.Profile
				Session string `json:"session"`
			}{p, token})
		default:
			httpx.WriteJSON(w, http.StatusOK, p)
		}
	}
}

// writeProfileError answers a profile service error; false when err is nil.
func writeProfileError(w http.ResponseWriter, r *http.Request, err error) bool {
	var verr *profile.ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &verr):
		fields := map[string]httpx.FieldError{}
		for k, code := range verr.Fields {
			fields[k] = httpx.FieldError{Code: code}
		}
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "one or more fields are invalid", fields)
	case errors.Is(err, profile.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "profile_not_found", "no such profile")
	case errors.Is(err, profile.ErrLastAdmin):
		httpx.WriteError(w, r, http.StatusConflict, "profile_last_admin", "at least one admin profile must remain")
	case errors.Is(err, profile.ErrAdminPinRequired):
		httpx.WriteError(w, r, http.StatusConflict, "profile_admin_pin_required", "admin profiles need a PIN once there's more than one profile")
	case errors.Is(err, profile.ErrSelf):
		httpx.WriteError(w, r, http.StatusConflict, "profile_self", "you can't delete your own profile")
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the profile")
	}
	return true
}

// humansOnly guards the routes that sit behind the door but before identify
// (the profile picker). A bearer token of kind mcp or agent passes the door,
// but starting a profile session with it would trade a read-only assistant
// token for a person's full access; those tokens are refused here.
func humansOnly(d Deps, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && d.Tokens != nil {
			if t, _, found := d.Tokens.Lookup(r.Context(), secret); found && t.Kind != apitoken.KindAPI {
				httpx.WriteError(w, r, http.StatusForbidden, codeTokenNotForREST, "this token is for the assistant endpoint (/mcp); it cannot use the rest of the API")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
