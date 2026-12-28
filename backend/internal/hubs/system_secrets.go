package hubs

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// This file is the secrets part of a backup sealed with a password
// (docs/archive/PLAN_TAKEOVER.md, T3): secret settings, password hashes, profiles
// with their PIN hashes, IPTV provider logins and — on its own tick — the
// certificate authority. It is only ever written into a sealed file (seal),
// and a plain file that carries it is refused (openBackup). A preview, the
// change log and the log name what comes along, never a value.

// backupSecrets is the secrets part of a sealed backup.
type backupSecrets struct {
	// Settings are the values of secret settings (API keys, tokens).
	Settings map[string]string `json:"settings,omitempty"`
	// Passwords are the bcrypt hashes of password settings, as stored.
	Passwords map[string]string `json:"passwords,omitempty"`
	Profiles  []backupProfile   `json:"profiles,omitempty"`
	IPTV      []backupIPTVLogin `json:"iptv,omitempty"`
	// Library are the media servers with their keys (table
	// library_instances); the whole row travels here, because without its
	// key a server is of no use.
	Library []backupLibraryServer `json:"library,omitempty"`
	CA      *backupCA             `json:"ca,omitempty"`
}

// backupLibraryServer is one media server of the library hub.
type backupLibraryServer struct {
	Slot         string   `json:"slot"`
	Kind         string   `json:"kind"`
	Dialect      string   `json:"dialect,omitempty"`
	Name         string   `json:"name,omitempty"`
	URL          string   `json:"url"`
	FallbackURLs []string `json:"fallbackUrls,omitempty"`
	Secret       string   `json:"secret"`
	UserID       string   `json:"userId,omitempty"`
	Libraries    []string `json:"libraries,omitempty"`
	PlayOnBox    bool     `json:"playOnBox,omitempty"`
}

// backupProfile is a profile by name. Boxes are box ids; on a restore only
// those the receiver has are kept.
type backupProfile struct {
	Name      string          `json:"name"`
	Role      store.Role      `json:"role"`
	PinHash   string          `json:"pinHash,omitempty"`
	Color     string          `json:"color,omitempty"`
	Overrides map[string]bool `json:"overrides,omitempty"`
	Bouquets  []string        `json:"bouquets,omitempty"`
	Boxes     []string        `json:"boxes,omitempty"`
	Simple    bool            `json:"simple,omitempty"`
}

// backupIPTVLogin is a stored IPTV provider whose config holds a login
// (an Xtream account, a playlist address that may carry a key), of the box
// the backup was made for.
type backupIPTVLogin struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	DisplayURL string `json:"displayUrl"`
	Config     string `json:"config"`
}

// backupCA is the certificate authority's certificate and key, PEM.
type backupCA struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// notCarriedSecrets stay on the installation that has them: the box's own
// WebControl login belongs to the box the receiver reaches, not to the
// sender ("Not carried" in the plan).
var notCarriedSecrets = map[string]bool{connector.KeyWebControlPassword: true}

// carriedIPTVKinds are the provider kinds whose config is a login. An
// uploaded list ("file") is not a secret and may be megabytes.
var carriedIPTVKinds = map[string]bool{iptvprovider.KindPlaylist: true, iptvprovider.KindXtream: true}

// Bounds for what a file may bring; anything beyond is not ours.
const (
	maxBackupProfiles   = 100
	maxBackupIPTVLogins = 200
	maxBackupLibrary    = 32
	maxIPTVConfigBytes  = 16 << 10
	maxBackupListItems  = 500
)

// backupSealOptions is the body of POST /api/v1/system/backup and of
// POST /api/v1/system/backup/save: the password, and whether the secrets
// part and the CA go into the sealed file.
type backupSealOptions struct {
	Password string `json:"password"`
	Secrets  bool   `json:"secrets"`
	CA       bool   `json:"ca"`
}

