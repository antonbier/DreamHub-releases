package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/tvpair"
	"github.com/antonbier/DreamHub/backend/internal/weburl"
)

// The TV's first-start wizard and the pairing of a phone (docs/PLAN_TV_HOME_SHORTCUTS.md, D8 and M1,
// docs/TV_CONTRACT.md "Onboarding").

// Error codes of the onboarding and pairing routes.
const (
	CodeTVPairWrong     = "tv_pair_code_wrong"
	CodeTVPairLocked    = "tv_pair_locked"
	CodeTVPairRate      = "tv_pair_rate_limited"
	CodeTVPairTooMany   = "tv_pair_too_many"
	CodeTVPairNotFound  = "tv_pair_not_found"
	CodeTVPairNotWaitng = "tv_pair_not_waiting"
	CodeTVPairOff       = "tv_pair_unavailable"
)

// onboardingMountExtra registers the routes; called from Mount.
func (h *TVHub) mountOnboarding(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/tv/onboarding", h.onboarding)
	mux.HandleFunc("POST /api/v1/tv/onboarding/dismiss", h.onboardingDismiss)
	mux.HandleFunc("POST /api/v1/tv/onboarding/plan", h.onboardingPlan)
	mux.HandleFunc("POST /api/v1/tv/pair", h.pairNew)
	mux.HandleFunc("GET /api/v1/tv/pair/waiting", h.pairWaiting)
	mux.HandleFunc("POST /api/v1/tv/pair/cancel", h.pairCancel)
	mux.HandleFunc("POST /api/v1/tv/pair/{id}/confirm", h.pairConfirm)
	mux.HandleFunc("POST /api/v1/tv/pair/{id}/deny", h.pairDeny)
}

func (h *TVHub) profileChoices(ctx context.Context) []tv.ProfileChoice {
	var choices []tv.ProfileChoice
	if list, err := h.Profiles.List(ctx); err == nil {
		for _, p := range list {
			choices = append(choices, tv.ProfileChoice{ID: p.ID, Name: p.Name})
		}
	}
	return choices
}

// onboarding answers the steps of the wizard. `due` is what the plugin acts on at its first start; the TV settings'
// entry asks with ?reopen=1.
func (h *TVHub) onboarding(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vals, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	onboarded := vals.Bool(tv.KeyOnboarded)
	if h.NoWizard {
		httpx.WriteJSON(w, http.StatusOK, tv.DisabledOnboarding(onboarded))
		return
	}
	due := !onboarded
	if later := vals.Int(tv.KeyOnboardingLater); due && later > 0 && h.now().Before(time.Unix(later, 0).Add(tv.LaterHours*time.Hour)) {
		due = false
	}
	if r.URL.Query().Get("reopen") == "1" {
		due = true
	}
	cur := map[string]any{}
	for _, k := range []string{tv.KeyLargeText, tv.KeyProfile, tv.KeyHomeTiles, tv.KeyMediathekHidden} {
		cur[k] = vals[k]
	}
	httpx.WriteJSON(w, http.StatusOK, tv.BuildOnboarding(h.profileChoices(ctx), onboarded, due, cur))
}

