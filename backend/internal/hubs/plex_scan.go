package hubs

import (
	"context"
	"errors"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// Asking Plex to scan its library after files were renamed or moved
// (docs/RENAME_PLAN.md, R5). MediaHub offers it as a step of its batch
// rename plan (media_plex.go); this file is PlexHub's side: which libraries,
// and the call itself. It changes nothing in Plex but its own file index, and
// only when the server answers — there is no queue that would scan later.

// scanTimeout bounds each call to the server.
const scanTimeout = 8 * time.Second

// ScanTargets are the libraries a scan would ask Plex to look at: the shown
// series libraries when shows is set, the shown film libraries when movies is.
// It asks the server itself (not the cache), so an answer means Plex is there.
func (h *Plex) ScanTargets(ctx context.Context, shows, movies bool) ([]plex.Library, error) {
	if h.Client == nil {
		return nil, errNotConfigured
	}
	c, err := h.config(ctx)
	if err != nil {
		return nil, err
	}
	if !c.configured() {
		return nil, errNotConfigured
	}
	if !h.worthTrying() {
		return nil, plex.ErrUnreachable
	}
	fctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	libs, err := h.Client.Libraries(fctx, c.conn)
	h.note(err)
	if err != nil {
		return nil, err
	}
	var out []plex.Library
	for _, l := range libs {
		if shown(l, c) && ((l.Type == "show" && shows) || (l.Type == "movie" && movies)) {
			out = append(out, l)
		}
	}
	return out, nil
}

// Scan asks Plex to scan each library. It goes on after a failure and returns
// them all joined, so one library that refuses doesn't leave the others
// unscanned.
func (h *Plex) Scan(ctx context.Context, libs []plex.Library) error {
	c, err := h.config(ctx)
	if err != nil {
		return err
	}
	if !c.configured() || h.Client == nil {
		return errNotConfigured
	}
	var errs []error
	for _, l := range libs {
		fctx, cancel := context.WithTimeout(ctx, scanTimeout)
		err := h.Client.ScanLibrary(fctx, c.conn, l.ID)
		cancel()
		h.note(err)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
