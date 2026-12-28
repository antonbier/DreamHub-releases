package extdecl

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Errors a caller can tell apart.
var (
	// ErrForbidden: the profile lacks extensions.manage.
	ErrForbidden = errors.New("extdecl: not allowed")
	// ErrExists: an extension with this id exists.
	ErrExists = errors.New("extdecl: an extension with this id exists")
	// ErrLimit: the box has the maximum number of declarative extensions.
	ErrLimit = errors.New("extdecl: too many extensions")
	// ErrIDChanged: an update may not rename an extension (its secrets,
	// events and history hang on the id).
	ErrIDChanged = errors.New("extdecl: the id of an extension cannot change")
	// ErrUnknownSecret: the manifest does not declare this secret name.
	ErrUnknownSecret = errors.New("extdecl: no such secret in the manifest")
	// ErrBadSecret: the value is empty, too long or has control characters.
	ErrBadSecret = errors.New("extdecl: invalid secret value")
)

// MaxExtensions per box and MaxSecretBytes per value.
const (
	MaxExtensions  = 20
	MaxSecretBytes = 1024
)

// Stored is an extension as saved, with its state. The secret values are
// never part of it, only which names have one.
type Stored struct {
	Manifest     Manifest
	Enabled      bool
	PausedReason string
	Revision     int
	CreatedBy    int64
	SecretsSet   []string
	WebhookSet   bool // a webhook secret exists (the secret itself is never kept)
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Service stores declarative extensions. It validates on the way in and
// writes a change-log entry for everything it changes. Nothing here runs an
// extension or touches the network.
type Service struct {
	Store   *store.Store
	Catalog Catalog
}

func need(perms perm.Set) error {
	if !perms.Has(perm.ExtensionsManage) {
		return ErrForbidden
	}
	return nil
}

func entry(who store.User, action, summary string, detail map[string]any) store.ChangeEntry {
	b, _ := json.Marshal(detail)
	return store.ChangeEntry{UserID: who.ID, Action: action, Summary: summary, Detail: b}
}

// Create validates raw and stores the extension, enabled. The manifest is
// all that is stored: secret values are entered afterwards with SetSecret.
func (s *Service) Create(ctx context.Context, who store.User, perms perm.Set, raw []byte) (Stored, error) {
	if err := need(perms); err != nil {
		return Stored{}, err
	}
	m, body, err := s.check(raw)
	if err != nil {
		return Stored{}, err
	}
	saved, err := s.Store.CreateDeclExt(ctx, store.DeclExt{ID: m.ID, CreatedBy: who.ID, Name: m.Name, Schema: SchemaVersion, Body: body}, MaxExtensions,
		entry(who, "extension.create", "Added extension "+m.Name, map[string]any{"id": m.ID, "hosts": m.Hosts, "secrets": m.Secrets, "actions": actionIDs(m)}))
	switch {
	case errors.Is(err, store.ErrDeclExtExists):
		return Stored{}, ErrExists
	case errors.Is(err, store.ErrDeclExtLimit):
		return Stored{}, ErrLimit
	case err != nil:
		return Stored{}, err
	}
	return s.stored(ctx, saved)
}

func (s *Service) check(raw []byte) (Manifest, string, error) {
	m, err := Parse(raw, s.Catalog)
	if err != nil {
		return Manifest{}, "", err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return Manifest{}, "", err
	}
	return m, string(b), nil
}

// Update replaces the manifest of id. Secret values whose name the new
// manifest drops are deleted. Whether the change widens the extension's
// reach is for the caller to show: see Widening.
func (s *Service) Update(ctx context.Context, who store.User, perms perm.Set, id string, raw []byte) (Stored, error) {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return Stored{}, err
	}
	m, body, err := s.check(raw)
	if err != nil {
		return Stored{}, err
	}
	if m.ID != id {
		return Stored{}, ErrIDChanged
	}
	w := Widening(cur.Manifest, m)
	defer func() {
		// A manifest without a webhook has no secret to keep.
		if m.Webhook == nil {
			_ = s.Store.ClearDeclExtWebhook(ctx, id)
		}
	}()
	if err := s.Store.UpdateDeclExt(ctx, id, m.Name, SchemaVersion, body, m.Secrets,
		entry(who, "extension.update", "Changed extension "+m.Name, map[string]any{"id": id, "newHosts": w.Hosts, "newSecrets": w.Secrets, "newActions": w.Actions, "changedActions": w.ChangedActions, "internet": w.Internet})); err != nil {
		return Stored{}, err
	}
	return s.Get(ctx, perms, id)
}