// onboardingDismiss: *Later* (the wizard stays away for a day) or *Don't show again* (never). Both are the
// wizard's own bookkeeping, not a change to what the TV shows.
func (h *TVHub) onboardingDismiss(w http.ResponseWriter, r *http.Request) {
	if h.wizardOff(w, r) {
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || (body.Mode != "later" && body.Mode != "never") {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"mode": "later"|"never"}`)
		return
	}
	var raw map[string]json.RawMessage
	if body.Mode == "never" {
		raw = map[string]json.RawMessage{tv.KeyOnboarded: json.RawMessage("true")}
	} else {
		raw = map[string]json.RawMessage{tv.KeyOnboardingLater: json.RawMessage(strconv.FormatInt(h.now().Unix(), 10))}
	}
	if err := h.Settings.Update(r.Context(), h.SettingsUser, raw); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "mode": body.Mode})
}

type onboardingRequest struct {
	LargeText *bool  `json:"largeText"`
	Profile   *int64 `json:"profile"`
	Pin       string `json:"pin"`
	Preset    string `json:"preset"`
}

// onboardingPlan turns the wizard's choices into a plan (the summary page). Nothing is written until the plan is
// applied through plans/{id}/apply; the apply also marks the TV onboarded.
func (h *TVHub) onboardingPlan(w http.ResponseWriter, r *http.Request) {
	if h.wizardOff(w, r) {
		return
	}
	var req onboardingRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"largeText": true, "profile": 2, "pin": "…", "preset": "series"}`)
		return
	}
	if h.Plans == nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "plans_unavailable", "plans are not available")
		return
	}
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	before, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	// What is asked for, as setting values.
	want := map[string]json.RawMessage{}
	var pinOf func(ctx context.Context) string // the chosen profile's PIN as it is now (a revision stamp, never the hash itself)
	put := func(k string, v any) {
		b, _ := json.Marshal(v)
		want[k] = b
	}
	if req.LargeText != nil {
		put(tv.KeyLargeText, *req.LargeText)
	}
	if req.Profile != nil {
		if *req.Profile < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "profile must be 0 or a profile id")
			return
		}
		// 0 means "the only profile": with several there is no such one, and the TV would be left without a profile.
		if *req.Profile == 0 && len(h.profileChoices(ctx)) > 1 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "there are several profiles: choose one")
			return
		}
		if *req.Profile != before.Int(tv.KeyProfile) && *req.Profile != 0 {
			// Who the TV signs in as is a decision about rights: a profile with a PIN needs its PIN here too.
			target, err := h.Store.User(ctx, *req.Profile)
			if errors.Is(err, store.ErrNotFound) {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "no such profile")
				return
			}
			if err != nil {
				httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the profile")
				return
			}
			if h.Profiles != nil {
				err = h.Profiles.CheckPin(target, req.Pin)
			}
			var locked *profile.LockedError
			switch {
			case errors.As(err, &locked):
				w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
				httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
				return
			case errors.Is(err, profile.ErrPinRequired):
				httpx.WriteError(w, r, http.StatusForbidden, "pin_required", "this profile has a PIN; send it with the plan")
				return
			case err != nil:
				httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
				return
			}
		}
		put(tv.KeyProfile, *req.Profile)
		if id := *req.Profile; id != 0 {
			pinOf = func(ctx context.Context) string {
				u, err := h.Store.User(ctx, id)
				if err != nil {
					return "gone"
				}
				sum := sha256.Sum256([]byte(u.PinHash))
				return hex.EncodeToString(sum[:6])
			}
		}
	}
	if req.Preset != "" {
		p, ok := tv.PresetOf(req.Preset)
		if !ok {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown preset")
			return
		}
		put(tv.KeyHomeTiles, tv.Join(p.Tiles))
		put(tv.KeyMediathekHidden, tv.Join(p.Hidden))
	}
	put(tv.KeyOnboarded, true)
	if err := h.Settings.Check(ctx, h.SettingsUser, want); err != nil {
		if ve, ok := settings.IsValidation(err); ok {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid_settings", "message": "a value is not allowed"}, "fields": ve.Fields})
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not check the settings")
		return
	}
	// Only what differs is a change; the onboarded mark is one while it is false.
	keys := []string{tv.KeyLargeText, tv.KeyProfile, tv.KeyHomeTiles, tv.KeyMediathekHidden, tv.KeyOnboarded}
	changes := []plan.Change{}
	apply := map[string]json.RawMessage{}
	for _, k := range keys {
		raw, ok := want[k]
		if !ok {
			continue
		}
		var to any
		_ = json.Unmarshal(raw, &to)
		if f, isNum := to.(float64); isNum {
			to = int64(f)
		}
		from := before[k]
		if from == to {
			continue
		}
		apply[k] = raw
		changes = append(changes, plan.Change{Type: "tv.setting", Before: map[string]any{"key": k, "value": from}, After: map[string]any{"key": k, "value": to}})
	}
	if len(apply) == 0 {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "plan": nil, "changes": []any{}})
		return
	}
	// The fingerprint covers the TV's settings and the PIN revision of the profile the plan signs the TV in as: a PIN
	// set, changed or removed between the preview and the apply makes the plan stale (M-09).
	fp := func(ctx context.Context, v settings.Values) string {
		s := ""
		for _, k := range keys {
			b, _ := json.Marshal(v[k])
			s += k + "=" + string(b) + ";"
		}
		if pinOf != nil {
			s += "pin=" + pinOf(ctx) + ";"
		}
		return s
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "tv.onboarding",
		Changes:     changes,
		Summary:     "Set up the TV",
		Detail:      map[string]any{"keys": keysOf(apply)},
		Fingerprint: fp(ctx, before),
		Current: func(ctx context.Context) (string, error) {
			v, err := h.Settings.Values(ctx, h.SettingsUser)
			if err != nil {
				return "", err
			}
			return fp(ctx, v), nil
		},
		Execute: func(ctx context.Context) error {
			return h.Settings.Update(ctx, h.SettingsUser, apply)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "plan": pl})
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for _, k := range []string{tv.KeyLargeText, tv.KeyProfile, tv.KeyHomeTiles, tv.KeyMediathekHidden, tv.KeyOnboarded} {
		if _, ok := m[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// --- pairing -------------------------------------------------------------

// The phone's page that takes the code is /pair (M2). The code never travels in a URL query the box can see: the TV's
// QR picture is asked for with the attempt id (`qr.png?pair=<attempt>`) and the server puts the code into the
// fragment of the address it encodes, so no access log of the loopback holds it (M-06).

// wizardOff answers 404 while the wizard and the pairing are switched off on the server (DREAMHUB_TV_WIZARD=0), as
// if the routes did not exist.
func (h *TVHub) wizardOff(w http.ResponseWriter, r *http.Request) bool {
	return h.switchedOff(w, r, "not_found")
}

func (h *TVHub) switchedOff(w http.ResponseWriter, r *http.Request, code string) bool {
	if h.NoWizard {
		httpx.WriteError(w, r, http.StatusNotFound, code, "the TV wizard and pairing are switched off on this server")
		return true
	}
	return false
}

func (h *TVHub) pairing(w http.ResponseWriter, r *http.Request) bool {
	if h.switchedOff(w, r, CodeTVPairOff) { // the phone's page names this code ("pairing is off")
		return false
	}
	if h.Pair == nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, CodeTVPairOff, "pairing is not available")
		return false
	}
	return true
}

