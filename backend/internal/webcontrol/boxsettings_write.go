package webcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
)

// BoxSettingsWriter is the write side of the receiver's setup menus
// (docs/BOXSETTINGS_PLAN.md, S3). A change is made from inside enigma2 only —
// its notifiers run and most settings act at once; the settings file is
// never edited from outside, enigma2 would overwrite it on shutdown.
//
// An OpenWebif box has it (POST /api/saveconfig); a Dreambox through its
// DreamHub plugin (boxsettings_dreambox_write.go), when the switch on the TV is on.
type BoxSettingsWriter interface {
	// CanWriteSettings says whether the box can be changed from here.
	CanWriteSettings(ctx context.Context) bool
	// SetConfig sets one item of a section to value: a bool, a number, a
	// string, or for a multi-choice a list of numbers. It does not read the
	// value back; the caller does.
	SetConfig(ctx context.Context, section, path string, value any) error
}

// ErrReadOnlyBox: the box has no way to change its settings from here.
var ErrReadOnlyBox = errors.New("webcontrol: this box's settings cannot be changed from here")

// CanWriteSettings: an OpenWebif box can; a Dreambox can when its DreamHub
// plugin has the set route and the switch on the TV is on.
func (c *HTTPClient) CanWriteSettings(ctx context.Context) bool {
	if c.runsOpenWebif(ctx) {
		return true
	}
	return c.settingsWrites(ctx)
}

// SetConfig changes one setting through OpenWebif's /api/saveconfig. A
// multi-choice is a toggle there — each call adds or removes one value
// (checked on the Solo2) — so the list is turned into one call per value
// that differs, reading the list back in between.
func (c *HTTPClient) SetConfig(ctx context.Context, section, path string, value any) error {
	if !c.runsOpenWebif(ctx) {
		if !validSectionKey(section) {
			return fmt.Errorf("webcontrol: invalid section key %q", section)
		}
		return c.setDreambox(ctx, section, path, value)
	}
	if !validSectionKey(section) {
		return fmt.Errorf("webcontrol: invalid section key %q", section)
	}
	if want, ok := value.([]any); ok {
		return c.setMulti(ctx, section, path, want)
	}
	return c.saveConfig(ctx, path, scalarString(value))
}

func (c *HTTPClient) saveConfig(ctx context.Context, path, value string) error {
	defer c.wrote()
	body, err := c.do(ctx, http.MethodPost, "/api/saveconfig", url.Values{"key": {path}, "value": {value}})
	if err != nil {
		return err
	}
	defer body.Close()
	var res struct {
		Result  bool   `json:"result"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<16)).Decode(&res); err != nil {
		return fmt.Errorf("webcontrol: parsing /api/saveconfig response: %w", err)
	}
	if !res.Result {
		return &RejectedError{Op: "set " + path, Text: res.Message}
	}
	return nil
}

func (c *HTTPClient) setMulti(ctx context.Context, section, path string, want []any) error {
	wantSet := map[string]bool{}
	for _, v := range want {
		wantSet[scalarString(v)] = true
	}
	items, err := c.ConfigItems(ctx, section)
	if err != nil {
		return err
	}
	var cur []any
	found := false
	for _, it := range items {
		if it.Path == path {
			cur, _ = it.Value.([]any)
			found = true
		}
	}
	if !found {
		return &RejectedError{Op: "set " + path, Text: "no such setting"}
	}
	have := map[string]bool{}
	for _, v := range cur {
		have[scalarString(v)] = true
	}
	for _, v := range togglesFor(have, wantSet) {
		if err := c.saveConfig(ctx, path, v); err != nil {
			return err
		}
	}
	return nil
}

// togglesFor lists the values to toggle to get from have to want, in a
// stable order.
func togglesFor(have, want map[string]bool) []string {
	var out []string
	for v := range want {
		if !have[v] {
			out = append(out, v)
		}
	}
	for v := range have {
		if !want[v] {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, aerr := strconv.ParseFloat(out[i], 64)
		b, berr := strconv.ParseFloat(out[j], 64)
		if aerr == nil && berr == nil && a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out
}
