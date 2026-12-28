package hubs

import (
	"context"
	"encoding/json"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// Plan capabilities (K4, docs/assistant/CAPABILITIES_PLAN.md) call the same
// plan builders as the REST routes and return the pending plan's preview.
// Nothing here applies a plan: applying is a person's step in DreamHub, and
// tokens of kind mcp/agent are refused there (K5).
//
// Not offered, because there is no plan to wrap: series.follow (SerienRecorder
// markers are read only in DreamHub today) and adscan.run (analysing changes
// nothing and runs as a job; the plan is the step after it, recordings.mark_ads).

// RegisterPlanCapabilities adds the plan capabilities for the hubs given.
func RegisterPlanCapabilities(reg *capability.Registry, timer *Timer, media *Media, netcast *Netcast, library *LibraryHub) error {
	var entries []capability.Entry
	if timer != nil {
		entries = append(entries, timer.timerCreateCapability(), timer.timerDeleteCapability(), timer.timerSetEnabledCapability(), timer.timerChangeCapability())
	}
	if media != nil {
		entries = append(entries, media.recordingsTrashCapability(), media.recordingsMarkAdsCapability(), media.recordingsRenameCapability(), media.recordingsMoveCapability())
	}
	if netcast != nil {
		entries = append(entries, netcast.reviewPlanCapability())
	}
	if library != nil {
		entries = append(entries, library.requestCapability())
	}
	for _, e := range entries {
		if err := reg.Register(e); err != nil {
			return err
		}
	}
	return nil
}

// bindArgs fills dst from validated capability arguments.
func bindArgs(args map[string]any, dst any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return &capability.Error{Code: capability.CodeInvalid, Message: "input is not valid"}
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return &capability.Error{Code: capability.CodeInvalid, Message: "input is not valid"}
	}
	return nil
}

func required(s *capability.Schema, names ...string) *capability.Schema {
	s.Required = names
	return s
}

func timerRefProps() map[string]*capability.Schema {
	return map[string]*capability.Schema{
		"serviceReference": str("the timer's service reference, exactly as timers.list gives it", 200),
		"begin":            prop(capability.Integer, "the timer's begin, Unix seconds UTC, exactly as timers.list gives it (including margins)"),
		"end":              prop(capability.Integer, "the timer's end, Unix seconds UTC, exactly as timers.list gives it (including margins)"),
	}
}

