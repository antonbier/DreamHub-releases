// Package mock is a fake DreamHub on another box, for mock mode and tests:
// it accepts one fixed code and answers like a Full box.
package mock

import (
	"context"
	"crypto/ecdh"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/backupcrypt"

	"github.com/antonbier/DreamHub/backend/internal/peer"
)

// Code is the pairing code the mock box "shows".
const Code = "1234 5678"

// Token is what pairing with the mock yields.
const Token = "dh_mockpeertoken"

// Client is a mock peer.Client.
type Client struct {
	mu      sync.Mutex
	Info_   peer.Info
	Caps    []string
	Revoked bool
	// Down makes every call fail like an unreachable box.
	Down bool

	// The takeover (docs/archive/PLAN_TAKEOVER.md, T6): the mock box "confirms" on
	// the second fetch and hands out a small backup, sealed with the
	// password when there is one.
	key      *ecdh.PrivateKey
	takeover *takeover
	// Decline makes the mock box decline every takeover.
	Decline bool
	// Fetches counts FetchTakeover calls, for tests.
	Fetches int
}

type takeover struct {
	id       string
	password string
	secrets  bool
	polls    int
}

// New returns a mock whose DreamHub speaks the current API level.
func New() *Client {
	return &Client{
		Info_: peer.Info{Version: "0.9.0", API: peer.APILevel, MinHubAPI: 1, DeviceName: "Dreambox ONE (mock)", Pairing: true},
		Caps:  []string{"webcontrol", "recordings.local", "packages", "services", "logs", "terminal", "docker", "extensions"},
	}
}

func (c *Client) Info(context.Context, string) (peer.Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Down {
		return peer.Info{}, peer.ErrUnreachable
	}
	return c.Info_, nil
}

func (c *Client) Pair(_ context.Context, _ string, code, _ string) (peer.PairResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Down {
		return peer.PairResult{}, peer.ErrUnreachable
	}
	if strings.ReplaceAll(code, " ", "") != strings.ReplaceAll(Code, " ", "") {
		return peer.PairResult{}, peer.ErrBadCode
	}
	return peer.PairResult{Token: Token, Info: c.Info_}, nil
}

func (c *Client) Capabilities(_ context.Context, _ string, token string) (peer.Capabilities, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.Down:
		return peer.Capabilities{}, peer.ErrUnreachable
	case c.Revoked || token != Token:
		return peer.Capabilities{}, peer.ErrUnauthorized
	}
	return peer.Capabilities{Info: c.Info_, Capabilities: c.Caps}, nil
}

func (c *Client) check(token string) error {
	switch {
	case c.Down:
		return peer.ErrUnreachable
	case c.Revoked || token != Token:
		return peer.ErrUnauthorized
	}
	return nil
}

func (c *Client) TakeoverKey(_ context.Context, _ string, token string) (peer.TakeoverKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.check(token); err != nil {
		return peer.TakeoverKey{}, err
	}
	k, err := peer.NewTakeoverKey()
	if err != nil {
		return peer.TakeoverKey{}, err
	}
	c.key = k
	return peer.TakeoverKey{PublicKey: k.PublicKey().Bytes()}, nil
}

func (c *Client) RequestTakeover(_ context.Context, _ string, token string, in peer.TakeoverRequest) (peer.TakeoverTicket, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.check(token); err != nil {
		return peer.TakeoverTicket{}, err
	}
	t := &takeover{id: "mocktakeover", secrets: in.Secrets}
	if in.Password != nil {
		if c.key == nil {
			return peer.TakeoverTicket{}, &peer.RemoteError{Status: 400, Code: "takeover_key_missing"}
		}
		pw, err := peer.OpenPassword(c.key, *in.Password)
		c.key = nil
		if err != nil {
			return peer.TakeoverTicket{}, &peer.RemoteError{Status: 400, Code: "takeover_password_unreadable"}
		}
		t.password = pw
	} else if in.Secrets || in.CA {
		return peer.TakeoverTicket{}, &peer.RemoteError{Status: 400, Code: "backup_password_required"}
	}
	c.takeover = t
	return peer.TakeoverTicket{ID: t.id, ExpiresAt: time.Now().Add(peer.TakeoverLife).UTC()}, nil
}

func (c *Client) FetchTakeover(_ context.Context, _ string, token, id string) (peer.TakeoverState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Fetches++
	if err := c.check(token); err != nil {
		return peer.TakeoverState{}, err
	}
	t := c.takeover
	if t == nil || t.id != id {
		return peer.TakeoverState{}, peer.ErrTakeoverGone
	}
	if c.Decline {
		c.takeover = nil
		return peer.TakeoverState{}, peer.ErrTakeoverDeclined
	}
	t.polls++
	if t.polls < 2 {
		return peer.TakeoverState{State: peer.TakeoverPending, ExpiresAt: time.Now().Add(peer.TakeoverLife).UTC()}, peer.ErrTakeoverPending
	}
	c.takeover = nil
	file, err := mockBackup(t)
	if err != nil {
		return peer.TakeoverState{}, err
	}
	return peer.TakeoverState{State: peer.TakeoverReady, File: file}, nil
}

func (c *Client) CancelTakeover(_ context.Context, _ string, token, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.check(token); err != nil {
		return err
	}
	if c.takeover != nil && c.takeover.id == id {
		c.takeover = nil
	}
	return nil
}

// mockBackup is the mock box's backup: a push topic (which the receiver
// keeps) and, sealed, a made-up TMDB key.
func mockBackup(t *takeover) (json.RawMessage, error) {
	at := time.Now().UTC().Format(time.RFC3339)
	inner := map[string]any{
		"version": 2, "exportedAt": at,
		"settings":  map[string]any{"push.topic": "dreamhub-mock-box"},
		"dashboard": map[string]any{"tiles": []any{}},
	}
	if t.password == "" {
		inner["version"] = 1
		return json.Marshal(inner)
	}
	if t.secrets {
		inner["secrets"] = map[string]any{"settings": map[string]string{"tmdb.apiKey": "mock-tmdb-key"}}
	}
	plain, err := json.Marshal(inner)
	if err != nil {
		return nil, err
	}
	env, err := backupcrypt.Seal(plain, t.password)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"version": 2, "exportedAt": at, "encrypted": env})
}
