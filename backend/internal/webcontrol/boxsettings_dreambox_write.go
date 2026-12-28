package webcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Changing a setting on a Dreambox (docs/BOXSETTINGS_PLAN.md, S3 on a
// Dreambox): its WebControl cannot, so the DreamHub plugin inside enigma2 does,
// through POST /dreamhub/settings/set (enigma2-plugin/src/websettings.py). The
// plugin refuses unless the switch "Change box settings from DreamHub" in its
// settings on the TV is on (off by default); until then CanWriteSettings is
// false and the page stays read-only.

// ErrSettingsWritesOff: the plugin has the route but the switch on the TV is off.
var ErrSettingsWritesOff = errors.New("webcontrol: changing settings is turned off in DreamHub's settings on the box")

// settingsWrites asks the plugin whether its set route is there and switched on;
// err is ErrNeedsPlugin when the box has no plugin route at all.
func (c *HTTPClient) settingsWritesErr(ctx context.Context) (bool, error) {
	var info struct {
		API    int  `json:"api"`
		Writes bool `json:"writes"`
	}
	if err := c.dreamboxGet(ctx, "info", nil, &info); err != nil {
		return false, err
	}
	return info.API >= 1 && info.Writes, nil
}

func (c *HTTPClient) settingsWrites(ctx context.Context) bool {
	on, err := c.settingsWritesErr(ctx)
	return err == nil && on
}

// storeOfSection is the plugin's store a section of this backend belongs to:
// the tree sections name it, a setup menu is the main settings file.
func storeOfSection(section string) string {
	if store, _, ok := parseTreeKey(section); ok {
		return store
	}
	return "settings"
}

// setDreambox changes one setting through the plugin. The plugin checks the
// value against the element (a wrong choice would silently become the default
// on DreamOS), sets it, saves it and writes the settings file.
func (c *HTTPClient) setDreambox(ctx context.Context, section, path string, value any) error {
	on, err := c.settingsWritesErr(ctx)
	switch {
	case errors.Is(err, ErrNeedsPlugin):
		return ErrReadOnlyBox
	case err != nil:
		return err
	case !on:
		return ErrSettingsWritesOff
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("webcontrol: set %s: %w", path, err)
	}
	defer c.wrote()
	body, err := c.doWithHeader(ctx, http.MethodPost, dreamboxSettingsPath+"set",
		url.Values{"store": {storeOfSection(section)}, "path": {path}, "value": {string(raw)}}, http.Header{"X-Dreamhub-Request": {"1"}})
	if err != nil {
		return err
	}
	defer body.Close()
	var res struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<16)).Decode(&res); err != nil {
		return fmt.Errorf("webcontrol: %sset: %w", dreamboxSettingsPath, err)
	}
	switch {
	case res.OK:
		return nil
	case res.Error == "writes_off":
		return ErrSettingsWritesOff
	}
	return &RejectedError{Op: "set " + path, Text: res.Error + ": " + res.Message}
}
