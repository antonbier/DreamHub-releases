package hubs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// An assistant may leave the channel name out of a timer proposal; the
// preview must still name the channel (Q8-02).
func TestBuildCreate_NamesTheChannelWhenTheCallerLeavesItOut(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, _ := st.EnsureDefaultUser(context.Background())
	now := func() time.Time { return mock.Evening.Add(18 * time.Hour) }
	h := &Timer{WC: mock.New(), Plans: plan.NewService(st, now), Now: now}

	begin := mock.Evening.Add(30 * time.Hour).Unix()
	p, err := h.buildCreate(context.Background(), user, createRequest{
		ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", Name: "Test", Begin: begin, End: begin + 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if !json.Valid(raw) || !containsStr(string(raw), `"serviceName":"RTL Television"`) {
		t.Fatalf("the preview does not name the channel: %s", raw)
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// A timer for the same programme exists already with other margins: the box
// would not drop the new one, so the preview warns it records twice (R2-3-01).
func TestBuildCreate_WarnsWhenTheProgrammeHasATimerWithOtherMargins(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, _ := st.EnsureDefaultUser(context.Background())
	now := func() time.Time { return mock.Evening }
	wc := mock.New()
	h := &Timer{WC: wc, Plans: plan.NewService(st, now), Now: now}

	timers, _ := wc.TimerList(context.Background())
	ex := timers[0]
	p, err := h.buildCreate(context.Background(), user, createRequest{
		ServiceReference: ex.ServiceReference, ServiceName: ex.ServiceName, Name: ex.Name, Begin: ex.Begin + 60, End: ex.End,
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range p.Warnings {
		if w.Code == CodeTimerSameProgramme {
			found = true
		}
	}
	if !found {
		t.Fatalf("no sameProgramme warning: %+v", p.Warnings)
	}
}
