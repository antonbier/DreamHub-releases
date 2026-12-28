// Package api implements DreamHub's core REST API and assembles the hubs'
// routes. Per PRINCIPLES.md's "API-first" principle, every route lives under
// /api/v1 and is the same API any client (the web UI, a mobile app) would
// call — no web-UI-only backend logic.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/weburl"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/agent"
	"github.com/antonbier/DreamHub/backend/internal/aichat"
	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/auth"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/dashboard"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/extension"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/jobs"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/peer"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/push"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/skip2/go-qrcode"
)

// Version is DreamHub's own version, following SemVer per PRINCIPLES.md.
// Reported by /api/v1/health so the Enigma2 plugin can detect a mismatch.
const Version = "0.15.0"

// Mount is a hub's set of routes. The core serves them under the given
// path prefixes, behind auth and the hub's enable switch.
type Mount struct {
	HubID    string
	Prefixes []string
	Register func(httpx.Mux)
	// Perms are the routes' permissions beyond the hub's own, by pattern;
	// a changing route without one is admin-only (guardMux).
	Perms map[string]perm.Perm
}

// PublicRoute is a hub route outside DreamHub's login — only for a client
// that can't have one (the box's own media player); its handler does its
// own checks. Still answers 404 hub_disabled when the hub is off.
type PublicRoute struct {
	HubID   string
	Pattern string
	Handler http.Handler
}

// Deps are the router's dependencies.
type Deps struct {
	// AllowedHosts are Host names accepted besides network.allowedHosts
	// (DREAMHUB_ALLOWED_HOSTS, for the container behind a reverse proxy).
	AllowedHosts []string
	// Container: the container image (config.Container); /whoami says so,
	// so the web UI leaves out what a container has no use for.
	Container bool
	// LANAddress is this machine's own address in the home network
	// (host:port, an IP). /health reports it so the feeds sheet can offer it
	// when the page was opened through a reverse proxy; empty when unknown.
	LANAddress string
	// NavHidden says that a hub does not belong in the navigation of the box
	// the request is about (Netcast on a box without the plugin); nil hides
	// nothing. The hub's routes stay; this only keeps its menu entry away.
	NavHidden  func(ctx context.Context, hubID string) bool
	Public     []PublicRoute
	WebControl webcontrol.Client
	// Boxes are the boxes the `box` query parameter picks from; nil means
	// the single box of the WebControl client above.
	Boxes *boxes.Registry
	// BoxManager adds, changes and removes boxes at runtime.
	BoxManager *boxes.Manager
	// Extensions are the registered extensions; a box can be switched on
	// through one of their actions (M9).
	Extensions *extension.Registry
	// Peer answers the DreamHub of another box that wants to pair with
	// this one (internal/peer).
	Peer *peer.Service
	// PairCode gives the code of an open pairing attempt (internal/tvpair), for the TV's QR picture; nil leaves
	// the picture out.
	PairCode   func(attempt string) (string, bool)
	Verifier   auth.Verifier
	Settings   *settings.Service
	Connectors *connector.Registry
	Hubs       *hub.Registry
	Plans      *plan.Service
	// Proposals are what assistants leave for a person (internal/proposal).
	Proposals *proposal.Service
	// Rules, RuleEval and RuleZone back the AutomationHub routes
	// (internal/rules); nil leaves them unrouted.
	Rules     *rules.Service
	RuleEval  *rules.Evaluator
	RuleZone  func(ctx context.Context, u store.User) *time.Location
	Dashboard *dashboard.Service
	Tokens    *apitoken.Service
	// Capabilities is the catalog; used to check a token's allow-list.
	Capabilities *capability.Registry
	// Agent answers the Ask tab's questions (internal/agent); nil leaves
	// the routes unrouted.
	Agent *agent.Agent
	// AIChat is the AI settings' provider layer (internal/aichat); nil without one.
	AIChat *aichat.Factory
	// MCP serves /mcp for assistants (internal/mcp); nil leaves it unrouted.
	MCP http.Handler
	// Hooks receives the inbound webhooks of declarative extensions
	// (POST /api/v1/hooks/{id}/{secret}, outside the login); nil leaves them
	// unrouted.
	Hooks *extdecl.Hooks
	// DeclExt and DeclPoller back the management routes of declarative
	// extensions (X7); nil leaves them unrouted.
	DeclExt    *extdecl.Service
	DeclPoller *extdecl.Poller
	// Watcher notices a hub's status actually changing between requests and
	// Store records that as a change-log event (hubStatuses) — see
	// internal/hub/watcher.go's doc comment for what this is and isn't.
	Watcher *hub.StatusWatcher
	Store   *store.Store
	// Events is the core event bus (internal/events, docs/archive/V1_PLAN.md WP7):
	// the persisted notification feed and its live SSE stream.
	Events *events.Bus
	// Enrich adds posters, ratings and overviews to titles
	// (internal/enrich); nil turns /api/v1/enrich off.
	Enrich *enrich.Service
	// Push (nil: not wired) sends the test notification.
	Push *push.Notifier
	// Jobs is the background queue (internal/jobs); nil disables its routes' work.
	Jobs   *jobs.Service
	Mounts []Mount
	// TLS is the box's own certificate authority behind the HTTPS port
	// (internal/localca); nil when HTTPS is off.
	TLS *localca.Holder
	// Profiles picks the profile behind each request (identity.go).
	Profiles *profile.Service
	// User is the first admin, for reading global settings outside any
	// request's profile (the Host check). A request's own profile comes
	// from current(r).
	User   store.User
	Logger *slog.Logger
	Now    func() time.Time
}

// NewRouter builds the full /api/v1 handler tree.
func NewRouter(d Deps) http.Handler {
	h, _ := NewRouterWithRoutes(d)
	return h
}

