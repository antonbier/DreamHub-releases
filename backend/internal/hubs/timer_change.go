package hubs

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Editing a timer (docs/PLAN_TIMERS_UX.md, T2, decision D6). The box's
// /web/timerchange has a bug in its conflict path: it changes the timer in
// memory, then fails on an undefined variable and reports a failure
// (ARCHITECTURE.md, "Timer write endpoints"). So DreamHub
//
//  1. estimates the conflict itself at plan time (the same estimate as for a
//     new timer) and refuses what can never work (a finished timer, a
//     running one's start, a time in the past);
//  2. changes the timer with timerchange (old values in channelOld / beginOld
//     / endOld);
//  3. reads the timer list back and compares — the box's answer alone is not
//     trusted, either way;
//  4. on any difference sends a second timerchange with the old values (a
//     half-changed timer is found under the new values) and reads again.

const (
	// CodeTimerChangeRunning: a running timer's start and channel stay.
	CodeTimerChangeRunning = "timer_change_running"
	// CodeTimerFinished: a timer that has run (or ended) cannot be edited.
	CodeTimerFinished = "timer_finished"
	// CodeTimerChangeRestored: the change failed and the timer was put back.
	CodeTimerChangeRestored = "timer_change_restored"
	// CodeTimerChangeBroken: the change failed and putting the timer back
	// failed too; the details carry how it was.
	CodeTimerChangeBroken = "timer_change_broken"
	// CodeTimerRepeatTimes: the times of a repeating timer stay as listed.
	CodeTimerRepeatTimes = "timer_repeat_times"
)

// timerFields are the values of a timer that can change. A nil pointer means
// "leave as it is".
type timerFields struct {
	ServiceReference *string `json:"serviceReference,omitempty"`
	Begin            *int64  `json:"begin,omitempty"`
	End              *int64  `json:"end,omitempty"`
	Name             *string `json:"name,omitempty"`
	Description      *string `json:"description,omitempty"`
	// Location is the recording folder ("" = the box's preferred one).
	Location *string `json:"location,omitempty"`
	Tags     *string `json:"tags,omitempty"`
	// AfterEvent: "0" nothing, "1" standby, "2" deep standby, "3" auto.
	AfterEvent *string `json:"afterEvent,omitempty"`
	// Repeated is the weekday bit mask (bit 0 = Monday), 0 = once.
	Repeated *int  `json:"repeated,omitempty"`
	Disabled *bool `json:"disabled,omitempty"`
}

type changeRequest struct {
	// ServiceReference, Begin and End name the timer exactly as listed.
	ServiceReference string      `json:"serviceReference"`
	Begin            int64       `json:"begin"`
	End              int64       `json:"end"`
	Change           timerFields `json:"change"`
}

