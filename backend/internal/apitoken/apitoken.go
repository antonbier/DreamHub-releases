// Package apitoken implements bearer API tokens: a way for app/API clients
// to authenticate that's separate from the Basic Auth password and
// individually revocable (PRINCIPLES.md, "Authentication"). Settings →
// Authentication generates and revokes them in the web UI.
package apitoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Kind says what a token is for (docs/assistant/CAPABILITIES_PLAN.md).
type Kind string

const (
	// KindAPI is the original token: an app or script acting as its owner.
	KindAPI Kind = "api"
	// KindMCP is for an outside assistant over MCP.
	KindMCP Kind = "mcp"
	// KindAgent is for the built-in assistant.
	KindAgent Kind = "agent"
)

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { return k == KindAPI || k == KindMCP || k == KindAgent }

// CanApply reports whether tokens of this kind may apply a plan. Only the
// api kind can: a person has to look at the real preview in DreamHub.
func (k Kind) CanApply() bool { return k == KindAPI }

// MaxAllowed bounds a token's allow-list.
const MaxAllowed = 200

// Token is a token as shown to a client — never the secret itself once
// created.
type Token struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Kind      Kind      `json:"kind"`
	// Allowed lists the capability ids a non-api token may call; empty for
	// api tokens.
	Allowed    []string   `json:"allowed"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	// NotifyProposals: a new proposal made with this token raises an inbox
	// notification (off by default).
	NotifyProposals bool `json:"notifyProposals"`
}

// AllowedFunc is the token's allow-list as a predicate, for
// capability.Caller.Allowed. Api tokens are not limited by it (nil).
func (t Token) AllowedFunc() func(id string) bool {
	if t.Kind == KindAPI {
		return nil
	}
	set := make(map[string]bool, len(t.Allowed))
	for _, id := range t.Allowed {
		set[id] = true
	}
	return func(id string) bool { return set[id] }
}

func fromStored(t store.APIToken) Token {
	out := Token{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, Kind: Kind(t.Kind), Allowed: []string{}, NotifyProposals: t.NotifyProposals}
	_ = json.Unmarshal([]byte(t.Allowed), &out.Allowed)
	if out.Allowed == nil {
		out.Allowed = []string{}
	}
	if !t.LastUsedAt.IsZero() {
		lu := t.LastUsedAt
		out.LastUsedAt = &lu
	}
	return out
}

func cleanAllowed(kind Kind, ids []string) ([]string, error) {
	if kind == KindAPI {
		return []string{}, nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > MaxAllowed {
		return nil, ErrInvalidAllowed
	}
	return out, nil
}

// Created is the one-time response to a successful creation: the token
// plus its plaintext secret, which is never retrievable again.
type Created struct {
	Token
	Secret string `json:"token"`
}

// ErrNameRequired is returned by Create for an empty name.
var ErrNameRequired = errors.New("apitoken: name is required")

// ErrNameTaken is returned by CreateKind when the user already has a token
// with this name (compared without regard to case): two connections of the
// same name cannot be told apart in the list or in the change log.
var ErrNameTaken = errors.New("apitoken: a token with this name exists")

// MaxNameRunes is the longest token name.
const MaxNameRunes = 100

// ErrNameTooLong is returned by CreateKind for a name over MaxNameRunes.
var ErrNameTooLong = errors.New("apitoken: name is too long")

// Errors returned by CreateKind and SetAllowed.
var (
	ErrInvalidKind    = errors.New("apitoken: unknown token kind")
	ErrInvalidAllowed = errors.New("apitoken: invalid allowed list")
)

// tokenPrefix makes a token recognizable at a glance (in logs, in a
// password manager) without weakening it — the random part still carries
// all the entropy.
const tokenPrefix = "dh_"

// Service creates, lists, revokes and verifies tokens.
type Service struct {
	store *store.Store
	now   func() time.Time
}

// NewService returns a Service. now overrides the clock in tests; nil means
// time.Now.
func NewService(st *store.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, now: now}
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// List returns a user's tokens, newest first.
func (s *Service) List(ctx context.Context, u store.User) ([]Token, error) {
	stored, err := s.store.APITokens(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Token, len(stored))
	for i, t := range stored {
		out[i] = fromStored(t)
	}
	return out, nil
}

// Create generates a new token, stores its hash and returns the plaintext
// secret once. The change is recorded in the change log (never the secret).
func (s *Service) Create(ctx context.Context, u store.User, name string) (Created, error) {
	return s.CreateKind(ctx, u, name, KindAPI, nil)
}

// CreateKind is Create for a token of the given kind. allowed is the list of
// capability ids a non-api token may call (the caller checks the ids exist).
func (s *Service) CreateKind(ctx context.Context, u store.User, name string, kind Kind, allowed []string) (Created, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Created{}, ErrNameRequired
	}
	if utf8.RuneCountInString(name) > MaxNameRunes {
		return Created{}, ErrNameTooLong
	}
	if !kind.Valid() {
		return Created{}, ErrInvalidKind
	}
	allowed, err := cleanAllowed(kind, allowed)
	if err != nil {
		return Created{}, err
	}
	existing, err := s.store.APITokens(ctx, u.ID)
	if err != nil {
		return Created{}, err
	}
	for _, t := range existing {
		if strings.EqualFold(t.Name, name) {
			return Created{}, ErrNameTaken
		}
	}
	allowedJSON, _ := json.Marshal(allowed)

	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return Created{}, fmt.Errorf("apitoken: generating token: %w", err)
	}
	secret := tokenPrefix + hex.EncodeToString(raw)

	stored, err := s.store.CreateAPIToken(ctx, u.ID, name, hash(secret), string(kind), string(allowedJSON))
	if err != nil {
		return Created{}, err
	}

	detail, _ := json.Marshal(map[string]any{"name": name, "kind": kind})
	_ = s.store.AppendChange(ctx, store.ChangeEntry{
		UserID: u.ID, Action: "apitoken.create", Summary: fmt.Sprintf("Created %s token %q", kind, name), Detail: detail,
	})

	return Created{Token: fromStored(stored), Secret: secret}, nil
}

// SetAllowed replaces the capability ids a non-api token may call.
// store.ErrNotFound if the token doesn't exist or belongs to another user.
func (s *Service) SetAllowed(ctx context.Context, u store.User, id int64, allowed []string) (Token, error) {
	tokens, err := s.store.APITokens(ctx, u.ID)
	if err != nil {
		return Token{}, err
	}
	for _, t := range tokens {
		if t.ID != id {
			continue
		}
		if Kind(t.Kind) == KindAPI {
			return Token{}, ErrInvalidAllowed
		}
		clean, err := cleanAllowed(Kind(t.Kind), allowed)
		if err != nil {
			return Token{}, err
		}
		b, _ := json.Marshal(clean)
		if err := s.store.SetAPITokenAllowed(ctx, u.ID, id, string(b)); err != nil {
			return Token{}, err
		}
		detail, _ := json.Marshal(map[string]any{"name": t.Name, "count": len(clean)})
		_ = s.store.AppendChange(ctx, store.ChangeEntry{
			UserID: u.ID, Action: "apitoken.allowed", Summary: fmt.Sprintf("Changed the allowed capabilities of token %q", t.Name), Detail: detail,
		})
		t.Allowed = string(b)
		return fromStored(t), nil
	}
	return Token{}, store.ErrNotFound
}

// SetNotifyProposals switches the inbox notification for new proposals made
// with a non-api token. store.ErrNotFound if the token doesn't exist or
// belongs to another user.
func (s *Service) SetNotifyProposals(ctx context.Context, u store.User, id int64, on bool) (Token, error) {
	tokens, err := s.store.APITokens(ctx, u.ID)
	if err != nil {
		return Token{}, err
	}
	for _, t := range tokens {
		if t.ID != id {
			continue
		}
		if Kind(t.Kind) == KindAPI {
			return Token{}, ErrInvalidKind
		}
		if err := s.store.SetAPITokenNotify(ctx, u.ID, id, on); err != nil {
			return Token{}, err
		}
		t.NotifyProposals = on
		return fromStored(t), nil
	}
	return Token{}, store.ErrNotFound
}

// Revoke deletes a token. store.ErrNotFound if it doesn't exist or belongs
// to another user.
func (s *Service) Revoke(ctx context.Context, u store.User, id int64) error {
	tokens, err := s.store.APITokens(ctx, u.ID)
	if err != nil {
		return err
	}
	var name string
	for _, t := range tokens {
		if t.ID == id {
			name = t.Name
		}
	}
	if err := s.store.DeleteAPIToken(ctx, u.ID, id); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"name": name})
	_ = s.store.AppendChange(ctx, store.ChangeEntry{
		UserID: u.ID, Action: "apitoken.revoke", Summary: fmt.Sprintf("Revoked API token %q", name), Detail: detail,
	})
	return nil
}

// Verify reports whether secret is a currently valid token. Safe to call on
// every request — a single indexed lookup by hash, no per-request password
// hashing (PRINCIPLES.md's bcrypt caching exists for the opposite reason:
// user-chosen passwords are deliberately slow to check; a 24-byte random
// token doesn't need that).
func (s *Service) Verify(ctx context.Context, secret string) bool {
	if secret == "" {
		return false
	}
	_, err := s.store.APITokenByHash(ctx, hash(secret))
	return err == nil
}

// Lookup returns the valid token behind secret and records its use. The
// token's kind decides what a request carrying it may do.
func (s *Service) Lookup(ctx context.Context, secret string) (Token, int64, bool) {
	if secret == "" {
		return Token{}, 0, false
	}
	t, err := s.store.APITokenByHash(ctx, hash(secret))
	if err != nil {
		return Token{}, 0, false
	}
	// Once a minute is plenty for "last used".
	if t.LastUsedAt.IsZero() || s.now().Sub(t.LastUsedAt) > time.Minute {
		if s.store.TouchAPIToken(ctx, t.ID) == nil {
			t.LastUsedAt = s.now()
		}
	}
	return fromStored(t), t.UserID, true
}

// Owner returns the ID of the profile a valid token belongs to.
func (s *Service) Owner(ctx context.Context, secret string) (int64, bool) {
	if secret == "" {
		return 0, false
	}
	t, err := s.store.APITokenByHash(ctx, hash(secret))
	if err != nil {
		return 0, false
	}
	return t.UserID, true
}
