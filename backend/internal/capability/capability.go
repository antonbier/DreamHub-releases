// Package capability is the one catalog of what DreamHub can read, report
// and plan (docs/assistant/CAPABILITIES_PLAN.md). The MCP server, rules,
// declarative extensions and the optional built-in agent all work from this
// list, so there is one place for permissions, input checks and limits.
//
// It is an allow-list: a REST route that is not registered here is not a
// capability. Nothing in this package applies a plan.
package capability

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Kind is what a capability does.
type Kind string

const (
	// Read returns data and changes nothing.
	Read Kind = "read"
	// Event names something that can happen (fed from the event bus, K3).
	Event Kind = "event"
	// Plan builds a preview and never applies it (K4).
	Plan Kind = "plan"
)

// Limits bound one capability. Zero values take the defaults.
type Limits struct {
	MaxRows     int           // rows per call (default 50)
	MaxBytes    int           // JSON bytes of output (default 24 KB)
	MinInterval time.Duration // between calls by the same caller (default none)
	Timeout     time.Duration // default 10 s
}

// Defaults for Limits.
const (
	DefaultMaxRows  = 50
	DefaultMaxBytes = 24 * 1024
	DefaultTimeout  = 10 * time.Second
)

// Caller is who makes a call: the owner profile's permissions, checked per
// call, and the optional list of capability ids the token allows.
type Caller struct {
	Key string // stable name for rate limiting (token id or "rule:<id>")
	// TokenID and TokenName identify the assistant token behind the call. A
	// call with a TokenID is limited by Registry.Guard and written to
	// Registry.Log; calls by a person or a rule have none.
	TokenID   int64
	TokenName string
	// User is the profile the call runs as (a token's owner); reads that
	// depend on the person (settings, what they may change) use it.
	User    store.User
	Perms   perm.Set
	Allowed func(id string) bool // nil: everything the permissions allow
	// Sensitive: the caller opted in to sensitive capabilities.
	Sensitive bool
}

// In is what a read function receives: validated input as decoded JSON
// (numbers are json.Number), and the registry-managed paging window.
type In struct {
	Args   map[string]any
	Offset int // rows to skip; 0 on the first call
	Limit  int // rows the registry will keep; return no more than this
}

// Out is what a read function returns. Rows is for lists; the registry
// pages and cuts them. Data is for a single object.
type Out struct {
	Data any
	Rows []any
	// More: the function has rows beyond Rows (it paged itself using
	// In.Offset and In.Limit).
	More bool
}

// ReadFunc implements a Read capability, in process.
type ReadFunc func(ctx context.Context, c Caller, in In) (Out, error)

// PlanFunc implements a Plan capability: it validates against the current
// state, creates a pending plan for c.User through the hub's own plan
// builder and returns its preview. It must not apply anything.
type PlanFunc func(ctx context.Context, c Caller, args map[string]any) (plan.Plan, error)

// Entry is one capability.
type Entry struct {
	ID          string // stable, dotted, lower-case; never renamed once released
	Kind        Kind
	Hub         string // owning hub, "core", or an extension id
	Title       string // English; the UI translates through i18n keys
	Description string // written for a model to read
	Perm        perm.Perm
	Input       *Schema // nil: no input (an empty object)
	Output      *Schema // nil: not described, nothing redacted
	Limits      Limits
	Sensitive   bool
	Needs       []hub.Requirement
	Read        ReadFunc // Kind Read only
	Plan        PlanFunc // Kind Plan only
	// Source is the event bus key an Event capability is fed from (the
	// bus keys are camelCase and older than the catalog; the id is the
	// stable name). Empty: fed by id through FeedID (extensions).
	Source string
	// SafeToAutomate (Plan only): the author says a rule's run stage may use
	// this plan. Extensions' actions carry the manifest's flag; nothing in the
	// core sets it. Default false.
	SafeToAutomate bool
	// Fingerprint (Plan only) is a digest of what the capability does beyond
	// its schemas — an extension action's steps and hosts. A rule's confirmed
	// envelope includes it, so a changed definition invalidates the
	// confirmation. Empty for the core's own capabilities.
	Fingerprint string
}

