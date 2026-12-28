package mock

import (
	"context"
	"errors"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/ai"
)

// ErrScriptEnded is returned when a test asks for more answers than it scripted.
var ErrScriptEnded = errors.New("mock: the scripted answers are used up")

// Chat is a scripted ai.Chat: each Complete call returns the next scripted
// answer (or error). It records every request, so tests can assert what the
// agent sent — and that nothing else was.
type Chat struct {
	mu       sync.Mutex
	script   []Step
	Requests []ai.Request
}

// Step is one scripted answer. Err wins over Response.
type Step struct {
	Response ai.Response
	Err      error
}

var _ ai.Chat = (*Chat)(nil)

// NewChat scripts the given steps.
func NewChat(steps ...Step) *Chat { return &Chat{script: steps} }

// Say is a step that answers with text.
func Say(text string) Step { return Step{Response: ai.Response{Text: text}} }

// Call is a step that asks for one tool call.
func Call(id, name, argsJSON string) Step {
	return Step{Response: ai.Response{ToolCalls: []ai.ToolCall{{ID: id, Name: name, Arguments: []byte(argsJSON)}}}}
}

func (c *Chat) Complete(ctx context.Context, req ai.Request) (ai.Response, error) {
	if err := ctx.Err(); err != nil {
		return ai.Response{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Requests = append(c.Requests, req)
	if len(c.script) == 0 {
		return ai.Response{}, ErrScriptEnded
	}
	s := c.script[0]
	c.script = c.script[1:]
	if s.Err != nil {
		return ai.Response{}, s.Err
	}
	return s.Response, nil
}
