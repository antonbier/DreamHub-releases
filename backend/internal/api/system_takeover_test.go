package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/hubs"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// Takeover T1 (docs/archive/PLAN_TAKEOVER.md): a backup restored onto a second
// installation keeps the receiver's own identity unless the request says the
// receiver replaces the other one, and leaves out what means nothing here.

type restorePreview struct {
	Plan struct {
		ID      string `json:"id"`
		Changes []struct {
			Type  string `json:"type"`
			After any    `json:"after"`
		} `json:"changes"`
		Warnings []struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"warnings"`
	} `json:"plan"`
}

const otherInstallationBackup = `{"version":1,"settings":{` +
	`"` + connector.KeyPushTopic + `":"dreamhub-box-topic-0123456789",` +
	`"` + connector.KeyPlexClientID + `":"box-client-id",` +
	`"` + hubs.KeyAppsAutostart + `":"pihole",` +
	`"` + hubs.KeyAppsBootID + `":"box-boot",` +
	`"` + settings.KeyLanguage + `":"it"},"dashboard":{"tiles":[]}}`

func planTakeover(t *testing.T, e *env, query string) restorePreview {
	t.Helper()
	resp, b := e.do(t, "POST", "/api/v1/system/backup/restore"+query, otherInstallationBackup, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, b)
	}
	var p restorePreview
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func applyTakeover(t *testing.T, e *env, p restorePreview) map[string]any {
	t.Helper()
	if resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	return settingValues(t, e)
}

func settingValues(t *testing.T, e *env) map[string]any {
	t.Helper()
	_, b := e.do(t, "GET", "/api/v1/settings", "", nil)
	var view struct {
		Sections []struct {
			Fields []struct {
				Key   string `json:"key"`
				Value any    `json:"value"`
			} `json:"fields"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(b, &view); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, s := range view.Sections {
		for _, f := range s.Fields {
			out[f.Key] = f.Value
		}
	}
	return out
}

func warning(p restorePreview, code string) []any {
	for _, w := range p.Plan.Warnings {
		if w.Code == code {
			list, _ := w.Params["settings"].([]any)
			return list
		}
	}
	return nil
}

func hasChange(p restorePreview, key string) bool {
	for _, c := range p.Plan.Changes {
		if c.Type == "settings."+key {
			return true
		}
	}
	return false
}

func TestSystemRestore_KeepsTheReceiversIdentity(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyPushTopic+`":"dreamhub-container-topic-987654","`+connector.KeyPlexClientID+`":"container-client-id"}}`, nil)

	p := planTakeover(t, e, "")
	if hasChange(p, connector.KeyPushTopic) || hasChange(p, connector.KeyPlexClientID) {
		t.Fatalf("the installation's ids must not be in the changes: %+v", p.Plan.Changes)
	}
	if !hasChange(p, settings.KeyLanguage) {
		t.Fatalf("ordinary settings still restore: %+v", p.Plan.Changes)
	}
	kept := warning(p, "backup.kept")
	if len(kept) != 2 || kept[0] != connector.KeyPlexClientID || kept[1] != connector.KeyPushTopic {
		t.Fatalf("the preview must name what is kept, got %v (warnings %+v)", kept, p.Plan.Warnings)
	}
	got := applyTakeover(t, e, p)
	if got[connector.KeyPushTopic] != "dreamhub-container-topic-987654" || got[connector.KeyPlexClientID] != "container-client-id" {
		t.Errorf("ids changed: topic %v, client %v", got[connector.KeyPushTopic], got[connector.KeyPlexClientID])
	}
	if got[settings.KeyLanguage] != "it" {
		t.Errorf("language: %v", got[settings.KeyLanguage])
	}
	// The boot id of another machine is never taken.
	if got[hubs.KeyAppsBootID] == "box-boot" {
		t.Errorf("the other machine's boot id was taken")
	}
	if d := warning(p, "backup.dropped"); len(d) != 1 || d[0] != hubs.KeyAppsBootID {
		t.Errorf("dropped on a box: %v", d)
	}
	// On a box the autostart list is the household's: it restores.
	if got[hubs.KeyAppsAutostart] != "pihole" {
		t.Errorf("autostart on a box: %v", got[hubs.KeyAppsAutostart])
	}
}