// Result is the answer of Call.
type Result struct {
	Data      any    `json:"data,omitempty"`
	Rows      []any  `json:"rows,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Next      string `json:"next,omitempty"`
}

// Error codes, stable for tools and the UI.
const (
	CodeUnknown     = "unknown_capability"
	CodeForbidden   = "forbidden"
	CodeUnavailable = "unavailable"
	CodeInvalid     = "invalid_input"
	CodeRateLimited = "rate_limited"
	CodeTimeout     = "timeout"
	CodeNotCallable = "not_callable"
	CodeFailed      = "failed"
	// CodeConflict: the input is valid, but the box's current state does
	// not allow it (the timer is gone, the recording is playing).
	CodeConflict = "conflict"
	// CodeNothingToDo: the input is valid and the box is fine, but there
	// is nothing to change (a recording already named by the scheme). A
	// rule's run that gets it makes no proposal and is no failure.
	CodeNothingToDo = "nothing_to_do"
)

// Error is a refused or failed call.
type Error struct {
	Code    string
	Message string
	// RetryAfter is set for CodeRateLimited.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

var idRe = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+$`)

// Registry holds the catalog. Safe for concurrent use.
type Registry struct {
	// Available reports whether an entry's hub requirements are met; the
	// string is the reason when not. nil: always available.
	Available func(Entry) (bool, string)
	// Guard limits calls by tokens (nil: no limits). Log receives one record
	// per call by a token, without content (nil: not logged).
	Guard *Guard
	Log   func(CallRecord)

	now func() time.Time

	mu      sync.Mutex
	entries map[string]Entry
	last    map[string]time.Time // caller key + "|" + id
	subs    map[int]subscription
	nextSub int
	// watchers hear when an event capability is registered or removed.
	watchers map[int]func(id string, added bool)
	nextW    int
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{now: time.Now, entries: map[string]Entry{}, last: map[string]time.Time{}, subs: map[int]subscription{}}
}

// Register adds an entry. Duplicate ids, malformed ids and broken schemas
// are refused, so a mistake fails at start-up and not in front of a model.
func (r *Registry) Register(e Entry) error {
	if !idRe.MatchString(e.ID) {
		return fmt.Errorf("capability %q: id must be dotted lower-case, e.g. disk.free", e.ID)
	}
	switch e.Kind {
	case Read:
		if e.Read == nil {
			return fmt.Errorf("capability %s: read capability without a function", e.ID)
		}
		if e.Plan != nil {
			return fmt.Errorf("capability %s: only plan capabilities have a plan function", e.ID)
		}
	case Event, Plan:
		if e.Read != nil {
			return fmt.Errorf("capability %s: only read capabilities have a read function", e.ID)
		}
		if e.Source != "" && e.Kind != Event {
			return fmt.Errorf("capability %s: only event capabilities have a source", e.ID)
		}
		if e.Kind == Plan && e.Plan == nil {
			return fmt.Errorf("capability %s: plan capability without a plan function", e.ID)
		}
		if e.Kind == Event && e.Plan != nil {
			return fmt.Errorf("capability %s: only plan capabilities have a plan function", e.ID)
		}
	default:
		return fmt.Errorf("capability %s: unknown kind %q", e.ID, e.Kind)
	}
	if e.Hub == "" || e.Title == "" || e.Description == "" || e.Perm == "" {
		return fmt.Errorf("capability %s: hub, title, description and perm are required", e.ID)
	}
	if e.Input != nil {
		if e.Input.Type != Object {
			return fmt.Errorf("capability %s: input must be an object", e.ID)
		}
		if err := e.Input.Check(true); err != nil {
			return fmt.Errorf("capability %s input: %w", e.ID, err)
		}
	}
	if e.Output != nil {
		if err := e.Output.Check(false); err != nil {
			return fmt.Errorf("capability %s output: %w", e.ID, err)
		}
	}
	r.mu.Lock()
	if _, dup := r.entries[e.ID]; dup {
		r.mu.Unlock()
		return fmt.Errorf("capability %s registered twice", e.ID)
	}
	r.entries[e.ID] = e
	var ws []func(string, bool)
	if e.Kind == Event {
		ws = r.watcherList()
	}
	r.mu.Unlock()
	// The observers run with the lock released (they subscribe).
	for _, w := range ws {
		w(e.ID, true)
	}
	return nil
}

func (r *Registry) watcherList() []func(string, bool) {
	out := make([]func(string, bool), 0, len(r.watchers))
	for _, w := range r.watchers {
		out = append(out, w)
	}
	return out
}