func loopbackOnly(w http.ResponseWriter, r *http.Request) bool {
	if !fromLoopback(r) {
		httpx.WriteError(w, r, http.StatusForbidden, CodeTVLoopbackOnly, "only the box itself answers for the TV")
		return false
	}
	return true
}

// pairNew makes a code for the QR dialog. `path` is what goes after the address of DreamHub (the plugin asks
// qr.png?path=… for the box's own address, or qr.png?text=<base><path> with `base` when tv.home.phoneUrl is set).
func (h *TVHub) pairNew(w http.ResponseWriter, r *http.Request) {
	if !h.pairing(w, r) || !loopbackOnly(w, r) {
		return
	}
	code, err := h.Pair.NewCode()
	if errors.Is(err, tvpair.ErrRateLimited) {
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusTooManyRequests, CodeTVPairRate, "too many codes asked for; wait a moment")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not make a code")
		return
	}
	base := ""
	if v, err := h.Settings.Values(r.Context(), h.SettingsUser); err == nil {
		if u, err := weburl.Parse(v.String(tv.KeyHomePhoneURL)); err == nil {
			base = u
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"v": tv.Version, "code": code.Display, "attempt": code.Attempt, "base": base,
		"expiresIn": int64(code.ExpiresAt.Sub(h.now()) / time.Second),
	})
}

// pairWaiting lists the phones that sent a right code and wait for the TV's yes or no.
func (h *TVHub) pairWaiting(w http.ResponseWriter, r *http.Request) {
	if !h.pairing(w, r) || !loopbackOnly(w, r) {
		return
	}
	type row struct {
		ID   string `json:"id"`
		Name string `json:"name,omitempty"`
		At   int64  `json:"at"`
	}
	attempt := r.URL.Query().Get("attempt")
	out := []row{}
	for _, q := range h.Pair.Waiting(attempt) {
		out = append(out, row{ID: q.ID, Name: q.Name, At: q.Created.Unix()})
	}
	// `open`: a phone can still send the code of this attempt, or one has and waits. When it is false the TV's dialog
	// says the code ran out and offers a new one (M-12).
	_, shown := h.Pair.CodeOf(attempt)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "requests": out, "open": shown || len(out) > 0})
}

// pairAnswer is the TV's yes or no for one request of the attempt its dialog shows. The yes is bound to the
// profile the TV would sign the phone in as and how that profile takes its PIN right now (M-05).
func (h *TVHub) pairAnswer(confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.pairing(w, r) || !loopbackOnly(w, r) {
			return
		}
		var body struct {
			Attempt string `json:"attempt"`
		}
		_ = httpx.DecodeJSON(r, &body) // an empty body is an attempt of none, which answers nothing
		var err error
		if confirm {
			u, vals, ok := h.tvProfile(w, r)
			if !ok {
				return
			}
			err = h.Pair.Confirm(r.PathValue("id"), body.Attempt, tvpair.Binding{
				Profile: u.ID, PinHash: u.PinHash, Trusted: !u.HasPin() || vals.Bool(tv.KeyAutoSignIn)})
		} else {
			err = h.Pair.Deny(r.PathValue("id"), body.Attempt)
		}
		switch {
		case errors.Is(err, tvpair.ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, CodeTVPairNotFound, "no such request")
		case errors.Is(err, tvpair.ErrNotPending):
			httpx.WriteError(w, r, http.StatusConflict, CodeTVPairNotWaitng, "the request was answered or has run out")
		case err != nil:
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not answer")
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "confirmed": confirm})
		}
	}
}

