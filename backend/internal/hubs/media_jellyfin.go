package hubs

import (
	"context"
	"errors"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Jellyfin / Emby naming and the library scan (docs/archive/PLAN_JELLYFIN.md, J6).
//
// The preset's folder names carry the id tag in the form of the connected
// server (naming.Extra.Emby, from TagKind); the facts come from the same TMDB
// lookup as Plex's (media_plex.go). The scan step is the same as Plex's: only
// when asked for, always listed in the preview, asked for after the files
// moved, and a server that went away in between is a note, not a failure.

// JellyfinScanner is what the batch rename needs of the Jellyfin / Emby hub:
// the dialect of the connected server (also the proof that it answers), the
// scan, and the dialect for the tags without calling the server. nil, or a
// hub that isn't set up, leaves the step out and the tags in Jellyfin's form.
type JellyfinScanner interface {
	ScanTarget(ctx context.Context) (kind string, err error)
	TagKind(ctx context.Context) string
	Scan(ctx context.Context) error
}

// batchJellyfinScan is the batch plan's answer to "jellyfinScan": which
// server will be asked to scan, or why none will.
type batchJellyfinScan struct {
	// Server: "jellyfin" or "emby".
	Server string `json:"server,omitempty"`
	// Error: jellyfin_not_configured, jellyfin_offline or
	// jellyfin_unauthorized.
	Error string `json:"error,omitempty"`
}

// planJellyfinScan works out the plan's server step: the server to scan, or
// the reason there is none.
func (h *Media) planJellyfinScan(ctx context.Context) (*batchJellyfinScan, bool) {
	if h.JellyfinScan == nil {
		return &batchJellyfinScan{Error: CodeJellyfinNotConfigured}, false
	}
	kind, err := h.JellyfinScan.ScanTarget(ctx)
	if err != nil {
		return &batchJellyfinScan{Error: jellyfinScanCode(err)}, false
	}
	return &batchJellyfinScan{Server: kind}, true
}

func jellyfinScanCode(err error) string {
	switch {
	case errors.Is(err, errNotConfigured):
		return CodeJellyfinNotConfigured
	case errors.Is(err, jellyfin.ErrUnauthorized):
		return CodeJellyfinUnauthorized
	}
	return CodeJellyfinOffline
}

// scanJellyfinAfter asks the server to scan after the files moved. The rename
// is done by then and stays done.
func (h *Media) scanJellyfinAfter(ctx context.Context, server string) string {
	user, _ := httpx.User(ctx)
	err := h.JellyfinScan.Scan(ctx)
	entry := store.ChangeEntry{UserID: user.ID, Action: "media.jellyfinScan", Summary: "Asked " + jellyfinServerName(server) + " to scan its libraries after the rename"}
	state := "done"
	if err != nil {
		state, entry.Summary = "failed", "Asked "+jellyfinServerName(server)+" to scan after the rename, but it did not answer: "+jellyfinScanCode(err)
	}
	if h.Store != nil {
		_ = h.Store.AppendChange(ctx, entry)
	}
	return state
}

func jellyfinServerName(kind string) string {
	if kind == jellyfin.ServerEmby {
		return "Emby"
	}
	return "Jellyfin"
}

// jellyfinScanChange is the plan's line for the scan step.
func jellyfinScanChange(server string) plan.Change {
	return plan.Change{Type: "jellyfin.scan", After: jellyfinServerName(server)}
}

// tagEmby says whether the id tags are written in Emby's form: only when the
// connected server is an Emby.
func (h *Media) tagEmby(ctx context.Context) bool {
	return h.JellyfinScan != nil && h.JellyfinScan.TagKind(ctx) == jellyfin.ServerEmby
}