func (h *Timer) planChange(w http.ResponseWriter, r *http.Request) {
	user, _ := httpx.User(r.Context())
	var req changeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.ServiceReference == "" || req.Begin <= 0 || req.End <= 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"serviceReference", "begin", "end", "change": {...}} as listed by GET /api/v1/timers`)
		return
	}
	pl, err := h.buildChange(r.Context(), user, req)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

func normLocation(s string) string {
	s = strings.TrimSpace(s)
	if s == "None" {
		return ""
	}
	return strings.TrimRight(s, "/")
}

func normAfter(s string) string {
	if s == "" {
		return "3"
	}
	return s
}

// sameTimer compares what an edit can change.
func sameTimer(a, b webcontrol.Timer) bool {
	return a.ServiceReference == b.ServiceReference && a.Begin == b.Begin && a.End == b.End &&
		a.Name == b.Name && a.Description == b.Description && a.Disabled == b.Disabled &&
		strings.Join(strings.Fields(a.Tags), " ") == strings.Join(strings.Fields(b.Tags), " ") &&
		a.Repeated == b.Repeated && normAfter(a.AfterEvent) == normAfter(b.AfterEvent) &&
		normLocation(a.Location) == normLocation(b.Location)
}

func timerRefOf(t webcontrol.Timer) webcontrol.TimerRef {
	return webcontrol.TimerRef{ServiceReference: t.ServiceReference, Begin: t.Begin, End: t.End}
}

// apply puts the requested values over t.
func (f timerFields) apply(t webcontrol.Timer) webcontrol.Timer {
	if f.ServiceReference != nil {
		t.ServiceReference = *f.ServiceReference
	}
	if f.Begin != nil {
		t.Begin = *f.Begin
	}
	if f.End != nil {
		t.End = *f.End
	}
	if f.Name != nil {
		t.Name = strings.TrimSpace(*f.Name)
	}
	if f.Description != nil {
		t.Description = *f.Description
	}
	if f.Location != nil {
		t.Location = strings.TrimSpace(*f.Location)
	}
	if f.Tags != nil {
		t.Tags = strings.Join(strings.Fields(*f.Tags), " ")
	}
	if f.AfterEvent != nil {
		t.AfterEvent = *f.AfterEvent
	}
	if f.Repeated != nil {
		t.Repeated = *f.Repeated
	}
	if f.Disabled != nil {
		t.Disabled = *f.Disabled
	}
	return t
}

// buildChange creates the plan for editing one timer (REST and the
// timer.change capability).
func (h *Timer) buildChange(ctx context.Context, user store.User, req changeRequest) (plan.Plan, error) {
	timers, err := h.WC.TimerList(ctx)
	if err != nil {
		return plan.Plan{}, newPlanError(http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
	}
	ref := webcontrol.TimerRef{ServiceReference: req.ServiceReference, Begin: req.Begin, End: req.End}
	t, ok := findTimer(timers, ref)
	if !ok {
		return plan.Plan{}, newPlanError(http.StatusNotFound, CodeTimerNotFound, "no timer with this service reference, begin and end")
	}
	if !h.mayChange(ctx, user, t) {
		return plan.Plan{}, newPlanError(http.StatusForbidden, CodeTimerNotYours, "this profile may only change timers it made")
	}
	now := h.Now().Unix()
	if (!t.Disabled && t.State == webcontrol.TimerEnded) || (t.Repeated == 0 && t.End <= now) {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeTimerFinished, "the timer has run already; it can't be edited")
	}

	after := req.Change.apply(t)
	if after.ServiceReference == "" {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_body", "serviceReference must not be empty")
	}
	if after.ServiceReference != t.ServiceReference {
		after.ServiceName = h.channelName(ctx, after.ServiceReference, timers)
	}
	if after.Name == "" {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_name", "the timer needs a name")
	}
	if after.AfterEvent != "" && after.AfterEvent != "0" && after.AfterEvent != "1" && after.AfterEvent != "2" && after.AfterEvent != "3" {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_after_event", "afterEvent is 0, 1, 2 or 3")
	}
	if after.Repeated < 0 || after.Repeated > 127 {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_repeated", "repeated is a weekday bit mask, 0 to 127")
	}
	if after.End <= after.Begin {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_times", "the end must be after the start")
	}
	if sameTimer(t, after) {
		return plan.Plan{}, newPlanError(http.StatusConflict, "timer_unchanged", "nothing would change")
	}
	timesChange := after.Begin != t.Begin || after.End != t.End
	if timesChange && (t.Repeated != 0 || after.Repeated != 0) {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeTimerRepeatTimes, "the times of a repeating timer can't be changed here")
	}
	if t.Active() {
		if after.Begin != t.Begin || after.ServiceReference != t.ServiceReference {
			return plan.Plan{}, newPlanError(http.StatusConflict, CodeTimerChangeRunning, "the timer is recording right now; only its end can change")
		}
		if after.Disabled {
			return plan.Plan{}, newPlanError(http.StatusConflict, CodeTimerToggleRunning, "the timer is recording right now; disabling it would stop the recording")
		}
	} else if t.Repeated == 0 && after.Begin < now && after.Begin != t.Begin {
		return plan.Plan{}, newPlanError(http.StatusConflict, "timer_in_past", "the new start has passed already")
	}
	if after.End <= now && after.Repeated == 0 {
		return plan.Plan{}, newPlanError(http.StatusConflict, "timer_in_past", "the new end has passed already")
	}
	if after.Disabled != t.Disabled && !after.Disabled && t.State == webcontrol.TimerEnded && after.End <= now {
		return plan.Plan{}, newPlanError(http.StatusConflict, "timer_in_past", "the timer's time has passed; it can't be enabled again")
	}

	var others []webcontrol.Timer
	for _, o := range timers {
		if o.ServiceReference == t.ServiceReference && o.Begin == t.Begin && o.End == t.End {
			continue
		}
		if o.ServiceReference == after.ServiceReference && o.Begin == after.Begin {
			return plan.Plan{}, newPlanError(http.StatusConflict, CodeTimerDuplicate, "another timer on this channel starts at the same time")
		}
		others = append(others, o)
	}
	var warnings []status.Problem
	if !after.Disabled && (after.ServiceReference != t.ServiceReference || timesChange || t.Disabled) {
		info, _ := h.WC.DeviceInfo(ctx)
		if clash := conflicts(others, info, after.ServiceReference, after.Begin, after.End); len(clash) > 0 {
			with := make([]map[string]any, 0, len(clash))
			for _, c := range clash {
				with = append(with, map[string]any{"name": c.Name, "serviceName": c.ServiceName, "begin": c.Begin, "end": c.End})
			}
			warnings = append(warnings, status.Problem{Code: CodeTimerConflict, Params: map[string]any{"with": with, "tuners": info.Tuners(), "estimate": true}})
		}
	}

	original := t.AsNewTimer()
	changed := asNew(after)
	newRef := timerRefOf(after)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "timer.change",
		Changes:     []plan.Change{{Type: "timer.change", Before: t, After: after}},
		Warnings:    warnings,
		Summary:     "Changed timer: " + t.Name + " (" + t.ServiceName + ")",
		Detail:      after,
		Fingerprint: fingerprint(timers),
		Current: func(ctx context.Context) (string, error) {
			now, err := h.WC.TimerList(ctx)
			if err != nil {
				return "", err
			}
			return fingerprint(now), nil
		},
		Execute: func(ctx context.Context) error {
			boxErr := h.WC.ChangeTimer(ctx, ref, changed)
			if errors.Is(boxErr, webcontrol.ErrWritesDisabled) {
				return boxErr
			}
			// Read back and compare — the box's answer is not trusted either
			// way (its conflict path changes the timer and reports failure).
			now, err := h.WC.TimerList(ctx)
			if err != nil {
				return err
			}
			if got, ok := findTimer(now, newRef); ok && boxErr == nil && sameTimer(got, after) {
				h.moveOwner(ctx, ref, newRef)
				return nil
			}
			// Put the timer back as it was. A half-changed one is found
			// under the new values, an untouched one under the old.
			from := ref
			if got, ok := findTimer(now, newRef); ok && !sameTimer(got, t) {
				from = newRef
			}
			if got, ok := findTimer(now, from); ok && !sameTimer(got, t) {
				if err := h.WC.ChangeTimer(ctx, from, original); err != nil {
					return h.changeBroken(ctx, t, err)
				}
			}
			back, err := h.WC.TimerList(ctx)
			if err != nil {
				return err
			}
			if got, ok := findTimer(back, ref); !ok || !sameTimer(got, t) {
				return h.changeBroken(ctx, t, boxErr)
			}
			f := &plan.Failure{Status: http.StatusConflict, Code: CodeTimerChangeRestored, Message: "the box did not take the change; the timer is as it was"}
			var rej *webcontrol.RejectedError
			if errors.As(boxErr, &rej) {
				f.Details = map[string]any{"boxText": rej.Text}
				f.Err = boxErr
			}
			return f
		},
	})
	return pl, nil
}

// changeBroken reports a timer that could not be put back.
func (h *Timer) changeBroken(ctx context.Context, original webcontrol.Timer, cause error) error {
	return &plan.Failure{Status: http.StatusBadGateway, Code: CodeTimerChangeBroken,
		Message: "the timer could not be changed or put back; check it on the box", Details: map[string]any{"timer": original}, Err: cause}
}

// moveOwner carries the record of who made a timer over to its new key.
func (h *Timer) moveOwner(ctx context.Context, from, to webcontrol.TimerRef) {
	if h.Owners == nil || (from.ServiceReference == to.ServiceReference && from.Begin == to.Begin) {
		return
	}
	owner, err := h.Owners.TimerOwner(ctx, from.ServiceReference, from.Begin)
	if err != nil || owner == 0 {
		return
	}
	_ = h.Owners.SetTimerOwner(ctx, to.ServiceReference, to.Begin, owner)
	_ = h.Owners.DeleteTimerOwner(ctx, from.ServiceReference, from.Begin)
}

// asNew is a listed timer as /web/timeradd and /web/timerchange take it.
func asNew(t webcontrol.Timer) webcontrol.NewTimer { return t.AsNewTimer() }