// NewRouterWithRoutes also returns every protected route with the
// permissions it needs — for the test that every changing route declares
// one, and for documentation.
func NewRouterWithRoutes(d Deps) (http.Handler, []Route) {
	if d.Now == nil {
		d.Now = time.Now
	}

	protected := http.NewServeMux()
	var routes []Route
	core := guardMux{mux: protected, hub: perm.Watch, routes: corePerms, seen: &routes}
	core.HandleFunc("GET /api/v1/whoami", handleWhoami(d))
	core.HandleFunc("GET /api/v1/deviceinfo", handleDeviceInfo(d))
	core.HandleFunc("GET /api/v1/deviceinfo/signal", handleTunerSignal(d))
	core.HandleFunc("GET /api/v1/settings", handleGetSettings(d))
	core.HandleFunc("PATCH /api/v1/settings", handlePatchSettings(d))
	core.HandleFunc("GET /api/v1/navigation", handleNavigation(d))
	core.HandleFunc("GET /api/v1/help", handleHelp(d))
	core.HandleFunc("GET /api/v1/hubs", handleHubs(d))
	core.HandleFunc("GET /api/v1/tls", handleTLS(d))
	core.HandleFunc("GET /api/v1/connectors", handleConnectors(d))
	core.HandleFunc("GET /api/v1/dashboard", handleGetDashboard(d))
	core.HandleFunc("PUT /api/v1/dashboard", handlePutDashboard(d))
	core.HandleFunc("DELETE /api/v1/dashboard", handleResetDashboard(d))
	core.HandleFunc("GET /api/v1/dashboard/template", handleGetDashboardTemplate(d))
	core.HandleFunc("PUT /api/v1/dashboard/template", handlePutDashboardTemplate(d))
	core.HandleFunc("POST /api/v1/enrich/lookup", handleEnrichLookup(d))
	core.HandleFunc("GET /api/v1/enrich/image/{size}/{file}", handleEnrichImage(d))
	core.HandleFunc("GET /api/v1/enrich/extras", handleEnrichExtras(d))
	core.HandleFunc("GET /api/v1/enrich/logo", handleEnrichLogo(d))
	core.HandleFunc("POST /api/v1/push/test", handlePushTest(d))
	core.HandleFunc("GET /api/v1/dashboard/sources", handleViewSources(d))
	core.HandleFunc("POST /api/v1/dashboard/view", handleView(d))
	core.HandleFunc("GET /api/v1/search", handleSearch(d))
	core.HandleFunc("GET /api/v1/capabilities", handleCapabilityCatalog(d))
	core.HandleFunc("GET /api/v1/tokens", handleListTokens(d))
	core.HandleFunc("POST /api/v1/tokens", handleCreateToken(d))
	core.HandleFunc("PATCH /api/v1/tokens/{id}", handleUpdateToken(d))
	core.HandleFunc("GET /api/v1/proposals", handleListProposals(d))
	core.HandleFunc("POST /api/v1/proposals", handleCreateProposal(d))
	core.HandleFunc("POST /api/v1/proposals/{id}/withdraw", handleWithdrawProposal(d))
	core.HandleFunc("POST /api/v1/proposals/{id}/open", handleOpenProposal(d))
	core.HandleFunc("DELETE /api/v1/proposals/{id}", handleDiscardProposal(d))
	if d.Rules != nil {
		core.HandleFunc("POST /api/v1/proposals/{id}/confirm-rule", handleConfirmRuleProposal(d))
	}
	core.HandleFunc("DELETE /api/v1/tokens/{id}", handleDeleteToken(d))
	if d.Agent != nil {
		registerAssistantRoutes(core, d)
	}
	if d.AIChat != nil {
		registerAISettingsRoutes(core, d)
	}
	if d.Rules != nil {
		registerRuleRoutes(core, d)
	}
	if d.DeclExt != nil {
		registerDeclExtRoutes(core, d)
	}
	core.HandleFunc("POST /api/v1/plans/{id}/apply", handleApplyPlan(d))
	core.HandleFunc("GET /api/v1/notifications", handleNotifications(d))
	core.HandleFunc("POST /api/v1/notifications/read", handleMarkNotificationsRead(d))
	core.HandleFunc("POST /api/v1/notifications/clear", handleClearNotifications(d))
	core.HandleFunc("DELETE /api/v1/notifications/{id}", handleDismissNotification(d))
	core.HandleFunc("GET /api/v1/events/stream", handleEventsStream(d))
	core.HandleFunc("GET /api/v1/jobs", handleJobs(d))
	core.HandleFunc("GET /api/v1/jobs/{id}", handleJob(d))
	core.HandleFunc("POST /api/v1/jobs/{id}/cancel", handleCancelJob(d))
	core.HandleFunc("GET /api/v1/openapi.json", handleOpenAPI)
	core.HandleFunc("GET /api/v1/boxes", handleListBoxes(d))
	core.HandleFunc("GET /api/v1/boxes/overview", handleBoxesOverview(d))
	core.HandleFunc("POST /api/v1/boxes/test", handleTestBox(d))
	core.HandleFunc("POST /api/v1/boxes/detect", handleDetectBox(d))
	core.HandleFunc("POST /api/v1/boxes", handleAddBox(d))
	core.HandleFunc("PATCH /api/v1/boxes/{id}", handleUpdateBox(d))
	core.HandleFunc("POST /api/v1/boxes/{id}/remove/plan", handleRemoveBoxPlan(d))
	core.HandleFunc("POST /api/v1/boxes/{id}/pair", handlePairBox(d))
	core.HandleFunc("DELETE /api/v1/boxes/{id}/pair", handleUnpairBox(d))
	core.HandleFunc("POST /api/v1/boxes/{id}/wake", handleWakeBox(d))
	core.HandleFunc("GET /api/v1/peer/capabilities", handlePeerCapabilities(d))
	core.HandleFunc("POST /api/v1/peer/code", handlePeerCode(d))
	core.HandleFunc("POST /api/v1/profiles", handleCreateProfile(d))
	core.HandleFunc("PATCH /api/v1/profiles/{id}", handleUpdateProfile(d))
	core.HandleFunc("DELETE /api/v1/profiles/{id}", handleDeleteProfile(d))
	core.HandleFunc("PUT /api/v1/profiles/me/pin", handleUpdateMyPin(d))
	core.HandleFunc("PUT /api/v1/profiles/me/simple", handleUpdateMySimple(d))
	core.HandleFunc("GET /api/v1/favourites", handleListFavourites(d))
	core.HandleFunc("PUT /api/v1/favourites", handleSetFavourite(d))
	checkDeclared(corePerms, routes)
	for _, m := range d.Mounts {
		sub := http.NewServeMux()
		var hubRoutes []Route
		// A mount with no hub (the library routes serve every media server
		// and so belong to no single hub switch) needs the plain watch right.
		hubPerm := perm.Watch
		if m.HubID != "" {
			hubPerm = d.Hubs.Perm(m.HubID)
		}
		m.Register(guardMux{mux: sub, hub: hubPerm, routes: m.Perms, seen: &hubRoutes})
		checkDeclared(m.Perms, hubRoutes)
		routes = append(routes, hubRoutes...)
		var guarded http.Handler = sub
		if m.HubID != "" {
			guarded = hubEnabledGuard(d, m.HubID, sub)
		}
		for _, p := range m.Prefixes {
			protected.Handle(p, guarded)
			protected.Handle(p+"/", guarded)
		}
	}

	mux := http.NewServeMux()
	// Public on purpose: the Enigma2 plugin checks the backend version before
	// it has any credentials, and must keep working when auth is enabled.
	mux.HandleFunc("GET /api/v1/health", handleHealth(d))
	// Public for the same reason health is: the Enigma2 launcher plugin
	// (docs/archive/V1_PLAN.md, WP8) shows this before any credentials exist, and
	// it encodes nothing secret — just the URL to open on a phone.
	mux.HandleFunc("GET /api/v1/qr.png", handleQR(d))
	// The box's CA certificate is public by nature (a device must fetch it
	// to trust it), and a plain link or a download from a phone's browser
	// carries no login. Settings → General shows the fingerprint, behind
	// the door, to compare it with.
	mux.HandleFunc("GET /api/v1/tls/ca.crt", handleTLSCA(d))
	// The API reference page: behind the door (a box with a password makes the
	// browser ask for it here, and it then sends it with the page's own request).
	registerAPIDocs(mux, d)
	// The DreamHub of another box pairs with this one (internal/peer): the
	// info is the version handshake, the code is the credential of the pairing.
	mux.HandleFunc("GET /api/v1/peer/info", handlePeerInfo(d))
	mux.HandleFunc("POST /api/v1/peer/pair", handlePeerPair(d))
	for _, p := range d.Public {
		mux.Handle(p.Pattern, hubEnabledGuard(d, p.HubID, p.Handler))
	}
	// The profile picker: behind the door, but before a profile is chosen.
	mux.Handle("GET /api/v1/profiles", auth.Middleware(d.Verifier, humansOnly(d, handleListProfiles(d))))
	mux.Handle("POST /api/v1/profiles/{id}/session", auth.Middleware(d.Verifier, humansOnly(d, handleStartSession(d))))
	mux.Handle("DELETE /api/v1/profiles/session", auth.Middleware(d.Verifier, humansOnly(d, handleEndSession(d))))
	mux.Handle("/api/v1/", auth.Middleware(d.Verifier, identify(d, withBox(d, protected))))
	if d.Hooks != nil {
		mux.HandleFunc("POST "+hooksPrefix+"{id}/{secret}", handleHook(d))
	}
	if d.MCP != nil {
		// Bearer tokens of kind mcp only (checked inside); the setting that
		// switches it on is checked inside as well.
		mux.Handle("/mcp", auth.Middleware(d.Verifier, d.MCP))
	}

	allowedHosts := func(r *http.Request) []string {
		v, err := d.Settings.Values(r.Context(), d.User)
		if err != nil {
			return nil
		}
		return append(v.AllowedHosts(), d.AllowedHosts...)
	}
	return httpx.RequestIDAndLogging(d.Logger, d.Now,
		httpx.HostCheck(allowedHosts,
			httpx.Gzip(csrfExceptMCP(httpx.CSRF(mux), mux)))), routes
}

