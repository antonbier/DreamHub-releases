package settings

import (
	"regexp"
	"strings"
)

// Core setting keys used outside this package.
const (
	KeyLanguage     = "general.language"
	KeyTimezoneMode = "general.timezoneMode"
	KeyTimezone     = "general.timezone"
	KeyAppearance   = "general.appearance"
	// KeySetupDone: the first-run wizard has been finished (or skipped) once
	// on this box. Kept on the box, not per browser, so a second device
	// doesn't offer the wizard again. Not shown in the settings form.
	KeySetupDone = "general.setupDone"
	// KeyFirstStepsHidden: the "First steps" card on the start page was put
	// away by a person (it also goes by itself once everything on it is done).
	// Kept on the box like KeySetupDone. Not shown in the settings form.
	KeyFirstStepsHidden = "general.firstStepsHidden"

	KeyAuthEnabled  = "auth.enabled"
	KeyAuthUsername = "auth.username"
	KeyAuthPassword = "auth.password"

	// KeyAllowedHosts is a comma-separated list of extra host names DreamHub
	// may be reached by (besides IP addresses, localhost and *.local), e.g.
	// a reverse-proxy name. See PRINCIPLES.md, "Security in the LAN".
	KeyAllowedHosts = "network.allowedHosts"

	// KeyMCPEnabled turns the /mcp endpoint on (docs/assistant/MCP_PLAN.md).
	// Off by default; tokens of kind mcp are made in DiscoveryHub → Connections.
	KeyMCPEnabled = "mcp.enabled"

	// KeyAutomationRunEnabled is the global kill switch of the rules' run
	// stage (docs/assistant/RULES_PLAN.md, R4): off, no rule applies anything
	// on its own, whatever its stage; its runs become proposals. Off by
	// default, so confirming a rule for the run stage does nothing until the
	// household also switches this on.
	KeyAutomationRunEnabled = "automation.runEnabled"
	// KeyAutomationPauseAll stops every rule of every stage.
	KeyAutomationPauseAll = "automation.pauseAll"
)

var hostLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$`)

// ValidHostName reports whether s is a DNS host name as the Host header
// carries it: dot-separated labels of letters, digits and hyphens. No scheme,
// port, path or spaces; an IP address needs no entry.
func ValidHostName(s string) bool {
	s = strings.TrimSuffix(s, ".")
	if s == "" || len(s) > 253 {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if len(l) > 63 || !hostLabel.MatchString(l) {
			return false
		}
	}
	return true
}

// AllowedHosts splits the network.allowedHosts setting.
func (v Values) AllowedHosts() []string {
	var out []string
	for _, h := range strings.Split(v.String(KeyAllowedHosts), ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// CoreSections are the settings owned by the core itself. Hubs and
// connectors register their own sections alongside these.
func CoreSections() []Section {
	return []Section{
		{
			ID:    "general",
			Label: "settings.general",
			Tab:   TabGeneral,
			Fields: []Field{
				{Key: KeyLanguage, Type: TypeEnum, Scope: ScopeUser, Label: "settings.general.language", Default: "en", Options: []string{"de", "it", "en"}},
				{Key: KeyTimezoneMode, Type: TypeEnum, Scope: ScopeUser, Label: "settings.general.timezoneMode", Default: "box", Options: []string{"box", "browser", "fixed"}},
				{Key: KeyTimezone, Type: TypeTimezone, Scope: ScopeUser, Label: "settings.general.timezone", Default: ""},
				{Key: KeyAppearance, Type: TypeEnum, Scope: ScopeUser, Label: "settings.general.appearance", Default: "dark", Options: []string{"dark", "light", "system"}},
				{Key: KeySetupDone, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.general.setupDone", Default: false, Hidden: true},
				{Key: KeyFirstStepsHidden, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.general.firstStepsHidden", Default: false, Hidden: true},
			},
			Check: func(v Values) map[string]FieldError {
				if v.String(KeyTimezoneMode) == "fixed" && v.String(KeyTimezone) == "" {
					return map[string]FieldError{KeyTimezone: {Code: ErrRequired, Params: map[string]any{"when": KeyTimezoneMode + "=fixed"}}}
				}
				return nil
			},
		},
		{
			ID:    "auth",
			Label: "settings.auth",
			Tab:   TabAccess,
			Fields: []Field{
				{Key: KeyAuthEnabled, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.auth.enabled", Default: false},
				{Key: KeyAuthUsername, Type: TypeString, Scope: ScopeGlobal, Label: "settings.auth.username", Default: ""},
				{Key: KeyAuthPassword, Type: TypePassword, Scope: ScopeGlobal, Label: "settings.auth.password", MinLength: 8},
			},
			// Enabling auth without credentials would lock everyone out.
			Check: func(v Values) map[string]FieldError {
				if !v.Bool(KeyAuthEnabled) {
					return nil
				}
				errs := map[string]FieldError{}
				if u := v.String(KeyAuthUsername); strings.TrimSpace(u) == "" {
					errs[KeyAuthUsername] = FieldError{Code: ErrRequired, Params: map[string]any{"when": KeyAuthEnabled}}
				} else if strings.ContainsRune(u, ':') {
					// Basic Auth splits at the first colon: such a name could never sign in.
					errs[KeyAuthUsername] = FieldError{Code: ErrInvalidOption, Params: map[string]any{"forbidden": ":"}}
				}
				if !v.Bool(KeyAuthPassword) {
					errs[KeyAuthPassword] = FieldError{Code: ErrRequired, Params: map[string]any{"when": KeyAuthEnabled}}
				}
				return errs
			},
		},
		{
			ID:    "network",
			Label: "settings.network",
			Tab:   TabAccess,
			Fields: []Field{
				{Key: KeyAllowedHosts, Type: TypeString, Scope: ScopeGlobal, Label: "settings.network.allowedHosts", Default: ""},
			},
			// A name that is no host name (a typo, a full address, a port) would
			// sit in the list and never match anything: say so.
			Check: func(v Values) map[string]FieldError {
				for _, h := range v.AllowedHosts() {
					if !ValidHostName(h) {
						return map[string]FieldError{KeyAllowedHosts: {Code: "invalid_host", Params: map[string]any{"entry": h}}}
					}
				}
				return nil
			},
		},
		{
			ID:    "mcp",
			Label: "settings.mcp",
			Tab:   TabAI,
			Fields: []Field{
				{Key: KeyMCPEnabled, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.mcp.enabled", Default: false},
			},
		},
		{
			ID:    "automation",
			Label: "settings.automation",
			Tab:   TabAI,
			Fields: []Field{
				{Key: KeyAutomationRunEnabled, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.automation.runEnabled", Default: false},
				{Key: KeyAutomationPauseAll, Type: TypeBool, Scope: ScopeGlobal, Label: "settings.automation.pauseAll", Default: false},
			},
		},
	}
}