func TestSystemRestore_ReplaceInstallationTakesTheIdentity(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyPushTopic+`":"dreamhub-container-topic-987654"}}`, nil)

	p := planTakeover(t, e, "?replaceInstallation=true")
	if !hasChange(p, connector.KeyPushTopic) || !hasChange(p, connector.KeyPlexClientID) {
		t.Fatalf("with the flag the ids are changes: %+v", p.Plan.Changes)
	}
	if k := warning(p, "backup.kept"); k != nil {
		t.Errorf("nothing is kept with the flag: %v", k)
	}
	got := applyTakeover(t, e, p)
	if got[connector.KeyPushTopic] != "dreamhub-box-topic-0123456789" || got[connector.KeyPlexClientID] != "box-client-id" {
		t.Errorf("ids not taken: topic %v, client %v", got[connector.KeyPushTopic], got[connector.KeyPlexClientID])
	}
}

func TestSystemRestore_SameIdentityIsNoNews(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyPushTopic+`":"dreamhub-box-topic-0123456789","`+connector.KeyPlexClientID+`":"box-client-id"}}`, nil)
	if k := warning(planTakeover(t, e, ""), "backup.kept"); k != nil {
		t.Errorf("restoring the installation's own backup names nothing as kept: %v", k)
	}
}

func TestSystemRestore_ContainerLeavesOutBoxOnlySettings(t *testing.T) {
	testContainer = true
	t.Cleanup(func() { testContainer = false })
	e := newEnv(t)

	p := planTakeover(t, e, "?replaceInstallation=true")
	if hasChange(p, hubs.KeyAppsAutostart) {
		t.Fatalf("autostart ids mean nothing in the container: %+v", p.Plan.Changes)
	}
	d := warning(p, "backup.dropped")
	if len(d) != 2 || d[0] != hubs.KeyAppsBootID || d[1] != hubs.KeyAppsAutostart {
		t.Fatalf("dropped in the container: %v", d)
	}
	if got := applyTakeover(t, e, p); got[hubs.KeyAppsAutostart] == "pihole" {
		t.Errorf("autostart ids taken in the container")
	}
}

// The preview says what the apply would do about a file that is not as clean
// as the one this version writes: a value that is refused, a setting this
// version does not have, and an old file with no start page.
func TestSystemRestore_PreviewSaysWhatWillBeRefusedOrSkipped(t *testing.T) {
	e := newEnv(t)
	preview := func(body string) restorePreview {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/system/backup/restore", body, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", resp.StatusCode, b)
		}
		var p restorePreview
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := preview(`{"version":1,"settings":{"` + settings.KeyLanguage + `":"xx","no.such.setting":1},"dashboard":{"tiles":[]}}`)
	if w := warning(p, "backup.invalid"); len(w) != 1 || w[0] != settings.KeyLanguage {
		t.Errorf("a refused value must be named: %v (warnings %+v)", w, p.Plan.Warnings)
	}
	if w := warning(p, "backup.unknown"); len(w) != 1 || w[0] != "no.such.setting" {
		t.Errorf("a setting this version does not have must be named: %v", w)
	}

	// A good file has neither warning.
	p = preview(`{"version":1,"settings":{"` + settings.KeyLanguage + `":"it"},"dashboard":{"tiles":[]}}`)
	if warning(p, "backup.invalid") != nil || warning(p, "backup.unknown") != nil {
		t.Errorf("a good file warns: %+v", p.Plan.Warnings)
	}

	// No dashboard part: the start page stays, it is not cleared.
	p = preview(`{"version":1,"settings":{"` + settings.KeyLanguage + `":"it"}}`)
	for _, c := range p.Plan.Changes {
		if c.Type == "dashboard" {
			t.Errorf("a file without a start page changes it: %+v", c)
		}
	}
}