// Get returns one extension.
func (s *Service) Get(ctx context.Context, perms perm.Set, id string) (Stored, error) {
	if err := need(perms); err != nil {
		return Stored{}, err
	}
	e, err := s.Store.DeclExt(ctx, id)
	if err != nil {
		return Stored{}, err
	}
	return s.stored(ctx, e)
}

// List returns all extensions.
func (s *Service) List(ctx context.Context, perms perm.Set) ([]Stored, error) {
	if err := need(perms); err != nil {
		return nil, err
	}
	rows, err := s.Store.DeclExts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Stored, 0, len(rows))
	for _, e := range rows {
		st, err := s.stored(ctx, e)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// SetEnabled pauses or resumes an extension. Pausing stops polling and
// webhooks (X3, X5) without deleting anything.
func (s *Service) SetEnabled(ctx context.Context, who store.User, perms perm.Set, id string, enabled bool) error {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return err
	}
	action, reason, verb := "extension.resume", "", "Resumed"
	if !enabled {
		action, reason, verb = "extension.pause", "paused by a person", "Paused"
	}
	return s.Store.SetDeclExtEnabled(ctx, id, enabled, reason, entry(who, action, verb+" extension "+cur.Manifest.Name, map[string]any{"id": id}))
}

// Delete removes an extension, its secrets and (later) its event history.
func (s *Service) Delete(ctx context.Context, who store.User, perms perm.Set, id string) error {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return err
	}
	return s.Store.DeleteDeclExt(ctx, id, entry(who, "extension.delete", "Removed extension "+cur.Manifest.Name, map[string]any{"id": id, "hosts": cur.Manifest.Hosts}))
}

// SetSecret stores the value behind a secret name the manifest declares. The
// value is never returned, logged or put in an error.
func (s *Service) SetSecret(ctx context.Context, who store.User, perms perm.Set, id, name, value string) error {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return err
	}
	if !contains(cur.Manifest.Secrets, name) {
		return ErrUnknownSecret
	}
	if err := CheckSecretValue(value); err != nil {
		return err
	}
	return s.Store.SetDeclExtSecret(ctx, id, name, value, entry(who, "extension.secret", "Set secret "+name+" of extension "+cur.Manifest.Name, map[string]any{"id": id, "secret": name}))
}

// CheckSecretValue is the one rule for a secret value, so a plan can refuse
// what SetSecret would refuse before anyone confirms it.
func CheckSecretValue(value string) error {
	if value == "" || len(value) > MaxSecretBytes || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ErrBadSecret
	}
	return nil
}

// ClearSecret removes the value behind a secret name.
func (s *Service) ClearSecret(ctx context.Context, who store.User, perms perm.Set, id, name string) error {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return err
	}
	return s.Store.ClearDeclExtSecret(ctx, id, name, entry(who, "extension.secret", "Cleared secret "+name+" of extension "+cur.Manifest.Name, map[string]any{"id": id, "secret": name}))
}

// Secret returns a value for the core's own use (the network layer filling a
// header in X2-X4). It is not behind a permission: callers are code, and
// nothing outside the core is handed this function.
func (s *Service) Secret(ctx context.Context, id, name string) (string, error) {
	return s.Store.DeclExtSecret(ctx, id, name)
}

func (s *Service) stored(ctx context.Context, e store.DeclExt) (Stored, error) {
	var m Manifest
	if err := json.Unmarshal([]byte(e.Body), &m); err != nil {
		return Stored{}, err
	}
	set, err := s.Store.DeclExtSecretNames(ctx, e.ID)
	if err != nil {
		return Stored{}, err
	}
	hook, err := s.Store.DeclExtHasWebhook(ctx, e.ID)
	if err != nil {
		return Stored{}, err
	}
	return Stored{Manifest: m, Enabled: e.Enabled, PausedReason: e.PausedReason, Revision: e.Revision, CreatedBy: e.CreatedBy,
		SecretsSet: set, WebhookSet: hook, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}, nil
}

