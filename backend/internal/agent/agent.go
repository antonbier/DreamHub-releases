// Package agent is the built-in assistant behind DiscoveryHub's Ask tab
// (docs/assistant/ASSISTANT_PLAN.md, "The built-in agent"): a bounded loop
// over ai.Chat in which the model may call capabilities from the catalog.
//
// It is the same door as MCP, run in process: tool calls go through
// capability.Registry with an `agent` token made for the asking profile, so
// the profile's permissions, the allow-list, the per-token limits and the
// call log apply unchanged. The rules that keep it harmless:
//
//   - it can read and propose, never apply: there is no apply tool, and the
//     `agent` token kind is refused on every apply route;
//   - text from the box (programme guide, file and channel names) reaches the
//     model only inside {"untrusted": …} markers, and the system prompt says
//     what that means;
//   - hard limits: 6 tool steps, a cap per tool result, a token budget per
//     question, 60 s, one question at a time per profile;
//   - nothing about a conversation is kept on the box: the caller passes the
//     earlier turns it holds in the browser, and the answer is returned, not
//     stored.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/mcp"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Limits of one question. Zero values take the defaults (DefaultLimits).
type Limits struct {
	// MaxSteps is the number of tool calls one question may run.
	MaxSteps int
	// MaxToolBytes caps what one tool result sends to the model.
	MaxToolBytes int
	// QuestionTokens is the token budget of one question, counted from the
	// provider's usage (or an estimate) over all its calls. The next call is
	// not made once it is reached; one call can overshoot by its own size.
	QuestionTokens int64
	// Timeout is the hard time limit of a question.
	Timeout time.Duration
	// MaxOutputTokens caps one model answer (the provider layer clamps it).
	MaxOutputTokens int
	// MaxSources caps the sources listed with an answer.
	MaxSources int
	// MaxAnswerRunes caps the answer text returned to the browser; a
	// provider that ignores the output cap cannot make the box send more.
	MaxAnswerRunes int
	// MaxRunning is the number of questions running at once across all
	// profiles: each holds a provider connection and up to 60 s.
	MaxRunning int
}

// DefaultLimits are the limits decided in ASSISTANT_PLAN.md. The question
// budget (30,000 tokens) is an assumption: a typical question is one to three
// tool calls of a few thousand tokens, and the shared daily budget
// (ai.dailyTokens, default 200,000) stays the real cost guard.
func DefaultLimits() Limits {
	return Limits{MaxSteps: 6, MaxToolBytes: 8 * 1024, QuestionTokens: 30000, Timeout: 60 * time.Second, MaxOutputTokens: 1024, MaxSources: 20, MaxAnswerRunes: 8000, MaxRunning: 2}
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	if l.MaxSteps <= 0 {
		l.MaxSteps = d.MaxSteps
	}
	if l.MaxToolBytes <= 0 {
		l.MaxToolBytes = d.MaxToolBytes
	}
	if l.QuestionTokens <= 0 {
		l.QuestionTokens = d.QuestionTokens
	}
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	if l.MaxOutputTokens <= 0 {
		l.MaxOutputTokens = d.MaxOutputTokens
	}
	if l.MaxSources <= 0 {
		l.MaxSources = d.MaxSources
	}
	if l.MaxAnswerRunes <= 0 {
		l.MaxAnswerRunes = d.MaxAnswerRunes
	}
	if l.MaxRunning <= 0 {
		l.MaxRunning = d.MaxRunning
	}
	return l
}

// Input limits.
const (
	MaxQuestionRunes = 2000
	MaxHistoryTurns  = 10
	MaxTurnRunes     = 4000
	// TokenName is the name of the automatically made agent token; it is
	// unique per profile because tokens belong to a profile.
	TokenName = "Ask assistant"
)

// Settings are the live, admin-controlled parts of the agent.
type Settings struct {
	// Allowed lists the capability ids the agent may use. Empty means every
	// read and plan capability that is not sensitive; naming a sensitive one
	// here is the opt-in.
	Allowed []string
	// QuestionTokens overrides Limits.QuestionTokens when positive.
	QuestionTokens int64
}

