package api_test

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The rule templates that name a plan (frontend/src/lib/rules.ts) must pass
// the real catalog: the event carries the values they refer to, with the
// types the plan's input asks for.
func TestRuleTemplatesWithPlansValidate(t *testing.T) {
	e := newEnv(t)
	owner := perm.For(store.User{Role: store.RoleAdmin})
	all := func(string) bool { return true }
	for name, doc := range map[string]string{
		"moveAfterRecording":  `{"name":"Move","trigger":{"event":"recording.finished","where":{"path":{"contains":".ts"}}},"conditions":[],"actions":[{"plan":"recordings.move","input":{"path":"$trigger.path","dir":"/media/hdd/movie"}}],"stage":"propose","limits":{"perDay":20,"maxChanges":5}}`,
		"extendLiveRecording": `{"name":"Overtime","trigger":{"event":"recording.started","where":{"name":{"contains":"Live"}}},"conditions":[],"actions":[{"plan":"timer.change","input":{"serviceReference":"$trigger.serviceReference","begin":"$trigger.begin","end":"$trigger.end","extendEnd":1800}}],"stage":"propose","limits":{"perDay":5,"maxChanges":1}}`,
		"requestAvailable":    `{"name":"Arrived","trigger":{"event":"library.request_available"},"conditions":[],"actions":[{"notify":"Now available: $trigger.title"}],"stage":"notify","limits":{"perDay":20,"maxChanges":1}}`,
	} {
		if _, _, err := rules.PrepareProposal(e.app.Capabilities, []byte(doc), owner, all); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
