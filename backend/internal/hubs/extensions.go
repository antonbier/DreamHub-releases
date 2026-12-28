package hubs

import (
	"context"
	"errors"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/extension"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Extensions is Extension Hub (docs/archive/EXTENSIONHUB_PLAN.md, E1, #46): one
// nav entry listing every registered extension's own card, each a few
// status/meter/list/action widgets an extension's separate process
// describes — never frontend code of its own (PRINCIPLES.md: "preview and
// confirm, always" stays intact because an action widget's button goes
// through the same plan.Service every built-in hub's own actions do).
type Extensions struct {
	Registry *extension.Registry
	Plans    *plan.Service
	ReadOnly bool
	// Declarative and Catalog bring in the extensions that are only a
	// manifest (X7): their cards come from the poller, and pressing a widget's
	// action builds the catalog plan ext.<id>.<action>. Nil: none.
	Declarative *extdecl.Poller
	Catalog     *capability.Registry
}

// Perms declares the one non-GET route that isn't admin-only by default
// (guardMux/identity.go): previewing an action is gated per-extension,
// inside the handler, by the extension's own declared Admin flag — not
// globally admin-only like an unannotated changing route would default to.
func (h *Extensions) Perms() map[string]perm.Perm {
	return map[string]perm.Perm{
		"POST /api/v1/extensions/{id}/actions/{action}/plan": perm.Watch,
		"GET /api/v1/extensions/{id}/settings":               perm.System,
		"PUT /api/v1/extensions/{id}/settings":               perm.System,
	}
}

// Mount registers Extension Hub's own routes (behind DreamHub's login).
// Register (the handshake) is mounted separately as a public route — see
// app.go — since an extension's process has no DreamHub login of its own.
func (h *Extensions) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/extensions", h.list)
	mux.HandleFunc("POST /api/v1/extensions/{id}/actions/{action}/plan", h.planAction)
	mux.HandleFunc("GET /api/v1/extensions/{id}/settings", h.settings)
	mux.HandleFunc("PUT /api/v1/extensions/{id}/settings", h.saveSettings)
}

// cardView is one extension's card, with its own status alongside the
// core's existing available/degraded/unavailable vocabulary
// (status.Level) — the same "always explain what's missing" rule every
// hub already follows, just evaluated per card instead of per hub.
type cardView struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Icon     string             `json:"icon"`
	Admin    bool               `json:"admin"`
	Level    status.Level       `json:"status"`
	Problems []status.Problem   `json:"problems"`
	Widgets  []extension.Widget `json:"widgets"`
	// Settings: the card offers a settings form (admins only).
	Settings bool `json:"settings,omitempty"`
	// Declarative: the extension is a manifest DreamHub interprets itself
	// (X7). Columns is its grid; Paused says it is stopped.
	Declarative bool `json:"declarative,omitempty"`
	Columns     int  `json:"columns,omitempty"`
	Paused      bool `json:"paused,omitempty"`
}

// Problem codes for a card's own status — local to this hub, like
// admin_services.go's restart warnings, rather than status.go's shared
// list: these describe something specific to an extension, not a
// connector or capability.
const (
	codeExtensionUnsupported = "extension.unsupportedVersion"
	codeExtensionUnreachable = "extension.unreachable"
)

func (h *Extensions) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	perms := perm.For(user)
	entries := h.Registry.List()
	cards := make([]cardView, 0, len(entries))
	for _, e := range entries {
		if e.Admin && !perms.Has(perm.System) {
			continue
		}
		card := cardView{ID: e.ID, Name: e.Name, Icon: e.Icon, Admin: e.Admin, Level: status.Available, Widgets: []extension.Widget{}, Problems: []status.Problem{}}
		if _, ok := e.Client.(extension.SettingsClient); ok && e.Settings && perms.Has(perm.System) {
			card.Settings = true
		}
		switch {
		case e.SchemaVersion > extension.SchemaVersion:
			card.Level = status.Unavailable
			card.Problems = append(card.Problems, status.Problem{Code: codeExtensionUnsupported, Params: map[string]any{"name": e.Name}})
		default:
			widgets, err := e.Client.Widgets(ctx)
			if err != nil {
				card.Level = status.Unavailable
				card.Problems = append(card.Problems, status.Problem{Code: codeExtensionUnreachable, Params: map[string]any{"name": e.Name}})
			} else {
				card.Widgets = widgets
			}
		}
		cards = append(cards, card)
	}
	if h.Declarative != nil {
		decl, err := h.Declarative.Cards(ctx, perms)
		if err != nil {
			decl = nil
		}
		for _, c := range decl {
			cards = append(cards, cardView{ID: c.ID, Name: c.Name, Icon: "extension", Level: status.Available, Problems: []status.Problem{},
				Widgets: c.Widgets, Declarative: true, Columns: c.Columns, Paused: c.Paused})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"extensions": cards})
}

