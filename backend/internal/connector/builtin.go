package connector

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/autotimer"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// IDs of the built-in connectors.
const (
	IDAutoTimer      = "autotimer"
	IDWebControl     = "webcontrol"
	IDSerienRecorder = "serienrecorder"
	IDTMDB           = "tmdb"
	IDOpenAI         = "openai"
	IDTVmaze         = "tvmaze"
	IDOMDb           = "omdb"
	IDFanart         = "fanart"
	IDPush           = "push"
	IDPlex           = "plex"
	IDJellyfin       = "jellyfin"
	IDJellyseerr     = "jellyseerr"
)

// Setting keys owned by connectors.
const (
	KeyTMDBAPIKey = "tmdb.apiKey"
	// KeyTMDBEnrich turns enrichment (posters, ratings, overviews for the
	// titles on screen, internal/enrich) on or off; with it off, TMDB is
	// only asked on an explicit rename suggestion.
	KeyTMDBEnrich = "tmdb.enrich"
	// KeyTMDBPictures decides alone whether a picture that is not stored on the
	// box may be fetched from TMDB's image server: "on", "off", or "auto" (the
	// default: on, unless "Load pictures, ratings and overviews" was switched off).
	KeyTMDBPictures = "tmdb.pictures"
	// KeyLibraryPluginData: use what other plugins on this receiver already know about titles
	// (EventDataManager, DreamMediaInfo): read only, in memory, on the receiver DreamHub runs on.
	KeyLibraryPluginData = "library.pluginData"
	// KeyTVmazeEnabled switches the TVmaze connector (episode lists for
	// SeriesHub's "missing episodes"); it sends followed series' names to
	// TVmaze, so it can be turned off.
	KeyTVmazeEnabled = "tvmaze.enabled"
	// KeyOMDbAPIKey: OMDb's free key, for Rotten Tomatoes, IMDb and
	// Metacritic ratings; KeyFanartAPIKey: fanart.tv's, for title logos.
	// Both optional, both only asked for a title's detail view.
	KeyOMDbAPIKey   = "omdb.apiKey"
	KeyFanartAPIKey = "fanart.apiKey"
	// Push notifications through ntfy (internal/push): where to publish,
	// and which events go out.
	KeyPushServer            = "push.server"
	KeyPushTopic             = "push.topic"
	KeyPushToken             = "push.token"
	KeyPushRecordingStarted  = "push.events.recordingStarted"
	KeyPushRecordingFinished = "push.events.recordingFinished"
	KeyPushDisk              = "push.events.disk"
	KeyPushConflict          = "push.events.conflict"
	KeyPushMissingEpisode    = "push.events.missingEpisode"
	KeyPushService           = "push.events.service"
	// Plex (internal/plex): the server's address and token — usually set
	// by signing in with a code at plex.tv/link (PlexHub), or by hand —
	// which libraries to show (comma-separated IDs, empty = every film and
	// series library), whether films may be played on the box, and the
	// identifier DreamHub signs in to Plex with (made once).
	KeyPlexURL       = "plex.url"
	KeyPlexToken     = "plex.token"
	KeyPlexLibraries = "plex.libraries"
	KeyPlexPlayOnBox = "plex.playOnBox"
	KeyPlexClientID  = "plex.clientId"
	// KeyPlexFallbackURLs: the server's other addresses (comma-separated),
	// tried in order when plex.url doesn't answer — filled in at sign-in
	// from plex.tv's list (the LAN one first), or typed.
	KeyPlexFallbackURLs = "plex.fallbackUrls"
	// Jellyfin / Emby (internal/jellyfin), one connector: the server's
	// address, an API key (secret), the server account whose watched state is
	// read and written, the dialect ("jellyfin", "emby" or empty = detected
	// on the first connection and then stored here), which libraries to show
	// (comma-separated ids, empty = every film and series library) and
	// whether films may be played on the box.
	KeyJellyfinURL       = "jellyfin.url"
	KeyJellyfinAPIKey    = "jellyfin.apiKey"
	KeyJellyfinUserID    = "jellyfin.userId"
	KeyJellyfinKind      = "jellyfin.kind"
	KeyJellyfinLibraries = "jellyfin.libraries"
	KeyJellyfinPlayOnBox = "jellyfin.playOnBox"
	// Jellyseerr / Overseerr (internal/jellyseerr), optional: the request
	// manager's address and API key. A request starts a download elsewhere.
	KeyJellyseerrURL    = "jellyseerr.url"
	KeyJellyseerrAPIKey = "jellyseerr.apiKey"
	// The AI settings (docs/archive/assistant/UX_PLAN.md, U1): one provider for
	// Recommendations, name suggestions, package explanations and the
	// Assistant. ai.openai.apiKey is the OpenAI key (and the optional key of
	// an own server); ai.openai.model, ai.provider and ai.dailyLimit are
	// gone (aichat.Migrate carries the model over).
	KeyOpenAIAPIKey  = "ai.openai.apiKey"
	KeyChatProvider  = "ai.chat.provider"
	KeyChatBaseURL   = "ai.chat.baseUrl"
	KeyChatModel     = "ai.chat.model"
	KeyClaudeAPIKey  = "ai.claude.apiKey"
	KeyAIDailyTokens = "ai.dailyTokens"
	// The built-in agent (internal/agent): capabilities it may use
	// (comma-separated ids; empty = every read and plan capability that is
	// not sensitive) and its token budget per question.
	KeyAgentAllowed        = "ai.agent.allowed"
	KeyAgentQuestionTokens = "ai.agent.questionTokens"

	// Optional credentials for WebControl (and every plugin API behind it,
	// e.g. SerienRecorder's). Only needed when the box enforces auth for
	// DreamHub's requests — see ARCHITECTURE.md, "WebControl auth for a
	// backend on the box itself".
	KeyWebControlUsername = "webcontrol.username"
	KeyWebControlPassword = "webcontrol.password"
)