// corePerms are the core routes' permissions beyond perm.Watch; the
// changing ones that every profile may use say so explicitly (a changing
// route without an entry would be admin-only).
var corePerms = map[string]perm.Perm{
	"PATCH /api/v1/settings":                                       perm.Watch, // per field: global ones need perm.SettingsGlobal (internal/settings)
	"PUT /api/v1/dashboard":                                        perm.Watch, // the profile's own
	"DELETE /api/v1/dashboard":                                     perm.Watch, // back to the role's template
	"GET /api/v1/dashboard/template":                               perm.Profiles,
	"PUT /api/v1/dashboard/template":                               perm.Profiles,
	"POST /api/v1/enrich/lookup":                                   perm.Watch, // a read with a body
	"POST /api/v1/dashboard/view":                                  perm.Watch, // a read with a body
	"POST /api/v1/plans/{id}/apply":                                perm.Watch, // the plan's creator, who needed the permission to plan it
	"POST /api/v1/notifications/read":                              perm.Watch,
	"POST /api/v1/notifications/clear":                             perm.Watch,
	"DELETE /api/v1/notifications/{id}":                            perm.Watch,
	"POST /api/v1/jobs/{id}/cancel":                                perm.Watch, // the job's owner, or perm.System
	"PUT /api/v1/profiles/me/pin":                                  perm.Watch,
	"PUT /api/v1/profiles/me/simple":                               perm.Watch,
	"PUT /api/v1/favourites":                                       perm.Watch,
	"POST /api/v1/push/test":                                       perm.System,
	"GET /api/v1/capabilities":                                     perm.System,
	"GET /api/v1/tokens":                                           perm.System,
	"POST /api/v1/tokens":                                          perm.System,
	"PATCH /api/v1/tokens/{id}":                                    perm.System,
	"POST /api/v1/proposals":                                       perm.Watch, // the capability's own permission is checked inside
	"POST /api/v1/proposals/{id}/withdraw":                         perm.Watch, // the token's own proposals
	"POST /api/v1/proposals/{id}/open":                             perm.Watch, // the capability's own permission is checked inside
	"POST /api/v1/proposals/{id}/confirm-rule":                     perm.AutomationManage,
	"DELETE /api/v1/proposals/{id}":                                perm.Watch, // the capability's own permission is checked inside
	"DELETE /api/v1/tokens/{id}":                                   perm.System,
	"GET /api/v1/ai/status":                                        perm.SettingsGlobal,
	"POST /api/v1/ai/test":                                         perm.SettingsGlobal,
	"GET /api/v1/assistant/status":                                 perm.AssistantUse,
	"POST /api/v1/assistant/ask":                                   perm.AssistantUse,
	"GET /api/v1/rules":                                            perm.AutomationManage,
	"POST /api/v1/rules":                                           perm.AutomationManage,
	"POST /api/v1/rules/dry-run":                                   perm.AutomationManage,
	"GET /api/v1/rules/{id}":                                       perm.AutomationManage,
	"PUT /api/v1/rules/{id}":                                       perm.AutomationManage,
	"DELETE /api/v1/rules/{id}":                                    perm.AutomationManage,
	"POST /api/v1/rules/{id}/stage":                                perm.AutomationManage,
	"POST /api/v1/rules/{id}/enabled":                              perm.AutomationManage,
	"GET /api/v1/rules/{id}/envelope":                              perm.AutomationManage,
	"POST /api/v1/rules/{id}/confirm-run":                          perm.AutomationManage,
	"POST /api/v1/rules/{id}/dry-run":                              perm.AutomationManage,
	"GET /api/v1/rules/{id}/runs":                                  perm.AutomationManage,
	"GET /api/v1/declarative-extensions":                           perm.ExtensionsManage,
	"GET /api/v1/declarative-extensions/{id}":                      perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/plan":                     perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/dry-run":                  perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/{id}/enabled/plan":        perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/{id}/remove/plan":         perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/{id}/secrets/{name}/plan": perm.ExtensionsManage,
	"POST /api/v1/declarative-extensions/{id}/webhook/plan":        perm.ExtensionsManage,
	"GET /api/v1/connectors":                                       perm.SettingsGlobal,
	"POST /api/v1/boxes/test":                                      perm.SettingsGlobal,
	"POST /api/v1/boxes/detect":                                    perm.SettingsGlobal,
	"POST /api/v1/boxes":                                           perm.SettingsGlobal,
	"PATCH /api/v1/boxes/{id}":                                     perm.SettingsGlobal,
	"POST /api/v1/boxes/{id}/remove/plan":                          perm.SettingsGlobal,
	"POST /api/v1/boxes/{id}/pair":                                 perm.SettingsGlobal,
	"DELETE /api/v1/boxes/{id}/pair":                               perm.SettingsGlobal,
	"POST /api/v1/boxes/{id}/wake":                                 perm.Control, // like the remote's power key
	"POST /api/v1/peer/code":                                       perm.SettingsGlobal,
	"POST /api/v1/profiles":                                        perm.Profiles,
	"PATCH /api/v1/profiles/{id}":                                  perm.Profiles,
	"DELETE /api/v1/profiles/{id}":                                 perm.Profiles,
}