func (h *Timer) timerCreateCapability() capability.Entry {
	margin := func(desc string) *capability.Schema {
		s := prop(capability.Integer, desc)
		s.Min, s.Max = capability.Num(0), capability.Num(MaxMargin)
		return s
	}
	return capability.Entry{
		ID: "timer.create", Kind: capability.Plan, Hub: hub.IDTimer, Perm: perm.TimersPlan,
		// The one core plan a rule's run stage may ever use (R4): a new
		// timer is visible, reversible in TimerHub and bounded by the
		// rule's limits. Everything else stays a proposal.
		SafeToAutomate: true,
		Title:          "Plan a new timer",
		Description:    "Prepares a recording timer and returns a preview with warnings (duplicate, tuner conflict). It changes nothing: a person has to review and apply the plan in DreamHub. begin and end are the broadcast times (Unix seconds, UTC); the box's margins are added on top unless marginBefore/marginAfter (minutes) are given. Take serviceReference, eventId and times from guide.search, never invent them. Internet channels cannot be recorded.",
		Input: required(obj(map[string]*capability.Schema{
			"serviceReference": str("service reference of the channel, as guide.search gives it", 200),
			"serviceName":      str("channel name, for the preview", 200),
			"name":             str("title of the recording", 200),
			"description":      str("short description", 500),
			"begin":            prop(capability.Integer, "broadcast start, Unix seconds UTC"),
			"end":              prop(capability.Integer, "broadcast end, Unix seconds UTC; at most 24 hours after begin"),
			"marginBefore":     margin("minutes to start earlier"),
			"marginAfter":      margin("minutes to stop later"),
			"eventId":          prop(capability.Integer, "EPG event id, as guide.search gives it, so the box links the timer to the programme"),
		}), "serviceReference", "name", "begin", "end"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req createRequest
			if err := bindArgs(args, &req); err != nil {
				return plan.Plan{}, err
			}
			pl, err := h.buildCreate(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}

func (h *Timer) timerDeleteCapability() capability.Entry {
	return capability.Entry{
		ID: "timer.delete", Kind: capability.Plan, Hub: hub.IDTimer, Perm: perm.TimersPlan,
		Title:       "Plan deleting a timer",
		Description: "Prepares deleting one timer, identified by serviceReference, begin and end exactly as timers.list gives them, and returns a preview. It changes nothing: a person has to review and apply the plan in DreamHub. A timer that is recording right now gets a warning. Only timers the owner of the token may change can be planned.",
		Input:       required(obj(timerRefProps()), "serviceReference", "begin", "end"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req deleteRequest
			if err := bindArgs(args, &req); err != nil {
				return plan.Plan{}, err
			}
			pl, err := h.buildDelete(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}

func (h *Timer) timerSetEnabledCapability() capability.Entry {
	props := timerRefProps()
	props["enabled"] = prop(capability.Boolean, "true to enable the timer, false to disable it")
	return capability.Entry{
		ID: "timer.set_enabled", Kind: capability.Plan, Hub: hub.IDTimer, Perm: perm.TimersPlan,
		Title:       "Plan disabling or enabling a timer",
		Description: "Prepares switching one timer off (it stays in the list but does not record) or on again, identified as in timer.delete, and returns a preview. It changes nothing: a person has to review and apply the plan in DreamHub. A timer that is recording right now cannot be disabled; enabling shows a tuner conflict estimate.",
		Input:       required(obj(props), "serviceReference", "begin", "end", "enabled"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req toggleRequest
			if err := bindArgs(args, &req); err != nil {
				return plan.Plan{}, err
			}
			pl, err := h.buildToggle(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}

func (h *Timer) timerChangeCapability() capability.Entry {
	props := timerRefProps()
	props["name"] = str("the timer's new name", 200)
	props["description"] = str("the timer's new description", 1000)
	props["newBegin"] = prop(capability.Integer, "the new begin, Unix seconds UTC, margins included; not for a running or repeating timer")
	props["newEnd"] = prop(capability.Integer, "the new end, Unix seconds UTC, margins included; not for a repeating timer")
	props["extendEnd"] = &capability.Schema{Type: capability.Integer, Description: "seconds to add to the timer's current end (60 to 14400), instead of newEnd; for overtime on a live broadcast", Min: capability.Num(60), Max: capability.Num(14400)}
	props["afterEvent"] = str("what the box does afterwards: 0 nothing, 1 standby, 2 deep standby, 3 automatic", 1)
	return capability.Entry{
		ID: "timer.change", Kind: capability.Plan, Hub: hub.IDTimer, Perm: perm.TimersPlan,
		Title:       "Plan editing a timer",
		Description: "Prepares changing one timer's name, description, start, end or what happens afterwards, identified as in timer.delete, and returns a preview with before and after and a tuner conflict estimate. It changes nothing: a person has to review and apply the plan in DreamHub. A timer that has run cannot be edited; a running one only changes its end.",
		Input:       required(obj(props), "serviceReference", "begin", "end"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var in struct {
				ServiceReference string  `json:"serviceReference"`
				Begin            int64   `json:"begin"`
				End              int64   `json:"end"`
				Name             *string `json:"name"`
				Description      *string `json:"description"`
				NewBegin         *int64  `json:"newBegin"`
				NewEnd           *int64  `json:"newEnd"`
				AfterEvent       *string `json:"afterEvent"`
				ExtendEnd        *int64  `json:"extendEnd"`
			}
			if err := bindArgs(args, &in); err != nil {
				return plan.Plan{}, err
			}
			if in.ExtendEnd != nil {
				if in.NewEnd != nil {
					return plan.Plan{}, &capability.Error{Code: capability.CodeInvalid, Message: "give newEnd or extendEnd, not both"}
				}
				end := in.End + *in.ExtendEnd
				in.NewEnd = &end
			}
			req := changeRequest{ServiceReference: in.ServiceReference, Begin: in.Begin, End: in.End,
				Change: timerFields{Name: in.Name, Description: in.Description, Begin: in.NewBegin, End: in.NewEnd, AfterEvent: in.AfterEvent}}
			pl, err := h.buildChange(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}

func (h *Media) recordingsTrashCapability() capability.Entry {
	paths := &capability.Schema{Type: capability.Array, Description: "recording files (.ts), as recordings.search gives them", Items: str("path of a recording", 1024), MaxItems: 50}
	return capability.Entry{
		ID: "recordings.trash", Kind: capability.Plan, Hub: hub.IDMedia, Perm: perm.RecordingsManage,
		Title:       "Plan moving recordings to the trash",
		Description: "Prepares moving up to 50 recordings to the trash (they can be restored from there) and returns a preview listing every file. It changes nothing: a person has to review and apply the plan in DreamHub, with the PIN when the profile has one. Recordings being recorded or played right now are refused. Only available when DreamHub runs on the box.",
		Input:       required(obj(map[string]*capability.Schema{"paths": paths}), "paths"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req pathsRequest
			if err := bindArgs(args, &req); err != nil || len(req.Paths) == 0 {
				return plan.Plan{}, &capability.Error{Code: capability.CodeInvalid, Message: "paths must hold at least one recording"}
			}
			roots, err := h.fileOpsRoots(ctx)
			if err != nil {
				return plan.Plan{}, capabilityPlanError(err)
			}
			clean, err := h.cleanPaths(req.Paths, roots)
			if err != nil {
				return plan.Plan{}, capabilityPlanError(err)
			}
			// The assistant works on recordings only: an ordinary video file (.mp4, .mkv) is
			// managed by a person in Recordings (docs/PLAN_RC113_FEEDBACK.md, M3).
			for _, p := range clean {
				if recfs.IsVideoFile(p) {
					return plan.Plan{}, &capability.Error{Code: capability.CodeInvalid, Message: "paths must be recordings (.ts); video files are not handled here"}
				}
			}
			pl, err := h.buildTrash(ctx, c.User, clean)
			return pl, capabilityPlanError(err)
		},
	}
}

func (h *Media) recordingsMarkAdsCapability() capability.Entry {
	span := required(obj(map[string]*capability.Schema{
		"start": prop(capability.Number, "start of the ad break in seconds from the beginning"),
		"end":   prop(capability.Number, "end of the ad break in seconds"),
	}), "start", "end")
	return capability.Entry{
		ID: "recordings.mark_ads", Kind: capability.Plan, Hub: hub.IDMedia, Perm: perm.RecordingsManage,
		Title:       "Plan marking ad breaks",
		Description: "Prepares writing ad breaks into a recording's cut list so the remote can jump past them; the recording itself is not changed. The recording must already have been analysed in DreamHub (the breaks must lie inside it). Returns a preview. It changes nothing: a person has to review and apply the plan in DreamHub. Only available when DreamHub runs on the box.",
		Input: required(obj(map[string]*capability.Schema{
			"path":   str("recording file (.ts), as recordings.search gives it", 1024),
			"blocks": {Type: capability.Array, Description: "the ad breaks", Items: span, MaxItems: 50},
		}), "path", "blocks"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req markRequest
			if err := bindArgs(args, &req); err != nil || req.Path == "" || len(req.Blocks) == 0 {
				return plan.Plan{}, &capability.Error{Code: capability.CodeInvalid, Message: "path and at least one block are required"}
			}
			pl, err := h.buildMark(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}
