package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/rules"
)

// A rule at the propose stage turns a real bus event into a proposal that a
// person opens and applies; the rule itself changes nothing on the box.
func TestRules_EventBecomesAProposalNothingIsApplied(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	owner, err := e.store.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svc := &rules.Service{Store: e.store, Catalog: e.app.Capabilities}
	st, err := svc.Create(ctx, owner, perm.For(owner), []byte(`{
	  "name": "Record the evening film",
	  "trigger": {"event": "recording.finished"},
	  "actions": [{"plan": "timer.create", "input": {"serviceReference": "1:0:19:283D:3FB:1:C00000:0:0:0:", "serviceName": "Das Erste HD", "name": "By a rule", "begin": 4102444800, "end": 4102446600}}],
	  "stage": "propose",
	  "limits": {"perDay": 3, "maxChanges": 2}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	origin := fmt.Sprintf("rule:%d", st.ID)

	var list struct {
		Proposals []struct {
			ID         int64
			Origin     string
			Capability string
		}
	}
	// The engine subscribes when it starts; publish until it has heard one.
	deadline := time.Now().Add(5 * time.Second)
	for len(list.Proposals) == 0 && time.Now().Before(deadline) {
		if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Film", "serviceName": "ZDF"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	}
	if len(list.Proposals) == 0 {
		t.Fatal("no proposal appeared")
	}
	for _, p := range list.Proposals {
		if p.Origin != origin || p.Capability != "timer.create" {
			t.Errorf("proposal: %+v", p)
		}
	}
	if strings.Contains(timerNames(t, e), "By a rule") {
		t.Fatal("the rule changed the box by itself")
	}

	// A person opens it, sees the plan and applies it.
	var rev proposalBody
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", list.Proposals[0].ID), "", nil, 200, &rev)
	if rev.Plan == nil || rev.Problem != nil {
		t.Fatalf("open: %+v", rev)
	}
	e.json(t, "POST", "/api/v1/plans/"+rev.Plan.ID+"/apply", "", nil, 200, nil)
	if !strings.Contains(timerNames(t, e), "By a rule") {
		t.Fatal("applying the opened plan made no timer")
	}

	// The run is on record, with the event's id as its key.
	runs, err := e.store.RuleRuns(ctx, st.ID, 10)
	if err != nil || len(runs) == 0 || runs[0].Result != rules.ResultProposed || !strings.HasPrefix(runs[0].EventKey, "n") {
		t.Errorf("runs: %+v %v", runs, err)
	}
}
