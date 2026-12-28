// Package mock implements extension.Client without a real extension
// process — a demo "smart socket" (status: on/off, one toggle action),
// deliberately the same smallest-possible shape
// docs/archive/EXTENSIONHUB_PLAN.md names for the first real reference extension
// (eWeLink/Sonoff), so the Extensions nav entry has something to show in
// mock mode and development, per PRINCIPLES.md's "Mock-first development".
// Registered directly into the registry (app.go) rather than over the
// real loopback handshake, since there's no separate process to run one
// from.
package mock

import (
	"context"
	"strconv"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/extension"
)

const actionToggle = "toggle"

// Client is a deterministic extension.Client: one socket, flips on Apply.
type Client struct {
	mu   sync.Mutex
	name string
	key  string
	on   bool
	rev  int // bumped on every flip, the fingerprint
}

var (
	_ extension.Client         = (*Client)(nil)
	_ extension.SettingsClient = (*Client)(nil)
)

// New returns a mock client, socket on.
func New() *Client { return &Client{on: true, name: "Smart socket"} }

func (c *Client) Widgets(ctx context.Context) ([]extension.Widget, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, tone := "Off", extension.ToneBad
	label := "Turn on"
	on := c.on
	if c.on {
		value, tone, label = "On", extension.ToneGood, "Turn off"
	}
	return []extension.Widget{
		{Type: extension.WidgetStatus, Label: c.name, Value: value, Tone: tone, Tile: true, Checked: &on},
		{Type: extension.WidgetList, Label: c.name + " · Usage", Tile: true, Rows: []extension.ListRow{
			{Label: "Power", Value: "212.5 W"}, {Label: "Today", Value: "1.42 kWh"}, {Label: "This month", Value: "18.30 kWh"}}},
		{Type: extension.WidgetAction, Label: c.name, ActionID: actionToggle, ButtonLabel: label},
	}, nil
}

func (c *Client) PlanAction(ctx context.Context, actionID string) (extension.ActionPreview, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if actionID != actionToggle {
		return extension.ActionPreview{}, extensionUnknownAction(actionID)
	}
	summary := "Turning the socket off."
	if !c.on {
		summary = "Turning the socket on."
	}
	return extension.ActionPreview{Summary: summary, Fingerprint: fingerprint(c.on, c.rev)}, nil
}

func (c *Client) Apply(ctx context.Context, actionID, fp string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if actionID != actionToggle {
		return extensionUnknownAction(actionID)
	}
	if fp != fingerprint(c.on, c.rev) {
		return extension.ErrStale
	}
	c.on = !c.on
	c.rev++
	return nil
}

func fingerprint(on bool, rev int) string {
	if on {
		return "on-" + strconv.Itoa(rev)
	}
	return "off-" + strconv.Itoa(rev)
}

type unknownActionError string

func (e unknownActionError) Error() string { return "extension/mock: unknown action " + string(e) }

func (e unknownActionError) Is(target error) bool { return target == extension.ErrUnknownAction }

func extensionUnknownAction(id string) error { return unknownActionError(id) }

// Settings is a demo form: a name and a secret key, kept in memory.
func (c *Client) Settings(context.Context) ([]extension.SettingField, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return []extension.SettingField{
		{Key: "name", Label: "Name", Type: extension.SettingText, Value: c.name},
		{Key: "key", Label: "Device key", Type: extension.SettingSecret, Set: c.key != "", Help: "From the maker's account."},
	}, nil
}

func (c *Client) SaveSettings(_ context.Context, values map[string]string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := values["name"]; ok {
		if v == "" {
			return &extension.SettingsError{Message: "Der Name darf nicht leer sein."}
		}
		c.name = v
	}
	if v := values["key"]; v != "" {
		c.key = v
	}
	return nil
}
