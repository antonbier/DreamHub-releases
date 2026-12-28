package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// openAIChat speaks the OpenAI chat-completions protocol with tools. It is
// also what OpenRouter, Ollama, LM Studio, vLLM and others offer, which is
// why the base URL is configurable.
type openAIChat struct {
	http  *http.Client
	base  string
	key   string
	model string
}

type oaMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type oaRequest struct {
	Model     string      `json:"model"`
	Messages  []oaMessage `json:"messages"`
	Tools     []oaTool    `json:"tools,omitempty"`
	MaxTokens int         `json:"max_tokens"`
}

type oaResponse struct {
	Choices []struct {
		Message struct {
			Content   *string      `json:"content"`
			Refusal   *string      `json:"refusal"`
			ToolCalls []oaToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
}

func (c *openAIChat) Complete(ctx context.Context, req Request) (Response, error) {
	body := oaRequest{Model: c.model, MaxTokens: clampMaxTokens(req.MaxTokens)}
	if req.System != "" {
		s := req.System
		body.Messages = append(body.Messages, oaMessage{Role: "system", Content: &s})
	}
	for _, m := range req.Messages {
		content := m.Content
		om := oaMessage{Role: string(m.Role), Content: &content}
		switch m.Role {
		case RoleTool:
			om.ToolCallID = m.ToolCallID
		case RoleAssistant:
			if content == "" && len(m.ToolCalls) > 0 {
				om.Content = nil
			}
			for _, tc := range m.ToolCalls {
				var o oaToolCall
				o.ID, o.Type = tc.ID, "function"
				o.Function.Name, o.Function.Arguments = tc.Name, string(tc.Arguments)
				om.ToolCalls = append(om.ToolCalls, o)
			}
		}
		body.Messages = append(body.Messages, om)
	}
	for _, t := range req.Tools {
		var o oaTool
		o.Type = "function"
		o.Function.Name, o.Function.Description = t.Name, t.Description
		o.Function.Parameters = t.Schema
		if len(o.Function.Parameters) == 0 {
			o.Function.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		body.Tools = append(body.Tools, o)
	}

	header := map[string]string{}
	if c.key != "" {
		header["Authorization"] = "Bearer " + c.key
	}
	data, err := post(ctx, c.http, c.base+"/v1/chat/completions", header, body, func(b []byte) string {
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
	var r oaResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return Response{}, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	if len(r.Choices) == 0 {
		return Response{}, ErrEmptyAnswer
	}
	ch := r.Choices[0]
	out := Response{
		Usage:     Usage{InputTokens: r.Usage.PromptTokens, OutputTokens: r.Usage.CompletionTokens},
		Truncated: ch.FinishReason == "length",
	}
	if ch.Message.Refusal != nil && *ch.Message.Refusal != "" || ch.FinishReason == "content_filter" {
		return Response{Usage: out.Usage}, ErrRefused
	}
	if ch.Message.Content != nil {
		out.Text = *ch.Message.Content
	}
	if len(ch.Message.ToolCalls) > MaxToolCalls {
		return Response{Usage: out.Usage}, ErrBadToolCall
	}
	for _, tc := range ch.Message.ToolCalls {
		args, ok := objectArgs(tc.Function.Arguments)
		if tc.Function.Name == "" || !ok {
			return Response{Usage: out.Usage}, ErrBadToolCall
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: args})
	}
	if out.Text == "" && len(out.ToolCalls) == 0 {
		return Response{Usage: out.Usage}, ErrEmptyAnswer
	}
	return out, nil
}