// --- WebControl -----------------------------------------------------------

// WebControl is the connector to the box's own `/web/*` API.
type WebControl struct{ Client webcontrol.Client }

func (WebControl) ID() string   { return IDWebControl }
func (WebControl) Name() string { return "WebControl" }
func (WebControl) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "webcontrol",
		Label: "settings.webcontrol",
		Tab:   settings.TabGeneral,
		Fields: []settings.Field{
			// The box's own login (usually root). Stored as a secret, not a
			// bcrypt hash: DreamHub has to send it, not verify it.
			{Key: KeyWebControlUsername, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.webcontrol.username", Default: ""},
			{Key: KeyWebControlPassword, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.webcontrol.password"},
		},
	}}
}
func (w WebControl) Check(ctx context.Context, _ settings.Values) Report {
	if _, err := w.Client.DeviceInfo(ctx); errors.Is(err, webcontrol.ErrUnauthorized) {
		return authRequired("WebControl")
	} else if err != nil {
		return Report{State: Unreachable, Problem: &status.Problem{
			Code:   status.CodeConnectorUnreachable,
			Params: map[string]any{"connector": "WebControl"},
			Fix:    status.FixCheckBoxConnection,
		}}
	}
	return Report{State: OK}
}

// --- SerienRecorder -------------------------------------------------------

// SerienRecorder talks to SerienRecorder's own web interface API
// (internal/serienrecorder), confirmed reachable live 2026-09-24 (issue
// #10, ARCHITECTURE.md) — a real reachability check, the same shape as
// WebControl's, not the placeholder "not implemented" this used to be.
type SerienRecorder struct {
	Client serienrecorder.Client
	Mock   bool
}