// Agent runs questions. Build it as a struct literal; the zero Limits mean
// the defaults.
type Agent struct {
	// Chat returns the (budgeted) model for a profile; ai.ErrNotConfigured
	// when no provider is set up.
	Chat func(ctx context.Context, u store.User) (ai.Chat, error)
	// Settings reads the live settings (nil: all defaults).
	Settings func(ctx context.Context, u store.User) (Settings, error)
	// Usage reports the shared daily token budget (nil: Status omits it).
	Usage func(ctx context.Context, u store.User) (used, limit int64, err error)

	Caps      *capability.Registry
	Proposals *proposal.Service
	Tokens    *apitoken.Service
	// Rules offers rule_dry_run and rule_propose (nil: not offered). They are
	// the MCP tools run in process under the agent token: a rule is only a
	// proposal a person confirms in the Inbox. Extension tools stay excluded.
	Rules  *mcp.RuleTools
	Limits Limits
	Now    func() time.Time
	Logger *slog.Logger

	mu      sync.Mutex
	busy    map[int64]bool
	running int
}

// Errors returned before a question starts. Everything that goes wrong
// after it started is an Answer with a State, so what was done (steps,
// proposals) is never lost.
var (
	ErrForbidden   = errors.New("agent: this profile may not use the assistant")
	ErrBusy        = errors.New("agent: this profile already has a question running")
	ErrBadQuestion = errors.New("agent: the question or the conversation is not valid")
)

// State says how a question ended.
type State string

const (
	// StateAnswered: the model gave an answer.
	StateAnswered State = "answered"
	// StateRefused: the model declined to answer.
	StateRefused State = "refused"
	// StateEmpty: the model returned neither text nor a tool call.
	StateEmpty State = "empty"
	// StateBadToolCall: the provider returned a tool call that could not be
	// read at all.
	StateBadToolCall State = "bad_tool_call"
	// StateStepLimit: the tool steps were used up and the model still did
	// not answer.
	StateStepLimit State = "step_limit"
	// StateQuestionBudget: the question's token budget is spent.
	StateQuestionBudget State = "question_budget"
	// StateDailyBudget: the shared daily token budget is spent.
	StateDailyBudget State = "daily_budget"
	// StateTimeout: the 60 s limit passed.
	StateTimeout State = "timeout"
	// StateCancelled: the caller went away.
	StateCancelled State = "cancelled"
	// StateUnavailable: the provider could not be reached.
	StateUnavailable State = "unavailable"
	// StateProviderAuth: the provider refused the key (HTTP 401 or 403).
	StateProviderAuth State = "provider_auth"
	// StateProviderLimit: the provider's own rate limit or quota (HTTP 429).
	StateProviderLimit State = "provider_limit"
	// StateProviderError: the provider answered with another error (a 5xx, a
	// wrong model or address): the fault is on its side or in Settings → AI.
	StateProviderError State = "provider_error"
)

// Turn is one earlier message of the conversation, held by the browser.
type Turn struct {
	Role string `json:"role"` // "user" or "assistant"
	Text string `json:"text"`
}

// Question is one request to the agent.
type Question struct {
	Text    string
	History []Turn
	// Language is the interface language of the profile ("en", "de", "it");
	// anything else answers in English.
	Language string
}

// Step is one tool call, for the progress list.
type Step struct {
	Capability string `json:"capability"`
	Title      string `json:"title"`
	Kind       string `json:"kind"` // "read" or "plan"
	OK         bool   `json:"ok"`
	// Code is the stable error code when the call failed.
	Code string `json:"code,omitempty"`
}

// Source is something the agent looked at (a row a read returned). It is
// what the answer was built from, so a wrong answer is noticeable. Title and
// Detail are text from the box: show them as plain text.
type Source struct {
	Capability string `json:"capability"`
	// Kind is "recording", "timer", "programme" or "series".
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	// Time is the row's time in Unix seconds UTC, 0 when it has none.
	Time int64 `json:"time,omitempty"`
}