// hubEnabledGuard answers 404 hub_disabled for a hub switched off in
// settings, so its routes behave as if it weren't installed.
func hubEnabledGuard(d Deps, hubID string, next http.Handler) http.Handler {
	if hubID == "" {
		return next // a route of no single hub (the library's stream)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := d.Settings.Values(r.Context(), d.User)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
			return
		}
		if !hub.Enabled(v, hubID) {
			httpx.WriteError(w, r, http.StatusNotFound, "hub_disabled", "this hub is disabled in settings")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serverTimeZone reports the box's own configured IANA zone (e.g.
// "Europe/Berlin"), for the per-user "box" display-zone mode (ROADMAP.md,
// "Time zones") — WebControl's API has no timezone field (confirmed,
// ARCHITECTURE.md), but /etc/localtime is a symlink to
// .../zoneinfo/<Area>/<City> on every Linux distribution (and macOS, useful
// for local dev) — that symlink target is the one place this is actually
// derivable without SSH. Empty on any error; callers fall back to the
// browser's own zone.
func serverTimeZone() string {
	return serverTimeZoneFrom(os.Getenv("TZ"), func() (string, error) { return os.Readlink("/etc/localtime") })
}

// serverTimeZoneFrom: a valid IANA name in TZ (also with the leading ":") wins, as it does for Go's time.Local, which
// every other place on the server uses (a container sets TZ while /etc/localtime points at Etc/UTC); then the link.
func serverTimeZoneFrom(tz string, readLink func() (string, error)) string {
	tz = strings.TrimPrefix(strings.TrimSpace(tz), ":")
	if tz != "" && tz != "Local" {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	target, err := readLink()
	if err != nil {
		return ""
	}
	const marker = "zoneinfo/"
	i := strings.LastIndex(target, marker)
	if i < 0 {
		return ""
	}
	return target[i+len(marker):]
}

// handleQR renders a QR code for the current origin as a PNG — used by the
// Enigma2 launcher plugin (docs/archive/V1_PLAN.md, WP8) so it needs no QR library
// and holds no logic of its own, and by the web UI's onboarding wizard.
// r.Host is exactly what a browser or the plugin already used to reach
// this server, so the code always points somewhere that actually works —
// unlike guessing an IP from the box's network interfaces, which could
// pick the wrong one on a multi-homed box (LAN + ZeroTier, see
// ARCHITECTURE.md). When the request came in on a loopback address and the
// box has no LAN address to name instead, the answer is 503 no_address, not
// a picture that would send the phone to itself.
func handleQR(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		content := originURL(r)
		// ?text= lets the TV's start page encode the household's own address (a reverse proxy); the same rule as
		// the setting tv.home.phoneUrl (internal/weburl): a real host, a valid port, not an address of the phone itself.
		t := strings.TrimSpace(r.URL.Query().Get("text"))
		if t != "" {
			u, err := weburl.Parse(t)
			if err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, "bad_request", "text: "+err.Error())
				return
			}
			content = u
		}
		// ?pair=<attempt> adds the pairing page and the code of that open attempt, in the fragment (the TV's pairing
		// dialog). The code is looked up here and never travels in a query, so no log of the loopback holds it. Only
		// the box's own plugin may ask, and nothing but the pairing page can be added.
		if a := r.URL.Query().Get("pair"); a != "" {
			if d.PairCode == nil || !loopbackRequest(r) {
				httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "only the box itself asks for the pairing picture")
				return
			}
			code, ok := d.PairCode(a)
			if !ok {
				httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such pairing attempt, or its code has run out")
				return
			}
			if content != "" {
				content = pairAddress(content, code)
			}
		}
		if content == "" {
			// no loopback picture: a phone would be sent to itself
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "no_address", "this box has no network address a phone can use (no route to the home network, or several to choose from)")
			return
		}
		size := 256 // the launcher's widget is 260 px; the TV asks for a bigger one with ?size=
		if q := r.URL.Query().Get("size"); q != "" {
			n, err := strconv.Atoi(q)
			if err != nil || n < 128 || n > 1024 {
				httpx.WriteError(w, r, http.StatusBadRequest, "bad_request", "size must be 128 to 1024")
				return
			}
			size = n
		}
		png, err := qrcode.Encode(content, qrcode.Medium, size)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not generate the QR code")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store") // the box's address can change (DHCP); never cache a stale one
		w.Write(png)
	}
}

