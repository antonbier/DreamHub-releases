package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Limits that protect a small box.
const (
	// MaxBodyBytes bounds one request. Tool input is small; a longer body is
	// not a legitimate call.
	MaxBodyBytes = 64 * 1024
	// MaxConcurrent is the number of requests served at once across all
	// tokens; one more gets 429 and a Retry-After.
	MaxConcurrent = 4
)

// Server is the /mcp endpoint. Build it with New.
type Server struct {
	// Enabled reports the mcp.enabled setting; off, the endpoint is a 404.
	Enabled func(ctx context.Context) bool
	Tokens  *apitoken.Service
	Users   func(ctx context.Context, id int64) (store.User, error)
	Caps    *capability.Registry
	// Proposals receives the calls of plan tools (they never plan directly).
	Proposals *proposal.Service
	// Rules enables rule_propose and rule_dry_run (nil: not offered).
	Rules *RuleTools
	// Resources and Prompts are what resources/list and prompts/list offer.
	Resources []Resource
	Prompts   []Prompt
	// Instructions is sent once, in the initialize answer.
	Instructions string
	// Version is DreamHub's version, reported in serverInfo.
	Version string
	Logger  *slog.Logger

	sem  chan struct{}
	gate *failGate
}

// New returns a Server with its concurrency cap in place.
func New(s Server) *Server {
	s.sem = make(chan struct{}, MaxConcurrent)
	s.gate = newFailGate()
	if s.Logger == nil {
		s.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.Version == "" {
		s.Version = "dev"
	}
	if s.Instructions == "" {
		s.Instructions = DefaultInstructions
	}
	return &s
}

// ServeHTTP implements the streamable HTTP transport: one POST per message.
// Every answer is a single JSON body; the server starts no streams and keeps
// no session, so GET and DELETE are 405 as the transport allows.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Enabled == nil || !s.Enabled(r.Context()) {
		httpx.WriteError(w, r, http.StatusNotFound, "mcp_disabled", "the assistant endpoint is switched off in settings")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		httpx.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "send JSON-RPC messages with POST")
		return
	}
	// A browser page must not be able to talk to the endpoint (DNS rebinding
	// aside, which the Host check covers): a request that names an origin
	// other than its own host is refused. Clients that are not browsers send
	// no Origin.
	if origin := r.Header.Get("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
			httpx.WriteError(w, r, http.StatusForbidden, "origin_not_allowed", "cross-origin requests are not allowed")
			return
		}
	}
	addr := remoteHost(r)
	if s.gate.blocked(addr) {
		w.Header().Set("Retry-After", "300")
		httpx.WriteError(w, r, http.StatusTooManyRequests, "too_many_failures", "too many rejected tokens from this address; wait a few minutes")
		return
	}
	tok, owner, ok := s.authenticate(r)
	if !ok {
		s.gate.fail(addr)
		w.Header().Set("WWW-Authenticate", `Bearer realm="DreamHub MCP"`)
		httpx.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "a bearer token of kind mcp is required")
		return
	}
	s.gate.clear(addr)
	if tok.Kind != apitoken.KindMCP {
		httpx.WriteError(w, r, http.StatusForbidden, "token_wrong_kind", "this token is not an assistant (mcp) token")
		return
	}
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	default:
		w.Header().Set("Retry-After", "1")
		httpx.WriteError(w, r, http.StatusTooManyRequests, "busy", "the box is serving other assistant requests; try again in a moment")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		httpx.WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "send application/json")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		httpx.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "the request is larger than the limit")
		return
	}
	user, err := s.Users(r.Context(), owner)
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="DreamHub MCP"`)
		httpx.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "the token's profile no longer exists")
		return
	}

	var req request
	trimmed := bytes.TrimSpace(body)
	switch {
	case len(trimmed) > 0 && trimmed[0] == '[':
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "batches are not supported; send one message per request"})
		return
	case json.Unmarshal(trimmed, &req) != nil:
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeParse, Message: "not valid JSON"})
		return
	case req.JSONRPC != "2.0" || req.Method == "":
		writeRPC(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: codeInvalidRequest, Message: "not a JSON-RPC 2.0 request"})
		return
	}
	if req.isNotification() {
		// notifications/initialized, notifications/cancelled, …: nothing to do.
		w.WriteHeader(http.StatusAccepted)
		return
	}

	c := &call{s: s, ctx: r.Context(), tok: tok, user: user}
	result, rerr := c.dispatch(req)
	if rerr != nil {
		writeRPC(w, http.StatusOK, req.ID, nil, rerr)
		return
	}
	writeRPC(w, http.StatusOK, req.ID, result, nil)
}

// authenticate resolves the bearer token. A request without one, or with an
// unknown or revoked one, is not authenticated; the cookie-less transport
// has no other way in.
func (s *Server) authenticate(r *http.Request) (apitoken.Token, int64, bool) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || s.Tokens == nil {
		return apitoken.Token{}, 0, false
	}
	t, owner, ok := s.Tokens.Lookup(r.Context(), strings.TrimSpace(secret))
	return t, owner, ok
}

func writeRPC(w http.ResponseWriter, status int, id json.RawMessage, result any, e *rpcError) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response{JSONRPC: "2.0", ID: id, Result: result, Error: e})
}

// call is one request's context.
type call struct {
	s    *Server
	ctx  context.Context
	tok  apitoken.Token
	user store.User
}

func (c *call) dispatch(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return c.initialize(req.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": c.tools()}, nil
	case "tools/call":
		return c.callTool(req.Params)
	case "resources/list":
		return c.listResources(), nil
	case "resources/read":
		return c.readResource(req.Params)
	case "prompts/list":
		return c.listPrompts(), nil
	case "prompts/get":
		return c.getPrompt(req.Params)
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "unknown method " + req.Method}
}

func (c *call) initialize(raw json.RawMessage) (any, *rpcError) {
	var p initializeParams
	if len(raw) > 0 && json.Unmarshal(raw, &p) != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "bad initialize parameters"}
	}
	version := protocolVersions[0]
	for _, v := range protocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	return initializeResult{
		ProtocolVersion: version,
		Capabilities: map[string]any{
			"tools":     map[string]any{"listChanged": false},
			"resources": map[string]any{"listChanged": false, "subscribe": false},
			"prompts":   map[string]any{"listChanged": false},
		},
		ServerInfo:   implementation{Name: "dreamhub", Version: c.s.Version},
		Instructions: c.s.Instructions,
	}, nil
}

// --- resources and prompts ----------------------------------------------------

func (c *call) listResources() any {
	list := make([]Resource, len(c.s.Resources))
	copy(list, c.s.Resources)
	return map[string]any{"resources": list}
}

func (c *call) readResource(raw json.RawMessage) (any, *rpcError) {
	var p struct {
		URI string `json:"uri"`
	}
	if json.Unmarshal(raw, &p) != nil || p.URI == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "uri is required"}
	}
	for _, r := range c.s.Resources {
		if r.URI == p.URI {
			text := r.Text
			if r.Read != nil {
				t, err := r.Read(c.ctx, c.user)
				if err != nil {
					return nil, &rpcError{Code: codeInternal, Message: "could not read the resource"}
				}
				text = t
			}
			return map[string]any{"contents": []resourceContents{{URI: r.URI, MimeType: r.MimeType, Text: capResource(text)}}}, nil
		}
	}
	return nil, &rpcError{Code: codeResourceNotFound, Message: "no such resource"}
}

func (c *call) listPrompts() any {
	list := make([]Prompt, len(c.s.Prompts))
	copy(list, c.s.Prompts)
	return map[string]any{"prompts": list}
}

func (c *call) getPrompt(raw json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "name is required, arguments must be strings"}
	}
	for _, pr := range c.s.Prompts {
		if pr.Name != p.Name {
			continue
		}
		for _, a := range pr.Arguments {
			if a.Required && strings.TrimSpace(p.Arguments[a.Name]) == "" {
				return nil, &rpcError{Code: codeInvalidParams, Message: "missing argument " + a.Name}
			}
		}
		msgs, err := pr.Render(p.Arguments)
		if err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
		}
		return map[string]any{"description": pr.Description, "messages": msgs}, nil
	}
	return nil, &rpcError{Code: codeInvalidParams, Message: "no such prompt"}
}