// MustRegister is Register for start-up code.
func (r *Registry) MustRegister(e Entry) {
	if err := r.Register(e); err != nil {
		panic(err)
	}
}

// Get returns one entry.
func (r *Registry) Get(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	return e, ok
}

// List returns all entries sorted by id (a stable order for the golden
// file and the UI).
func (r *Registry) List() []Entry {
	r.mu.Lock()
	out := make([]Entry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e)
	}
	r.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// DefaultAllowed is the reach of a new assistant token: every read and plan
// capability that is not sensitive. Sensitive ones are opted into one by one.
func (r *Registry) DefaultAllowed() []string {
	out := []string{}
	for _, e := range r.List() {
		if (e.Kind == Read || e.Kind == Plan) && !e.Sensitive {
			out = append(out, e.ID)
		}
	}
	return out
}

func fail(code, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// admit runs the checks every call shares: the capability exists, has the
// wanted kind, the caller may use it, its hub is up, and the input is valid
// (strictly, against the schema). It returns the entry, the validated
// arguments and the paging offset from the reserved `cursor` key.
func (r *Registry) admit(c Caller, id string, kind Kind, raw []byte) (Entry, map[string]any, int, error) {
	e, ok := r.Get(id)
	if !ok {
		return e, nil, 0, fail(CodeUnknown, "no capability %q", id)
	}
	if !c.Perms.Has(e.Perm) || (c.Allowed != nil && !c.Allowed(id)) || (e.Sensitive && !c.Sensitive) {
		return e, nil, 0, fail(CodeForbidden, "not allowed to use %s", id)
	}
	if e.Kind != kind {
		return e, nil, 0, fail(CodeNotCallable, "%s is a %s capability and cannot be called as a %s", id, e.Kind, kind)
	}
	if r.Available != nil {
		if up, why := r.Available(e); !up {
			return e, nil, 0, fail(CodeUnavailable, "%s is unavailable: %s", id, why)
		}
	}

	v, err := decode(raw)
	if err != nil {
		return e, nil, 0, fail(CodeInvalid, "input is not valid JSON: %v", err)
	}
	args, _ := v.(map[string]any)
	if args == nil {
		return e, nil, 0, fail(CodeInvalid, "input must be an object")
	}
	offset := 0
	if kind == Read {
		if cur, has := args["cursor"]; has {
			// "cursor" is reserved: registry-managed paging for every read.
			s, _ := cur.(string)
			n, ok := parseCursor(s)
			if !ok {
				return e, nil, 0, fail(CodeInvalid, "bad cursor")
			}
			offset = n
			delete(args, "cursor")
		}
	}
	in := e.Input
	if in == nil {
		in = &Schema{Type: Object}
	}
	if err := in.Validate(args); err != nil {
		return e, nil, 0, fail(CodeInvalid, "%v", err)
	}
	return e, args, offset, nil
}

// Call runs a read capability for a caller: permission, allow-list,
// availability, strict input, rate limit, timeout, then truncation and
// redaction of the output. raw is the JSON input (empty means {}).
func (r *Registry) Call(ctx context.Context, c Caller, id string, raw []byte) (Result, error) {
	start := r.now()
	release, lerr := r.enter(c)
	if lerr != nil {
		r.record(c, id, Read, start, lerr)
		return Result{}, lerr
	}
	defer release()
	res, err := r.call(ctx, c, id, raw)
	r.record(c, id, Read, start, err)
	return res, err
}

func (r *Registry) call(ctx context.Context, c Caller, id string, raw []byte) (Result, error) {
	e, args, offset, err := r.admit(c, id, Read, raw)
	if err != nil {
		return Result{}, err
	}
	lim := e.Limits
	if lim.MaxRows <= 0 {
		lim.MaxRows = DefaultMaxRows
	}
	if lim.MaxBytes <= 0 {
		lim.MaxBytes = DefaultMaxBytes
	}
	if lim.Timeout <= 0 {
		lim.Timeout = DefaultTimeout
	}
	if wait := r.throttle(c.Key, e); wait > 0 {
		return Result{}, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("%s may be called once every %s", id, e.Limits.MinInterval), RetryAfter: wait}
	}

	cctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	type ret struct {
		out Out
		err error
	}
	ch := make(chan ret, 1)
	go func() {
		out, err := e.Read(cctx, c, In{Args: args, Offset: offset, Limit: lim.MaxRows})
		ch <- ret{out, err}
	}()
	var out Out
	select {
	case rr := <-ch:
		if rr.err != nil {
			var ce *Error
			if errors.As(rr.err, &ce) {
				return Result{}, ce
			}
			return Result{}, fail(CodeFailed, "%s failed", id)
		}
		out = rr.out
	case <-cctx.Done():
		return Result{}, fail(CodeTimeout, "%s took longer than %s", id, lim.Timeout)
	}
	return finish(e, lim, offset, out)
}