// originURL is the address a phone can use to open this DreamHub: the one
// the request came in on, with the box's LAN address in place of a
// loopback one (the TV plugin asks through 127.0.0.1). "" when the request
// came in on a loopback address and the box has no address to name instead:
// a phone cannot open the box's own loopback, so there is no address.
func originURL(r *http.Request) string {
	scheme := "http"
	// Behind a TLS-terminating reverse proxy (a household domain with
	// HTTPS) DreamHub itself sees plain HTTP; the proxy says so.
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	h := reachableHost(r.Host)
	if h == "" {
		return ""
	}
	return scheme + "://" + h
}

// LANHostPort is this machine's LAN address with the port of listenAddr
// (":8765"), or "" when the box has no address to name.
func LANHostPort(listenAddr string) string {
	_, port, err := net.SplitHostPort(listenAddr)
	if err != nil || port == "" {
		return ""
	}
	return reachableHost("127.0.0.1:" + port)
}

// The two questions about the machine's network, as variables so a test can answer them.
var (
	// routeSource: the local address the kernel would use to reach the LAN. Dialing UDP sends nothing.
	routeSource = func() (net.IP, error) {
		c, err := net.Dial("udp", "192.0.2.1:9")
		if err != nil {
			return nil, err
		}
		defer c.Close()
		lan, ok := c.LocalAddr().(*net.UDPAddr)
		if !ok {
			return nil, errors.New("no UDP address")
		}
		return lan.IP, nil
	}
	interfaceAddrs = net.InterfaceAddrs
)

// usableForPhone: an address a phone on the home network could in principle reach.
func usableForPhone(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() && !ip.IsMulticast()
}

// lanIP is this machine's address in the home network, or nil. Preferred: the address the kernel routes
// to the LAN with. A box with no default route (a LAN without a gateway, no internet) has none to
// name, so the one private IPv4 address among its interfaces is used; with two or more (LAN and
// Wi-Fi, a Docker bridge) it is ambiguous and nothing is named rather than a guess.
func lanIP() net.IP {
	if ip, err := routeSource(); err == nil && usableForPhone(ip) {
		return ip
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return nil
	}
	var found net.IP
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || !ip.IsPrivate() || !usableForPhone(ip) {
			continue
		}
		if found != nil && !found.Equal(ip) {
			return nil // ambiguous
		}
		found = ip
	}
	return found
}

// reachableHost swaps a loopback host (the TV plugin calls 127.0.0.1) for the
// box's LAN address, since a phone can't reach the box's own loopback. A host
// that is not loopback is returned as it is; for a loopback one with no LAN
// address to name the answer is "" (never the loopback again).
func reachableHost(host string) string {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, ""
	}
	h = strings.Trim(h, "[]")
	if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return host
	}
	lan := lanIP()
	if lan == nil {
		return ""
	}
	if port == "" {
		return lan.String()
	}
	return net.JoinHostPort(lan.String(), port)
}

func handleHealth(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{
			"status":     "ok",
			"version":    Version,
			"lanAddress": d.LANAddress,
			// The address a phone can use (the TV plugin shows it under its QR code).
			"address": originURL(r),
			// Server time in UTC, so clients can warn when the box clock is off
			// (CONCEPT.md, "Time zones").
			"time":           d.Now().UTC().Format(time.RFC3339),
			"serverTimeZone": serverTimeZone(),
		})
	}
}

// handleWhoami reports the request's profile and what it may do. Protected
// (behind auth), so it doubles as a credentials check: the web UI's login
// screen submits a username/password as a Basic Auth header here and
// treats 200 as success, 401 as a wrong password (see
// frontend/src/composables/useAuth.ts); a 401 profile_required means the
// door opened and a profile must be picked next.
func handleWhoami(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := current(r)
		_, single, _ := d.Profiles.Single(r.Context())
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"id":          me.ID,
			"username":    me.Name,
			"role":        string(me.Role),
			"color":       me.Color,
			"hasPin":      me.HasPin(),
			"simple":      me.Simple,
			"permissions": perm.For(me).List(),
			// Whether this household picks profiles at all (else there's
			// nothing to switch to and no "switch profile" menu entry).
			"profiles":  !single,
			"container": d.Container,
		})
	}
}

func handleDeviceInfo(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, err := d.WebControl.DeviceInfo(r.Context())
		if err != nil {
			d.Logger.Error("deviceinfo failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, info)
	}
}

// handleTunerSignal: the reception of the tuner showing the current
// channel. {available: false} when the box has no such call; signal is
// null when it gives no numbers (standby, no tuner in use).
func handleTunerSignal(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := d.WebControl.TunerSignal(r.Context())
		switch {
		case errors.Is(err, webcontrol.ErrNotFound):
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "signal": nil})
		case err != nil:
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": true, "signal": s})
		}
	}
}

func handleGetSettings(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, err := d.Settings.View(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("settings view failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load settings")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"sections": view})
	}
}

