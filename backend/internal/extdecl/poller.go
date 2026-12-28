package extdecl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extnet"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Poller reads the sources of declarative extensions (X3): HTTP JSON, HTTP
// text and catalog reads. Every HTTP request goes through Guard.Do; the
// poller has no client of its own. It polls a source only while something
// needs it (a page or tile that called Watch, or a rule subscribed to an
// event the source feeds), keeps the last value with its age, and turns
// changes of a picked field into catalog events.
type Poller struct {
	Service *Service
	Guard   *extnet.Guard
	// Catalog receives the extensions' events (ext.<id>.<event>) and runs
	// catalog-read sources.
	Catalog *capability.Registry
	// Owner builds the caller a catalog-read source runs as: the profile that
	// created the extension. Nil: such sources report "no_owner".
	Owner func(ctx context.Context, profileID int64) (capability.Caller, bool)
	// Actions, when set, keeps the extensions' action capabilities (X4) in
	// step with the manifests on every Tick.
	Actions *Actions
	Logger  *slog.Logger
	Now     func() time.Time
	// Interval is how often Run looks for due sources (default 5 s).
	Interval time.Duration

	mu     sync.Mutex
	states map[string]*extState // by extension id
	events map[string]string    // registered catalog ids -> extension id
	evSig  map[string]string    // registered catalog id -> revision it was registered at
}

// LeaseTTL is how long a Watch keeps an extension's sources wanted.
const LeaseTTL = 60 * time.Second

// MaxBackoff caps the retry delay after failures.
const MaxBackoff = 5 * time.Minute

// Failure codes besides extnet.Code*.
const (
	CodeSecretMissing = "secret_missing"
	CodeHTTPStatus    = "http_status"
	CodeNoValue       = "no_value"
	CodeBadResponse   = "bad_response"
	CodeNoOwner       = "no_owner"
	CodeCapability    = "capability_failed"
)

type extState struct {
	revision int
	lease    time.Time
	sources  map[string]*srcState
	fired    map[string]time.Time // event id -> last firing
	history  []HistoryEntry       // recent source events, oldest first (timeline widgets)
}

type srcState struct {
	fields    map[string]any
	at        time.Time // last success
	failing   bool
	since     time.Time // failing since
	code, msg string
	fails     int
	next      time.Time // not before
}

