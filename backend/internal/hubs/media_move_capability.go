package hubs

import (
	"context"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
)

// Moving recordings as a plan capability: what the *Move …* preview in the
// recordings does, so an assistant can propose it and an Automations rule can
// file a finished recording ("recording.finished" carries its path). Either
// way it lands in the inbox as a proposal; the person sees every file's new
// place and applies. A move is undone for a day through the change log.

// maxMoveCapabilityPaths keeps a proposal about a recording or a season.
const maxMoveCapabilityPaths = 50

type moveCapabilityArgs struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
	Dir   string   `json:"dir"`
}

func (h *Media) recordingsMoveCapability() capability.Entry {
	return capability.Entry{
		ID: "recordings.move", Kind: capability.Plan, Hub: hub.IDMedia, Perm: perm.RecordingsManage,
		Title:       "Plan moving recordings into another folder",
		Description: "Prepares moving recordings, with all their side files, into another recording folder (made on the way when it does not exist yet) and returns a preview listing every recording and where it goes. It changes nothing: a person has to open the proposal in DreamHub and confirm. Give either `path` (one recording file, as recordings.search or recording.finished gives it) or `paths`, and `dir`, the absolute target folder, which must be a recording folder or below one (recordings.search shows folders). Only works when DreamHub runs on the box itself.",
		Input: required(obj(map[string]*capability.Schema{
			"path":  str("recording file (.ts)", 1024),
			"paths": {Type: capability.Array, Description: "recording files (.ts)", Items: str("path of a recording", 1024), MaxItems: maxMoveCapabilityPaths},
			"dir":   str("absolute target folder, e.g. /media/hdd/movie/Serien/Dark", 1024),
		}), "dir"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var a moveCapabilityArgs
			if err := bindArgs(args, &a); err != nil {
				return plan.Plan{}, err
			}
			paths := a.Paths
			if a.Path != "" {
				paths = append([]string{a.Path}, paths...)
			}
			if len(paths) == 0 {
				return plan.Plan{}, &capability.Error{Code: capability.CodeInvalid, Message: "give path or paths"}
			}
			_, pl, err := h.buildMove(ctx, c.User, moveRequest{Paths: paths, Dir: a.Dir})
			if err != nil {
				return plan.Plan{}, capabilityPlanError(err)
			}
			if pl == nil {
				return plan.Plan{}, &capability.Error{Code: capability.CodeNothingToDo, Message: "nothing would move: the recordings are in that folder already, or each was skipped"}
			}
			return *pl, nil
		},
	}
}