func handlePatchSettings(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Values map[string]json.RawMessage `json:"values"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Values == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"values": {"<key>": <value>, ...}}`)
			return
		}
		if err := d.Settings.Update(r.Context(), current(r), body.Values); err != nil {
			if verr, ok := settings.IsValidation(err); ok {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "one or more settings are invalid; nothing was saved", verr.Fields)
				return
			}
			d.Logger.Error("settings update failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save settings")
			return
		}
		view, err := d.Settings.View(r.Context(), current(r))
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "saved, but could not reload settings")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"sections": view})
	}
}

// hubStatuses evaluates every hub for the current user.
func hubStatuses(d Deps, r *http.Request) ([]hub.Status, settings.Values, error) {
	v, err := d.Settings.Values(r.Context(), current(r))
	if err != nil {
		return nil, nil, err
	}
	reports := d.Connectors.Reports(r.Context(), v, d.Settings.Version())
	statuses := d.Hubs.StatusesFor(r.Context(), v, reports)
	recordStatusTransitions(d, r, statuses)
	return statuses, v, nil
}

// recordStatusTransitions writes any hub status change (internal/hub's
// StatusWatcher) to the change log, with no owning user — that's how a
// system-detected event is told apart from one a user made (see
// internal/store's ChangeEntry). Best-effort: a logging failure here must
// never break the request that happened to notice the transition.
func recordStatusTransitions(d Deps, r *http.Request, statuses []hub.Status) {
	if d.Watcher == nil || d.Store == nil {
		return
	}
	for _, t := range d.Watcher.DiffBox(box.Key(r.Context()), statuses) {
		detail, _ := json.Marshal(map[string]any{"hub": t.HubID, "from": t.From, "to": t.To})
		if err := d.Store.AppendChange(r.Context(), store.ChangeEntry{
			Action: "hub.statusChanged", Summary: t.Summary(), Detail: detail,
		}); err != nil {
			d.Logger.Error("recording hub status transition failed", "requestId", httpx.RequestID(r.Context()), "error", err)
		}
	}
}

func handleNavigation(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		statuses, v, err := hubStatuses(d, r)
		if err != nil {
			d.Logger.Error("navigation failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not build navigation")
			return
		}
		if d.NavHidden != nil {
			for i := range statuses {
				if d.NavHidden(r.Context(), statuses[i].ID) {
					statuses[i].Hidden = true
				}
			}
		}
		nav := d.Hubs.Navigation(statuses, perms(r), "")
		if d.Boxes != nil {
			reports := d.Connectors.Reports(r.Context(), v, d.Settings.Version())
			nav.Box = &hub.BoxInfo{ID: box.Key(r.Context()), Full: d.Boxes.Full(r.Context()), Capabilities: d.Boxes.Capabilities(r.Context(), reports)}
		}
		httpx.WriteJSON(w, http.StatusOK, nav)
	}
}

// handleHubs is the diagnostics view: every hub the user may see, including
// disabled ones, with status, problems and requirements.
func handleHubs(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		statuses, _, err := hubStatuses(d, r)
		if err != nil {
			d.Logger.Error("hub status failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not evaluate hubs")
			return
		}
		visible := make([]hub.Status, 0, len(statuses))
		for _, s := range statuses {
			if hub.Visible(s.Perm, perms(r)) {
				visible = append(visible, s)
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"hubs": visible})
	}
}

func handleConnectors(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := d.Settings.Values(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("connector status failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not evaluate connectors")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"connectors": d.Connectors.SortedReports(r.Context(), v, d.Settings.Version())})
	}
}

// handleGetDashboard returns the current user's dashboard layout,
// reconciled against the built-in tile catalog (internal/dashboard).
func handleGetDashboard(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		layout, err := d.Dashboard.Get(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("dashboard get failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load the dashboard")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, layout)
	}
}

// handlePutDashboard saves the dashboard layout directly — no
// preview-and-confirm step, same exception as DreamHub's own settings
// (PRINCIPLES.md): this changes the app's own state, not the device.
func handlePutDashboard(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body dashboard.Layout
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"tiles": [{"type", "width", "hidden"}, ...]}`)
			return
		}
		layout, err := d.Dashboard.Save(r.Context(), current(r), body)
		if err != nil {
			if errors.Is(err, dashboard.ErrInvalidTile) {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_tile", err.Error())
				return
			}
			d.Logger.Error("dashboard save failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the dashboard")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, layout)
	}
}

// handleResetDashboard drops the profile's own start page, back to its
// role's template (docs/archive/PROFILES_PLAN.md, P4).
func handleResetDashboard(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		layout, err := d.Dashboard.Reset(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("dashboard reset failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not reset the dashboard")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, layout)
	}
}

// handleGetDashboardTemplate returns the viewers' start page, as an admin
// designs it.
func handleGetDashboardTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		layout, err := d.Dashboard.Template(r.Context())
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load the template")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, layout)
	}
}

func handlePutDashboardTemplate(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body dashboard.Layout
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"tiles": [...]}`)
			return
		}
		layout, err := d.Dashboard.SaveTemplate(r.Context(), current(r), body)
		if errors.Is(err, dashboard.ErrInvalidTile) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_tile", err.Error())
			return
		}
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the template")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, layout)
	}
}