// ProposalRef is a proposal the agent made.
type ProposalRef struct {
	ID         int64  `json:"id"`
	Capability string `json:"capability"`
	Title      string `json:"title"`
}

// Answer is the result of a question.
type Answer struct {
	State State  `json:"state"`
	Text  string `json:"text"`
	// Truncated: the provider cut the answer at its output cap.
	Truncated bool          `json:"truncated,omitempty"`
	Steps     []Step        `json:"steps"`
	Sources   []Source      `json:"sources"`
	Proposals []ProposalRef `json:"proposals"`
	// MoreSources counts sources left out by the cap.
	MoreSources int `json:"moreSources,omitempty"`
	// TokensUsed is what this question spent (provider usage or estimate).
	TokensUsed int64 `json:"tokensUsed"`
}

// Status is what the Ask tab needs before the first question.
type Status struct {
	// Configured: a provider is set up (key or address).
	Configured bool `json:"configured"`
	// BudgetUsed and BudgetLimit are the shared daily tokens; both zero when
	// unknown.
	BudgetUsed  int64 `json:"budgetUsed"`
	BudgetLimit int64 `json:"budgetLimit"`
	// Busy: this profile has a question running.
	Busy bool `json:"busy"`
	// Capabilities counts the tools the agent has for this profile.
	Capabilities int `json:"capabilities"`
}

func (a *Agent) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Agent) logger() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Status reports availability for the Ask tab.
func (a *Agent) Status(ctx context.Context, u store.User) (Status, error) {
	var st Status
	if _, err := a.Chat(ctx, u); err == nil {
		st.Configured = true
	} else if !errors.Is(err, ai.ErrNotConfigured) && !errors.Is(err, ai.ErrInvalidBaseURL) {
		return st, err
	}
	if a.Usage != nil {
		if used, limit, err := a.Usage(ctx, u); err == nil {
			st.BudgetUsed, st.BudgetLimit = used, limit
		}
	}
	a.mu.Lock()
	st.Busy = a.busy[u.ID]
	a.mu.Unlock()
	if cfg, err := a.settings(ctx, u); err == nil {
		if allowed, err := a.allowedFor(ctx, u, cfg.Allowed); err == nil {
			st.Capabilities = len(a.visible(u, allowed))
		}
	}
	return st, nil
}

func (a *Agent) settings(ctx context.Context, u store.User) (Settings, error) {
	if a.Settings == nil {
		return Settings{}, nil
	}
	return a.Settings(ctx, u)
}

