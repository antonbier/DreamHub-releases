package hubs

import (
	"context"
	"net/http"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// "Restart GUI" as a plan (docs/BOXSETTINGS_PLAN.md, S4): enigma2 writes every
// setting it holds when it shuts down cleanly, so this saves a change at once
// (OpenWebif never does) and applies the ones that need a restart. It stops a
// running recording, so a running one makes the preview refuse unless the
// request confirms it for exactly those recordings; and it does nothing while
// the box is in standby, so then there is no plan.
const (
	CodeGUIRestartRecording = "gui_restart_recording" // 409: details.names; send confirmRecording
	CodeGUIRestartStandby   = "gui_restart_standby"   // 409: the box would ignore it
	CodeGUIRestartUnsupport = "gui_restart_unsupported"

	ProblemGUIRestart           = "boxsettings.restartGui"           // the picture goes away for a moment
	ProblemGUIRestartRecordings = "boxsettings.restartCutsRecording" // params: names, count
)

func (h *BoxSettings) planRestartGUI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConfirmRecording bool `json:"confirmRecording"`
	}
	_ = httpx.DecodeJSON(r, &body) // the body is optional
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	restarter, ok := h.WC.(webcontrol.GUIRestarter)
	if !ok || h.Plans == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeGUIRestartUnsupport, "this box cannot be restarted from here")
		return
	}
	standby, err := h.WC.InStandby(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach the box")
		return
	}
	if standby {
		httpx.WriteError(w, r, http.StatusConflict, CodeGUIRestartStandby, "the box is in standby; it would ignore a restart")
		return
	}
	names := recordingsRunning(ctx, h.WC, h.now())
	if len(names) > 0 && !body.ConfirmRecording {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeGUIRestartRecording, "a recording is running; a restart would cut it",
			map[string]any{"names": strings.Join(names, ", "), "count": len(names)})
		return
	}
	warnings := []status.Problem{{Code: ProblemGUIRestart}}
	if len(names) > 0 {
		warnings = append(warnings, status.Problem{Code: ProblemGUIRestartRecordings, Params: map[string]any{"names": strings.Join(names, ", "), "count": len(names)}})
	}
	fingerprint := func(ctx context.Context) (string, error) {
		standby, err := h.WC.InStandby(ctx)
		if err != nil {
			return "", err
		}
		state := "awake|"
		if standby {
			state = "standby|"
		}
		return state + strings.Join(recordingsRunning(ctx, h.WC, h.now()), "\x00"), nil
	}
	fp, err := fingerprint(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach the box")
		return
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "boxsettings.restartGui",
		Changes:     []plan.Change{{Type: "boxsettings.restartGui", After: map[string]any{"recordings": names}}},
		Warnings:    warnings,
		Summary:     "Restarted the box's GUI",
		Detail:      map[string]any{"recordings": names},
		Fingerprint: fp,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			defer h.forget(ctx)
			return restarter.RestartGUI(ctx)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}