// handleSearch queries every registered hub search provider (internal/hub,
// "The hub contract") for hubs the current user can currently see —
// CONCEPT.md, "Global search". An empty or missing q returns no results
// rather than erroring.
func handleSearch(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": []hub.SearchResult{}})
			return
		}
		// limit is how many results one hub may contribute: the palette
		// takes the default, the search page asks for more.
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		v, err := d.Settings.Values(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("search failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not search")
			return
		}
		reports := d.Connectors.Reports(r.Context(), v, d.Settings.Version())
		// fast=1: a short time limit per hub; the hubs that missed it are
		// named in "late", to be asked again with hubs=<ids> (the palette
		// shows the quick hubs first and adds a slow one when it answers).
		opt := hub.SearchOptions{PerHub: limit}
		fast := r.URL.Query().Get("fast") == "1"
		if fast {
			opt.Budget = hub.SearchFastBudget
		}
		if ids := r.URL.Query().Get("hubs"); ids != "" {
			opt.Only = strings.Split(ids, ",")
		}
		results, late := d.Hubs.SearchWith(r.Context(), v, reports, perms(r), q, opt)
		// counts are per area over everything found; area narrows the list
		// (old callers send neither and get the same answer plus counts).
		counts := hub.AreaCounts(results)
		results = hub.InArea(results, r.URL.Query().Get("area"))
		out := map[string]any{"results": results, "counts": counts}
		if fast {
			if late == nil {
				late = []string{}
			}
			out["late"] = late
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

// handleViewSources lists the view sources custom dashboard tiles can use
// right now (internal/hub/view.go) — only hubs the user can currently see.
func handleViewSources(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := d.Settings.Values(r.Context(), current(r))
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load settings")
			return
		}
		reports := d.Connectors.Reports(r.Context(), v, d.Settings.Version())
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": d.Hubs.ViewSources(v, reports, perms(r))})
	}
}

// viewBody is a custom tile's criteria, evaluated for display (a saved
// tile) or for the builder's live preview. Read-only despite the POST: the
// criteria are structured, not a query string.
type viewBody struct {
	Source string        `json:"source"`
	Query  hub.ViewQuery `json:"query"`
	// TimeZone is the zone "from 20:15" means (the user's display zone);
	// UTC when empty or unknown.
	TimeZone string `json:"timeZone"`
}

func handleView(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body viewBody
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Source == "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"source", "query", "timeZone"}`)
			return
		}
		loc := time.UTC
		if body.TimeZone != "" {
			if l, err := time.LoadLocation(body.TimeZone); err == nil {
				loc = l
			}
		}
		v, err := d.Settings.Values(r.Context(), current(r))
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load settings")
			return
		}
		reports := d.Connectors.Reports(r.Context(), v, d.Settings.Version())
		res, err := d.Hubs.View(r.Context(), v, reports, perms(r), body.Source, body.Query, d.Now(), loc)
		switch {
		case errors.Is(err, hub.ErrUnknownSource):
			httpx.WriteError(w, r, http.StatusNotFound, "unknown_source", "no hub offers this source")
		case errors.Is(err, hub.ErrSourceUnavailable):
			httpx.WriteError(w, r, http.StatusConflict, "source_unavailable", "this source's hub is disabled or unavailable")
		case err != nil:
			httpx.WriteError(w, r, http.StatusBadGateway, "source_failed", "the source could not be read")
		default:
			httpx.WriteJSON(w, http.StatusOK, res)
		}
	}
}

// capabilityView is one catalog entry as the Connections tab shows it: no
// functions, no schemas (those are for models and are in the golden file).
type capabilityView struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Hub         string `json:"hub"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Sensitive   bool   `json:"sensitive"`
}

// handleCapabilityCatalog lists what an assistant token can be given.
func handleCapabilityCatalog(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := []capabilityView{}
		if d.Capabilities != nil {
			for _, e := range d.Capabilities.List() {
				out = append(out, capabilityView{ID: e.ID, Kind: string(e.Kind), Hub: e.Hub, Title: e.Title,
					Description: e.Description, Sensitive: e.Sensitive})
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"capabilities": out})
	}
}

// handleListTokens lists the current user's API tokens — never the secret
// itself (internal/apitoken).
func handleListTokens(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokens, err := d.Tokens.List(r.Context(), current(r))
		if err != nil {
			d.Logger.Error("listing tokens failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not list tokens")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
	}
}

// handleCreateToken generates a new API token and returns its secret once
// (PRINCIPLES.md: a separate, revocable credential for app/API clients).
func handleCreateToken(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name    string    `json:"name"`
			Kind    string    `json:"kind"`
			Allowed *[]string `json:"allowed"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name": "...", "kind": "api"|"mcp"|"agent", "allowed": ["capability.id", ...]}`)
			return
		}
		kind := apitoken.Kind(body.Kind)
		if body.Kind == "" {
			kind = apitoken.KindAPI
		}
		var allowed []string
		switch {
		case !kind.Valid():
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "unknown token kind",
				map[string]httpx.FieldError{"kind": {Code: "invalid"}})
			return
		case kind == apitoken.KindAPI:
			if body.Allowed != nil {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "an api token has no allow-list",
					map[string]httpx.FieldError{"allowed": {Code: "not_allowed"}})
				return
			}
		case body.Allowed != nil:
			allowed = *body.Allowed
			if bad := unknownCapabilities(d, allowed); bad != "" {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "unknown capability "+bad,
					map[string]httpx.FieldError{"allowed": {Code: "unknown_capability"}})
				return
			}
		default:
			allowed = defaultAllowed(d)
		}
		created, err := d.Tokens.CreateKind(r.Context(), current(r), body.Name, kind, allowed)
		if err != nil {
			if errors.Is(err, apitoken.ErrNameRequired) {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "a name is required",
					map[string]httpx.FieldError{"name": {Code: "required"}})
				return
			}
			if errors.Is(err, apitoken.ErrNameTooLong) {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "the name is too long",
					map[string]httpx.FieldError{"name": {Code: "too_long"}})
				return
			}
			if errors.Is(err, apitoken.ErrNameTaken) {
				httpx.WriteError(w, r, http.StatusConflict, "token_name_taken", "a connection with this name exists; choose another")
				return
			}
			if errors.Is(err, apitoken.ErrInvalidAllowed) {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "too many capabilities",
					map[string]httpx.FieldError{"allowed": {Code: "too_many"}})
				return
			}
			d.Logger.Error("creating token failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not create the token")
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, created)
	}
}

// unknownCapabilities returns the first id that is not a read, plan or
// event capability in the catalog, or "".
func unknownCapabilities(d Deps, ids []string) string {
	for _, id := range ids {
		if d.Capabilities == nil {
			return id
		}
		if _, ok := d.Capabilities.Get(strings.TrimSpace(id)); !ok {
			return id
		}
	}
	return ""
}

