package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// putRecording writes a recording as the box names it into the mock FS and
// returns its path.
func putRecording(box *mock.Client, base, title, desc string) string {
	box.FS.Put(mock.Root+base+".ts", "recording")
	box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
	box.FS.Put(mock.Root+base+".eit", "eit")
	return "/" + mock.Root + base + ".ts"
}

// recordings.rename (RENAME_PLAN.md, R8) is the batch rename's preview as a
// plan capability: it plans, never applies, and says nothing_to_do when the
// recording is already named by the scheme.
func TestRecordingsRenameCapability(t *testing.T) {
	box := mock.New()
	ep := putRecording(box, "20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	e := newEnvWith(t, box)
	ctx := context.Background()
	admin := e.caller(e.app.User, false)

	pl, err := e.app.Capabilities.Plan(ctx, admin, "recordings.rename", []byte(fmt.Sprintf(`{"path":%q}`, ep)))
	if err != nil || pl.Action != "media.batchRename" || len(pl.Changes) != 1 || pl.Changes[0].Type != "recording.rename" {
		t.Fatalf("plan: %+v, %v", pl, err)
	}
	if _, err := box.FS.Lstat(mock.Root + "20231005 2015 - RTL - Bones.ts"); err != nil {
		t.Fatal("planning renamed the recording")
	}
	if resp, b := e.apply(t, pl.ID); resp.StatusCode != 200 {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	renamed := "/" + mock.Root + "Bones - S03E07 - Der Mann im Keller.ts"
	if _, err := box.FS.Lstat(renamed[1:]); err != nil {
		t.Fatalf("not renamed by the default scheme: %v", err)
	}

	// A repeat of the same episode, recorded later: the name is taken by the
	// first one, so the repeat gets the day it was recorded, not left out.
	again := putRecording(box, "20231105 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	rep, err := e.app.Capabilities.Plan(ctx, admin, "recordings.rename", []byte(fmt.Sprintf(`{"path":%q}`, again)))
	if err != nil || len(rep.Changes) != 1 {
		t.Fatalf("repeat: %+v, %v", rep, err)
	}
	if to, _ := rep.Changes[0].After.(string); !strings.HasPrefix(to, mock.Root+"Bones - S03E07 - Der Mann im Keller (20") {
		t.Errorf("repeat named %v, want the day added", rep.Changes[0].After)
	}

	want := func(c capability.Caller, in, code, msg string) {
		t.Helper()
		_, err := e.app.Capabilities.Plan(ctx, c, "recordings.rename", []byte(in))
		var ce *capability.Error
		if !asCapError(err, &ce) || ce.Code != code || !strings.Contains(ce.Message, msg) {
			t.Errorf("%s: want %s (%q), got %v", in, code, msg, err)
		}
	}
	want(admin, fmt.Sprintf(`{"path":%q}`, renamed), capability.CodeNothingToDo, "already_named")
	want(admin, fmt.Sprintf(`{"paths":[%q,"/etc/passwd"]}`, renamed), capability.CodeNothingToDo, "already_named, outside_folders")
	want(admin, `{}`, capability.CodeInvalid, "path or paths")
	want(admin, `{"path":"x","source":"omdb"}`, capability.CodeInvalid, "")
	want(admin, `{"path":"/media/hdd/movie/x.ts","source":"tmdb"}`, capability.CodeConflict, "tmdb_not_configured")
	user := e.caller(store.User{ID: 999, Role: store.RoleUser}, false)
	want(user, fmt.Sprintf(`{"path":%q}`, renamed), capability.CodeForbidden, "")
	if en, ok := e.app.Capabilities.Get("recordings.rename"); !ok || en.SafeToAutomate {
		t.Error("renaming must never be applied by a rule on its own")
	}
}

// A rule proposes the rename when a recording ends; the person opens the
// proposal in the inbox and applies it. A recording already named by the
// scheme makes no proposal and does not count as a failed run.
func TestRules_RenameAfterRecordingIsAProposal(t *testing.T) {
	box := mock.New()
	ep := putRecording(box, "20231012 2015 - RTL - Bones", "Bones", "S03E08 - Die Frau im Sumpf")
	e := newEnvWith(t, box)
	ctx := context.Background()
	owner, err := e.store.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svc := &rules.Service{Store: e.store, Catalog: e.app.Capabilities}
	st, err := svc.Create(ctx, owner, perm.For(owner), []byte(`{
	  "name": "Rename after recording",
	  "trigger": {"event": "recording.finished", "where": {"path": {"contains": ".ts"}}},
	  "actions": [{"plan": "recordings.rename", "input": {"path": "$trigger.path"}}],
	  "stage": "propose",
	  "limits": {"perDay": 20, "maxChanges": 5}
	}`))
	if err != nil {
		t.Fatal(err)
	}

	var list struct {
		Proposals []struct {
			ID         int64
			Origin     string
			Capability string
			Input      map[string]any
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(list.Proposals) == 0 && time.Now().Before(deadline) {
		if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Bones", "service": "RTL", "path": ep}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	}
	if len(list.Proposals) == 0 {
		t.Fatal("no proposal appeared")
	}
	p := list.Proposals[0]
	if p.Origin != fmt.Sprintf("rule:%d", st.ID) || p.Capability != "recordings.rename" || p.Input["path"] != ep {
		t.Fatalf("proposal: %+v", p)
	}
	if _, err := box.FS.Lstat(mock.Root + "20231012 2015 - RTL - Bones.ts"); err != nil {
		t.Fatal("the rule renamed the recording by itself")
	}

	// An event without a file (another box's, or the box named none) does
	// not start the template's rule at all: no run, so no failure.
	if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Bones", "service": "RTL"}); err != nil {
		t.Fatal(err)
	}

	var rev proposalBody
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", p.ID), "", nil, 200, &rev)
	if rev.Plan == nil || rev.Problem != nil {
		t.Fatalf("open: %+v", rev)
	}
	e.json(t, "POST", "/api/v1/plans/"+rev.Plan.ID+"/apply", "", nil, 200, nil)
	renamed := "/" + mock.Root + "Bones - S03E08 - Die Frau im Sumpf.ts"
	if _, err := box.FS.Lstat(renamed[1:]); err != nil {
		t.Fatalf("applying the opened plan did not rename: %v", err)
	}

	// The same recording again (already named): nothing to do, no proposal,
	// no failure — three of these must not pause the rule.
	before := len(list.Proposals)
	for i := 0; i < 4; i++ {
		if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Bones", "service": "RTL", "path": renamed}); err != nil {
			t.Fatal(err)
		}
	}
	deadline = time.Now().Add(5 * time.Second)
	nothing := 0
	for nothing < 4 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		runs, err := e.store.RuleRuns(ctx, st.ID, 20)
		if err != nil {
			t.Fatal(err)
		}
		nothing = 0
		for _, r := range runs {
			if r.Result == rules.ResultNothing {
				nothing++
			}
		}
	}
	if nothing < 4 {
		t.Fatalf("expected 4 runs with nothing to do, got %d", nothing)
	}
	e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
	if open := len(list.Proposals); open > before {
		t.Errorf("proposals: %d, want at most %d (the opened one may be settled)", open, before)
	}
	rule, err := e.store.Rule(ctx, st.ID)
	if err != nil || rule.Failures != 0 || rule.PausedReason != "" || !rule.Enabled {
		t.Errorf("rule after runs with nothing to do: %+v, %v", rule, err)
	}

	// A proposal opened after its recording was renamed another way (in
	// MediaHub, by hand) says there is nothing left to do; it is no error.
	ep2 := putRecording(box, "20231019 2015 - RTL - Bones", "Bones", "S03E09 - Der Junge im Baum")
	if _, err := e.events.Publish(ctx, events.RecordingFinished, map[string]any{"name": "Bones", "service": "RTL", "path": ep2}); err != nil {
		t.Fatal(err)
	}
	var pid int64
	for deadline = time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		e.json(t, "GET", "/api/v1/proposals", "", nil, 200, &list)
		for _, q := range list.Proposals {
			if q.Input["path"] == ep2 {
				pid = q.ID
			}
		}
	}
	if pid == 0 {
		t.Fatal("no proposal for the second recording")
	}
	admin := e.caller(e.app.User, false)
	pl, err := e.app.Capabilities.Plan(ctx, admin, "recordings.rename", []byte(fmt.Sprintf(`{"path":%q}`, ep2)))
	if err != nil {
		t.Fatal(err)
	}
	if resp, b := e.apply(t, pl.ID); resp.StatusCode != 200 {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	// The file under the old name is gone: nothing left to rename.
	var stale proposalBody
	e.json(t, "POST", fmt.Sprintf("/api/v1/proposals/%d/open", pid), "", nil, 200, &stale)
	if stale.Plan != nil || stale.Problem == nil || stale.Problem.Code != capability.CodeNothingToDo {
		t.Errorf("open after renaming elsewhere: %+v", stale)
	}
}
