package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/api"
	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
)

// Settings → System → About DreamHub: a newer version, its preview, and the
// install started on confirm — never before.
func TestAdminSelfUpdate_PlanAndApply(t *testing.T) {
	e := newEnv(t)
	resp, b := e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil)
	var view struct {
		Available bool                `json:"available"`
		Current   string              `json:"current"`
		Latest    *selfupdate.Release `json:"latest"`
	}
	json.Unmarshal(b, &view)
	if resp.StatusCode != http.StatusOK || !view.Available || view.Current != api.Version || view.Latest == nil || view.Latest.Version != "99.0.0" {
		t.Fatalf("view: %d %s", resp.StatusCode, b)
	}

	resp, b = e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil)
	var p struct {
		Plan struct {
			ID       string                  `json:"id"`
			Warnings []struct{ Code string } `json:"warnings"`
		} `json:"plan"`
	}
	json.Unmarshal(b, &p)
	if resp.StatusCode != http.StatusOK || p.Plan.ID == "" {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	codes := []string{}
	for _, w := range p.Plan.Warnings {
		codes = append(codes, w.Code)
	}
	if strings.Join(codes, ",") != "selfupdate.restart,selfupdate.fromGitHub" {
		t.Fatalf("warnings: %v", codes)
	}
	if len(e.selfUpdate.Started) != 0 {
		t.Fatal("the preview started the update")
	}

	resp, b = e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil)
	if resp.StatusCode != http.StatusOK || len(e.selfUpdate.Started) != 1 || e.selfUpdate.Started[0].Version != "99.0.0" {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if _, b := e.do(t, "GET", "/api/v1/admin/self-update", "", nil); !strings.Contains(string(b), `"to":"99.0.0"`) || !strings.Contains(string(b), `"ok":true`) {
		t.Fatalf("last run: %s", b)
	}
	if _, b := e.do(t, "GET", "/api/v1/changes", "", nil); !strings.Contains(string(b), "Update DreamHub "+api.Version+" → 99.0.0") {
		t.Fatalf("no change-log entry: %s", b)
	}
}

func TestAdminSelfUpdate_UpToDateAndCheckFailed(t *testing.T) {
	e := newEnv(t)
	e.selfUpdate.Release = &selfupdate.Release{Version: api.Version, Source: selfupdate.SourceFeed, Package: "dreamhub"}
	if resp, b := e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "nothing_to_do") {
		t.Fatalf("up to date: %d %s", resp.StatusCode, b)
	}
	e.selfUpdate.Err = errors.New("no internet")
	resp, b := e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "no internet") {
		t.Fatalf("check failed: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("plan after a failed check: %d %s", resp.StatusCode, b)
	}
}

// A system without dpkg or systemctl (a development machine) says it can't,
// instead of showing "check failed" for ever.
func TestAdminSelfUpdate_NotAvailableHere(t *testing.T) {
	e := newEnv(t)
	e.selfUpdate.Err = selfupdate.ErrUnavailable
	resp, b := e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"available":false`) || strings.Contains(string(b), `"error"`) {
		t.Fatalf("view: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
}

// A failed check is tried again soon; one that worked stands for twelve hours.
func TestAdminSelfUpdate_AFailedCheckIsRetriedSoon(t *testing.T) {
	e := newEnv(t)
	e.selfUpdate.Err = errors.New("no internet")
	if _, b := e.do(t, "GET", "/api/v1/admin/self-update", "", nil); !strings.Contains(string(b), "no internet") {
		t.Fatalf("first: %s", b)
	}
	e.selfUpdate.Err = nil
	// Still inside the retry time: the failure stands.
	if _, b := e.do(t, "GET", "/api/v1/admin/self-update", "", nil); !strings.Contains(string(b), "no internet") {
		t.Fatalf("cached: %s", b)
	}
	// Asking again by hand works at once.
	if _, b := e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil); strings.Contains(string(b), "no internet") || !strings.Contains(string(b), "99.0.0") {
		t.Fatalf("check now: %s", b)
	}
}

// The installed version is looked at again at apply time.
func TestAdminSelfUpdate_StalePlanDoesNotDowngrade(t *testing.T) {
	e := newEnv(t)
	e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil)
	_, b := e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil)
	var p struct {
		Plan struct{ ID string } `json:"plan"`
	}
	json.Unmarshal(b, &p)
	e.selfUpdate.StartErr = selfupdate.ErrNotNewer
	resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "selfupdate_not_newer") {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
}

// The container image only notices a newer version: no install button, no
// plan, and /whoami tells the web UI to leave the Docker tab out.
func TestAdminSelfUpdate_ContainerOnlyNotices(t *testing.T) {
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	e := newEnv(t)
	resp, b := e.do(t, "GET", "/api/v1/admin/self-update?check=1", "", nil)
	var view struct {
		Available bool                `json:"available"`
		Container bool                `json:"container"`
		Latest    *selfupdate.Release `json:"latest"`
	}
	json.Unmarshal(b, &view)
	if resp.StatusCode != http.StatusOK || view.Available || !view.Container || view.Latest == nil || view.Latest.Version != "99.0.0" {
		t.Fatalf("view: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/admin/self-update/plan", "", nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "selfupdate_container") {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	if _, b := e.do(t, "GET", "/api/v1/whoami", "", nil); !strings.Contains(string(b), `"container":true`) {
		t.Fatalf("whoami: %s", b)
	}
}
