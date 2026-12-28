package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type settingsPlan struct {
	Plan struct {
		ID      string `json:"id"`
		Changes []struct {
			Type   string         `json:"type"`
			Before map[string]any `json:"before"`
			After  map[string]any `json:"after"`
		} `json:"changes"`
		Warnings []struct {
			Code string `json:"code"`
		} `json:"warnings"`
	} `json:"plan"`
}

func (p settingsPlan) warns(code string) bool {
	for _, w := range p.Plan.Warnings {
		if w.Code == code {
			return true
		}
	}
	return false
}

func (e *env) settingsValue(t *testing.T, section, path string) any {
	t.Helper()
	_, b := e.do(t, "GET", "/api/v1/boxsettings/sections/"+section+"?refresh=1", "", nil)
	var sec struct {
		Items []struct {
			Path  string `json:"path"`
			Value any    `json:"value"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &sec); err != nil {
		t.Fatal(err)
	}
	for _, it := range sec.Items {
		if it.Path == path {
			return it.Value
		}
	}
	t.Fatalf("%s not in %s: %s", path, section, b)
	return nil
}

func TestBoxSettings_APlanChangesAValueAndReadsItBack(t *testing.T) {
	e := newEnv(t)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[{"section":"usage","path":"config.recording.margin_before","value":7}]}`, nil, 200, &p)
	if len(p.Plan.Changes) != 1 || p.Plan.Changes[0].Before["value"] != float64(5) || p.Plan.Changes[0].After["value"] != float64(7) {
		t.Fatalf("preview: %+v", p.Plan.Changes)
	}
	if !p.warns("boxsettings.notSaved") || p.warns("boxsettings.risk") {
		t.Errorf("warnings: %+v", p.Plan.Warnings)
	}
	if got := e.settingsValue(t, "usage", "config.recording.margin_before"); got != float64(5) {
		t.Fatalf("the preview already changed the box: %v", got)
	}
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	if got := e.settingsValue(t, "usage", "config.recording.margin_before"); got != float64(7) {
		t.Errorf("after apply: %v", got)
	}
	if len(e.wc.SettingSets) != 1 {
		t.Errorf("sets: %v", e.wc.SettingSets)
	}
}

func TestBoxSettings_ChoiceBoolAndMultiChoice(t *testing.T) {
	e := newEnv(t)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[
		{"section":"usage","path":"config.usage.show_message_when_recording_starts","value":false},
		{"section":"usage","path":"config.seek.speeds_forward","value":[2,16]},
		{"section":"vti_user_interface","path":"config.usage.servicelist_mode","value":"compact"}]}`, nil, 200, &p)
	if len(p.Plan.Changes) != 3 || !p.warns("boxsettings.guiRestart") {
		t.Fatalf("plan: %+v", p)
	}
	if p.Plan.Changes[2].After["valueLabel"] != "Compact" {
		t.Errorf("the choice's label is missing: %+v", p.Plan.Changes[2].After)
	}
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	if e.settingsValue(t, "vti_user_interface", "config.usage.servicelist_mode") != "compact" ||
		e.settingsValue(t, "usage", "config.usage.show_message_when_recording_starts") != false {
		t.Error("values not changed")
	}
	if l, _ := e.settingsValue(t, "usage", "config.seek.speeds_forward").([]any); len(l) != 2 {
		t.Errorf("multi-choice: %v", l)
	}
}

func TestBoxSettings_PlanRefusesWhatIsNotChangeable(t *testing.T) {
	e := newEnv(t)
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"unknown setting":    {`{"changes":[{"section":"usage","path":"config.nope","value":1}]}`, 404},
		"unknown section":    {`{"changes":[{"section":"nope","path":"config.recording.margin_before","value":1}]}`, 404},
		"a secret":           {`{"changes":[{"section":"tree.settings.plugins.demo","path":"config.plugins.demo.password","value":"x"}],"confirmRisk":true}`, 404},
		"box state":          {`{"changes":[{"section":"tree.settings.plugins.demo","path":"config.plugins.demo.lastscan","value":1}]}`, 404},
		"a heading":          {`{"changes":[{"section":"vti_user_interface","path":"config.usage.description","value":1}]}`, 404},
		"a read-only item":   {`{"changes":[{"section":"vti_user_interface","path":"config.usage.picon_dir","value":"x"}]}`, 404},
		"text for a number":  {`{"changes":[{"section":"usage","path":"config.recording.margin_before","value":"7"}]}`, 400},
		"a fraction":         {`{"changes":[{"section":"usage","path":"config.recording.margin_before","value":7.5}]}`, 400},
		"unknown choice":     {`{"changes":[{"section":"usage","path":"config.usage.setup_level","value":"root"}]}`, 400},
		"unknown multi":      {`{"changes":[{"section":"usage","path":"config.seek.speeds_forward","value":[3]}]}`, 400},
		"the same one twice": {`{"changes":[{"section":"usage","path":"config.recording.margin_before","value":1},{"section":"usage","path":"config.recording.margin_before","value":2}]}`, 404},
		"nothing":            {`{"changes":[]}`, 400},
		"already the value":  {`{"changes":[{"section":"usage","path":"config.recording.margin_before","value":5}]}`, 409},
	} {
		if resp, b := e.do(t, "POST", "/api/v1/boxsettings/plan", c.body, nil); resp.StatusCode != c.want {
			t.Errorf("%s: %d: %s", name, resp.StatusCode, b)
		}
	}
}

func TestBoxSettings_ARiskySettingNeedsAConfirmationWithoutAPin(t *testing.T) {
	e := newEnv(t)
	body := `{"changes":[{"section":"avsetup","path":"config.av.colorformat","value":"hdmi_yuv"}]`
	resp, b := e.do(t, "POST", "/api/v1/boxsettings/plan", body+`}`, nil)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "boxsettings_risk_unconfirmed") {
		t.Fatalf("unconfirmed: %d %s", resp.StatusCode, b)
	}
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", body+`,"confirmRisk":true}`, nil, 200, &p)
	if !p.warns("boxsettings.risk") || p.Plan.Changes[0].After["risk"] != "A" {
		t.Errorf("the preview does not mark the risk: %+v", p)
	}
}

func TestBoxSettings_ARiskySettingAsksTheProfilesPin(t *testing.T) {
	e := newEnv(t)
	admin, _, _ := e.household(t) // the admin has the PIN 1234
	body := func(extra string) string {
		return `{"changes":[{"section":"avsetup","path":"config.av.colorformat","value":"hdmi_yuv"}]` + extra + `}`
	}
	for extra, want := range map[string]int{
		``:                    403, // no PIN
		`,"confirmRisk":true`: 403, // "are you sure" is not enough when there is a PIN
		`,"pin":"0000"`:       403,
		`,"pin":"1234"`:       200,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/boxsettings/plan", body(extra), withProfile(admin)); resp.StatusCode != want {
			t.Errorf("%q: %d: %s", extra, resp.StatusCode, b)
		}
	}
	// a setting that is not risky needs none of it
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[{"section":"usage","path":"config.recording.margin_after","value":3}]}`, withProfile(admin), 200, nil)
}