// SourceView is the last known state of one source.
type SourceView struct {
	Source string         `json:"source"`
	Fields map[string]any `json:"fields,omitempty"`
	// At is the time of the last successful read (zero: never read), Age
	// the seconds since then.
	At  time.Time `json:"at,omitempty"`
	Age int       `json:"age"`
	// Reachable is false while the last attempt failed; Fields then still
	// hold the last good values.
	Reachable bool      `json:"reachable"`
	Code      string    `json:"code,omitempty"`
	Message   string    `json:"message,omitempty"`
	Since     time.Time `json:"since,omitempty"`
	Every     int       `json:"every"`
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Poller) log() *slog.Logger {
	if p.Logger != nil {
		return p.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// Watch tells the poller that someone looks at the extension (its page is
// open, a tile is on the start page). Call it every 30 s or so while that
// holds; polling stops LeaseTTL after the last call.
func (p *Poller) Watch(extID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state(extID).lease = p.now().Add(LeaseTTL)
}

func (p *Poller) state(extID string) *extState {
	if p.states == nil {
		p.states = map[string]*extState{}
	}
	st := p.states[extID]
	if st == nil {
		st = &extState{sources: map[string]*srcState{}, fired: map[string]time.Time{}}
		p.states[extID] = st
	}
	return st
}

// State returns the last known state of every source of an extension.
func (p *Poller) State(ctx context.Context, extID string) ([]SourceView, error) {
	e, err := p.Service.Store.DeclExt(ctx, extID)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal([]byte(e.Body), &m); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state(extID)
	now := p.now()
	out := make([]SourceView, 0, len(m.Sources))
	for _, s := range m.Sources {
		v := SourceView{Source: s.ID, Reachable: true, Every: s.Every}
		if ss := st.sources[s.ID]; ss != nil {
			v.Fields, v.At = copyFields(ss.fields), ss.at
			if !ss.at.IsZero() {
				v.Age = int(now.Sub(ss.at) / time.Second)
			}
			if ss.failing {
				v.Reachable, v.Code, v.Message, v.Since = false, ss.code, ss.msg, ss.since
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func copyFields(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// Run polls until ctx ends. It is a background job.
func (p *Poller) Run(ctx context.Context) {
	iv := p.Interval
	if iv <= 0 {
		iv = 5 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		p.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type extension struct {
	m        Manifest
	enabled  bool
	revision int
	owner    int64
}

func (p *Poller) load(ctx context.Context) ([]extension, error) {
	rows, err := p.Service.Store.DeclExts(ctx)
	if err != nil {
		return nil, err
	}
	var out []extension
	for _, r := range rows {
		var m Manifest
		if json.Unmarshal([]byte(r.Body), &m) != nil {
			continue
		}
		out = append(out, extension{m, r.Enabled, r.Revision, r.CreatedBy})
	}
	return out, nil
}

// Tick registers the extensions' events and polls every source that is
// wanted and due. Exported for tests; Run calls it.
func (p *Poller) Tick(ctx context.Context) {
	exts, err := p.load(ctx)
	if err != nil {
		p.log().Warn("extensions: list failed", "err", err)
		return
	}
	p.syncEvents(exts)
	if p.Actions != nil {
		ms := make([]Manifest, len(exts))
		for i, e := range exts {
			ms[i] = e.m
		}
		p.Actions.sync(ms)
	}
	for _, e := range exts {
		if !e.enabled {
			continue
		}
		for _, s := range e.m.Sources {
			if ctx.Err() != nil {
				return
			}
			if p.due(e, s) {
				p.poll(ctx, e, s)
			}
		}
	}
}

// due reports whether the source is wanted now and its time has come.
func (p *Poller) due(e extension, s Source) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state(e.m.ID)
	if st.revision != e.revision { // a changed manifest starts over
		*st = extState{lease: st.lease, revision: e.revision, sources: map[string]*srcState{}, fired: map[string]time.Time{}}
	}
	now := p.now()
	if !p.wanted(e.m, s.ID, st, now) {
		return false
	}
	ss := st.sources[s.ID]
	return ss == nil || !now.Before(ss.next)
}

// wanted: a lease is live, or an event fed by this source has a subscriber.
func (p *Poller) wanted(m Manifest, src string, st *extState, now time.Time) bool {
	if now.Before(st.lease) {
		return true
	}
	if p.Catalog == nil {
		return false
	}
	for _, ev := range m.Events {
		if ev.When.Source == src && p.Catalog.Subscribers(EventID(m.ID, ev.ID)) > 0 {
			return true
		}
	}
	return false
}

// EventID is the catalog id of an extension's event. The extension id's
// hyphens become underscores (catalog ids allow none); extension ids have no
// underscores, so two extensions cannot collide.
func EventID(extID, event string) string {
	return "ext." + strings.ReplaceAll(extID, "-", "_") + "." + event
}

func (p *Poller) poll(ctx context.Context, e extension, s Source) {
	fields, err := p.fetch(ctx, e, s)
	now := p.now()
	p.mu.Lock()
	st := p.state(e.m.ID)
	ss := st.sources[s.ID]
	if ss == nil {
		ss = &srcState{}
		st.sources[s.ID] = ss
	}
	every := time.Duration(s.Every) * time.Second
	var fire []capability.Occurrence
	if err != nil {
		p.failed(e.m.ID, s.ID, ss, err, now, every)
	} else {
		if ss.failing {
			p.log().Info("extension source reachable again", "ext", e.m.ID, "source", s.ID)
		}
		prev := ss.fields
		ss.fields, ss.at, ss.failing, ss.fails, ss.code, ss.msg = fields, now, false, 0, "", ""
		ss.next = now.Add(every)
		fire = p.edges(e.m, s.ID, st, prev, fields, now)
		for _, o := range fire {
			st.history = append(st.history, HistoryEntry{At: o.At, Event: eventName(e.m, o.ID), Source: s.ID, Value: text(o.Params["value"])})
		}
		if n := len(st.history); n > MaxHistory {
			st.history = append([]HistoryEntry(nil), st.history[n-MaxHistory:]...)
		}
	}
	p.mu.Unlock()
	for _, o := range fire { // outside the lock: handlers may call back
		raw, _ := json.Marshal(o.Params)
		p.Catalog.FeedID(o.ID, raw, o.At)
	}
}

// eventName finds the manifest's event id behind a catalog id.
func eventName(m Manifest, catalogID string) string {
	for _, ev := range m.Events {
		if EventID(m.ID, ev.ID) == catalogID {
			return ev.ID
		}
	}
	return catalogID
}

// Card is what the UI shows for one declarative extension right now. Asking
// for it counts as looking at it: it takes the Watch lease, so the sources
// are polled while the page or tile keeps asking (about every 30 s).
func (p *Poller) Card(ctx context.Context, extID string) (Card, error) {
	return p.CardFor(ctx, extID, nil)
}

// CardFor is Card as seen by a viewer with the permissions viewer. A source
// that reads a catalog capability is read as the profile that created the
// extension, so its values are shown only to viewers who hold the
// permission that capability needs themselves; for the others the widgets
// that depend on it are left out. nil viewer: no filtering (internal use).
func (p *Poller) CardFor(ctx context.Context, extID string, viewer perm.Set) (Card, error) {
	e, err := p.Service.Store.DeclExt(ctx, extID)
	if err != nil {
		return Card{}, err
	}
	var m Manifest
	if err := json.Unmarshal([]byte(e.Body), &m); err != nil {
		return Card{}, err
	}
	views, err := p.State(ctx, extID)
	if err != nil {
		return Card{}, err
	}
	p.mu.Lock()
	hist := append([]HistoryEntry(nil), p.state(extID).history...)
	p.mu.Unlock()
	if e.Enabled {
		p.Watch(extID)
	}
	if viewer != nil {
		shown := p.hideUnreadable(m, views, viewer)
		hidden := map[string]bool{}
		for i, v := range views {
			if v.Fields != nil && shown[i].Fields == nil {
				hidden[v.Source] = true
			}
		}
		if len(hidden) > 0 {
			kept := hist[:0]
			for _, h := range hist {
				if !hidden[h.Source] {
					kept = append(kept, h)
				}
			}
			hist = kept
		}
		views = shown
	}
	return Render(m, !e.Enabled, views, hist), nil
}

// hideUnreadable blanks the values of capability sources the viewer may not
// read (an unknown value leaves its widgets out).
func (p *Poller) hideUnreadable(m Manifest, views []SourceView, viewer perm.Set) []SourceView {
	cap := map[string]string{}
	for _, s := range m.Sources {
		if s.Capability != nil {
			cap[s.ID] = s.Capability.ID
		}
	}
	if len(cap) == 0 {
		return views
	}
	out := make([]SourceView, len(views))
	for i, v := range views {
		out[i] = v
		id, ok := cap[v.Source]
		if !ok {
			continue
		}
		e, found := capability.Entry{}, false
		if p.Catalog != nil {
			e, found = p.Catalog.Get(id)
		}
		if !found || (e.Perm != "" && !viewer.Has(e.Perm)) {
			out[i].Fields, out[i].At, out[i].Age = nil, time.Time{}, 0
		}
	}
	return out
}

func (p *Poller) failed(extID, srcID string, ss *srcState, err error, now time.Time, every time.Duration) {
	code, msg, retry := classify(err)
	switch code {
	case extnet.CodeRateLimited, extnet.CodeBusy:
		// Our own caps, not the device's fault: wait and try again, do not
		// mark the source unreachable.
		if retry <= 0 {
			retry = 3 * time.Second
		}
		ss.next = now.Add(retry)
		return
	}
	if !ss.failing {
		ss.failing, ss.since = true, now
		p.log().Warn("extension source unreachable", "ext", extID, "source", srcID, "code", code)
	}
	ss.fails++
	ss.code, ss.msg = code, msg
	back := every
	for i := 1; i < ss.fails && back < MaxBackoff; i++ {
		back *= 2
	}
	if back > MaxBackoff {
		back = MaxBackoff
	}
	ss.next = now.Add(back)
}

// classify turns an error into a stable code and a message that is safe to
// show (extnet errors never carry URLs, headers or bodies).
func classify(err error) (code, msg string, retry time.Duration) {
	if ne, ok := err.(*extnet.Error); ok {
		return ne.Code, ne.Message, ne.RetryAfter
	}
	if fe, ok := err.(*fetchError); ok {
		return fe.code, fe.msg, 0
	}
	return CodeBadResponse, "the source could not be read", 0
}

type fetchError struct{ code, msg string }

func (e *fetchError) Error() string { return e.code + ": " + e.msg }

func ferr(code, format string, a ...any) error {
	return &fetchError{code, fmt.Sprintf(format, a...)}
}

// SecretFunc returns a secret value of the extension being polled.
type SecretFunc func(ctx context.Context, name string) (string, error)

// fetch reads one source once.
func (p *Poller) fetch(ctx context.Context, e extension, s Source) (map[string]any, error) {
	return p.fetchWith(ctx, e.m, e.owner, s, func(ctx context.Context, name string) (string, error) {
		return p.Service.Secret(ctx, e.m.ID, name)
	})
}

func (p *Poller) fetchWith(ctx context.Context, m Manifest, owner int64, s Source, secret SecretFunc) (map[string]any, error) {
	var doc any
	switch {
	case s.HTTP != nil:
		body, err := p.get(ctx, m, s, secret)
		if err != nil {
			return nil, err
		}
		switch s.Format {
		case "text":
			return pickText(string(body), s.Pick)
		case "ics":
			return icsFields(string(body), p.now()), nil
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return nil, ferr(CodeBadResponse, "the answer is not JSON")
		}
	case s.Capability != nil:
		d, err := p.readCapability(ctx, m, owner, s)
		if err != nil {
			return nil, err
		}
		doc = d
	default:
		return nil, ferr(CodeBadResponse, "the source has no request")
	}
	out, err := pickJSON(doc, s.Pick)
	if err != nil {
		return nil, err
	}
	if s.Rows != nil {
		out["rows"] = rowFields(doc, *s.Rows)
	}
	return out, nil
}

// rowFields are the lines of a list source: for each element of the array
// its title and second line as plain text, at most MaxRows, a row without a
// title left out.
func rowFields(doc any, spec RowsSpec) []any {
	out := []any{}
	items, err := ParsePath(spec.Items)
	if err != nil {
		return out
	}
	arr, ok := items.walk(doc)
	list, isList := arr.([]any)
	if !ok || !isList {
		return out
	}
	text := func(expr string, el any) string {
		if expr == "" {
			return ""
		}
		p, err := ParsePath(expr)
		if err != nil {
			return ""
		}
		x, ok := p.Eval(el)
		if !ok {
			return ""
		}
		var t string
		switch n := normalize(x).(type) {
		case string:
			t = n
		case nil:
		default:
			t = fmt.Sprint(n)
		}
		t = strings.Join(strings.Fields(t), " ")
		if r := []rune(t); len(r) > 120 {
			t = string(r[:120])
		}
		return t
	}
	for _, el := range list {
		title := text(spec.Title, el)
		if title == "" {
			continue
		}
		out = append(out, map[string]any{"title": title, "line": text(spec.Line, el)})
		if len(out) == MaxRows {
			break
		}
	}
	return out
}

// icsFields is what an ics source keeps: the events around now as one field.
func icsFields(body string, now time.Time) map[string]any {
	evs := ParseICS(body, now, now.Location())
	list := make([]any, 0, len(evs))
	for _, e := range evs {
		list = append(list, e.Fields())
	}
	return map[string]any{"events": list}
}

func (p *Poller) get(ctx context.Context, m Manifest, s Source, secret SecretFunc) ([]byte, error) {
	h := s.HTTP
	hdr := make(map[string]string, len(h.Headers))
	for k, v := range h.Headers {
		sv, err := fill(ctx, v, secret)
		if err != nil {
			return nil, err
		}
		hdr[k] = sv
	}
	method := h.Method
	if method == "" {
		method = "GET"
	}
	var body []byte
	if h.Body != "" {
		sv, err := fill(ctx, h.Body, secret)
		if err != nil {
			return nil, err
		}
		body = []byte(sv)
	}
	hosts := make([]string, len(m.Hosts))
	for i, x := range m.Hosts {
		hosts[i] = strings.ToLower(x)
	}
	resp, err := p.Guard.Do(ctx, m.ID, extnet.Policy{Hosts: hosts, Internet: m.Internet, SelfSigned: m.AcceptSelfSigned},
		extnet.Request{Method: method, URL: h.URL, Header: hdr, Body: body})
	if err != nil {
		return nil, err
	}
	if resp.Status < 200 || resp.Status > 299 {
		return nil, ferr(CodeHTTPStatus, "the device answered %d", resp.Status)
	}
	return resp.Body, nil
}

// fill replaces {secret:name} with the stored value. A missing value is an
// error naming the secret (a name, not the value).
func fill(ctx context.Context, s string, secret SecretFunc) (string, error) {
	if !strings.Contains(s, "{secret:") {
		return s, nil
	}
	var err error
	out := secretRe.ReplaceAllStringFunc(s, func(ref string) string {
		name := secretRe.FindStringSubmatch(ref)[1]
		if secret == nil {
			err = ferr(CodeSecretMissing, "secret %q has no value", name)
			return ""
		}
		v, e := secret(ctx, name)
		if e != nil || v == "" {
			err = ferr(CodeSecretMissing, "secret %q has no value", name)
			return ""
		}
		return v
	})
	return out, err
}

func (p *Poller) readCapability(ctx context.Context, m Manifest, owner int64, s Source) (any, error) {
	if p.Catalog == nil || p.Owner == nil {
		return nil, ferr(CodeNoOwner, "no profile to read as")
	}
	c, ok := p.Owner(ctx, owner)
	if !ok {
		return nil, ferr(CodeNoOwner, "the profile that created the extension is gone")
	}
	c.Key = "ext:" + m.ID
	c.Sensitive = false
	res, err := p.Catalog.Call(ctx, c, s.Capability.ID, s.Capability.Input)
	if err != nil {
		return nil, ferr(CodeCapability, "reading %s failed", s.Capability.ID)
	}
	raw, _ := json.Marshal(map[string]any{"data": res.Data, "rows": res.Rows})
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	_ = dec.Decode(&doc)
	return doc, nil
}

// normalize turns decoded JSON scalars into string, bool or float64.
func normalize(v any) any {
	if n, ok := v.(json.Number); ok {
		if f, err := n.Float64(); err == nil {
			return f
		}
		return n.String()
	}
	return v
}

func pickJSON(doc any, pick map[string]string) (map[string]any, error) {
	out := map[string]any{}
	for name, expr := range pick {
		path, err := ParsePath(expr)
		if err != nil {
			continue
		}
		if v, ok := path.Eval(doc); ok {
			out[name] = normalize(v)
		}
	}
	if len(out) == 0 && len(pick) > 0 {
		return nil, ferr(CodeNoValue, "none of the picked values is in the answer")
	}
	return out, nil
}

func pickText(body string, pick map[string]string) (map[string]any, error) {
	out := map[string]any{}
	for name, expr := range pick {
		re, err := regexp.Compile(expr)
		if err != nil {
			continue
		}
		m := re.FindStringSubmatch(body)
		if len(m) < 2 {
			continue
		}
		v := strings.TrimSpace(m[1])
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			out[name] = f
		} else {
			out[name] = v
		}
	}
	if len(out) == 0 && len(pick) > 0 {
		return nil, ferr(CodeNoValue, "none of the picked values is in the answer")
	}
	return out, nil
}

// ---- events ----

// edges returns the occurrences this successful read raises. A field seen
// for the first time only sets the baseline; nothing fires. Called with the
// lock held.
func (p *Poller) edges(m Manifest, src string, st *extState, prev, cur map[string]any, now time.Time) []capability.Occurrence {
	var out []capability.Occurrence
	for _, ev := range m.Events {
		w := ev.When
		if w.Source != src {
			continue
		}
		pv, hadPrev := prev[w.Field]
		nv, hasNew := cur[w.Field]
		if !hadPrev || !hasNew || !crossed(w, pv, nv) {
			continue
		}
		id := EventID(m.ID, ev.ID)
		if last, ok := st.fired[ev.ID]; ok && ev.Debounce > 0 && now.Sub(last) < time.Duration(ev.Debounce)*time.Second {
			continue
		}
		st.fired[ev.ID] = now
		out = append(out, capability.Occurrence{ID: id, At: now, Params: map[string]any{
			"source": src, "field": w.Field, "value": text(nv), "previous": text(pv),
		}})
	}
	return out
}

// crossed: the condition holds now and did not before.
func crossed(w EventWhen, prev, cur any) bool {
	switch {
	case w.Above != nil:
		a, ok1 := num(prev)
		b, ok2 := num(cur)
		return ok1 && ok2 && a <= *w.Above && b > *w.Above
	case w.Below != nil:
		a, ok1 := num(prev)
		b, ok2 := num(cur)
		return ok1 && ok2 && a >= *w.Below && b < *w.Below
	default:
		return !same(prev, w.Becomes) && same(cur, w.Becomes)
	}
}

func num(v any) (float64, bool) {
	switch x := normalize(v).(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func same(a, b any) bool {
	if x, ok := a.(bool); ok {
		y, ok := b.(bool)
		return ok && x == y
	}
	if _, isB := b.(bool); isB {
		return false
	}
	if x, ok := num(a); ok {
		if y, ok := num(b); ok {
			return x == y
		}
	}
	return text(a) == text(b)
}

func text(v any) string {
	switch x := normalize(v).(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// syncEvents registers a catalog event per declared event, and removes the
// ones whose extension or event is gone. A paused extension keeps its
// events so rules built on them stay valid; it just does not poll.
func (p *Poller) syncEvents(exts []extension) {
	if p.Catalog == nil {
		return
	}
	want := map[string]string{}
	p.mu.Lock()
	if p.events == nil {
		p.events = map[string]string{}
		p.evSig = map[string]string{}
	}
	p.mu.Unlock()
	type wanted struct {
		id    string
		entry func() capability.Entry
	}
	for _, e := range exts {
		var ws []wanted
		for _, ev := range e.m.Events {
			ev := ev
			ws = append(ws, wanted{EventID(e.m.ID, ev.ID), func() capability.Entry { return eventEntry(e.m, ev, EventID(e.m.ID, ev.ID)) }})
		}
		if w := e.m.Webhook; w != nil {
			ws = append(ws, wanted{EventID(e.m.ID, w.Event), func() capability.Entry { return webhookEntry(e.m, *w) }})
		}
		sig := strconv.Itoa(e.revision)
		for _, w := range ws {
			want[w.id] = e.m.ID
			p.mu.Lock()
			_, have := p.events[w.id]
			same := p.evSig[w.id] == sig
			p.mu.Unlock()
			if have && same {
				continue
			}
			if have { // the manifest changed: replace the entry, subscriptions stay
				p.Catalog.Unregister(w.id)
			}
			if err := p.Catalog.Register(w.entry()); err != nil {
				p.log().Warn("extension event not registered", "id", w.id, "err", err)
				continue
			}
			p.mu.Lock()
			p.events[w.id] = e.m.ID
			p.evSig[w.id] = sig
			p.mu.Unlock()
		}
	}
	p.mu.Lock()
	var gone []string
	for id := range p.events {
		if _, ok := want[id]; !ok {
			gone = append(gone, id)
			delete(p.events, id)
			delete(p.evSig, id)
		}
	}
	live := map[string]bool{}
	for _, e := range exts {
		live[e.m.ID] = true
	}
	for id := range p.states {
		if !live[id] {
			delete(p.states, id)
		}
	}
	p.mu.Unlock()
	sort.Strings(gone)
	for _, id := range gone {
		p.Catalog.Unregister(id)
	}
}

func eventEntry(m Manifest, ev Event, id string) capability.Entry {
	desc := fmt.Sprintf("Raised by the declarative extension %q when the field %q of its source %q ", m.ID, ev.When.Field, ev.When.Source)
	switch {
	case ev.When.Above != nil:
		desc += "rises above " + strconv.FormatFloat(*ev.When.Above, 'f', -1, 64) + "."
	case ev.When.Below != nil:
		desc += "falls below " + strconv.FormatFloat(*ev.When.Below, 'f', -1, 64) + "."
	default:
		// The wanted value is free text from the manifest (up to 100
		// characters): the catalog is handed to assistants as trusted
		// documentation, so it is not repeated here.
		desc += "becomes the value the manifest names."
	}
	str := func(d string, untrusted bool) *capability.Schema {
		return &capability.Schema{Type: capability.String, Description: d, MaxLength: 200, Untrusted: untrusted}
	}
	return capability.Entry{
		ID: id, Kind: capability.Event, Hub: "extensions", Title: "Extension event " + m.ID + "/" + ev.ID,
		Description: desc, Perm: perm.Watch,
		Output: &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{
			"source":   str("The source that was read.", false),
			"field":    str("The field that changed.", false),
			"value":    str("The new value, as read from the device (untrusted text).", true),
			"previous": str("The value before (untrusted text).", true),
		}},
	}
}

// Probe reads every source of a manifest once and returns what they gave.
// Nothing is stored and no event is raised: it is the "dry run" of X7. The
// manifest need not be saved, so secret supplies the values (nil: none).
func (p *Poller) Probe(ctx context.Context, who store.User, m Manifest, secret SecretFunc) []SourceView {
	out := make([]SourceView, 0, len(m.Sources))
	// A probe is judged under its own key, never the manifest's id: a draft
	// may carry the id of an installed extension (or any id at all), and its
	// requests must neither eat that extension's request budget nor add a
	// rate-table entry per invented id.
	m.ID = "probe:" + strconv.FormatInt(who.ID, 10)
	for _, s := range m.Sources {
		v := SourceView{Source: s.ID, Reachable: true, Every: s.Every}
		fields, err := p.fetchWith(ctx, m, who.ID, s, secret)
		if err != nil {
			code, msg, _ := classify(err)
			v.Reachable, v.Code, v.Message = false, code, msg
		} else {
			v.Fields, v.At = fields, p.now()
		}
		out = append(out, v)
	}
	return out
}

// webhookEntry is the catalog event raised by an extension's inbound
// webhook. Its fields are exactly the declared params; they come from
// whoever called the URL, so every one is untrusted text.
func webhookEntry(m Manifest, w Webhook) capability.Entry {
	props := map[string]*capability.Schema{}
	for _, name := range w.Params {
		props[name] = &capability.Schema{Type: capability.String, Description: "Parameter " + name + " of the webhook call (untrusted text).", MaxLength: MaxHookValue, Untrusted: true}
	}
	return capability.Entry{
		ID: EventID(m.ID, w.Event), Kind: capability.Event, Hub: "extensions", Title: "Extension webhook event " + m.ID + "/" + w.Event,
		Description: fmt.Sprintf("Raised when something calls the inbound webhook of the declarative extension %q. The parameters are chosen by the caller.", m.ID),
		Perm:        perm.Watch,
		Output:      &capability.Schema{Type: capability.Object, Properties: props},
	}
}