// addSecrets fills out.Secrets as opts asks; on a failure it has answered
// already. Only a person signed in to a profile may take secrets out: an API
// token — a paired hub's peer token is one, with full rights — never may
// (the plan: "the peer token alone is not enough to get secrets").
func (h *System) addSecrets(w http.ResponseWriter, r *http.Request, out *backupFile, opts backupSealOptions) bool {
	if !opts.Secrets && !opts.CA {
		return true
	}
	if httpx.TokenKind(r.Context()) != "" {
		httpx.WriteError(w, r, http.StatusForbidden, "backup_secrets_token", "secrets only leave for a signed-in profile, not for a token")
		return false
	}
	if opts.Password == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_required", "secrets only leave in a file sealed with a password")
		return false
	}
	sec, err := h.collectSecrets(r.Context(), opts.Secrets)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the secrets")
		return false
	}
	if opts.CA {
		a := h.TLS.Get()
		if a == nil {
			httpx.WriteError(w, r, http.StatusConflict, "backup_ca_unavailable", "this installation has no certificate authority (HTTPS is off)")
			return false
		}
		crt, key, err := a.Export()
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the certificate authority")
			return false
		}
		sec.CA = &backupCA{Cert: string(crt), Key: string(key)}
	}
	out.Secrets = &sec
	return true
}