func (SerienRecorder) ID() string                   { return IDSerienRecorder }
func (SerienRecorder) Name() string                 { return "SerienRecorder" }
func (SerienRecorder) Settings() []settings.Section { return nil }
func (s SerienRecorder) Check(ctx context.Context, _ settings.Values) Report {
	if s.Mock {
		return Report{State: OK}
	}
	// markers is read from the plugin's local database; info would ask the
	// plugin's internet server inside enigma2's main thread on every check
	// (see serienrecorder.HTTPClient.Info).
	if _, err := s.Client.Markers(ctx); errors.Is(err, serienrecorder.ErrNotInstalled) {
		return notInstalled("SerienRecorder")
	} else if errors.Is(err, serienrecorder.ErrUnauthorized) {
		return authRequired("SerienRecorder")
	} else if err != nil {
		return Report{State: Unreachable, Problem: &status.Problem{
			Code:   status.CodeConnectorUnreachable,
			Params: map[string]any{"connector": "SerienRecorder"},
			Fix:    status.FixCheckBoxConnection,
		}}
	}
	return Report{State: OK}
}

// --- AutoTimer ------------------------------------------------------------

// AutoTimer is the optional AutoTimer plugin's web API. No hub *requires*
// it: TimerHub just shows or hides its AutoTimer section, so a box without
// the plugin (a normal setup) doesn't get a permanent "degraded" warning.
// The state still shows up under Diagnostics/connectors.
type AutoTimer struct{ Client autotimer.Client }

func (AutoTimer) ID() string                   { return IDAutoTimer }
func (AutoTimer) Name() string                 { return "AutoTimer" }
func (AutoTimer) Settings() []settings.Section { return nil }
func (a AutoTimer) Check(ctx context.Context, _ settings.Values) Report {
	if a.Client == nil {
		return notInstalled("AutoTimer")
	}
	_, err := a.Client.List(ctx)
	switch {
	case errors.Is(err, autotimer.ErrNotInstalled):
		return notInstalled("AutoTimer")
	case errors.Is(err, autotimer.ErrUnauthorized):
		return authRequired("AutoTimer")
	case err != nil:
		return Report{State: Unreachable, Problem: &status.Problem{
			Code:   status.CodeConnectorUnreachable,
			Params: map[string]any{"connector": "AutoTimer"},
			Fix:    status.FixCheckBoxConnection,
		}}
	}
	return Report{State: OK}
}

func notInstalled(plugin string) Report {
	return Report{State: NotInstalled, Problem: &status.Problem{
		Code:      status.CodeConnectorNotInstalled,
		Params:    map[string]any{"connector": plugin},
		Fix:       status.FixInstallPlugin,
		FixParams: map[string]any{"plugin": plugin},
	}}
}

// --- Plex -----------------------------------------------------------------

// Plex is a Plex Media Server (internal/plex). Optional; the server is
// often not always on, so "unreachable" only degrades PlexHub, which keeps
// showing its cache (hub.Requirement.Cached).
type Plex struct{ Client plex.Client }

func (Plex) ID() string   { return IDPlex }
func (Plex) Name() string { return "Plex" }
func (Plex) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "plex",
		Label: "settings.plex",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyPlexURL, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.plex.url", Default: ""},
			{Key: KeyPlexFallbackURLs, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.plex.fallbackUrls", Default: ""},
			{Key: KeyPlexToken, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.plex.token"},
			{Key: KeyPlexPlayOnBox, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.plex.playOnBox", Default: true},
			{Key: KeyPlexLibraries, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.plex.libraries", Default: "", Hidden: true},
			{Key: KeyPlexClientID, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.plex.clientId", Default: "", Hidden: true},
		},
		Check: func(v settings.Values) map[string]settings.FieldError {
			errs := map[string]settings.FieldError{}
			if u := v.String(KeyPlexURL); u != "" && !httpURL(u) {
				errs[KeyPlexURL] = settings.FieldError{Code: settings.ErrInvalidURL}
			}
			for _, u := range PlexFallbackURLs(v.String(KeyPlexFallbackURLs)) {
				if !httpURL(u) {
					errs[KeyPlexFallbackURLs] = settings.FieldError{Code: settings.ErrInvalidURL}
				}
			}
			if len(errs) == 0 {
				return nil
			}
			return errs
		},
	}}
}

// PlexFallbackURLs splits plex.fallbackUrls into addresses, without a
// trailing slash.
func PlexFallbackURLs(raw string) []string {
	var out []string
	for _, u := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		out = append(out, strings.TrimRight(u, "/"))
	}
	return out
}

func httpURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.Hostname() == "" {
		return false
	}
	// A name and password in the address would be shown in every read of the
	// setting (the key fields are the place for secrets); a port must be one.
	if p.User != nil {
		return false
	}
	if port := p.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

func (p Plex) Check(ctx context.Context, v settings.Values) Report {
	if v.String(KeyPlexURL) == "" || v.String(KeyPlexToken) == "" {
		return notConfigured("Plex", "plex")
	}
	// Any of the server's addresses will do: PlexHub switches to the one
	// that answers.
	var err error
	for _, u := range append([]string{v.String(KeyPlexURL)}, PlexFallbackURLs(v.String(KeyPlexFallbackURLs))...) {
		if _, err = p.Client.Server(ctx, plex.Conn{URL: u, Token: v.String(KeyPlexToken)}); !errors.Is(err, plex.ErrUnreachable) {
			break
		}
	}
	switch {
	case errors.Is(err, plex.ErrUnauthorized):
		return Report{State: NotConfigured, Problem: &status.Problem{
			Code: status.CodeConnectorAuthRequired, Params: map[string]any{"connector": "Plex"},
			Fix: status.FixConfigureInSettings, FixParams: map[string]any{"section": "plex"},
		}}
	case err != nil:
		return Report{State: Unreachable, Problem: &status.Problem{
			Code: status.CodeConnectorUnreachable, Params: map[string]any{"connector": "Plex"},
			Fix: "fix.plexOffline",
		}}
	}
	return Report{State: OK}
}

// --- Jellyfin / Emby ---------------------------------------------------------

// Jellyfin is a Jellyfin or Emby server (internal/jellyfin). Optional and
// often not always on, like Plex: "unreachable" only degrades its hub,
// which keeps showing its cache.
type Jellyfin struct{ Client jellyfin.Client }

func (Jellyfin) ID() string   { return IDJellyfin }
func (Jellyfin) Name() string { return "Jellyfin / Emby" }
func (Jellyfin) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "jellyfin",
		Label: "settings.jellyfin",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyJellyfinURL, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.url", Default: ""},
			{Key: KeyJellyfinAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.apiKey"},
			{Key: KeyJellyfinUserID, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.userId", Default: "", Hidden: true},
			{Key: KeyJellyfinKind, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.kind", Default: "", Hidden: true},
			{Key: KeyJellyfinPlayOnBox, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.playOnBox", Default: true},
			{Key: KeyJellyfinLibraries, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.jellyfin.libraries", Default: "", Hidden: true},
		},
		Check: func(v settings.Values) map[string]settings.FieldError {
			errs := map[string]settings.FieldError{}
			if u := v.String(KeyJellyfinURL); u != "" && !httpURL(u) {
				errs[KeyJellyfinURL] = settings.FieldError{Code: settings.ErrInvalidURL}
			}
			// The account id goes into request paths: only what looks like an id.
			if id := v.String(KeyJellyfinUserID); id != "" && !jellyfin.ValidID(id) {
				errs[KeyJellyfinUserID] = settings.FieldError{Code: settings.ErrInvalidOption}
			}
			if k := v.String(KeyJellyfinKind); k != "" && k != jellyfin.ServerJellyfin && k != jellyfin.ServerEmby {
				errs[KeyJellyfinKind] = settings.FieldError{Code: settings.ErrInvalidOption}
			}
			if len(errs) == 0 {
				return nil
			}
			return errs
		},
	}}
}

func (j Jellyfin) Check(ctx context.Context, v settings.Values) Report {
	if j.Client == nil || v.String(KeyJellyfinURL) == "" || v.String(KeyJellyfinAPIKey) == "" {
		return notConfigured("Jellyfin / Emby", "jellyfin")
	}
	// The dialect decides the paths; when it is not stored yet, ask the
	// server what it is.
	kind := v.String(KeyJellyfinKind)
	if kind == "" {
		info, err := j.Client.PublicInfo(ctx, strings.TrimRight(v.String(KeyJellyfinURL), "/"))
		if err == nil {
			kind = info.Kind
		}
	}
	_, err := j.Client.Server(ctx, jellyfin.Conn{URL: strings.TrimRight(v.String(KeyJellyfinURL), "/"), APIKey: v.String(KeyJellyfinAPIKey), UserID: v.String(KeyJellyfinUserID), Kind: kind})
	switch {
	case errors.Is(err, jellyfin.ErrUnauthorized):
		return Report{State: NotConfigured, Problem: &status.Problem{
			Code: status.CodeConnectorAuthRequired, Params: map[string]any{"connector": "Jellyfin / Emby"},
			Fix: status.FixConfigureInSettings, FixParams: map[string]any{"section": "jellyfin"},
		}}
	case err != nil:
		return Report{State: Unreachable, Problem: &status.Problem{
			Code: status.CodeConnectorUnreachable, Params: map[string]any{"connector": "Jellyfin / Emby"},
			Fix: "fix.jellyfinOffline",
		}}
	}
	return Report{State: OK}
}

// --- TMDB -----------------------------------------------------------------

// TMDB provides movie/series metadata for enrichment. Optional for every
// hub that uses it.
type TMDB struct{}

func (TMDB) ID() string   { return IDTMDB }
func (TMDB) Name() string { return "TMDB" }
func (TMDB) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "tmdb",
		Label: "settings.tmdb",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyTMDBAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.tmdb.apiKey"},
			{Key: KeyTMDBEnrich, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.tmdb.enrich", Default: true},
			{Key: KeyTMDBPictures, Type: settings.TypeEnum, Scope: settings.ScopeGlobal, Label: "settings.tmdb.pictures", Default: "auto", Options: []string{"auto", "on", "off"}},
		},
	}}
}

