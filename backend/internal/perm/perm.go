// Package perm is DreamHub's permission model (docs/archive/PROFILES_PLAN.md, P1):
// code asks "may this user do X?", never "is this user an admin?". A role
// is a named set of permissions defined here and nowhere else, so a new
// role (a kids role, later) is one more entry in roles below — no hub
// changes. A viewer profile can additionally have a few switches flipped
// by an admin (Switchable); everything else follows the role.
package perm

import "github.com/antonbier/DreamHub/backend/internal/store"

// Perm is one thing a user may do.
type Perm string

// The permissions. Reads of the everyday hubs need Watch; everything that
// changes something names what it changes.
const (
	// Watch: see the everyday hubs — live TV, recordings, guide, Plex,
	// series, radio — and the user's own dashboard, notifications and
	// personal settings.
	Watch Perm = "watch"
	// Control: the box's remote, switching channels, messages on the TV.
	Control Perm = "control"
	// PlexUse: play a Plex film on the box, mark it watched, sync.
	PlexUse Perm = "plex.use"
	// JellyfinUse: the same for the Jellyfin / Emby library hub.
	JellyfinUse Perm = "jellyfin.use"
	// Discovery: ask the AI for recommendations (costs money; budgeted).
	Discovery Perm = "discovery"
	// TimersPlan: plan recordings, and delete or change the timers this
	// user made through DreamHub.
	TimersPlan Perm = "timers.plan"
	// TimersManage: delete or switch off any timer on the box.
	TimersManage Perm = "timers.manage"
	// RecordingsManage: rename, trash, restore and edit recordings.
	RecordingsManage Perm = "recordings.manage"
	// SettingsGlobal: settings shared by everyone, connectors, hub switches.
	SettingsGlobal Perm = "settings.global"
	// System: SystemHub, AdminHub, the change log, API tokens, diagnostics.
	System Perm = "system"
	// Profiles: create, change and delete profiles.
	Profiles Perm = "profiles"
	// ChannelsManage: ChannelHub — the channel list, its backups, picons.
	ChannelsManage Perm = "channels.manage"
	// AutomationManage: write, change and pause rules (internal/rules). A
	// rule then runs with the permissions of the profile that owns it.
	AutomationManage Perm = "automation.manage"
	// ExtensionsManage: create, change, pause and remove declarative
	// extensions and enter their secrets (internal/extdecl). Admin only: an
	// extension decides which hosts the box talks to.
	ExtensionsManage Perm = "extensions.manage"
	// AssistantUse: ask the built-in assistant (DiscoveryHub → Ask). Costs
	// money like Discovery (budgeted); off for viewers by default, an admin
	// can grant it with the role it belongs to.
	AssistantUse Perm = "assistant.use"
	// IPTVAdult: see the adult groups of the IPTV hub. Off for viewers unless
	// an admin switches it on for the profile; the backend leaves those groups
	// out of the answers for everyone else (docs/archive/IPTV_PLAN.md, decision 12).
	IPTVAdult Perm = "iptv.adult"
	// LibraryRequest: ask the request manager (Jellyseerr) for a title no
	// server has — a download starts somewhere else. Off for viewers unless an
	// admin switches it on for the profile (docs/PLAN_LIBRARY_UX3.md, V7).
	LibraryRequest Perm = "library.request"
)

// all lists every permission, in display order.
var all = []Perm{Watch, Control, PlexUse, JellyfinUse, Discovery, TimersPlan, TimersManage,
	RecordingsManage, SettingsGlobal, System, Profiles, ChannelsManage, AutomationManage, ExtensionsManage, AssistantUse, IPTVAdult, LibraryRequest}

// All returns every permission.
func All() []Perm { return append([]Perm(nil), all...) }

// roles defines what each role may do. Admin may do everything.
var roles = map[store.Role][]Perm{
	store.RoleAdmin: all,
	store.RoleUser:  {Watch, Control, PlexUse, JellyfinUse, Discovery, TimersPlan},
}

// Switchable are the permissions an admin can grant or take away per
// viewer profile (docs/archive/PROFILES_PLAN.md: "a few, not a matrix").
var Switchable = []Perm{TimersPlan, RecordingsManage, IPTVAdult, LibraryRequest}

// Set is a user's effective permissions.
type Set map[Perm]bool

// Has reports whether the set contains p.
func (s Set) Has(p Perm) bool { return s[p] }

// List returns the set's permissions in display order.
func (s Set) List() []Perm {
	out := []Perm{}
	for _, p := range all {
		if s[p] {
			out = append(out, p)
		}
	}
	return out
}

// ForRole returns a role's permissions; an unknown role gets none.
func ForRole(r store.Role) Set {
	s := Set{}
	for _, p := range roles[r] {
		s[p] = true
	}
	return s
}

// For returns a user's effective permissions: the role's, with the
// profile's switches applied. Admins ignore switches — an admin who can't
// manage something could lock everyone out of it.
func For(u store.User) Set {
	s := ForRole(u.Role)
	if u.Role == store.RoleAdmin {
		return s
	}
	for _, p := range Switchable {
		if on, ok := u.Overrides[string(p)]; ok {
			s[p] = on
		}
	}
	return s
}

// ValidRole reports whether r is a role profiles can have.
func ValidRole(r store.Role) bool { _, ok := roles[r]; return ok }

// IsSwitchable reports whether p can be switched per profile.
func IsSwitchable(p string) bool {
	for _, s := range Switchable {
		if string(s) == p {
			return true
		}
	}
	return false
}
