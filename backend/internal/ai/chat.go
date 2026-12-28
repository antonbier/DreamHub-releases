package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Chat is the tool-using side of the provider layer
// (docs/assistant/ASSISTANT_PLAN.md, "The provider layer"): one call,
// messages and tool definitions in, text and/or tool calls out. The fixed
// tasks of Client (recommend, suggest a name, explain a package) stay as
// they are; Chat is what the built-in agent loop (A2) runs on.
//
// A Chat is cheap and bound to one provider configuration (key, model, base
// URL): callers build one per request from the current settings with
// NewChat, so a settings change takes effect at once.
type Chat interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// Role of a message in a conversation.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// RoleTool carries the result of one tool call back to the model.
	RoleTool Role = "tool"
)

// Message is one turn. The system prompt is not a message: it is
// Request.System, so both protocols can place it where they want it.
type Message struct {
	Role    Role
	Content string
	// ToolCalls are the calls an assistant message asked for.
	ToolCalls []ToolCall
	// ToolCallID (RoleTool) names the call this result answers.
	ToolCallID string
	// IsError (RoleTool) marks a result that is an error text.
	IsError bool
}

// ToolDef describes one tool the model may call. Schema is a JSON Schema
// object for the arguments.
type ToolDef struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

// ToolCall is one call the model asked for. Arguments is always a JSON
// object (a provider's empty or missing arguments become "{}"); whether it
// fits the tool's schema is the caller's check, not the provider's.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// Request is one completion call.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int // output cap; 0 means DefaultMaxTokens
}

// Usage is what the provider reports for one call. Providers that do not
// report it (some local servers) leave it zero; Budget then counts an
// estimate (see EstimateTokens).
type Usage struct {
	InputTokens  int64
	OutputTokens int64
}

// Total is input plus output.
func (u Usage) Total() int64 { return u.InputTokens + u.OutputTokens }

// Response is the model's answer: text, tool calls, or both.
type Response struct {
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
	// Truncated reports that the output cap cut the answer off.
	Truncated bool
}

// Limits of the provider layer, in one place.
const (
	DefaultMaxTokens = 1024
	// MaxTokensCeiling is the most a request can ask for, whatever the caller says.
	MaxTokensCeiling = 4096
	// MaxToolCalls bounds the calls read out of one response; a model that
	// returns more is treated as broken, not silently trimmed.
	MaxToolCalls = 16
	// maxResponseBytes caps what is read from a provider.
	maxResponseBytes = 4 << 20
	chatTimeout      = 60 * time.Second
)

// Errors of the provider layer. Messages never contain the API key or the
// conversation.
var (
	// ErrEmptyAnswer: no text and no tool call came back.
	ErrEmptyAnswer = errors.New("ai: the provider returned an empty answer")
	// ErrRefused: the model declined to answer (a refusal stop reason).
	ErrRefused = errors.New("ai: the model refused to answer")
	// ErrBadToolCall: a tool call could not be read (no name, arguments not
	// a JSON object, too many calls).
	ErrBadToolCall = errors.New("ai: the provider returned a tool call that could not be read")
	// ErrBudget: the shared daily token budget is spent.
	ErrBudget = errors.New("ai: today's token budget is used up")
	// ErrBadAnswer: the provider answered 2xx with something that is not its
	// API's JSON (an HTML page behind a wrong base URL, a proxy's login page,
	// a cut-off body). It was reached, so this is not a network failure.
	ErrBadAnswer = errors.New("ai: the provider's answer could not be read")
	// ErrInvalidBaseURL: the configured base URL is not an http(s) address.
	ErrInvalidBaseURL = errors.New("ai: the provider base URL is not valid")
)

// ProviderError is a provider's own error answer (HTTP status and message).
// The message is the provider's text about the request, never our request.
type ProviderError struct {
	Status  int
	Message string
}

