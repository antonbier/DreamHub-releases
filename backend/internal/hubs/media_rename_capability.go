package hubs

import (
	"context"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
)

// Rename by scheme as a plan capability (docs/RENAME_PLAN.md, R8): what the
// batch rename's preview does for the selection in MediaHub, for one
// recording or a few, so an Automations rule can propose it after a
// recording ends ("recording.finished" carries the file's path) and an
// assistant can propose it too. Either way it lands in the inbox as a
// proposal; the person opens it, sees before → after, and applies. Not
// safe to automate: a rename moves files a person may be looking for.
//
// Left out on purpose: the AI (a rule must not spend the daily AI budget
// on its own) and names chosen by hand. The person who wants either opens
// the recording in MediaHub's batch rename.

// maxRenameCapabilityPaths: a proposal is about a recording or a season,
// not the whole disk (the batch rename in MediaHub takes more).
const maxRenameCapabilityPaths = 50

type renameCapabilityArgs struct {
	Path         string   `json:"path"`
	Paths        []string `json:"paths"`
	Source       string   `json:"source"`
	Folders      bool     `json:"folders"`
	PlexScan     bool     `json:"plexScan"`
	JellyfinScan bool     `json:"jellyfinScan"`
}

func (h *Media) recordingsRenameCapability() capability.Entry {
	source := str(`where the name's facts come from: "metadata" (the recording's own details) or "tmdb" (completed by TMDB: the episode recognised, a film's year); default "tmdb" when a TMDB key is set, else "metadata"`, 10)
	source.Enum = []string{"metadata", "tmdb"}
	return capability.Entry{
		ID: "recordings.rename", Kind: capability.Plan, Hub: hub.IDMedia, Perm: perm.RecordingsManage,
		Title:       "Plan renaming recordings by the naming scheme",
		Description: "Prepares renaming recordings by the naming scheme set in Settings, Recordings (with all their side files), and returns a preview listing every recording before and after. It changes nothing: a person has to review and apply the plan in DreamHub. Give one recording as path (an automation passes $trigger.path of recording.finished) or up to 50 as paths. A recording already named by the scheme, being recorded or played, or whose new name is taken is left alone; when that leaves nothing to rename the answer is nothing_to_do. Only available when DreamHub runs on the box.",
		Input: obj(map[string]*capability.Schema{
			"path":         str("recording file (.ts), as recordings.search or recording.finished gives it", 1024),
			"paths":        {Type: capability.Array, Description: "recording files (.ts), as recordings.search gives them", Items: str("path of a recording", 1024), MaxItems: maxRenameCapabilityPaths},
			"source":       source,
			"folders":      prop(capability.Boolean, "also sort the recordings into folders by the folder schemes; default false"),
			"plexScan":     prop(capability.Boolean, "after renaming, ask the connected Plex to scan its libraries; default false"),
			"jellyfinScan": prop(capability.Boolean, "after renaming, ask the connected Jellyfin or Emby server to scan its libraries (needs an administrator's key); default false"),
		}),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var a renameCapabilityArgs
			if err := bindArgs(args, &a); err != nil {
				return plan.Plan{}, err
			}
			req, err := h.renameCapabilityRequest(ctx, c, a)
			if err != nil {
				return plan.Plan{}, err
			}
			res, err := h.buildBatchRename(ctx, c.User, req)
			if err != nil {
				return plan.Plan{}, capabilityPlanError(err)
			}
			if res.Plan == nil {
				return plan.Plan{}, &capability.Error{Code: capability.CodeNothingToDo, Message: nothingToRename(res.Items)}
			}
			return *res.Plan, nil
		},
	}
}

// renameCapabilityRequest turns the capability's input into the batch
// rename's request: the paths together, the source defaulting to TMDB when a
// key is set.
func (h *Media) renameCapabilityRequest(ctx context.Context, c capability.Caller, a renameCapabilityArgs) (batchRenameRequest, error) {
	var paths []string
	if p := strings.TrimSpace(a.Path); p != "" {
		paths = append(paths, p)
	}
	for _, p := range a.Paths {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 || len(paths) > maxRenameCapabilityPaths {
		return batchRenameRequest{}, &capability.Error{Code: capability.CodeInvalid, Message: "give path or paths: 1 to 50 recordings"}
	}
	src := a.Source
	if src == "" {
		src = "metadata"
		if h.TMDB != nil && h.Settings != nil {
			if v, err := h.Settings.Values(ctx, c.User); err == nil && v.String(connector.KeyTMDBAPIKey) != "" {
				src = "tmdb"
			}
		}
	}
	return batchRenameRequest{Paths: paths, Source: src, Folders: a.Folders, PlexScan: a.PlexScan, JellyfinScan: a.JellyfinScan}, nil
}

// nothingToRename says why no recording is renamed: each state or skip
// reason once, in a stable order ("already_named, target_exists").
func nothingToRename(items []batchItem) string {
	seen := map[string]bool{}
	for _, it := range items {
		why := it.Reason
		if it.Status == BatchUnchanged {
			why = "already_named"
		}
		if why != "" {
			seen[why] = true
		}
	}
	whys := make([]string, 0, len(seen))
	for w := range seen {
		whys = append(whys, w)
	}
	sort.Strings(whys)
	if len(whys) == 0 {
		return "nothing to rename"
	}
	return "nothing to rename: " + strings.Join(whys, ", ")
}