// Plan runs a plan capability for a caller: the same checks as Call, then
// the hub's plan builder. The result is a pending plan owned by c.User; it
// is never applied here (applying is a person's step in DreamHub, and tokens
// of kind mcp/agent are refused there). A plan is an object, so it is not
// paged or cut; the builders bound their own size.
func (r *Registry) Plan(ctx context.Context, c Caller, id string, raw []byte) (plan.Plan, error) {
	start := r.now()
	release, lerr := r.enter(c)
	if lerr != nil {
		r.record(c, id, Plan, start, lerr)
		return plan.Plan{}, lerr
	}
	defer release()
	p, err := r.plan(ctx, c, id, raw)
	r.record(c, id, Plan, start, err)
	return p, err
}

func (r *Registry) plan(ctx context.Context, c Caller, id string, raw []byte) (plan.Plan, error) {
	e, args, _, err := r.admit(c, id, Plan, raw)
	if err != nil {
		return plan.Plan{}, err
	}
	lim := e.Limits
	if lim.Timeout <= 0 {
		lim.Timeout = DefaultTimeout
	}
	if wait := r.throttle(c.Key, e); wait > 0 {
		return plan.Plan{}, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("%s may be called once every %s", id, e.Limits.MinInterval), RetryAfter: wait}
	}
	cctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()
	type ret struct {
		p   plan.Plan
		err error
	}
	ch := make(chan ret, 1)
	go func() {
		p, err := e.Plan(cctx, c, args)
		ch <- ret{p, err}
	}()
	select {
	case rr := <-ch:
		if rr.err != nil {
			var ce *Error
			if errors.As(rr.err, &ce) {
				return plan.Plan{}, ce
			}
			return plan.Plan{}, fail(CodeFailed, "%s failed", id)
		}
		return rr.p, nil
	case <-cctx.Done():
		return plan.Plan{}, fail(CodeTimeout, "%s took longer than %s", id, lim.Timeout)
	}
}

// throttle enforces Limits.MinInterval per caller and capability; it returns
// how long to wait, or 0 when the call may go ahead (and records it).
func (r *Registry) throttle(key string, e Entry) time.Duration {
	if e.Limits.MinInterval <= 0 {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key + "|" + e.ID
	now := r.now()
	if t, ok := r.last[k]; ok {
		if wait := e.Limits.MinInterval - now.Sub(t); wait > 0 {
			return wait
		}
	}
	r.last[k] = now
	return 0
}

func finish(e Entry, lim Limits, offset int, out Out) (Result, error) {
	res := Result{Data: out.Data, Rows: out.Rows}
	cut := false
	if len(res.Rows) > lim.MaxRows {
		res.Rows = res.Rows[:lim.MaxRows]
		cut = true
	}
	// Redact first, so the byte budget counts what is actually sent.
	body, err := normalize(res)
	if err != nil {
		return Result{}, fail(CodeFailed, "%s returned output that is not JSON", e.ID)
	}
	if e.Output != nil {
		body = redactResult(e.Output, body)
	}
	mark := func() {
		if cut || out.More {
			body.Truncated = cut
			body.Next = "n:" + strconv.Itoa(offset+len(body.Rows))
		}
	}
	mark()
	// The paging marker counts against the budget, so re-mark after each cut.
	for size(body) > lim.MaxBytes && len(body.Rows) > 0 {
		body.Rows = body.Rows[:len(body.Rows)-1]
		cut = true
		mark()
	}
	if size(body) > lim.MaxBytes {
		return Result{}, fail(CodeFailed, "%s output exceeds %d bytes even without rows", e.ID, lim.MaxBytes)
	}
	return body, nil
}

func parseCursor(s string) (int, bool) {
	rest, ok := strings.CutPrefix(s, "n:")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil && n >= 0
}