func (TMDB) Check(_ context.Context, v settings.Values) Report {
	if v.String(KeyTMDBAPIKey) == "" {
		return notConfigured("TMDB", "tmdb")
	}
	return Report{State: OK}
}

// --- TVmaze ---------------------------------------------------------------

// TVmaze provides complete episode lists (SeriesHub's missing episodes).
// Public API, no key: on unless switched off. Optional for every hub.
type TVmaze struct{}

func (TVmaze) ID() string   { return IDTVmaze }
func (TVmaze) Name() string { return "TVmaze" }
func (TVmaze) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "tvmaze",
		Label: "settings.tvmaze",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyTVmazeEnabled, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.tvmaze.enabled", Default: true},
		},
	}}
}
func (TVmaze) Check(_ context.Context, v settings.Values) Report {
	if !v.Bool(KeyTVmazeEnabled) {
		return notConfigured("TVmaze", "tvmaze")
	}
	return Report{State: OK}
}

// --- OMDb -----------------------------------------------------------------

// OMDb provides ratings TMDB doesn't have: Rotten Tomatoes, IMDb,
// Metacritic. Optional; needs a free key.
type OMDb struct{}

func (OMDb) ID() string   { return IDOMDb }
func (OMDb) Name() string { return "OMDb" }
func (OMDb) Settings() []settings.Section {
	return []settings.Section{{
		ID:     "omdb",
		Label:  "settings.omdb",
		Tab:    settings.TabLibrary,
		Fields: []settings.Field{{Key: KeyOMDbAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.omdb.apiKey"}},
	}}
}
func (OMDb) Check(_ context.Context, v settings.Values) Report {
	if v.String(KeyOMDbAPIKey) == "" {
		return notConfigured("OMDb", "omdb")
	}
	return Report{State: OK}
}

// --- Jellyseerr -----------------------------------------------------------

// Jellyseerr (or Overseerr) is the request manager: DreamHub asks it whether a
// title was requested and, after a preview, requests one. Optional.
type Jellyseerr struct{ Client jellyseerr.Client }

func (Jellyseerr) ID() string   { return IDJellyseerr }
func (Jellyseerr) Name() string { return "Jellyseerr" }
func (Jellyseerr) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "jellyseerr",
		Label: "settings.jellyseerr",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyJellyseerrURL, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.jellyseerr.url", Default: ""},
			{Key: KeyJellyseerrAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.jellyseerr.apiKey"},
		},
		Check: func(v settings.Values) map[string]settings.FieldError {
			if u := v.String(KeyJellyseerrURL); u != "" && !httpURL(u) {
				return map[string]settings.FieldError{KeyJellyseerrURL: {Code: settings.ErrInvalidURL}}
			}
			return nil
		},
	}}
}
func (j Jellyseerr) Check(ctx context.Context, v settings.Values) Report {
	if j.Client == nil || v.String(KeyJellyseerrURL) == "" || v.String(KeyJellyseerrAPIKey) == "" {
		return notConfigured("Jellyseerr", "jellyseerr")
	}
	_, err := j.Client.Version(ctx, jellyseerr.Conn{URL: v.String(KeyJellyseerrURL), APIKey: v.String(KeyJellyseerrAPIKey)})
	switch {
	case errors.Is(err, jellyseerr.ErrUnauthorized):
		return Report{State: NotConfigured, Problem: &status.Problem{
			Code: status.CodeConnectorAuthRequired, Params: map[string]any{"connector": "Jellyseerr"},
			Fix: status.FixConfigureInSettings, FixParams: map[string]any{"section": "jellyseerr"},
		}}
	case err != nil:
		return Report{State: Unreachable, Problem: &status.Problem{
			Code: status.CodeConnectorUnreachable, Params: map[string]any{"connector": "Jellyseerr"},
			Fix: status.FixConfigureInSettings, FixParams: map[string]any{"section": "jellyseerr"},
		}}
	}
	return Report{State: OK}
}