// pairCancel: the TV's dialog was closed or replaced; its code and the requests waiting on it are dropped.
func (h *TVHub) pairCancel(w http.ResponseWriter, r *http.Request) {
	if !h.pairing(w, r) || !loopbackOnly(w, r) {
		return
	}
	var body struct {
		Attempt string `json:"attempt"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Attempt == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"attempt": "…"}`)
		return
	}
	h.Pair.Cancel(body.Attempt)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version})
}

func (h *TVHub) pairConfirm(w http.ResponseWriter, r *http.Request) { h.pairAnswer(true)(w, r) }
func (h *TVHub) pairDeny(w http.ResponseWriter, r *http.Request)    { h.pairAnswer(false)(w, r) }

// sourceOf tells phones apart for the throttling of wrong codes: the address the request came from. Behind a
// reverse proxy every phone has the proxy's address, then they share one allowance (the safe side).
func sourceOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// PairClaim is the phone's side, public (the phone has no login yet): it sends the code and gets the id and the
// secret of its request. Nothing logs the code.
func (h *TVHub) PairClaim(w http.ResponseWriter, r *http.Request) {
	if !h.pairing(w, r) {
		return
	}
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Code == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"code": "ABCD-EFGH"}`)
		return
	}
	id, secret, err := h.Pair.Claim(sourceOf(r), body.Code, body.Name)
	switch {
	case errors.Is(err, tvpair.ErrLocked):
		w.Header().Set("Retry-After", strconv.Itoa(int(tvpair.FailWindow/time.Second)))
		httpx.WriteError(w, r, http.StatusTooManyRequests, CodeTVPairLocked, "too many wrong codes; wait and ask the TV for a new one")
	case errors.Is(err, tvpair.ErrWrongCode):
		httpx.WriteError(w, r, http.StatusForbidden, CodeTVPairWrong, "wrong or expired code")
	case errors.Is(err, tvpair.ErrTooMany):
		httpx.WriteError(w, r, http.StatusTooManyRequests, CodeTVPairTooMany, "too many phones are waiting")
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not pair")
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "id": id, "secret": secret, "expiresIn": int64(tvpair.RequestTTL / time.Second)})
	}
}

// PairSession is the phone's poll: pending until the TV answered, then a session of the TV's profile (once), or
// the reason there is none. A profile with a PIN that the TV does not sign in on its own is asked for the PIN here
// too (the answer is {"state":"confirmed","pin":true} until it comes).
func (h *TVHub) PairSession(w http.ResponseWriter, r *http.Request) {
	if !h.pairing(w, r) {
		return
	}
	var body struct {
		Secret string `json:"secret"`
		Pin    string `json:"pin"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"secret": "…"}`)
		return
	}
	id := r.PathValue("id")
	h.pairMu.Lock()
	defer h.pairMu.Unlock()
	snap, err := h.Pair.Status(id, body.Secret)
	if err != nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVPairNotFound, "no such request")
		return
	}
	if snap.State != tvpair.Confirmed {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "state": string(snap.State)})
		return
	}
	// The yes was given for one profile and one PIN policy. If the TV's profile or that profile's PIN changed since,
	// the yes is void: the phone asks again (M-05).
	ctx := r.Context()
	u, _, ok := h.tvProfile(w, r)
	if !ok {
		return
	}
	if u.ID != snap.Bound.Profile || u.PinHash != snap.Bound.PinHash {
		h.Pair.Consume(id)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "state": string(tvpair.Expired)})
		return
	}
	var token string
	switch {
	case snap.Bound.Trusted:
		token, _, err = h.Profiles.StartTrustedSession(ctx, u.ID)
	case body.Pin == "":
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "state": "confirmed", "pin": true})
		return
	default:
		token, _, err = h.Profiles.StartSession(ctx, u.ID, body.Pin)
	}
	var locked *profile.LockedError
	switch {
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
		httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
	case errors.Is(err, profile.ErrWrongPin):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not sign the phone in")
	default:
		h.Pair.Consume(id) // one session per confirmation
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"v": tv.Version, "state": "confirmed", "pin": false, "token": token,
			"profile":   map[string]any{"id": u.ID, "name": u.Name, "role": u.Role},
			"expiresIn": int64(profile.SessionIdle / time.Second),
		})
	}
}
