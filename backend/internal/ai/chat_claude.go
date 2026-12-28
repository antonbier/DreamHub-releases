package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// claudeChat speaks Anthropic's Messages API with native tool use.
type claudeChat struct {
	http  *http.Client
	base  string
	key   string
	model string
}

const claudeAPIVersion = "2023-06-01"

type clBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type clMessage struct {
	Role    string    `json:"role"`
	Content []clBlock `json:"content"`
}

type clTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type clRequest struct {
	Model     string      `json:"model"`
	System    string      `json:"system,omitempty"`
	Messages  []clMessage `json:"messages"`
	Tools     []clTool    `json:"tools,omitempty"`
	MaxTokens int         `json:"max_tokens"`
}

type clResponse struct {
	Content    []clBlock `json:"content"`
	StopReason string    `json:"stop_reason"`
	Usage      struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
	} `json:"usage"`
}

func (c *claudeChat) Complete(ctx context.Context, req Request) (Response, error) {
	body := clRequest{Model: c.model, System: req.System, MaxTokens: clampMaxTokens(req.MaxTokens)}
	// Anthropic refuses tool_use and tool_result blocks in a request that
	// defines no tools (the agent's last round offers none): the earlier
	// calls and results then go as plain text.
	asText := len(req.Tools) == 0
	for _, m := range req.Messages {
		switch m.Role {
		case RoleTool:
			if asText {
				label := "[tool result]"
				if m.IsError {
					label = "[tool error]"
				}
				body.Messages = append(body.Messages, clMessage{Role: "user", Content: []clBlock{{Type: "text", Text: label + " " + m.Content}}})
				continue
			}
			b := clBlock{Type: "tool_result", ToolUseID: m.ToolCallID, Content: m.Content, IsError: m.IsError}
			// Consecutive results of one assistant turn share a user message.
			if n := len(body.Messages); n > 0 && body.Messages[n-1].Role == "user" && isToolResults(body.Messages[n-1]) {
				body.Messages[n-1].Content = append(body.Messages[n-1].Content, b)
			} else {
				body.Messages = append(body.Messages, clMessage{Role: "user", Content: []clBlock{b}})
			}
		case RoleAssistant:
			var blocks []clBlock
			if m.Content != "" {
				blocks = append(blocks, clBlock{Type: "text", Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				if asText {
					blocks = append(blocks, clBlock{Type: "text", Text: "[tool call] " + tc.Name + " " + string(tc.Arguments)})
					continue
				}
				in := tc.Arguments
				if len(in) == 0 {
					in = json.RawMessage("{}")
				}
				blocks = append(blocks, clBlock{Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: in})
			}
			if len(blocks) == 0 {
				continue
			}
			body.Messages = append(body.Messages, clMessage{Role: "assistant", Content: blocks})
		default:
			body.Messages = append(body.Messages, clMessage{Role: "user", Content: []clBlock{{Type: "text", Text: m.Content}}})
		}
	}
	for _, t := range req.Tools {
		s := t.Schema
		if len(s) == 0 {
			s = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		body.Tools = append(body.Tools, clTool{Name: t.Name, Description: t.Description, InputSchema: s})
	}

	data, err := post(ctx, c.http, c.base+"/v1/messages",
		map[string]string{"x-api-key": c.key, "anthropic-version": claudeAPIVersion}, body,
		func(b []byte) string {
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(b, &e)
			return e.Error.Message
		})
	if err != nil {
		return Response{}, err
	}
	var r clResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return Response{}, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	out := Response{
		Usage:     Usage{InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens},
		Truncated: r.StopReason == "max_tokens",
	}
	if r.StopReason == "refusal" {
		return Response{Usage: out.Usage}, ErrRefused
	}
	var text []string
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "tool_use":
			args, ok := objectArgs(string(b.Input))
			if b.Name == "" || !ok || len(out.ToolCalls) >= MaxToolCalls {
				return Response{Usage: out.Usage}, ErrBadToolCall
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Arguments: args})
		}
	}
	out.Text = strings.Join(text, "")
	if out.Text == "" && len(out.ToolCalls) == 0 {
		return Response{Usage: out.Usage}, ErrEmptyAnswer
	}
	return out, nil
}

func isToolResults(m clMessage) bool {
	return len(m.Content) > 0 && m.Content[0].Type == "tool_result"
}