// effectiveAllowed is the allow-list of the configured ids that exist, or the
// default list when none is configured.
func (a *Agent) effectiveAllowed(configured []string) []string {
	out := a.valid(configured)
	if len(configured) == 0 {
		for _, id := range a.Caps.DefaultAllowed() {
			if !excluded(id) {
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

// valid keeps the ids that exist, are a read or a plan and are not excluded,
// without duplicates. Whatever the source of a list (the setting or the
// agent token a person edited), only these can ever reach the model.
func (a *Agent) valid(ids []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if seen[id] {
			continue
		}
		seen[id] = true
		if e, ok := a.Caps.Get(id); ok && !excluded(id) && (e.Kind == capability.Read || e.Kind == capability.Plan) {
			out = append(out, id)
		}
	}
	return out
}

// allowedFor is the allow-list that applies to the profile's questions. A
// configured ai.agent.allowed wins (the setting is the owner's explicit
// choice, applied to the token on each question). Otherwise the agent token's
// own list is kept once it exists, so what a person ticked in the Connect
// tab stays; before the token exists it is the default list.
func (a *Agent) allowedFor(ctx context.Context, u store.User, configured []string) ([]string, error) {
	if len(configured) > 0 {
		return a.effectiveAllowed(configured), nil
	}
	tokens, err := a.Tokens.List(ctx, u)
	if err != nil {
		return nil, err
	}
	for _, t := range tokens {
		if t.Kind == apitoken.KindAgent && t.Name == TokenName {
			out := a.valid(t.Allowed)
			sort.Strings(out)
			return out, nil
		}
	}
	return a.effectiveAllowed(nil), nil
}

// excluded lists what the built-in agent never gets, whatever the setting
// says: managing declarative extensions (their manifests can reach other
// hosts) stays with outside assistants and a person's own review. Naming
// such an id in ai.agent.allowed does not opt in.
func excluded(id string) bool {
	return strings.HasPrefix(id, "extension.") || strings.HasPrefix(id, "rule.") || strings.HasPrefix(id, "rules.")
}

// visible lists the tools the profile may use: reads and plans that the
// allow-list names and the profile's permissions cover. Tool name → entry.
// allowedList is the resolved list (allowedFor), or the settings' list when a
// caller has no token to consult.
func (a *Agent) visible(u store.User, allowedList []string) map[string]capability.Entry {
	allowed := map[string]bool{}
	for _, id := range a.valid(allowedList) {
		allowed[id] = true
	}
	p := perm.For(u)
	out := map[string]capability.Entry{}
	for _, e := range a.Caps.List() {
		if (e.Kind != capability.Read && e.Kind != capability.Plan) || !allowed[e.ID] || !p.Has(e.Perm) {
			continue
		}
		out[mcp.ToolName(e.ID)] = e
	}
	return out
}

// token returns the profile's agent token, made on first use. Its allow-list
// is brought in line with the settings only when ai.agent.allowed is set
// (pinned); otherwise a person's edit of the token stands. The secret of a new token is
// dropped: nothing ever authenticates with it, the token only gives the
// agent's calls an identity (limits, call log, proposal origin) and is
// refused on every apply route like an mcp token.
func (a *Agent) token(ctx context.Context, u store.User, allowed []string, pinned bool) (apitoken.Token, error) {
	tokens, err := a.Tokens.List(ctx, u)
	if err != nil {
		return apitoken.Token{}, err
	}
	for _, t := range tokens {
		if t.Kind != apitoken.KindAgent || t.Name != TokenName {
			continue
		}
		if pinned && !sameSet(t.Allowed, allowed) {
			return a.Tokens.SetAllowed(ctx, u, t.ID, allowed)
		}
		return t, nil
	}
	c, err := a.Tokens.CreateKind(ctx, u, TokenName, apitoken.KindAgent, allowed)
	if err != nil {
		return apitoken.Token{}, err
	}
	return c.Token, nil
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}

// lock admits a question: one per profile, and at most max across all
// profiles (a small box does not run several long provider calls at once).
func (a *Agent) lock(id int64, max int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy == nil {
		a.busy = map[int64]bool{}
	}
	if a.busy[id] || a.running >= max {
		return false
	}
	a.busy[id] = true
	a.running++
	return true
}

func (a *Agent) unlock(id int64) {
	a.mu.Lock()
	delete(a.busy, id)
	a.running--
	a.mu.Unlock()
}

// run is the state of one question.
type run struct {
	a       *Agent
	u       store.User
	tok     apitoken.Token
	caller  capability.Caller
	tools   map[string]capability.Entry
	rules   *mcp.Server // carries the rule tools; nil when they are not offered
	ruleOn  map[string]bool
	lim     Limits
	ans     Answer
	steps   int
	sources map[string]bool
}

// Ask runs one question for a profile. The error cases are the ones before
// anything ran (permission, a question already running, bad input, no
// provider); afterwards the result is always an Answer with a State.
func (a *Agent) Ask(ctx context.Context, u store.User, q Question) (Answer, error) {
	if !perm.For(u).Has(perm.AssistantUse) {
		return Answer{}, ErrForbidden
	}
	hist, err := cleanQuestion(q)
	if err != nil {
		return Answer{}, err
	}
	chat, err := a.Chat(ctx, u)
	if err != nil {
		return Answer{}, err
	}
	cfg, err := a.settings(ctx, u)
	if err != nil {
		return Answer{}, err
	}
	lim := a.Limits.withDefaults()
	if !a.lock(u.ID, lim.MaxRunning) {
		return Answer{}, ErrBusy
	}
	defer a.unlock(u.ID)

	if cfg.QuestionTokens > 0 {
		lim.QuestionTokens = cfg.QuestionTokens
	}
	allowed, err := a.allowedFor(ctx, u, cfg.Allowed)
	if err != nil {
		return Answer{}, fmt.Errorf("agent: reading the agent token: %w", err)
	}
	tok, err := a.token(ctx, u, allowed, len(cfg.Allowed) > 0)
	if err != nil {
		return Answer{}, fmt.Errorf("agent: preparing the agent token: %w", err)
	}
	r := &run{
		a: a, u: u, tok: tok, lim: lim, tools: a.visible(u, allowed), sources: map[string]bool{},
		caller: capability.Caller{
			Key: fmt.Sprintf("token:%d", tok.ID), TokenID: tok.ID, TokenName: tok.Name,
			User: u, Perms: perm.For(u), Allowed: tok.AllowedFunc(),
			Sensitive: true, // the allow-list is the opt-in, as for mcp tokens
		},
		ans: Answer{Steps: []Step{}, Sources: []Source{}, Proposals: []ProposalRef{}},
	}
	if a.Rules != nil && a.Proposals != nil {
		r.rules = &mcp.Server{Caps: a.Caps, Proposals: a.Proposals, Rules: a.Rules, Logger: a.logger()}
		// A pinned list (ai.agent.allowed) narrows the rule tools too: they
		// are offered only when it names them.
		r.ruleOn = map[string]bool{}
		for _, t := range mcp.RuleToolDefs(r.rules, u) {
			if len(cfg.Allowed) == 0 || hasID(cfg.Allowed, t.Name) {
				r.ruleOn[t.Name] = true
			}
		}
		if len(r.ruleOn) == 0 {
			r.rules = nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	r.loop(ctx, chat, q, hist)
	return r.ans, nil
}

func cleanQuestion(q Question) ([]ai.Message, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" || utf8.RuneCountInString(text) > MaxQuestionRunes || len(q.History) > MaxHistoryTurns {
		return nil, ErrBadQuestion
	}
	var msgs []ai.Message
	for _, t := range q.History {
		txt := strings.TrimSpace(t.Text)
		if txt == "" || utf8.RuneCountInString(txt) > MaxTurnRunes {
			return nil, ErrBadQuestion
		}
		switch t.Role {
		case "user":
			msgs = append(msgs, ai.Message{Role: ai.RoleUser, Content: txt})
		case "assistant":
			msgs = append(msgs, ai.Message{Role: ai.RoleAssistant, Content: txt})
		default:
			return nil, ErrBadQuestion
		}
	}
	return append(msgs, ai.Message{Role: ai.RoleUser, Content: text}), nil
}

// finalNote is added to the system prompt for the last call, when no more
// tool steps are allowed.
const finalNote = "\n\nYou have used all the tool steps you may use for this question. No tools are available now. Answer with what you already have, and say plainly what you could not find out."

func (r *run) loop(ctx context.Context, chat ai.Chat, q Question, msgs []ai.Message) {
	defs := r.toolDefs()
	system := systemPrompt(r.a.now(), q.Language)
	final := false
	// Each round either ends the question or runs at least one tool call, so
	// this is a bound, not a count that is normally reached.
	for round := 0; round < r.lim.MaxSteps+2; round++ {
		if r.ans.TokensUsed >= r.lim.QuestionTokens {
			r.ans.State = StateQuestionBudget
			return
		}
		req := ai.Request{System: system, Messages: msgs, MaxTokens: r.lim.MaxOutputTokens}
		if final {
			req.System += finalNote
		} else {
			req.Tools = defs
		}
		resp, err := chat.Complete(ctx, req)
		if err != nil {
			r.ans.State = r.failure(ctx, err)
			// A refusal and the like may still have cost tokens, which the
			// budget wrapper has recorded; the question's own count is only
			// for the limit, so nothing more to add here.
			return
		}
		used := resp.Usage.Total()
		if used == 0 {
			used = ai.EstimateTokens(req, resp)
		}
		r.ans.TokensUsed += used

		if len(resp.ToolCalls) == 0 {
			text := strings.TrimSpace(resp.Text)
			if text == "" {
				r.ans.State = StateEmpty
				return
			}
			r.ans.State, r.ans.Text, r.ans.Truncated = StateAnswered, text, resp.Truncated
			if utf8.RuneCountInString(text) > r.lim.MaxAnswerRunes {
				r.ans.Text, r.ans.Truncated = string([]rune(text)[:r.lim.MaxAnswerRunes]), true
			}
			return
		}
		if final {
			// No tools were offered; a model that asks anyway has not answered.
			r.ans.State = StateStepLimit
			return
		}
		calls := normalizeCalls(resp.ToolCalls, round)
		msgs = append(msgs, ai.Message{Role: ai.RoleAssistant, Content: resp.Text, ToolCalls: calls})
		for _, tc := range calls {
			if ctx.Err() != nil {
				r.ans.State = r.failure(ctx, ctx.Err())
				return
			}
			content, isErr := r.runTool(ctx, tc)
			msgs = append(msgs, ai.Message{Role: ai.RoleTool, ToolCallID: tc.ID, Content: content, IsError: isErr})
		}
		if r.steps >= r.lim.MaxSteps {
			final = true
		}
	}
	r.ans.State = StateStepLimit
}

// normalizeCalls gives every call a unique id: providers may omit it, and
// every call needs a result message that names it.
func normalizeCalls(calls []ai.ToolCall, round int) []ai.ToolCall {
	out := make([]ai.ToolCall, len(calls))
	seen := map[string]bool{}
	for i, c := range calls {
		if c.ID == "" || seen[c.ID] {
			c.ID = fmt.Sprintf("call_%d_%d", round, i)
		}
		seen[c.ID] = true
		out[i] = c
	}
	return out
}

// failure maps an error of the provider layer to a State.
func (r *run) failure(ctx context.Context, err error) State {
	switch {
	case errors.Is(err, ai.ErrBudget):
		return StateDailyBudget
	case errors.Is(err, ai.ErrRefused):
		return StateRefused
	case errors.Is(err, ai.ErrEmptyAnswer):
		return StateEmpty
	case errors.Is(err, ai.ErrBadToolCall):
		return StateBadToolCall
	case errors.Is(err, ai.ErrBadAnswer):
		// Reached, but not an API answer (a wrong base URL serving a web
		// page): "try later" would not help, the address or model would.
		return StateProviderError
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return StateTimeout
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		return StateCancelled
	}
	// The error carries the provider's status and message, never the key or
	// the conversation (internal/ai); the screen only says what kind of
	// failure it was, so a person knows whether to look at the key, wait or
	// try later.
	r.a.logger().Warn("assistant: the provider failed", "error", err)
	var pe *ai.ProviderError
	if errors.As(err, &pe) {
		switch {
		case pe.Status == 401 || pe.Status == 403:
			return StateProviderAuth
		case pe.Status == 429:
			return StateProviderLimit
		default:
			return StateProviderError
		}
	}
	return StateUnavailable
}

func (r *run) toolDefs() []ai.ToolDef {
	names := make([]string, 0, len(r.tools))
	for n := range r.tools {
		names = append(names, n)
	}
	sort.Strings(names)
	defs := make([]ai.ToolDef, 0, len(names))
	for _, n := range names {
		t := mcp.ToolFor(n, r.tools[n])
		schema, _ := json.Marshal(t.InputSchema)
		defs = append(defs, ai.ToolDef{Name: n, Description: t.Description, Schema: schema})
	}
	if r.rules != nil {
		for _, t := range mcp.RuleToolDefs(r.rules, r.u) {
			if !r.ruleOn[t.Name] {
				continue
			}
			schema, _ := json.Marshal(t.InputSchema)
			defs = append(defs, ai.ToolDef{Name: t.Name, Description: t.Description, Schema: schema})
		}
	}
	return defs
}

// runTool executes one call and returns the text for the model. An unknown
// or not allowed tool looks the same as a missing one. A call beyond the step
// limit is refused without running.
func (r *run) runTool(ctx context.Context, tc ai.ToolCall) (string, bool) {
	if r.steps >= r.lim.MaxSteps {
		return "step_limit: no more tool calls are allowed for this question", true
	}
	r.steps++
	if r.rules != nil && r.ruleOn[tc.Name] {
		return r.ruleTool(ctx, tc)
	}
	e, ok := r.tools[tc.Name]
	if !ok {
		r.addStep(Step{Capability: shorten(tc.Name, 64), Title: "unknown tool", Kind: "read", Code: "unknown_tool"})
		return "unknown_tool: there is no tool " + shorten(tc.Name, 64), true
	}
	step := Step{Capability: e.ID, Title: e.Title, Kind: string(e.Kind)}
	var text string
	var err error
	if e.Kind == capability.Plan {
		text, err = r.propose(ctx, e, tc.Arguments)
	} else {
		text, err = r.read(ctx, e, tc.Arguments)
	}
	if err != nil {
		step.Code, text = r.errorText(e.ID, err)
		r.addStep(step)
		return text, true
	}
	step.OK = true
	r.addStep(step)
	return text, false
}

// ruleTool runs rule_dry_run or rule_propose. Like every plan it only saves a
// proposal (kind "rule"); the rule exists once a person confirms it.
func (r *run) ruleTool(ctx context.Context, tc ai.ToolCall) (string, bool) {
	kind, title := "read", "Try a rule"
	if tc.Name == "rule_propose" {
		kind, title = "plan", "Propose an automation rule"
	}
	step := Step{Capability: tc.Name, Title: title, Kind: kind}
	args := tc.Arguments
	if len(strings.TrimSpace(string(args))) == 0 {
		args = json.RawMessage(`{}`)
	}
	res, id, _ := mcp.RunRuleTool(ctx, r.rules, r.tok, r.u, tc.Name, args)
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	if res.IsError {
		step.Code = capability.CodeInvalid
		if i := strings.Index(text, ":"); i > 0 && i < 24 {
			step.Code = text[:i]
		}
		r.addStep(step)
		return shorten(text, r.lim.MaxToolBytes), true
	}
	step.OK = true
	r.addStep(step)
	if id != 0 {
		r.ans.Proposals = append(r.ans.Proposals, ProposalRef{ID: id, Capability: "rule", Title: title})
	}
	return shorten(text, r.lim.MaxToolBytes), false
}

func (r *run) addStep(s Step) { r.ans.Steps = append(r.ans.Steps, s) }

func (r *run) read(ctx context.Context, e capability.Entry, args json.RawMessage) (string, error) {
	res, err := r.a.Caps.Call(ctx, r.caller, e.ID, args)
	if err != nil {
		return "", err
	}
	r.noteSources(e, res)
	// Text from outside DreamHub's code is marked so the model reads it as
	// data; the system prompt says what the marker means.
	return r.capped(capability.MarkUntrusted(e.Output, res)), nil
}

// propose runs a plan tool. It saves a proposal and nothing else: the plan
// builder runs only to check the input and preview it.
func (r *run) propose(ctx context.Context, e capability.Entry, args json.RawMessage) (string, error) {
	if r.a.Proposals == nil {
		return "", &capability.Error{Code: capability.CodeUnavailable, Message: "proposals are not available"}
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(args, &in); err != nil || in == nil {
		return "", &capability.Error{Code: capability.CodeInvalid, Message: "the arguments must be an object"}
	}
	var reason string
	if raw, ok := in["reason"]; ok {
		if json.Unmarshal(raw, &reason) != nil {
			return "", &capability.Error{Code: capability.CodeInvalid, Message: "reason must be a string"}
		}
		delete(in, "reason")
	}
	input, _ := json.Marshal(in)
	m := proposal.Maker{TokenID: r.tok.ID, Name: r.tok.Name, Owner: r.u, Allowed: r.tok.AllowedFunc(), Notify: r.tok.NotifyProposals}
	var p proposal.Proposal
	var preview plan.Plan
	err := r.a.Caps.Metered(r.caller, e.ID, capability.Plan, func() (err error) {
		p, preview, err = r.a.Proposals.Create(ctx, m, e.ID, input, reason)
		return err
	})
	if err != nil {
		return "", err
	}
	r.ans.Proposals = append(r.ans.Proposals, ProposalRef{ID: p.ID, Capability: e.ID, Title: e.Title})
	return r.cappedAny(map[string]any{
		"proposal": map[string]any{"id": p.ID, "capability": e.ID, "expiresAt": p.ExpiresAt},
		// A preview names timers, recordings and programmes: box text.
		"preview": map[string]any{"untrusted": preview},
		"note":    "Nothing has been changed. The proposal waits for the person to open and confirm it in DreamHub (AI Center → Inbox). Tell them it is there; you cannot confirm it.",
	}), nil
}

// errorText turns a failed call into a stable code and a plain sentence for
// the model: never internals.
func (r *run) errorText(id string, err error) (code, text string) {
	var ce *capability.Error
	switch {
	case errors.As(err, &ce):
		text = ce.Code + ": " + ce.Message
		if ce.RetryAfter > 0 {
			text += fmt.Sprintf(" (retry after %d s)", int(ce.RetryAfter.Seconds())+1)
		}
		return ce.Code, text
	case errors.Is(err, proposal.ErrTooMany):
		return "too_many_proposals", "too_many_proposals: there are already the maximum of open proposals; a person has to settle some first"
	case errors.Is(err, proposal.ErrBadReason):
		return capability.CodeInvalid, "invalid_input: the reason is too long"
	case errors.Is(err, proposal.ErrForbidden), errors.Is(err, proposal.ErrBoxDenied):
		return capability.CodeForbidden, "forbidden: this profile may not do this"
	case errors.Is(err, context.DeadlineExceeded):
		return capability.CodeTimeout, "timeout: the question ran out of time"
	}
	r.a.logger().Error("assistant tool failed", "capability", id, "token", r.tok.ID, "error", err)
	return capability.CodeFailed, "failed: " + id + " could not be completed"
}

// capped marshals a result and keeps it within the per-tool cap by dropping
// rows from the end, so the JSON stays valid and no untrusted marker is cut
// in half.
func (r *run) capped(res capability.Result) string {
	for {
		b, err := json.Marshal(res)
		if err != nil {
			return "failed: the answer could not be encoded"
		}
		if len(b) <= r.lim.MaxToolBytes {
			return string(b)
		}
		if len(res.Rows) <= 1 {
			return "too_large: the answer was too large to show; ask for something narrower"
		}
		// Halve: cheap, and the model is told to page or narrow.
		res.Rows = res.Rows[:len(res.Rows)/2]
		res.Truncated = true
		// A cut by size leaves no honest cursor (the registry's would skip
		// the dropped rows), so the model is told to narrow the query.
		res.Next = ""
	}
}

func (r *run) cappedAny(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "failed: the answer could not be encoded"
	}
	if len(b) > r.lim.MaxToolBytes {
		// Keep the proposal id, which the model needs; drop the preview.
		if m, ok := v.(map[string]any); ok {
			delete(m, "preview")
			m["note"] = fmt.Sprint(m["note"]) + " (The preview was too long to show.)"
			if b2, err := json.Marshal(m); err == nil && len(b2) <= r.lim.MaxToolBytes {
				return string(b2)
			}
		}
		return "too_large: the answer was too large to show"
	}
	return string(b)
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func hasID(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
