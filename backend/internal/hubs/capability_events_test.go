package hubs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/plan"
)

func eventRegistry(t *testing.T) *capability.Registry {
	t.Helper()
	reg := capability.NewRegistry()
	if err := RegisterEventCapabilities(reg); err != nil {
		t.Fatal(err)
	}
	return reg
}

// Every bus key is in the catalog exactly once, so a new key cannot be
// forgotten (and cannot reach rules or assistants by accident either way).
func TestEventCapabilitiesCoverEveryBusKey(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range eventCapabilities() {
		if seen[e.Source] {
			t.Errorf("bus key %s registered twice", e.Source)
		}
		seen[e.Source] = true
		if e.Output == nil || e.Output.Properties["box"] == nil {
			t.Errorf("%s: params schema missing", e.ID)
		}
	}
	for _, k := range events.All {
		if !seen[k] {
			t.Errorf("bus key %s has no event capability", k)
		}
	}
	if len(seen) != len(events.All) {
		t.Errorf("catalog has %d events, bus has %d keys", len(seen), len(events.All))
	}
}

func TestEventSubscribeIsFedFromBusKeys(t *testing.T) {
	reg := eventRegistry(t)
	var got []capability.Occurrence
	cancel, err := reg.Subscribe("disk.low", func(e capability.Occurrence) { got = append(got, e) })
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_700_000_000, 0)
	// Unknown fields are dropped; the bus key, not the id, is the source.
	n := reg.Feed(events.DiskAboveLimit, json.RawMessage(`{"model":"WD","percent":93.5,"path":"/media/hdd"}`), at)
	if n != 1 || len(got) != 1 {
		t.Fatalf("delivered %d, got %d", n, len(got))
	}
	if got[0].ID != "disk.low" || got[0].Params["model"] != "WD" || !got[0].At.Equal(at) {
		t.Errorf("event = %+v", got[0])
	}
	if _, leaked := got[0].Params["path"]; leaked {
		t.Error("a field outside the schema reached the subscriber")
	}
	reg.Feed(events.RecordingFinished, json.RawMessage(`{"name":"x"}`), at)
	if len(got) != 1 {
		t.Error("an event for another id reached the subscriber")
	}
	cancel()
	cancel() // idempotent
	if reg.Feed(events.DiskAboveLimit, nil, at) != 0 || len(got) != 1 {
		t.Error("cancelled subscriber still called")
	}
}

func TestSubscribeRefusesNonEventsAndSurvivesPanics(t *testing.T) {
	reg := eventRegistry(t)
	if _, err := reg.Subscribe("nope.nothing", func(capability.Occurrence) {}); err == nil {
		t.Error("unknown id accepted")
	}
	reg.MustRegister(capability.Entry{ID: "timer.create", Kind: capability.Plan, Hub: "timer", Title: "t", Description: "d", Perm: "timers.plan",
		Plan: func(context.Context, capability.Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil }})
	if _, err := reg.Subscribe("timer.create", func(capability.Occurrence) {}); err == nil {
		t.Error("plan capability accepted as an event")
	}
	ok := false
	reg.Subscribe("recording.started", func(capability.Occurrence) { panic("boom") })
	reg.Subscribe("recording.started", func(capability.Occurrence) { ok = true })
	reg.Feed(events.RecordingStarted, json.RawMessage(`{"name":"a"}`), time.Now())
	if !ok {
		t.Error("a panicking handler stopped the others")
	}
}