// planDeclarative handles a widget press on a declarative extension: the
// action is a catalog plan capability, so the plan is the one an assistant or
// a rule would get - the caller's own permission for it is checked there.
func (h *Extensions) planDeclarative(w http.ResponseWriter, r *http.Request, id, action string) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	c := capability.Caller{Key: "user:" + strconv.FormatInt(user.ID, 10), User: user, Perms: perm.For(user)}
	p, err := h.Catalog.Plan(ctx, c, extdecl.ActionID(id, action), nil)
	if err != nil {
		st, code, msg := capabilityFailure(err)
		httpx.WriteError(w, r, st, code, msg)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// capabilityFailure maps a catalog error of an extension's action to the
// status, code and message the routes answer with.
func capabilityFailure(err error) (int, string, string) {
	var ce *capability.Error
	if errors.As(err, &ce) {
		st := map[string]int{
			capability.CodeUnknown: http.StatusNotFound, capability.CodeForbidden: http.StatusForbidden,
			capability.CodeUnavailable: http.StatusServiceUnavailable, capability.CodeInvalid: http.StatusBadRequest,
			capability.CodeConflict: http.StatusConflict, capability.CodeRateLimited: http.StatusTooManyRequests,
			capability.CodeTimeout: http.StatusGatewayTimeout,
		}[ce.Code]
		if st == 0 {
			st = http.StatusBadGateway
		}
		return st, "extension_action_" + ce.Code, ce.Message
	}
	return http.StatusBadGateway, "extension_unavailable", "could not prepare the action"
}

// settingsClient finds the extension and its settings, answering the
// error itself when it has none.
func (h *Extensions) settingsClient(w http.ResponseWriter, r *http.Request) (extension.SettingsClient, bool) {
	e, ok := h.Registry.Get(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "extension_not_found", "no such extension")
		return nil, false
	}
	sc, ok := e.Client.(extension.SettingsClient)
	if !ok || !e.Settings {
		httpx.WriteError(w, r, http.StatusNotFound, "extension_no_settings", "this extension has no settings")
		return nil, false
	}
	return sc, true
}

func (h *Extensions) settings(w http.ResponseWriter, r *http.Request) {
	sc, ok := h.settingsClient(w, r)
	if !ok {
		return
	}
	fields, err := sc.Settings(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "extension_unavailable", "could not reach the extension")
		return
	}
	if fields == nil {
		fields = []extension.SettingField{}
	}
	for i := range fields { // a secret never leaves the extension, whatever it sends
		if fields[i].Type == extension.SettingSecret {
			fields[i].Set = fields[i].Set || fields[i].Value != ""
			fields[i].Value = ""
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"fields": fields})
}