func actionIDs(m Manifest) []string {
	out := []string{}
	for _, a := range m.Actions {
		out = append(out, a.ID)
	}
	return out
}

// Reach lists what a change adds to what an extension may do. Everything
// here needs a fresh confirmation (X7 shows it as a diff).
type Reach struct {
	Hosts          []string `json:"hosts,omitempty"`
	Secrets        []string `json:"secrets,omitempty"`
	Actions        []string `json:"actions,omitempty"`
	ChangedActions []string `json:"changedActions,omitempty"`
	// ChangedEvents: events that are new or whose trigger (value, level,
	// debounce) changed, which changes when an automation on them starts.
	ChangedEvents []string `json:"changedEvents,omitempty"`
	Internet      bool     `json:"internet,omitempty"`
	SelfSigned    bool     `json:"selfSigned,omitempty"`
	Webhook       bool     `json:"webhook,omitempty"`
}

// None reports whether the change widens nothing.
func (r Reach) None() bool {
	return len(r.Hosts) == 0 && len(r.Secrets) == 0 && len(r.Actions) == 0 && len(r.ChangedActions) == 0 && len(r.ChangedEvents) == 0 &&
		!r.Internet && !r.SelfSigned && !r.Webhook
}

// Widening compares two manifests of the same extension: new hosts, secrets
// and actions, an action whose steps or permission changed, and the
// internet / self-signed / webhook switches turning on. Shrinking is not
// reported.
func Widening(old, next Manifest) Reach {
	var r Reach
	for _, h := range next.Hosts {
		if !contains(old.Hosts, h) {
			r.Hosts = append(r.Hosts, h)
		}
	}
	for _, sec := range next.Secrets {
		if !contains(old.Secrets, sec) {
			r.Secrets = append(r.Secrets, sec)
		}
	}
	prev := map[string]string{}
	for _, a := range old.Actions {
		b, _ := json.Marshal(a)
		prev[a.ID] = string(b)
	}
	for _, a := range next.Actions {
		b, _ := json.Marshal(a)
		old, had := prev[a.ID]
		switch {
		case !had:
			r.Actions = append(r.Actions, a.ID)
		case old != string(b):
			r.ChangedActions = append(r.ChangedActions, a.ID)
		}
	}
	prevEv := map[string]string{}
	for _, e := range old.Events {
		b, _ := json.Marshal(e)
		prevEv[e.ID] = string(b)
	}
	for _, e := range next.Events {
		b, _ := json.Marshal(e)
		if prevEv[e.ID] != string(b) {
			r.ChangedEvents = append(r.ChangedEvents, e.ID)
		}
	}
	sort.Strings(r.Actions)
	sort.Strings(r.ChangedActions)
	sort.Strings(r.ChangedEvents)
	r.Internet = next.Internet && !old.Internet
	r.SelfSigned = next.AcceptSelfSigned && !old.AcceptSelfSigned
	r.Webhook = next.Webhook != nil && old.Webhook == nil
	return r
}

// ErrNoWebhook: the manifest declares no webhook.
var ErrNoWebhook = errors.New("extdecl: the extension declares no webhook")

// RotateWebhook generates a new webhook secret, keeps only its hash and
// returns the secret itself - the one and only time it is visible. The old
// secret stops working at once. The same call creates the first secret.
func (s *Service) RotateWebhook(ctx context.Context, who store.User, perms perm.Set, id string) (string, error) {
	cur, err := s.Get(ctx, perms, id)
	if err != nil {
		return "", err
	}
	if cur.Manifest.Webhook == nil {
		return "", ErrNoWebhook
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	secret := base64.RawURLEncoding.EncodeToString(b)
	verb := "Created"
	if cur.WebhookSet {
		verb = "Rotated"
	}
	if err := s.Store.SetDeclExtWebhook(ctx, id, hashSecret(secret),
		entry(who, "extension.webhook", verb+" the webhook secret of extension "+cur.Manifest.Name, map[string]any{"id": id, "event": cur.Manifest.Webhook.Event})); err != nil {
		return "", err
	}
	return secret, nil
}

// hashSecret is what is stored: the URL secret is 256 random bits, so a plain
// SHA-256 is enough (nothing to brute-force) and the secret cannot be read back.
func hashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}