func TestBoxSettings_APlanIsStaleWhenTheBoxChangedMeanwhile(t *testing.T) {
	e := newEnv(t)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[{"section":"usage","path":"config.recording.margin_before","value":7}]}`, nil, 200, &p)
	// someone changes it on the TV
	if err := e.wc.SetConfig(nil, "usage", "config.recording.margin_before", float64(9)); err != nil {
		t.Fatal(err)
	}
	resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("%d: %s", resp.StatusCode, b)
	}
	if got := e.settingsValue(t, "usage", "config.recording.margin_before"); got != float64(9) {
		t.Errorf("a stale plan overwrote the value: %v", got)
	}
}

func TestBoxSettings_WhatTheBoxDoesNotHoldIsPutBack(t *testing.T) {
	m := mock.New()
	m.IgnoreSetting = "config.recording.margin_after"
	e := newEnvWith(t, m)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[
		{"section":"usage","path":"config.recording.margin_before","value":7},
		{"section":"usage","path":"config.recording.margin_after","value":3}]}`, nil, 200, &p)
	resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(b), "boxsettings_write_mismatch") {
		t.Fatalf("%d: %s", resp.StatusCode, b)
	}
	if got := e.settingsValue(t, "usage", "config.recording.margin_before"); got != float64(5) {
		t.Errorf("the first value was not put back: %v", got)
	}
}

