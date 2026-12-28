package mock

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The real box names the channel of a timer it was given a reference for;
// the mock does too (Q2-02: conflict warnings showed an empty channel).
func TestAddTimer_NamesTheChannel(t *testing.T) {
	c := New()
	if err := c.AddTimer(context.Background(), webcontrol.NewTimer{ServiceReference: TVRTL.ServiceReference, Name: "x", Begin: 1, End: 2}); err != nil {
		t.Fatal(err)
	}
	list, _ := c.TimerList(context.Background())
	for _, tm := range list {
		if tm.Name == "x" && tm.ServiceName != "RTL Television" {
			t.Fatalf("service name %q", tm.ServiceName)
		}
	}
}