// defaultAllowed is a new assistant token's reach: every read and plan
// capability that is not sensitive. Sensitive ones are ticked per token.
func defaultAllowed(d Deps) []string {
	if d.Capabilities == nil {
		return []string{}
	}
	return d.Capabilities.DefaultAllowed()
}

// handleUpdateToken replaces an assistant token's allow-list.
func handleUpdateToken(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
			return
		}
		var body struct {
			Allowed         *[]string `json:"allowed"`
			NotifyProposals *bool     `json:"notifyProposals"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || (body.Allowed == nil && body.NotifyProposals == nil) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"allowed": ["capability.id", ...]} and/or {"notifyProposals": true|false}`)
			return
		}
		if body.Allowed != nil {
			if bad := unknownCapabilities(d, *body.Allowed); bad != "" {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "unknown capability "+bad,
					map[string]httpx.FieldError{"allowed": {Code: "unknown_capability"}})
				return
			}
		}
		var t apitoken.Token
		if body.Allowed != nil {
			t, err = d.Tokens.SetAllowed(r.Context(), current(r), id, *body.Allowed)
		}
		if err == nil && body.NotifyProposals != nil {
			t, err = d.Tokens.SetNotifyProposals(r.Context(), current(r), id, *body.NotifyProposals)
		}
		switch {
		case errors.Is(err, store.ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "token_not_found", "no such token")
		case errors.Is(err, apitoken.ErrInvalidAllowed), errors.Is(err, apitoken.ErrInvalidKind):
			field := "allowed"
			if body.Allowed == nil {
				field = "notifyProposals" // the only thing the caller sent
			}
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "this token has no allow-list or no inbox notification, or the list is too long",
				map[string]httpx.FieldError{field: {Code: "invalid"}})
		case err != nil:
			d.Logger.Error("updating token failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not update the token")
		default:
			httpx.WriteJSON(w, http.StatusOK, t)
		}
	}
}

// handleDeleteToken revokes a token; 404 if it doesn't exist or belongs to
// another user (never distinguished in the response, so one user can't
// probe another's token IDs).
func handleDeleteToken(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
			return
		}
		if err := d.Tokens.Revoke(r.Context(), current(r), id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httpx.WriteError(w, r, http.StatusNotFound, "token_not_found", "no such token")
				return
			}
			d.Logger.Error("revoking token failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not revoke the token")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleApplyPlan executes a previewed plan — the second of the two steps of
// every change (PRINCIPLES.md, "Preview and confirm").
func handleApplyPlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Also checked at the door (identify); this is the line that stays
		// true if a route is ever mounted elsewhere.
		if k := apitoken.Kind(httpx.TokenKind(r.Context())); k != "" && !k.CanApply() {
			httpx.WriteError(w, r, http.StatusForbidden, codeTokenCannotApply, "this token cannot apply a plan; a person applies it in DreamHub")
			return
		}
		res, err := d.Plans.Apply(r.Context(), current(r), r.PathValue("id"))
		var failure *plan.Failure
		switch {
		case err == nil:
			if d.Proposals != nil {
				d.Proposals.Applied(r.Context(), current(r), res.PlanID)
			}
			httpx.WriteJSON(w, http.StatusOK, res)
		case errors.Is(err, plan.ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "plan_not_found", "plan not found, expired or already used; preview again")
		case errors.Is(err, plan.ErrNotOwner):
			httpx.WriteError(w, r, http.StatusForbidden, "plan_forbidden", "this plan belongs to another user")
		case errors.Is(err, plan.ErrPermissionLost):
			httpx.WriteError(w, r, http.StatusForbidden, "plan_forbidden", "this profile may no longer do this")
		case errors.Is(err, plan.ErrStale):
			httpx.WriteError(w, r, http.StatusConflict, "plan_stale", "the state changed since the preview; nothing was done, preview again")
		case errors.Is(err, webcontrol.ErrWritesDisabled):
			httpx.WriteError(w, r, http.StatusConflict, "writes_disabled", "changes to the box are disabled (DREAMHUB_ENABLE_DEVICE_WRITES=0)")
		case errors.As(err, &failure):
			d.Logger.Warn("plan apply refused", "requestId", httpx.RequestID(r.Context()), "code", failure.Code, "error", err)
			httpx.WriteErrorDetails(w, r, failure.Status, failure.Code, failure.Message, failure.Details)
		case errors.Is(err, webcontrol.ErrUnauthorized):
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unauthorized", "WebControl asked for credentials; set them in Settings → WebControl")
		default:
			d.Logger.Error("plan apply failed", "requestId", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, http.StatusBadGateway, "apply_failed", "the change could not be applied")
		}
	}
}

// isTunerScan is a network tuner's POST /feeds/<key>/lineup.post (docs/archive/PLAN_FEEDS.md,
// X6): a server that cannot send DreamHub's header asks for a channel scan,
// which changes nothing (the handler only answers 200 for a feed's key).
func isTunerScan(r *http.Request) bool {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/feeds/") {
		return false
	}
	rest := strings.TrimPrefix(r.URL.Path, "/feeds/")
	key, file, ok := strings.Cut(rest, "/")
	return ok && key != "" && file == "lineup.post"
}

// csrfExceptMCP lets /mcp and the webhook URLs past the CSRF header check. The CSRF check exists
// because a browser attaches Basic Auth credentials on its own; /mcp accepts
// only an explicit bearer token, which a foreign web page can neither read nor
// send, and refuses a request whose Origin is not its own host.
func csrfExceptMCP(checked, plain http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" || (r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, hooksPrefix)) ||
			isTunerScan(r) {
			plain.ServeHTTP(w, r)
			return
		}
		checked.ServeHTTP(w, r)
	})
}

// loopbackRequest: the box's own plugin asks, directly and not through a reverse proxy.
func loopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, k := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if r.Header.Get(k) != "" {
			return false
		}
	}
	return true
}

// pairAddress is the address the phone opens for a pairing code: the pairing page, the code in the fragment.
func pairAddress(origin, code string) string {
	return strings.TrimRight(origin, "/") + "/pair#code=" + url.QueryEscape(code)
}