func (h *Extensions) saveSettings(w http.ResponseWriter, r *http.Request) {
	sc, ok := h.settingsClient(w, r)
	if !ok {
		return
	}
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Values) > 100 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"values": {"key": "value"}}`)
		return
	}
	if err := sc.SaveSettings(r.Context(), body.Values); err != nil {
		var se *extension.SettingsError
		if errors.As(err, &se) {
			httpx.WriteError(w, r, http.StatusBadRequest, "extension_setting_rejected", se.Message)
			return
		}
		httpx.WriteError(w, r, http.StatusBadGateway, "extension_unavailable", "could not reach the extension")
		return
	}
	h.settings(w, r)
}

// actionFingerprint is PlanAction's own fingerprint, scoped to this
// extension+action so a stale plan for one can't be confused with
// another's.
func actionFingerprint(id, action, fp string) string { return id + "|" + action + "|" + fp }

func (h *Extensions) planAction(w http.ResponseWriter, r *http.Request) {
	id, action := r.PathValue("id"), r.PathValue("action")
	e, ok := h.Registry.Get(id)
	if !ok && h.Declarative != nil && h.Catalog != nil && actionIDPattern.MatchString(action) {
		if _, err := h.Declarative.Service.Store.DeclExt(r.Context(), id); err == nil {
			h.planDeclarative(w, r, id, action)
			return
		}
	}
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "extension_not_found", "no such extension")
		return
	}
	if !actionIDPattern.MatchString(action) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_action", "unknown action")
		return
	}
	user, _ := httpx.User(r.Context())
	pl, pe := h.PlanRegistered(r.Context(), user, e, action)
	if pe != nil {
		httpx.WriteError(w, r, pe.Status, pe.Code, pe.Message)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// PlanError is a refusal of PlanRegistered, ready for httpx.WriteError.
type PlanError struct {
	Status        int
	Code, Message string
}

// PlanRegistered builds the plan of an action of a registered extension for
// user: the preview comes from the extension, nothing is sent until the plan
// is applied. The web's action buttons and the TV's switch share it.
func (h *Extensions) PlanRegistered(ctx context.Context, user store.User, e extension.Entry, action string) (plan.Plan, *PlanError) {
	id := e.ID
	if !actionIDPattern.MatchString(action) {
		return plan.Plan{}, &PlanError{http.StatusBadRequest, "invalid_action", "unknown action"}
	}
	if e.Admin && !perm.For(user).Has(perm.System) {
		return plan.Plan{}, &PlanError{http.StatusForbidden, "forbidden", "this profile may not do this"}
	}
	preview, err := e.Client.PlanAction(ctx, action)
	if errors.Is(err, extension.ErrUnknownAction) {
		return plan.Plan{}, &PlanError{http.StatusNotFound, "invalid_action", "this extension has no such action"}
	}
	if err != nil {
		return plan.Plan{}, &PlanError{http.StatusBadGateway, "extension_unavailable", "could not reach the extension"}
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "extension." + id + "." + action,
		Warnings:    preview.Warnings,
		Summary:     preview.Summary,
		Detail:      map[string]string{"extension": id, "action": action},
		Fingerprint: actionFingerprint(id, action, preview.Fingerprint),
		Current: func(ctx context.Context) (string, error) {
			p, err := e.Client.PlanAction(ctx, action)
			if err != nil {
				return "", err
			}
			return actionFingerprint(id, action, p.Fingerprint), nil
		},
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return &plan.Failure{Status: http.StatusConflict, Code: "writes_disabled", Message: "device writes are disabled"}
			}
			if err := e.Client.Apply(ctx, action, preview.Fingerprint); err != nil {
				if errors.Is(err, extension.ErrStale) {
					return plan.ErrStale // the extension itself says the preview is out of date
				}
				return &plan.Failure{Status: http.StatusBadGateway, Code: "extension_apply_failed", Message: "the extension could not apply this", Err: err}
			}
			return nil
		},
	})
	return pl, nil
}

// actionIDPattern is what an extension's action id may look like; it goes
// into a URL path.
var actionIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// --- registration handshake -------------------------------------------------

// registerRequest is what an extension's process posts to register
// itself (docs/archive/EXTENSIONHUB_PLAN.md, "The contract").
type registerRequest struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Icon          string `json:"icon"`
	Admin         bool   `json:"admin"`
	SchemaVersion int    `json:"schemaVersion"`
	Settings      bool   `json:"settings"`
	TV            bool   `json:"tv"`
	// BaseURL is where DreamHub's backend calls the extension back — must
	// be a loopback address (ARCHITECTURE.md's systemd notes, E3's
	// isolation: the extension binds only to localhost, nothing
	// extension-related is reachable except through DreamHub itself).
	BaseURL string `json:"baseUrl"`
}

// Register answers the loopback-only handshake (POST
// /api/v1/extensions/register, mounted as a public route in app.go: an
// extension's process has no DreamHub login). Modeled on Plex.Stream's
// own loopback check (hubs/plex_play.go) — the same reasoning: this
// box's own processes only, nothing reachable over the network.
func (h *Extensions) Register(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "only a process on this device may register")
		return
	}
	// Behind a reverse proxy on this device every client looks like loopback;
	// a proxied request carries a forwarding header and is not a local process.
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Real-IP") != "" {
		httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "only a process on this device may register")
		return
	}
	var req registerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.ID == "" || req.Name == "" || req.BaseURL == "" || req.SchemaVersion < 1 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"id","name","schemaVersion" (>= 1),"baseUrl",...}`)
		return
	}
	baseHost, _, err := net.SplitHostPort(mustHost(req.BaseURL))
	if ip := net.ParseIP(baseHost); err != nil || ip == nil || !ip.IsLoopback() {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "baseUrl must be a loopback address")
		return
	}
	h.Registry.Register(extension.Entry{
		Registration: extension.Registration{ID: req.ID, Name: req.Name, Icon: req.Icon, Admin: req.Admin, SchemaVersion: req.SchemaVersion, Settings: req.Settings, TV: req.TV},
		Client:       extension.HTTPClient{BaseURL: req.BaseURL},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"registered": true, "coreSchemaVersion": extension.SchemaVersion})
}

// mustHost strips a URL down to its host:port for the loopback check,
// tolerating a bare host:port without a scheme too.
func mustHost(baseURL string) string {
	u, err := neturl.Parse(baseURL)
	if err == nil && u.Host != "" {
		if _, _, err := net.SplitHostPort(u.Host); err == nil {
			return u.Host
		}
		return u.Host + ":80"
	}
	return baseURL
}