func (e *ProviderError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("ai: provider answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("ai: provider answered HTTP %d: %s", e.Status, e.Message)
}

// Provider names, as stored in the setting ai.chat.provider.
const (
	ProviderOpenAI     = "openai"
	ProviderCompatible = "compatible"
	ProviderClaude     = "claude"
)

// Config is one provider's settings.
type Config struct {
	Provider string
	APIKey   string
	Model    string // empty = the provider's default
	// BaseURL is only used by ProviderCompatible (and as a test hook for the
	// others). See ValidateBaseURL for the rules.
	BaseURL string
	// HTTP overrides the client (tests). The default never follows redirects.
	HTTP *http.Client
}

// Default models, used when Config.Model is empty.
const (
	DefaultOpenAIModel = "gpt-4o-mini"
	DefaultClaudeModel = "claude-haiku-5-5"
)

// NewChat returns the Chat for cfg. ErrNotConfigured when the provider
// needs a key (openai, claude) or an address (compatible) that is not set.
func NewChat(cfg Config) (Chat, error) {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient()
	}
	switch cfg.Provider {
	case ProviderOpenAI, "":
		if cfg.APIKey == "" {
			return nil, ErrNotConfigured
		}
		base := cfg.BaseURL
		if base == "" {
			base = "https://api.openai.com"
		}
		return &openAIChat{http: hc, base: strings.TrimRight(base, "/"), key: cfg.APIKey, model: orDefault(cfg.Model, DefaultOpenAIModel)}, nil
	case ProviderCompatible:
		if cfg.BaseURL == "" {
			return nil, ErrNotConfigured
		}
		if err := ValidateBaseURL(cfg.BaseURL); err != nil {
			return nil, err
		}
		if cfg.Model == "" {
			// No sensible default for a server we know nothing about.
			return nil, ErrNotConfigured
		}
		// The key may be empty: Ollama and LM Studio do not ask for one.
		return &openAIChat{http: hc, base: strings.TrimRight(cfg.BaseURL, "/"), key: cfg.APIKey, model: cfg.Model}, nil
	case ProviderClaude:
		if cfg.APIKey == "" {
			return nil, ErrNotConfigured
		}
		base := cfg.BaseURL
		if base == "" {
			base = "https://api.anthropic.com"
		}
		return &claudeChat{http: hc, base: strings.TrimRight(base, "/"), key: cfg.APIKey, model: orDefault(cfg.Model, DefaultClaudeModel)}, nil
	}
	return nil, fmt.Errorf("ai: unknown provider %q", cfg.Provider)
}

// ValidateBaseURL checks a user-typed provider address.
//
// Network assumption (docs/assistant/ASSISTANT_PLAN.md, A1): the extension
// host policy (internal/extnet) deliberately does NOT apply. It forbids
// loopback and LAN addresses, and a local model server (Ollama, LM Studio,
// vLLM on the LAN or on the box itself) is exactly such an address. The base
// URL is set only in Settings by an admin, like the Plex address, and is a
// destination the admin chose for the data the AI features send. What we do
// enforce: http(s) only, a host, no credentials in the URL, no query or
// fragment, and the client never follows redirects (so a server cannot
// bounce the key or the conversation elsewhere).
func ValidateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ErrInvalidBaseURL
	}
	return nil
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: chatTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func clampMaxTokens(n int) int {
	switch {
	case n <= 0:
		return DefaultMaxTokens
	case n > MaxTokensCeiling:
		return MaxTokensCeiling
	}
	return n
}

// post sends a JSON body and returns the (size-capped) answer body. Non-2xx
// answers become *ProviderError with the provider's message when it has one.
func post(ctx context.Context, hc *http.Client, endpoint string, header map[string]string, body any, errMessage func([]byte) string) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("ai: encoding request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("ai: building request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		// err can carry the URL, never the headers or body.
		return nil, fmt.Errorf("ai: calling the provider: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("ai: reading the provider's answer: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("%w: it is too large", ErrBadAnswer)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &ProviderError{Status: resp.StatusCode, Message: truncate(errMessage(data), 300)}
	}
	return data, nil
}

// objectArgs normalises tool-call arguments to a JSON object.
func objectArgs(raw string) (json.RawMessage, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return json.RawMessage("{}"), true
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, false
	}
	return json.RawMessage(raw), true
}