func TestBoxSettings_AFailedSetIsReported(t *testing.T) {
	m := mock.New()
	m.FailSetting = "config.recording.margin_before"
	e := newEnvWith(t, m)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[{"section":"usage","path":"config.recording.margin_before","value":7}]}`, nil, 200, &p)
	if resp, _ := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil); resp.StatusCode < 400 {
		t.Errorf("apply: %d", resp.StatusCode)
	}
}

func TestBoxSettings_ABoxThatCannotBeChangedSaysSo(t *testing.T) {
	m := mock.New()
	m.ReadOnlySettings = true
	e := newEnvWith(t, m)
	_, b := e.do(t, "GET", "/api/v1/boxsettings", "", nil)
	if !strings.Contains(string(b), `"writes":false`) || !strings.Contains(string(b), `"available":true`) {
		t.Errorf("overview: %s", b)
	}
	resp, b := e.do(t, "POST", "/api/v1/boxsettings/plan", `{"changes":[{"section":"usage","path":"config.recording.margin_before","value":7}]}`, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "boxsettings_read_only") {
		t.Errorf("plan: %d %s", resp.StatusCode, b)
	}
}

func TestBoxSettings_RestartGUIIsAPlanAndWaitsForARunningRecording(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/restart-gui", `{}`, nil, 200, &p)
	if !p.warns("boxsettings.restartGui") || p.warns("boxsettings.restartCutsRecording") {
		t.Errorf("warnings: %+v", p.Plan.Warnings)
	}
	if m.GUIRestarts != 0 {
		t.Fatal("a preview restarted the box")
	}
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 200, nil)
	if m.GUIRestarts != 1 {
		t.Errorf("restarts: %d", m.GUIRestarts)
	}
}

func TestBoxSettings_RestartGUIRefusesARunningRecordingUnlessConfirmed(t *testing.T) {
	m := mock.New()
	m.AddTimer(context.Background(), webcontrol.NewTimer{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", Name: "Tatort", Begin: fixedNow.Unix() - 600, End: fixedNow.Unix() + 3000})
	e := newEnvWith(t, m)
	resp, b := e.do(t, "POST", "/api/v1/boxsettings/restart-gui", `{}`, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "gui_restart_recording") || !strings.Contains(string(b), "Tatort") {
		t.Fatalf("%d: %s", resp.StatusCode, b)
	}
	var p settingsPlan
	e.json(t, "POST", "/api/v1/boxsettings/restart-gui", `{"confirmRecording":true}`, nil, 200, &p)
	if !p.warns("boxsettings.restartCutsRecording") {
		t.Errorf("the preview does not name the recording: %+v", p.Plan.Warnings)
	}
}

func TestBoxSettings_RestartGUIDoesNothingInStandby(t *testing.T) {
	m := mock.New()
	m.Standby = true
	e := newEnvWith(t, m)
	resp, b := e.do(t, "POST", "/api/v1/boxsettings/restart-gui", `{}`, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "gui_restart_standby") {
		t.Errorf("%d: %s", resp.StatusCode, b)
	}
}