// collectSecrets reads secret settings, password hashes, profiles and IPTV
// logins (withSecrets), for the box of ctx.
func (h *System) collectSecrets(ctx context.Context, withSecrets bool) (backupSecrets, error) {
	var out backupSecrets
	if !withSecrets {
		return out, nil
	}
	secrets, hashes, err := h.Settings.Secrets(ctx)
	if err != nil {
		return out, err
	}
	for k := range notCarriedSecrets {
		delete(secrets, k)
		delete(hashes, k)
	}
	if len(secrets) > 0 {
		out.Settings = secrets
	}
	if len(hashes) > 0 {
		out.Passwords = hashes
	}
	users, err := h.Store.Users(ctx)
	if err != nil {
		return out, err
	}
	for _, u := range users {
		out.Profiles = append(out.Profiles, backupProfile{Name: u.Name, Role: u.Role, PinHash: u.PinHash, Color: u.Color,
			Overrides: u.Overrides, Bouquets: u.Bouquets, Boxes: u.Boxes, Simple: u.Simple})
	}
	if h.LibraryTable != nil {
		rows, err := h.LibraryTable.Rows(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			if r.URL == "" || r.Secret == "" {
				continue
			}
			out.Library = append(out.Library, backupLibraryServer{Slot: r.Slot, Kind: r.Kind, Dialect: r.Dialect, Name: r.Name,
				URL: r.URL, FallbackURLs: r.FallbackURLs, Secret: r.Secret, UserID: r.UserID, Libraries: r.Libraries, PlayOnBox: r.PlayOnBox})
		}
	}
	providers, err := h.Store.IPTVProviders(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range providers {
		if !carriedIPTVKinds[p.Kind] {
			continue
		}
		full, err := h.Store.IPTVProvider(ctx, p.ID)
		if err != nil {
			return out, err
		}
		out.IPTV = append(out.IPTV, backupIPTVLogin{Kind: full.Kind, Name: full.Name, DisplayURL: full.DisplayURL, Config: full.Config})
	}
	return out, nil
}

// secretsPlan is what a restore does with a file's secrets part.
type secretsPlan struct {
	changes  []plan.Change
	warnings []status.Problem
	detail   map[string]any
	execute  func(ctx context.Context) error // nil: nothing to do
	// settingsFirst writes the secret settings and password hashes; it runs
	// before the ordinary settings, which may need them to validate (a
	// login switched on needs its password). Nil: nothing to do.
	settingsFirst func(ctx context.Context) error
}

// errSecretsAnswered: planSecrets has answered the request already.
var errSecretsAnswered = errors.New("answered")

// planSecrets previews the secrets part of in. Values never go into a
// change, a warning or the detail: settings by key, profiles and IPTV
// providers by name, the CA by its (public) fingerprint.
func (h *System) planSecrets(w http.ResponseWriter, r *http.Request, in *backupSecrets) (secretsPlan, error) {
	var sp secretsPlan
	if in == nil {
		return sp, nil
	}
	ctx := r.Context()
	detail := map[string]any{}
	var steps []func(context.Context) error

	// Settings: only global secret and password settings this DreamHub
	// knows; a password must be a bcrypt hash (nothing is re-hashed).
	curSecrets, curHashes, err := h.Settings.Secrets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return sp, errSecretsAnswered
	}
	pick := func(vals, cur map[string]string, t settings.Type, kind string) (map[string]string, []string) {
		out := map[string]string{}
		var keys []string
		for k, v := range vals {
			f, ok := h.Settings.Field(k)
			if !ok || f.Type != t || f.Scope != settings.ScopeGlobal || notCarriedSecrets[k] || v == "" ||
				(t == settings.TypePassword && !settings.IsPasswordHash(v)) {
				continue
			}
			if cur[k] == v {
				continue
			}
			out[k] = v
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sp.changes = append(sp.changes, plan.Change{Type: "secret." + kind + "." + k})
		}
		return out, keys
	}
	secrets, secretKeys := pick(in.Settings, curSecrets, settings.TypeSecret, "setting")
	hashes, hashKeys := pick(in.Passwords, curHashes, settings.TypePassword, "password")
	if len(secretKeys) > 0 {
		detail["settings"] = secretKeys
	}
	if len(hashKeys) > 0 {
		detail["passwords"] = hashKeys
	}
	if len(secrets)+len(hashes) > 0 {
		sp.settingsFirst = func(ctx context.Context) error { return h.Settings.RestoreSecrets(ctx, secrets, hashes) }
	}

	// Profiles: matched by name; same name replaced, new ones added, none
	// deleted.
	if len(in.Profiles) > 0 {
		profiles := validProfiles(in.Profiles)
		users, err := h.Store.Users(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the profiles")
			return sp, errSecretsAnswered
		}
		known, err := h.boxIDs(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the boxes")
			return sp, errSecretsAnswered
		}
		out := mergeProfiles(users, profiles, known)
		if code, names := profileInvariant(out.merged); code != "" {
			httpx.WriteErrorDetails(w, r, http.StatusConflict, code, "the restore would leave the profiles without a usable administrator", map[string]any{"profiles": names})
			return sp, errSecretsAnswered
		}
		for _, n := range out.replaced {
			sp.changes = append(sp.changes, plan.Change{Type: "secret.profile.replace", After: n})
		}
		for _, n := range out.added {
			sp.changes = append(sp.changes, plan.Change{Type: "secret.profile.add", After: n})
		}
		if len(out.replaced) > 0 {
			detail["profilesReplaced"] = out.replaced
		}
		if len(out.added) > 0 {
			detail["profilesAdded"] = out.added
		}
		if len(out.replaced)+len(out.added) > 0 {
			steps = append(steps, func(ctx context.Context) error { return h.restoreProfiles(ctx, profiles) })
		}
	}

	// IPTV logins: on the box of the request, matched by kind and shown
	// address; a match takes the backup's login, the rest are added.
	if len(in.IPTV) > 0 {
		logins := validIPTVLogins(in.IPTV)
		have, err := h.Store.IPTVProviders(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the IPTV providers")
			return sp, errSecretsAnswered
		}
		var names []string
		var todo []backupIPTVLogin
		for _, l := range logins {
			match, found := findIPTVProvider(have, l)
			if found {
				full, err := h.Store.IPTVProvider(ctx, match.ID)
				if err == nil && full.Config == l.Config {
					continue
				}
			}
			kind := "secret.iptv.add"
			if found {
				kind = "secret.iptv.replace"
			}
			sp.changes = append(sp.changes, plan.Change{Type: kind, After: map[string]string{"name": l.Name, "address": l.DisplayURL}})
			names = append(names, l.Name)
			todo = append(todo, l)
		}
		if len(todo) > 0 {
			detail["iptv"] = names
			steps = append(steps, func(ctx context.Context) error { return h.restoreIPTVLogins(ctx, todo) })
		}
	}

	// Media servers: matched by kind and address (or the same row key); a
	// match takes the backup's details, the rest are added. A server whose
	// details a person edited here after the backup stays as it is only if
	// it is equal; nothing is deleted.
	if len(in.Library) > 0 && h.LibraryTable != nil {
		servers := validLibraryServers(in.Library)
		rows, err := h.LibraryTable.Rows(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the media servers")
			return sp, errSecretsAnswered
		}
		var names []string
		var todo []store.LibraryInstance
		for _, l := range servers {
			next := l.row()
			kind := "secret.library.add"
			if m, found := findLibraryRow(rows, l); found {
				if libraryRowSame(m, next) {
					continue
				}
				next.Slot, next.Position, next.CreatedAt = m.Slot, m.Position, m.CreatedAt
				kind = "secret.library.replace"
			} else if next.Slot == "" || libraryRowTaken(rows, next.Slot) {
				next.Slot = instances.NewSlot()
			}
			sp.changes = append(sp.changes, plan.Change{Type: kind, After: map[string]string{"name": l.Name, "kind": l.Kind, "address": l.URL}})
			names = append(names, l.Name)
			todo = append(todo, next)
		}
		if len(todo) > 0 {
			detail["library"] = names
			steps = append(steps, func(ctx context.Context) error {
				for _, row := range todo {
					if _, err := h.LibraryTable.Save(ctx, row); err != nil {
						return err
					}
				}
				return nil
			})
		}
	}

	// The CA: only where HTTPS runs; the receiver makes its own leaf.
	if in.CA != nil {
		a := h.TLS.Get()
		crt, key := []byte(in.CA.Cert), []byte(in.CA.Key)
		switch {
		case a == nil:
			sp.warnings = append(sp.warnings, status.Problem{Code: "backup.caSkipped"})
		case a.Check(crt, key) != nil:
			sp.warnings = append(sp.warnings, status.Problem{Code: "backup.caUnusable"})
		default:
			cur, _, _ := a.Export()
			before, after := localca.Fingerprint(cur), localca.Fingerprint(crt)
			if before != after {
				sp.changes = append(sp.changes, plan.Change{Type: "secret.ca", Before: before, After: after})
				sp.warnings = append(sp.warnings, status.Problem{Code: "backup.caReplaced"})
				detail["ca"] = after
				steps = append(steps, func(context.Context) error { return a.Replace(crt, key) })
			}
		}
	}

	if len(detail) > 0 {
		sp.detail = detail
	}
	if len(steps) > 0 {
		sp.execute = func(ctx context.Context) error {
			for _, step := range steps {
				if err := step(ctx); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return sp, nil
}

// boxIDs are the ids of the boxes this installation knows.
func (h *System) boxIDs(ctx context.Context) (map[string]bool, error) {
	boxes, err := h.Store.Boxes(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{box.DefaultID: true}
	for _, b := range boxes {
		out[b.ID] = true
	}
	return out, nil
}

// validProfiles keeps the profiles of a file that are well formed, the first
// of each name.
func validProfiles(in []backupProfile) []backupProfile {
	var out []backupProfile
	seen := map[string]bool{}
	for i, p := range in {
		if i >= maxBackupProfiles {
			break
		}
		p.Name = strings.TrimSpace(p.Name)
		key := strings.ToLower(p.Name)
		if p.Name == "" || utf8.RuneCountInString(p.Name) > 30 || seen[key] || !perm.ValidRole(p.Role) ||
			(p.PinHash != "" && !settings.IsPasswordHash(p.PinHash)) ||
			len(p.Bouquets) > maxBackupListItems || len(p.Boxes) > maxBackupListItems {
			continue
		}
		if !contains(profile.Colors, p.Color) {
			p.Color = profile.Colors[0]
		}
		o := map[string]bool{}
		for k, v := range p.Overrides {
			if perm.IsSwitchable(k) {
				o[k] = v
			}
		}
		p.Overrides = o
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// profileMerge is the receiver's profiles as they would be after a restore.
type profileMerge struct {
	merged          []store.User
	added, replaced []string
}

// mergeProfiles applies in onto users: a profile of the same name (as the
// store compares names, without case) takes the backup's role, PIN hash,
// colour, switches, bouquets, boxes and view; the others are added. Box ids
// the receiver does not have are left out; a profile that was limited to
// boxes none of which is here keeps no box rather than getting all.
func mergeProfiles(users []store.User, in []backupProfile, knownBoxes map[string]bool) profileMerge {
	var out profileMerge
	out.merged = append(out.merged, users...)
	for _, p := range in {
		u := store.User{Name: p.Name, Role: p.Role, PinHash: p.PinHash, Color: p.Color, Overrides: p.Overrides,
			Bouquets: p.Bouquets, Simple: p.Simple, Boxes: keepBoxes(p.Boxes, knownBoxes)}
		i := -1
		for j, have := range out.merged {
			if strings.EqualFold(have.Name, p.Name) {
				i = j
			}
		}
		if i < 0 {
			out.merged = append(out.merged, u)
			out.added = append(out.added, p.Name)
			continue
		}
		have := out.merged[i]
		u.ID, u.Name, u.CreatedAt = have.ID, have.Name, have.CreatedAt
		if sameJSON(profileShape(have), profileShape(u)) {
			continue
		}
		out.merged[i] = u
		out.replaced = append(out.replaced, have.Name)
	}
	return out
}

// profileShape is what a restore may change about a profile, for telling
// whether it changes anything.
func profileShape(u store.User) any {
	o := u.Overrides
	if o == nil {
		o = map[string]bool{}
	}
	b, bx := u.Bouquets, u.Boxes
	if b == nil {
		b = []string{}
	}
	if bx == nil {
		bx = []string{}
	}
	return []any{u.Role, u.PinHash, u.Color, o, b, bx, u.Simple}
}

func keepBoxes(ids []string, known map[string]bool) []string {
	if len(ids) == 0 {
		return nil
	}
	var out []string
	for _, id := range ids {
		if known[id] {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return []string{store.NoBox}
	}
	return out
}

// profileInvariant is the profile service's own rule (internal/profile,
// checkInvariants) applied to the profiles a restore would leave: at least
// one administrator, and each administrator with a PIN once there is more
// than one profile. It returns the error code and the profiles at fault.
func profileInvariant(users []store.User) (string, []string) {
	var admins, noPin []string
	for _, u := range users {
		if u.Role == store.RoleAdmin {
			admins = append(admins, u.Name)
			if len(users) > 1 && u.PinHash == "" {
				noPin = append(noPin, u.Name)
			}
		}
	}
	if len(admins) == 0 {
		return "restore_no_admin", []string{}
	}
	if len(noPin) > 0 {
		sort.Strings(noPin)
		return "restore_admin_pin_required", noPin
	}
	return "", nil
}

// restoreProfiles writes the merge again against the profiles as they are
// now (they may have changed since the preview), after checking the rule.
func (h *System) restoreProfiles(ctx context.Context, in []backupProfile) error {
	users, err := h.Store.Users(ctx)
	if err != nil {
		return err
	}
	known, err := h.boxIDs(ctx)
	if err != nil {
		return err
	}
	m := mergeProfiles(users, in, known)
	if code, names := profileInvariant(m.merged); code != "" {
		return &plan.Failure{Status: http.StatusConflict, Code: code,
			Message: "the restore would leave the profiles without a usable administrator", Details: map[string]any{"profiles": names}}
	}
	for _, u := range m.merged {
		switch {
		case u.ID == 0:
			if _, err := h.Store.CreateUser(ctx, u); err != nil {
				return err
			}
		case contains(m.replaced, u.Name):
			if err := h.Store.UpdateUser(ctx, u); err != nil {
				return err
			}
		}
	}
	return nil
}

// validIPTVLogins keeps the logins of a file this DreamHub can use.
func validIPTVLogins(in []backupIPTVLogin) []backupIPTVLogin {
	var out []backupIPTVLogin
	for i, l := range in {
		if i >= maxBackupIPTVLogins {
			break
		}
		if !carriedIPTVKinds[l.Kind] || l.Name == "" || len(l.Name) > iptvBackupFieldMax ||
			len(l.DisplayURL) > iptvBackupFieldMax || len(l.Config) > maxIPTVConfigBytes {
			continue
		}
		if _, err := iptvprovider.FromRecord(nil, l.Kind, l.Config); err != nil {
			continue
		}
		out = append(out, l)
	}
	return out
}

func findIPTVProvider(have []store.IPTVProvider, l backupIPTVLogin) (store.IPTVProvider, bool) {
	for _, p := range have {
		if p.Kind == l.Kind && p.DisplayURL == l.DisplayURL {
			return p, true
		}
	}
	return store.IPTVProvider{}, false
}

// restoreIPTVLogins writes the logins on the box of ctx: a provider of the
// same kind and shown address takes the backup's config (its name stays),
// the others are added.
func (h *System) restoreIPTVLogins(ctx context.Context, in []backupIPTVLogin) error {
	have, err := h.Store.IPTVProviders(ctx)
	if err != nil {
		return err
	}
	for _, l := range in {
		if p, found := findIPTVProvider(have, l); found {
			p.Config = l.Config
			if err := h.Store.UpdateIPTVProvider(ctx, p, ""); err != nil {
				return err
			}
			continue
		}
		if _, err := h.Store.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: l.Kind, Name: l.Name, DisplayURL: l.DisplayURL, Config: l.Config}); err != nil {
			return err
		}
	}
	return nil
}

// row is the stored form of a server of a file.
func (l backupLibraryServer) row() store.LibraryInstance {
	return store.LibraryInstance{Slot: l.Slot, Kind: l.Kind, Dialect: l.Dialect, Name: l.Name, URL: l.URL,
		FallbackURLs: l.FallbackURLs, Secret: l.Secret, UserID: l.UserID, Libraries: l.Libraries, PlayOnBox: l.PlayOnBox}
}

// validLibraryServers keeps the servers of a file that are well formed: a
// known kind, an http(s) address, a key, short texts. An odd row key is
// dropped (a new one is made), so a file cannot name a row of its own choice.
func validLibraryServers(in []backupLibraryServer) []backupLibraryServer {
	var out []backupLibraryServer
	for i, l := range in {
		if i >= maxBackupLibrary {
			break
		}
		if l.Kind != "plex" && l.Kind != "jellyfin" {
			continue
		}
		u, ok := cleanAddress(l.URL)
		if !ok || l.Secret == "" || !plainText(l.Secret, 512) || !plainText(l.Name, 80) || !plainText(l.UserID, 120) ||
			(l.Dialect != "" && l.Dialect != "jellyfin" && l.Dialect != "emby") {
			continue
		}
		l.URL = u
		var fb []string
		for _, f := range l.FallbackURLs {
			if f, ok := cleanAddress(f); ok && f != u && len(fb) < maxInstanceFallbackCount {
				fb = append(fb, f)
			}
		}
		l.FallbackURLs = fb
		ids, ok := cleanIDs(l.Libraries)
		if !ok {
			continue
		}
		l.Libraries = ids
		if !validLibrarySlot(l.Slot, l.Kind) {
			l.Slot = ""
		}
		out = append(out, l)
	}
	return out
}

// validLibrarySlot: the two names of the servers that came from the old
// settings, or what NewSlot makes.
func validLibrarySlot(slot, kind string) bool {
	if slot == "plex" || slot == "jellyfin" {
		return slot == kind
	}
	if len(slot) != 11 || slot[0] != 'i' {
		return false
	}
	for _, c := range slot[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func findLibraryRow(rows []store.LibraryInstance, l backupLibraryServer) (store.LibraryInstance, bool) {
	for _, r := range rows {
		if r.Kind == l.Kind && r.URL == l.URL {
			return r, true
		}
	}
	for _, r := range rows {
		if l.Slot != "" && r.Slot == l.Slot && r.Kind == l.Kind {
			return r, true
		}
	}
	return store.LibraryInstance{}, false
}

func libraryRowTaken(rows []store.LibraryInstance, slot string) bool {
	for _, r := range rows {
		if r.Slot == slot {
			return true
		}
	}
	return false
}

func libraryRowSame(a, b store.LibraryInstance) bool {
	return a.Kind == b.Kind && a.Dialect == b.Dialect && a.Name == b.Name && a.URL == b.URL && a.Secret == b.Secret &&
		a.UserID == b.UserID && a.PlayOnBox == b.PlayOnBox &&
		strings.Join(a.FallbackURLs, ",") == strings.Join(b.FallbackURLs, ",") && strings.Join(a.Libraries, ",") == strings.Join(b.Libraries, ",")
}
