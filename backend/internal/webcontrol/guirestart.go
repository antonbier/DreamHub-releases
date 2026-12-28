package webcontrol

import (
	"context"
	"net/http"
	"net/url"
)

// GUIRestarter restarts enigma2's user interface ("Restart GUI", powerstate
// 3). enigma2 then writes every setting it holds in memory to disk, which is
// why box settings offers it (docs/BOXSETTINGS_PLAN.md, S4); it also stops a
// running recording and takes the picture away for a while. Checked on the
// Solo2 and the One (ARCHITECTURE.md); it does nothing while the box is in
// standby.
type GUIRestarter interface {
	RestartGUI(ctx context.Context) error
}

// RestartGUI asks for powerstate 3. An OpenWebif box takes it as a GET on its
// own API, a Dreambox as a POST on WebControl.
func (c *HTTPClient) RestartGUI(ctx context.Context) error {
	defer c.wrote()
	var body interface{ Close() error }
	var err error
	if c.runsOpenWebif(ctx) {
		body, err = c.get(ctx, "/api/powerstate?"+url.Values{"newstate": {"3"}}.Encode())
	} else {
		body, err = c.do(ctx, http.MethodPost, "/web/powerstate", url.Values{"newstate": {"3"}})
	}
	if err != nil {
		return err
	}
	return body.Close()
}
