package hubs

import (
	"context"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

// Asking Jellyfin or Emby to scan after files were renamed or moved
// (docs/archive/PLAN_JELLYFIN.md, J6). MediaHub offers it as a step of its batch
// rename plan (media_jellyfin.go); this file is the hub's side: which server
// and the call itself. Both servers only offer "scan every library" and want
// an administrator's key for it (J1), so there is no choice of library. It
// changes nothing on the server but its own file index.

// jellyfinScanTimeout bounds the call to the server.
const jellyfinScanTimeout = 8 * time.Second

// ScanTarget asks the server itself (not the cache) whether it is there and
// which dialect it speaks, so an answer means the scan can be asked for.
func (h *Jellyfin) ScanTarget(ctx context.Context) (kind string, err error) {
	if h.Client == nil {
		return "", errNotConfigured
	}
	c, err := h.config(ctx)
	if err != nil {
		return "", err
	}
	if !c.reachable() {
		return "", errNotConfigured
	}
	if !h.worthTrying() {
		return "", jellyfin.ErrUnreachable
	}
	fctx, cancel := context.WithTimeout(ctx, jellyfinScanTimeout)
	defer cancel()
	// The public description needs no key: it proves the server answers, and
	// names its dialect while none is stored (detectKind keeps it for later).
	info, err := h.Client.PublicInfo(fctx, c.conn.URL)
	h.note(err)
	if err != nil {
		return "", err
	}
	if c.conn.Kind == "" {
		_ = h.detectKind(fctx, &c) // asks again, once: it stores the answer
		return jellyfin.NormalizeKind(info.Kind), nil
	}
	return jellyfin.NormalizeKind(c.conn.Kind), nil
}

// TagKind is the dialect the id tags in folder names are written in: the
// connected server's, "" when none is set up. It never calls the server.
func (h *Jellyfin) TagKind(ctx context.Context) string {
	c, err := h.config(ctx)
	if err != nil || !c.reachable() {
		return ""
	}
	return jellyfin.NormalizeKind(c.conn.Kind)
}

// Scan asks the server to look for new and renamed files in all libraries.
func (h *Jellyfin) Scan(ctx context.Context) error {
	c, err := h.config(ctx)
	if err != nil {
		return err
	}
	if !c.reachable() || h.Client == nil {
		return errNotConfigured
	}
	fctx, cancel := context.WithTimeout(ctx, jellyfinScanTimeout)
	defer cancel()
	err = h.Client.Scan(fctx, c.conn)
	h.note(err)
	return err
}
