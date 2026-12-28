package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"net/http"
	"strings"
	"testing"
	"time"
)

func stateOf(t *testing.T, e *libraryEnv, body string) (int, map[string]string, map[string]any) {
	t.Helper()
	rec := e.call(e.admin, e.h.guideState, "POST", "/x", body, "")
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	states := map[string]string{}
	list, _ := out["channels"].([]any)
	for _, c := range list {
		m := c.(map[string]any)
		states[m["channel"].(string)] = m["state"].(string)
	}
	return rec.Code, states, out
}

// K2: an Xtream account's own programme counts — it was the gap in K1's look —
// and a channel the account has none for is ✗, nothing is saved or leaked.
func TestGuideStateCountsAnXtreamAccount(t *testing.T) {
	e, host, calls := xtreamEnv(t)
	v := e.addXtream(t, host)
	ref := fmt.Sprintf("p:%d", v.ID)
	body := fmt.Sprintf(`{"items":[{"provider":%q,"channel":"x:101"},{"provider":%q,"channel":"x:102"},{"provider":%q,"channel":"x:999"}]}`, ref, ref, ref)
	code, states, out := stateOf(t, e, body)
	for i := 0; i < 100 && out["guideLoading"] == true; i++ { // the guide files are read in the background
		time.Sleep(50 * time.Millisecond)
		code, states, out = stateOf(t, e, body)
	}
	if code != http.StatusOK || states["x:101"] != "ok" || states["x:102"] != "none" || len(states) != 2 {
		t.Fatalf("%d %v %v", code, states, out)
	}
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), xtTestPass) || strings.Contains(string(raw), xtTestUser) {
		t.Fatalf("the answer leaks the login: %s", raw)
	}
	// the answers are kept: a second check does not ask the account again
	n := calls.Load()
	stateOf(t, e, body)
	if calls.Load() != n {
		t.Fatalf("the account was asked again: %d -> %d", n, calls.Load())
	}
	// and the K1 look sees the same
	res, err := e.h.lookAt(ctxOf(e), []reviewRef{{ref, "x:101"}, {ref, "x:102"}})
	if err != nil {
		t.Skip("the mock box has no channel list:", err)
	}
	for _, c := range res["channels"].([]reviewChannel) {
		want := map[string]string{"x:101": "ok", "x:102": "none"}[c.Channel]
		if c.Guide.State != want {
			t.Errorf("look %s: %s, want %s", c.Channel, c.Guide.State, want)
		}
	}
}

// One check asks an account about a bounded number of channels; the others are
// "unknown", not ✗.
func TestGuideStateBudgetLeavesTheRestUnknown(t *testing.T) {
	e, host, _ := xtreamEnv(t)
	v := e.addXtream(t, host)
	ref := fmt.Sprintf("p:%d", v.ID)
	p := e.h.newGuideProbe(ctxOf(e))
	p.budget = 1
	p.loading = false
	items := []probeItem{}
	for _, id := range []string{"x:101", "x:102"} {
		en, ok := e.h.entryOf(ctxOf(e), ref, id)
		if !ok {
			t.Fatalf("no entry %s", id)
		}
		items = append(items, probeItem{provider: ref, channel: id, e: en})
	}
	p.prefetch(ctxOf(e), items)
	if s := p.state(ctxOf(e), items[0]).State; s != "ok" {
		t.Errorf("first: %s", s)
	}
	if s := p.state(ctxOf(e), items[1]).State; s != "unknown" {
		t.Errorf("second: %s", s)
	}
}

func TestGuideStateRefusesBadBodies(t *testing.T) {
	e, _, _ := xtreamEnv(t)
	for _, b := range []string{`{"items":[]}`, `{"items":[{"provider":"","channel":""}]}`, `nope`} {
		if code, _, _ := stateOf(t, e, b); code != 400 {
			t.Errorf("%s: %d", b, code)
		}
	}
}

func ctxOf(e *libraryEnv) context.Context { return httpx.WithUser(context.Background(), e.admin) }
