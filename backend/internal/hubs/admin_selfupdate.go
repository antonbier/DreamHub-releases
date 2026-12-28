package hubs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// DreamHub updating itself (internal/selfupdate): Settings → System →
// "About DreamHub" shows whether a newer version is out and installs it as a
// plan; the watch below puts a new version into the notification inbox once.
// This is the one way DreamHub changes its own package — the package browser
// and "Update all" still refuse it (selfPackage), because their apt-get runs
// inside dreamhub.service and would be stopped half-way.

const (
	// CodeSelfUpdateRestart: DreamHub restarts during the update; the page
	// reconnects by itself.
	CodeSelfUpdateRestart = "selfupdate.restart"
	// CodeSelfUpdateGitHub: no DreamHub feed on the box; the package comes
	// from the GitHub release, checked against its published checksum.
	CodeSelfUpdateGitHub = "selfupdate.fromGitHub"

	selfUpdateCheckEvery = 12 * time.Hour
	// A failed check (no internet) is tried again soon, not in twelve hours.
	selfUpdateRetryAfter = 5 * time.Minute
	// One check runs apt-get update and a GitHub call; it does not depend on
	// the request that asked.
	selfUpdateCheckTimeout = 2 * time.Minute
	selfUpdateFirst        = 10 * time.Minute
)

type selfUpdateState struct {
	// check lets one check run at a time; a second caller waits and then
	// takes its answer.
	check     sync.Mutex
	mu        sync.Mutex
	latest    *selfupdate.Release
	checkedAt time.Time
	err       string
	announced string // the version last put into the inbox
	// unavailable: no dpkg or systemctl here (a development machine).
	unavailable bool
}

// checkSelfUpdate asks the updater, unless the last answer is fresh enough
// (twelve hours; five minutes after a failure). force asks again at once.
func (h *Admin) checkSelfUpdate(ctx context.Context, force bool) (*selfupdate.Release, time.Time, string) {
	s := &h.selfUpdate
	s.check.Lock()
	defer s.check.Unlock()
	s.mu.Lock()
	age := h.now().Sub(s.checkedAt)
	ttl := selfUpdateCheckEvery
	if s.err != "" {
		ttl = selfUpdateRetryAfter
	}
	if !s.checkedAt.IsZero() && age < ttl && !force {
		defer s.mu.Unlock()
		return s.latest, s.checkedAt, s.err
	}
	s.mu.Unlock()

	// Not the request's context: someone leaving the page must not cancel the
	// check and have "no internet" remembered for everyone.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), selfUpdateCheckTimeout)
	defer cancel()
	rel, err := h.SelfUpdate.Latest(cctx, h.AppVersion)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkedAt = h.now()
	s.err = ""
	if err != nil {
		// Keep the last good answer; say the check failed.
		s.err = err.Error()
		s.unavailable = errors.Is(err, selfupdate.ErrUnavailable)
		return s.latest, s.checkedAt, s.err
	}
	s.unavailable = false
	s.latest = rel
	return s.latest, s.checkedAt, s.err
}

// selfUpdateView answers GET /api/v1/admin/self-update (?check=1 asks again
// now): the running version, a newer one if there is, and the last install.
func (h *Admin) selfUpdateView(w http.ResponseWriter, r *http.Request) {
	if h.SelfUpdate == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "container": h.Container, "current": h.AppVersion, "latest": nil, "run": nil})
		return
	}
	ctx := r.Context()
	rel, at, errText := h.checkSelfUpdate(ctx, r.URL.Query().Get("check") == "1")
	if h.selfUpdateUnavailable() {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "current": h.AppVersion, "latest": nil, "run": nil})
		return
	}
	run, _ := h.SelfUpdate.LastRun(ctx)
	out := map[string]any{
		"available": !h.ReadOnly && !h.Container,
		"container": h.Container,
		"current":   h.AppVersion,
		"latest":    rel,
		"checkedAt": at,
		"run":       run,
	}
	if errText != "" {
		out["error"] = errText
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Admin) selfUpdateUnavailable() bool {
	h.selfUpdate.mu.Lock()
	defer h.selfUpdate.mu.Unlock()
	return h.selfUpdate.unavailable
}