// --- fanart.tv ------------------------------------------------------------

// Fanart provides title logos. Optional; needs a free personal key.
type Fanart struct{}

func (Fanart) ID() string   { return IDFanart }
func (Fanart) Name() string { return "fanart.tv" }
func (Fanart) Settings() []settings.Section {
	return []settings.Section{{
		ID:     "fanart",
		Label:  "settings.fanart",
		Tab:    settings.TabLibrary,
		Fields: []settings.Field{{Key: KeyFanartAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.fanart.apiKey"}},
	}}
}
func (Fanart) Check(_ context.Context, v settings.Values) Report {
	if v.String(KeyFanartAPIKey) == "" {
		return notConfigured("fanart.tv", "fanart")
	}
	return Report{State: OK}
}

// --- Push (ntfy) -------------------------------------------------------------

// Push sends notifications to the phone through ntfy. Optional: without a
// topic nothing is sent.
type Push struct{}

func (Push) ID() string   { return IDPush }
func (Push) Name() string { return "ntfy" }
func (Push) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "push",
		Label: "settings.push",
		Tab:   settings.TabNotifications,
		Fields: []settings.Field{
			{Key: KeyPushServer, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.push.server", Default: "https://ntfy.sh"},
			{Key: KeyPushTopic, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.push.topic", Default: ""},
			{Key: KeyPushToken, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.push.token"},
			{Key: KeyPushRecordingFinished, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.recordingFinished", Default: true},
			{Key: KeyPushRecordingStarted, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.recordingStarted", Default: false},
			{Key: KeyPushMissingEpisode, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.missingEpisode", Default: true},
			{Key: KeyPushConflict, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.conflict", Default: true},
			{Key: KeyPushDisk, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.disk", Default: true},
			{Key: KeyPushService, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.push.service", Default: true},
		},
		Check: func(v settings.Values) map[string]settings.FieldError {
			errs := map[string]settings.FieldError{}
			if u, err := url.Parse(v.String(KeyPushServer)); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				errs[KeyPushServer] = settings.FieldError{Code: "push_server"}
			} else if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
				// 169.254.x.x is where cloud hosts keep their metadata service; no ntfy server lives there.
				errs[KeyPushServer] = settings.FieldError{Code: "push_server_local"}
			}
			if t := v.String(KeyPushTopic); t != "" && !pushTopic.MatchString(t) {
				errs[KeyPushTopic] = settings.FieldError{Code: "push_topic"}
			}
			if len(errs) == 0 {
				return nil
			}
			return errs
		},
	}}
}
func (Push) Check(_ context.Context, v settings.Values) Report {
	if v.String(KeyPushTopic) == "" {
		return notConfigured("ntfy", "push")
	}
	return Report{State: OK}
}

// pushTopic is ntfy's topic syntax.
var pushTopic = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// --- OpenAI ---------------------------------------------------------------

// OpenAI is the first AI provider. The AI provider interface itself (used by
// DiscoveryHub) comes with DiscoveryHub; this connector owns the settings
// and reports whether AI is usable.
type OpenAI struct{}

func (OpenAI) ID() string   { return IDOpenAI }
func (OpenAI) Name() string { return "OpenAI" }
func (OpenAI) Settings() []settings.Section {
	return []settings.Section{{
		ID:    "ai",
		Label: "settings.ai",
		Tab:   settings.TabAI,
		Fields: []settings.Field{
			// 1 Provider: openai uses the OpenAI key, compatible talks to any
			// OpenAI-style server at the base URL (Ollama, LM Studio,
			// OpenRouter, vLLM; the key may stay empty), claude uses its own key.
			{Key: KeyChatProvider, Type: settings.TypeEnum, Scope: settings.ScopeGlobal, Label: "settings.ai.chat.provider", Default: "openai", Options: []string{"openai", "claude", "compatible"}},
			// 2 Access.
			{Key: KeyOpenAIAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.ai.openai.apiKey"},
			{Key: KeyClaudeAPIKey, Type: settings.TypeSecret, Scope: settings.ScopeGlobal, Label: "settings.ai.claude.apiKey"},
			{Key: KeyChatBaseURL, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.ai.chat.baseUrl", Default: ""},
			// Empty means the provider's default model.
			{Key: KeyChatModel, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.ai.chat.model", Default: ""},
			// 3 Budget: one daily token limit (Recommendations and the Assistant).
			{Key: KeyAIDailyTokens, Type: settings.TypeInt, Scope: settings.ScopeGlobal, Label: "settings.ai.dailyTokens", Default: int64(200000), Min: int64p(0), Max: int64p(50000000)},
			// Advanced.
			{Key: KeyAgentAllowed, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.ai.agent.allowed", Default: ""},
			{Key: KeyAgentQuestionTokens, Type: settings.TypeInt, Scope: settings.ScopeGlobal, Label: "settings.ai.agent.questionTokens", Default: int64(30000), Min: int64p(1000), Max: int64p(500000)},
		},
		Check: func(v settings.Values) map[string]settings.FieldError {
			if u := v.String(KeyChatBaseURL); u != "" && ai.ValidateBaseURL(u) != nil {
				return map[string]settings.FieldError{KeyChatBaseURL: {Code: settings.ErrInvalidURL}}
			}
			return nil
		},
	}}
}
func (OpenAI) Check(_ context.Context, v settings.Values) Report {
	ready := false
	switch v.String(KeyChatProvider) {
	case "claude":
		ready = v.String(KeyClaudeAPIKey) != ""
	case "compatible":
		ready = v.String(KeyChatBaseURL) != "" && v.String(KeyChatModel) != ""
	default:
		ready = v.String(KeyOpenAIAPIKey) != ""
	}
	if !ready {
		return notConfigured("OpenAI", "ai")
	}
	return Report{State: OK}
}

// authRequired means the box asked for credentials DreamHub doesn't have or
// that are wrong.
func authRequired(name string) Report {
	return Report{State: NotConfigured, Problem: &status.Problem{
		Code:      status.CodeConnectorAuthRequired,
		Params:    map[string]any{"connector": name},
		Fix:       status.FixConfigureInSettings,
		FixParams: map[string]any{"section": "webcontrol"},
	}}
}

func notConfigured(name, section string) Report {
	return Report{State: NotConfigured, Problem: &status.Problem{
		Code:      status.CodeConnectorNotConfigured,
		Params:    map[string]any{"connector": name},
		Fix:       status.FixConfigureInSettings,
		FixParams: map[string]any{"section": section},
	}}
}

func int64p(v int64) *int64 { return &v }
