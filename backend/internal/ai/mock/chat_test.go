package mock

import (
	"context"
	"errors"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/ai"
)

func TestChat_ScriptedInOrderAndRecorded(t *testing.T) {
	c := NewChat(Call("1", "timers_list", `{}`), Say("done"), Step{Err: ai.ErrRefused})
	ctx := context.Background()
	r, _ := c.Complete(ctx, ai.Request{System: "s"})
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Name != "timers_list" {
		t.Fatalf("%+v", r)
	}
	r, _ = c.Complete(ctx, ai.Request{})
	if r.Text != "done" {
		t.Fatalf("%+v", r)
	}
	if _, err := c.Complete(ctx, ai.Request{}); !errors.Is(err, ai.ErrRefused) {
		t.Fatal(err)
	}
	if _, err := c.Complete(ctx, ai.Request{}); !errors.Is(err, ErrScriptEnded) || len(c.Requests) != 4 || c.Requests[0].System != "s" {
		t.Fatalf("%v %d", err, len(c.Requests))
	}
}