// planSelfUpdate answers POST /api/v1/admin/self-update/plan: the update to
// the newest version, applied through the plan.
func (h *Admin) planSelfUpdate(w http.ResponseWriter, r *http.Request) {
	if h.Container {
		httpx.WriteError(w, r, http.StatusConflict, "selfupdate_container", "DreamHub runs as a container: update it by pulling the next image")
		return
	}
	if h.SelfUpdate == nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "selfupdate_unavailable", "updating DreamHub isn't available on this system")
		return
	}
	ctx := r.Context()
	rel, _, errText := h.checkSelfUpdate(ctx, true)
	if h.selfUpdateUnavailable() {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "selfupdate_unavailable", "updating DreamHub isn't available on this system")
		return
	}
	if rel == nil {
		if errText != "" {
			httpx.WriteErrorDetails(w, r, http.StatusBadGateway, "selfupdate_check_failed", "couldn't find out about a newer version", map[string]any{"output": errText})
			return
		}
		httpx.WriteError(w, r, http.StatusConflict, "nothing_to_do", "DreamHub is up to date")
		return
	}
	release := *rel
	warnings := []status.Problem{{Code: CodeSelfUpdateRestart}}
	if release.Source == selfupdate.SourceGitHub {
		warnings = append(warnings, status.Problem{Code: CodeSelfUpdateGitHub})
	}
	from := h.AppVersion
	summary := "Update DreamHub " + from + " → " + release.Version
	user, _ := httpx.User(ctx)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action: "dreamhub.update",
		Changes: []plan.Change{{
			Type:   "package.upgrade",
			Before: map[string]string{"name": release.Package, "version": from},
			After:  map[string]string{"name": release.Package, "version": release.Version},
		}},
		Warnings:    warnings,
		Summary:     summary,
		Detail:      map[string]any{"from": from, "to": release.Version, "source": release.Source},
		Fingerprint: release.Version,
		Current: func(context.Context) (string, error) {
			return release.Version, nil
		},
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return &plan.Failure{Status: http.StatusConflict, Code: "writes_disabled", Message: "device writes are disabled", Err: webcontrol.ErrWritesDisabled}
			}
			err := h.SelfUpdate.Start(ctx, from, release)
			prefix := ""
			if err != nil {
				prefix = "Failed: "
			}
			_ = h.Store.AppendChange(context.WithoutCancel(ctx), store.ChangeEntry{UserID: user.ID, Action: "admin.selfUpdate", Summary: prefix + summary})
			switch {
			case err == nil:
				return nil
			case errors.Is(err, selfupdate.ErrRunning):
				return &plan.Failure{Status: http.StatusConflict, Code: "selfupdate_running", Message: "an update is already running", Err: err}
			case errors.Is(err, selfupdate.ErrNotNewer):
				return &plan.Failure{Status: http.StatusConflict, Code: "selfupdate_not_newer", Message: "DreamHub is already at this version or newer", Err: err}
			case errors.Is(err, selfupdate.ErrChecksum):
				return &plan.Failure{Status: http.StatusBadGateway, Code: "selfupdate_checksum", Message: "the download doesn't match the published checksum", Err: err}
			}
			return &plan.Failure{Status: http.StatusBadGateway, Code: "selfupdate_failed", Message: "the update couldn't be started", Details: map[string]any{"output": err.Error()}, Err: err}
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl, "release": release})
}

// WatchSelfUpdate runs until ctx is done; meant for its own goroutine. A new
// version goes into the notification inbox once per version and run of
// DreamHub (it never installs anything by itself).
func (h *Admin) WatchSelfUpdate(ctx context.Context, bus Publisher, logger *slog.Logger) {
	if h.SelfUpdate == nil || h.NoSelfUpdateWatch {
		return
	}
	timer := time.NewTimer(selfUpdateFirst)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			rel, _, errText := h.checkSelfUpdate(ctx, true)
			if h.selfUpdateUnavailable() {
				return
			}
			if errText != "" && logger != nil {
				logger.Debug("self-update check failed", "error", errText)
			}
			if rel != nil {
				h.announceSelfUpdate(ctx, bus, rel)
			}
			timer.Reset(selfUpdateCheckEvery)
		}
	}
}

// announceSelfUpdate puts a new version into the inbox once — ever, not once
// per run of DreamHub: the inbox itself remembers (a restart, or an update that
// failed and was never made, does not announce the same version again).
func (h *Admin) announceSelfUpdate(ctx context.Context, bus Publisher, rel *selfupdate.Release) {
	s := &h.selfUpdate
	s.mu.Lock()
	done := s.announced == rel.Version
	s.announced = rel.Version
	s.mu.Unlock()
	if done {
		return
	}
	if h.Store != nil {
		if seen, err := h.Store.HasNotification(ctx, events.DreamHubUpdateAvailable, "version", rel.Version); err == nil && seen {
			return
		}
	}
	bus.Publish(ctx, events.DreamHubUpdateAvailable, map[string]any{"version": rel.Version, "current": h.AppVersion})
}
