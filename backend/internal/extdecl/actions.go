package extdecl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"log/slog"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extnet"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Actions turns the actions of declarative extensions into catalog plan
// capabilities (X4). Pressing one only builds a plan whose preview lists
// every step; nothing is sent until a person applies it. Applying runs the
// steps in order through Guard.Do (HTTP) — this type has no client of its
// own — and takes secret values only from Service.Secret, all of them before
// the first step, so a missing secret sends nothing.
type Actions struct {
	Service *Service
	Guard   *extnet.Guard
	Catalog *capability.Registry
	Plans   *plan.Service
	// Publish raises a bell notification for a notify step (nil: dropped).
	Publish func(ctx context.Context, key string, params any)
	// WOL sends a magic packet to broadcast ("" = the local network's
	// broadcast address). Nil: Wake-on-LAN steps fail with "wol_unavailable".
	WOL func(ctx context.Context, mac net.HardwareAddr, broadcast netip.Addr) error
	// Sleep waits for a wait step (nil: a real timer).
	Sleep  func(ctx context.Context, d time.Duration) error
	Logger *slog.Logger

	mu         sync.Mutex
	registered map[string]string // catalog id -> signature of what is registered
}

// NoticeAction is the bus key of a notify step (translated client-side).
const NoticeAction = "extension.notice"

// ActionID is the catalog id of an extension's action: the same mapping as
// EventID (hyphens of the extension id become underscores).
func ActionID(extID, action string) string { return EventID(extID, action) }

// Codes of a failed run, shown through plan.Failure.
const (
	CodeActionFailed   = "extension_action_failed"
	CodeActionSecret   = "extension_secret_missing"
	CodeWOLUnavailable = "wol_unavailable"
)

func (a *Actions) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.Default()
}

// Sync registers a plan capability per action of every extension and removes
// the ones whose extension or action is gone. A paused extension keeps its
// entries (rules built on them stay valid); building a plan for it fails.
func (a *Actions) Sync(ctx context.Context) {
	if a.Catalog == nil || a.Service == nil {
		return
	}
	rows, err := a.Service.Store.DeclExts(ctx)
	if err != nil {
		a.log().Warn("extension actions: list failed", "err", err)
		return
	}
	var exts []Manifest
	for _, r := range rows {
		var m Manifest
		if json.Unmarshal([]byte(r.Body), &m) == nil {
			exts = append(exts, m)
		}
	}
	a.sync(exts)
}

func (a *Actions) sync(exts []Manifest) {
	if a.Catalog == nil {
		return
	}
	a.mu.Lock()
	if a.registered == nil {
		a.registered = map[string]string{}
	}
	a.mu.Unlock()
	want := map[string]bool{}
	for _, m := range exts {
		for _, act := range m.Actions {
			id := ActionID(m.ID, act.ID)
			want[id] = true
			sig := actionSig(m, act)
			a.mu.Lock()
			have := a.registered[id]
			a.mu.Unlock()
			if have == sig {
				continue
			}
			if have != "" {
				// Changed title, permission or flag: replace the entry.
				a.Catalog.Unregister(id)
			}
			if err := a.Catalog.Register(a.entry(m, act, id)); err != nil {
				a.log().Warn("extension action not registered", "id", id, "err", err)
				a.mu.Lock()
				delete(a.registered, id)
				a.mu.Unlock()
				continue
			}
			a.mu.Lock()
			a.registered[id] = sig
			a.mu.Unlock()
		}
	}
	a.mu.Lock()
	var gone []string
	for id := range a.registered {
		if !want[id] {
			gone = append(gone, id)
			delete(a.registered, id)
		}
	}
	a.mu.Unlock()
	sort.Strings(gone)
	for _, id := range gone {
		a.Catalog.Unregister(id)
	}
}

func (a *Actions) entry(m Manifest, act Action, id string) capability.Entry {
	p := perm.Control
	if act.Permission == "system" {
		p = perm.System
	}
	var hosts []string
	for _, s := range act.Steps {
		if s.HTTP != nil {
			if h := hostOf(s.HTTP.URL); h != "" {
				hosts = append(hosts, h)
			}
		}
	}
	desc := fmt.Sprintf("Prepares running the action %q of the declarative extension %q (%d step(s)) and returns a preview listing every request that would be sent. It sends nothing: a person has to review and apply the plan in DreamHub.", act.ID, m.ID, len(act.Steps))
	return capability.Entry{
		ID: id, Kind: capability.Plan, Hub: "extensions", Perm: p,
		Title:          fmt.Sprintf("Plan action %s of extension %s", act.ID, m.ID),
		Description:    desc,
		SafeToAutomate: act.SafeToAutomate,
		Fingerprint:    actionSig(m, act),
		Input:          actionInput(act),
		Plan: func(ctx context.Context, c capability.Caller, in map[string]any) (plan.Plan, error) {
			value, _ := in["value"].(string)
			return a.build(ctx, c, m.ID, act.ID, value)
		},
	}
}

// actionInput is the input schema of an action's plan: nothing, or the one
// value it takes (the text "on" or "off" for a switch).
func actionInput(act Action) *capability.Schema {
	if act.Value == nil {
		return nil
	}
	val := &capability.Schema{Type: capability.String, MaxLength: 40, Description: "the value to set"}
	if act.Value.Kind == ValueSwitch {
		val.Enum = []string{"on", "off"}
	}
	return &capability.Schema{Type: capability.Object, Properties: map[string]*capability.Schema{"value": val}, Required: []string{"value"}}
}

// Codes of a refused value.
const CodeValueUnsupported = "value_kind_unsupported"

// withValue returns the action with its parameters and the value put into the
// URL, headers, body and preview. Parameters and the value are limited to
// letters, digits and . _ : - (checked when the manifest is read and here for
// the value), so nothing put in can leave the URL's path or query.
func withValue(act Action, value string) Action {
	repl := func(t string) string {
		t = paramRe.ReplaceAllStringFunc(t, func(ref string) string { return act.Params[paramRe.FindStringSubmatch(ref)[1]] })
		return strings.ReplaceAll(t, "{value}", value)
	}
	out := act
	out.Preview = repl(act.Preview)
	out.Steps = make([]Step, len(act.Steps))
	for i, st := range act.Steps {
		out.Steps[i] = st
		if st.HTTP != nil {
			h := *st.HTTP
			h.URL, h.Body = repl(h.URL), repl(h.Body)
			if len(h.Headers) > 0 {
				h.Headers = map[string]string{}
				for k, v := range st.HTTP.Headers {
					h.Headers[k] = repl(v)
				}
			}
			out.Steps[i].HTTP = &h
		}
	}
	return out
}

// checkValue says whether value is one this action runs with. Only a switch
// is run; number and choice are valid manifests the backend does not run yet.
func checkValue(act Action, value string) error {
	switch {
	case act.Value == nil && value == "":
		return nil
	case act.Value == nil:
		return &capability.Error{Code: capability.CodeInvalid, Message: "this action takes no value"}
	case act.Value.Kind != ValueSwitch:
		return &capability.Error{Code: capability.CodeInvalid, Message: CodeValueUnsupported + ": only a switch can be run so far"}
	case value != "on" && value != "off":
		return &capability.Error{Code: capability.CodeInvalid, Message: "a switch takes \"on\" or \"off\""}
	}
	return nil
}

// actionSig identifies what a catalog entry was built from, so Sync only
// replaces an entry when its manifest part changed. The plan closure
// captures the action, so any change of it needs a new entry.
func actionSig(m Manifest, act Action) string {
	b, _ := json.Marshal([]any{m.Name, m.Hosts, m.Internet, m.AcceptSelfSigned, act})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// loaded reads the current manifest of an extension.
func (a *Actions) loaded(ctx context.Context, extID string) (Manifest, store.DeclExt, error) {
	row, err := a.Service.Store.DeclExt(ctx, extID)
	if err != nil {
		return Manifest{}, store.DeclExt{}, err
	}
	var m Manifest
	if err := json.Unmarshal([]byte(row.Body), &m); err != nil {
		return Manifest{}, row, err
	}
	return m, row, nil
}

func findAction(m Manifest, id string) (Action, bool) {
	for _, a := range m.Actions {
		if a.ID == id {
			return a, true
		}
	}
	return Action{}, false
}

func conflict(format string, args ...any) error {
	return &capability.Error{Code: capability.CodeConflict, Message: fmt.Sprintf(format, args...)}
}

// secretValues returns the values of the declared secrets that are set, for
// scrubbing. A read error leaves that one out.
func (a *Actions) secretValues(ctx context.Context, m Manifest) []string {
	var out []string
	for _, name := range m.Secrets {
		if v, err := a.Service.Secret(ctx, m.ID, name); err == nil && v != "" {
			out = append(out, v)
		}
	}
	return out
}

// scrubber returns a function that masks references and any literal secret
// value in a text. Preview, change log and errors all go through it.
func scrubber(values []string) func(string) string {
	return func(s string) string {
		s = secretRe.ReplaceAllStringFunc(s, func(ref string) string {
			return "•••(" + secretRe.FindStringSubmatch(ref)[1] + ")"
		})
		for _, v := range values {
			if len(v) >= 3 {
				s = strings.ReplaceAll(s, v, "•••")
			}
		}
		return s
	}
}

// build makes the plan for one action: the preview, and a draft whose
// Execute is the only place anything is sent.
func (a *Actions) build(ctx context.Context, c capability.Caller, extID, actID, value string) (plan.Plan, error) {
	if a.Plans == nil {
		return plan.Plan{}, &capability.Error{Code: capability.CodeUnavailable, Message: "plans are not available"}
	}
	m, row, err := a.loaded(ctx, extID)
	if err != nil {
		return plan.Plan{}, conflict("the extension no longer exists")
	}
	act, ok := findAction(m, actID)
	if !ok {
		return plan.Plan{}, conflict("the extension no longer has this action")
	}
	if !row.Enabled {
		return plan.Plan{}, conflict("the extension is paused")
	}
	if err := checkValue(act, value); err != nil {
		return plan.Plan{}, err
	}
	fpAct := act // the fingerprint is of the manifest's action, not of one value
	act = withValue(act, value)
	scrub := scrubber(a.secretValues(ctx, m))

	var changes []plan.Change
	var warnings []status.Problem
	missing := map[string]bool{}
	hostSet := map[string]bool{}
	for i, s := range act.Steps {
		ch, hs := a.previewStep(i+1, m, s, scrub)
		changes = append(changes, ch)
		for _, h := range hs {
			hostSet[h] = true
		}
		for _, name := range stepSecrets(s) {
			if v, err := a.Service.Secret(ctx, m.ID, name); err != nil || v == "" {
				missing[name] = true
			}
		}
	}
	for _, name := range sortedKeys(missing) {
		warnings = append(warnings, status.Problem{Code: "extension.secretMissing", Params: map[string]any{"extension": m.ID, "secret": name}})
	}
	hosts := sortedKeys(hostSet)

	rl := &runLog{Extension: m.ID, Action: act.ID, Hosts: hosts}
	fp := fingerprint(row, fpAct)
	userID := c.User.ID
	draft := plan.Draft{
		Action:      "extension.action.run",
		Changes:     changes,
		Warnings:    warnings,
		Summary:     scrub(summaryOf(act, m)),
		Detail:      rl,
		Fingerprint: fp,
		Current: func(ctx context.Context) (string, error) {
			_, r, err := a.loaded(ctx, extID)
			if err != nil {
				return "gone", nil
			}
			cur, ok := func() (Action, bool) {
				var mm Manifest
				if json.Unmarshal([]byte(r.Body), &mm) != nil {
					return Action{}, false
				}
				return findAction(mm, actID)
			}()
			if !ok {
				return "gone", nil
			}
			return fingerprint(r, cur), nil
		},
		Execute: func(ctx context.Context) error {
			err := a.execute(ctx, m, act, rl, scrub)
			if err != nil {
				a.logFailure(ctx, userID, rl, scrub)
			}
			return err
		},
	}
	return a.Plans.Create(ctx, c.User, draft), nil
}

func summaryOf(act Action, m Manifest) string {
	if act.Preview != "" {
		return act.Preview
	}
	return fmt.Sprintf("Ran action “%s” of the extension “%s”", act.Title, m.Name)
}

func fingerprint(row store.DeclExt, act Action) string {
	b, _ := json.Marshal(act)
	h := sha256.Sum256(append([]byte(fmt.Sprintf("%d:%v:", row.Revision, row.Enabled)), b...))
	return hex.EncodeToString(h[:])
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// stepSecrets lists the secret names a step references.
func stepSecrets(s Step) []string {
	if s.HTTP == nil {
		return nil
	}
	set := map[string]bool{}
	add := func(t string) {
		for _, m := range secretRe.FindAllStringSubmatch(t, -1) {
			set[m[1]] = true
		}
	}
	for _, v := range s.HTTP.Headers {
		add(v)
	}
	add(s.HTTP.Body)
	return sortedKeys(set)
}

// previewStep describes one step for the person: method, host, path, headers
// and body with secrets masked. It also returns the hosts the step contacts.
func (a *Actions) previewStep(n int, m Manifest, s Step, scrub func(string) string) (plan.Change, []string) {
	switch {
	case s.HTTP != nil:
		method := s.HTTP.Method
		if method == "" {
			method = "GET"
		}
		after := map[string]any{"extension": m.ID, "step": n, "method": method, "host": "", "path": ""}
		var hosts []string
		if u, err := url.Parse(s.HTTP.URL); err == nil {
			after["host"] = strings.ToLower(u.Host)
			p := u.EscapedPath()
			if u.RawQuery != "" {
				p += "?" + u.RawQuery
			}
			after["path"] = scrub(p)
			hosts = append(hosts, strings.ToLower(u.Host))
		}
		if len(s.HTTP.Headers) > 0 {
			hdr := map[string]string{}
			for k, v := range s.HTTP.Headers {
				hdr[k] = scrub(v)
			}
			after["headers"] = hdr
		}
		if s.HTTP.Body != "" {
			after["body"] = scrub(s.HTTP.Body)
		}
		return plan.Change{Type: "extension.http", After: after}, hosts
	case s.WOL != nil:
		after := map[string]any{"extension": m.ID, "step": n, "mac": s.WOL.MAC}
		if s.WOL.Broadcast != "" {
			after["broadcast"] = s.WOL.Broadcast
		}
		return plan.Change{Type: "extension.wol", After: after}, nil
	case s.Wait > 0:
		return plan.Change{Type: "extension.wait", After: map[string]any{"extension": m.ID, "step": n, "seconds": s.Wait}}, nil
	default:
		return plan.Change{Type: "extension.notify", After: map[string]any{"extension": m.ID, "step": n, "text": scrub(s.Notify)}}, nil
	}
}

// runLog is the change-log detail of a run: what was done, step by step. It
// is filled while the action executes; plan.Apply marshals it afterwards.
type runLog struct {
	Extension string    `json:"extension"`
	Action    string    `json:"action"`
	Hosts     []string  `json:"hosts"`
	Result    string    `json:"result"`
	Steps     []stepLog `json:"steps"`
}

type stepLog struct {
	Step   int    `json:"step"`
	Type   string `json:"type"`
	Host   string `json:"host,omitempty"`
	Status int    `json:"status,omitempty"`
	Result string `json:"result"`
}

// prepared is a step with its secrets filled in; it exists only inside
// execute and is never logged or returned.
type prepared struct {
	method string
	url    string
	header map[string]string
	body   []byte
}

func failure(status int, code, msg string, details any, err error) *plan.Failure {
	return &plan.Failure{Status: status, Code: code, Message: msg, Details: details, Err: err}
}

// execute runs the steps in order. All secrets are resolved first.
func (a *Actions) execute(ctx context.Context, m Manifest, act Action, rl *runLog, scrub func(string) string) error {
	if a.Guard == nil {
		rl.Result = "unavailable"
		return failure(http.StatusServiceUnavailable, CodeActionFailed, "the network layer is not available", nil, nil)
	}
	// 1. Fill every secret before anything is sent.
	secret := func(ctx context.Context, name string) (string, error) { return a.Service.Secret(ctx, m.ID, name) }
	preps := make([]*prepared, len(act.Steps))
	for i, s := range act.Steps {
		if s.HTTP == nil {
			continue
		}
		p := &prepared{method: s.HTTP.Method, url: s.HTTP.URL, header: map[string]string{}}
		if p.method == "" {
			p.method = "GET"
		}
		for k, v := range s.HTTP.Headers {
			fv, err := fill(ctx, v, secret)
			if err != nil {
				rl.Result = CodeSecretMissing
				return failure(http.StatusConflict, CodeActionSecret, scrub(err.Error()), map[string]any{"step": i + 1}, nil)
			}
			p.header[k] = fv
		}
		if s.HTTP.Body != "" {
			fv, err := fill(ctx, s.HTTP.Body, secret)
			if err != nil {
				rl.Result = CodeSecretMissing
				return failure(http.StatusConflict, CodeActionSecret, scrub(err.Error()), map[string]any{"step": i + 1}, nil)
			}
			p.body = []byte(fv)
		}
		preps[i] = p
	}
	hosts := make([]string, len(m.Hosts))
	for i, h := range m.Hosts {
		hosts[i] = strings.ToLower(h)
	}
	pol := extnet.Policy{Hosts: hosts, Internet: m.Internet, SelfSigned: m.AcceptSelfSigned}

	// 2. Run.
	for i, s := range act.Steps {
		n := i + 1
		fail := func(typ, host string, st int, code, msg string, err error) error {
			rl.Steps = append(rl.Steps, stepLog{Step: n, Type: typ, Host: host, Status: st, Result: code})
			rl.Result = code
			return failure(http.StatusBadGateway, CodeActionFailed, scrub(fmt.Sprintf("step %d failed: %s", n, msg)),
				map[string]any{"step": n, "code": code}, err)
		}
		switch {
		case s.HTTP != nil:
			p := preps[i]
			host := hostOf(p.url)
			resp, err := a.Guard.Do(ctx, m.ID, pol, extnet.Request{Method: p.method, URL: p.url, Header: p.header, Body: p.body})
			if err != nil {
				code := "unreachable"
				var ee *extnet.Error
				if errors.As(err, &ee) {
					code = ee.Code
				}
				// extnet errors are safe by construction; scrub anyway.
				return fail("http", host, 0, code, code, errors.New(scrub(err.Error())))
			}
			if resp.Status < 200 || resp.Status > 299 {
				return fail("http", host, resp.Status, CodeHTTPStatus, fmt.Sprintf("the device answered %d", resp.Status), nil)
			}
			rl.Steps = append(rl.Steps, stepLog{Step: n, Type: "http", Host: host, Status: resp.Status, Result: "ok"})
		case s.WOL != nil:
			if err := a.sendWOL(ctx, s.WOL); err != nil {
				code := "wol_failed"
				if errors.Is(err, errNoWOL) {
					code = CodeWOLUnavailable
				}
				return fail("wol", s.WOL.Broadcast, 0, code, code, nil)
			}
			rl.Steps = append(rl.Steps, stepLog{Step: n, Type: "wol", Host: s.WOL.Broadcast, Result: "ok"})
		case s.Wait > 0:
			if err := a.sleep(ctx, time.Duration(s.Wait)*time.Second); err != nil {
				return fail("wait", "", 0, "interrupted", "interrupted", nil)
			}
			rl.Steps = append(rl.Steps, stepLog{Step: n, Type: "wait", Result: "ok"})
		default:
			if a.Publish != nil {
				a.Publish(ctx, NoticeAction, map[string]any{"extension": m.ID, "name": m.Name, "text": s.Notify})
			}
			rl.Steps = append(rl.Steps, stepLog{Step: n, Type: "notify", Result: "ok"})
		}
	}
	rl.Result = "ok"
	return nil
}

var errNoWOL = errors.New("extdecl: no wake-on-lan sender")

func (a *Actions) sendWOL(ctx context.Context, w *WOL) error {
	if a.WOL == nil {
		return errNoWOL
	}
	mac, err := net.ParseMAC(w.MAC)
	if err != nil {
		return err
	}
	var bc netip.Addr
	if w.Broadcast != "" {
		bc, err = netip.ParseAddr(w.Broadcast)
		if err != nil {
			return fmt.Errorf("the broadcast address of a wake-on-lan step must be an IP address")
		}
		if r := extnet.Classify(bc, nil, false); r != extnet.ReasonOK {
			return fmt.Errorf("wake-on-lan broadcast address refused")
		}
	}
	return a.WOL(ctx, mac, bc)
}

func (a *Actions) sleep(ctx context.Context, d time.Duration) error {
	if a.Sleep != nil {
		return a.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// logFailure writes the change-log entry of a run that did not complete
// (plan.Apply writes the one for a run that did).
func (a *Actions) logFailure(ctx context.Context, userID int64, rl *runLog, scrub func(string) string) {
	detail, _ := json.Marshal(rl)
	e := store.ChangeEntry{
		UserID: userID, Action: "extension.action.failed",
		Summary: scrub(fmt.Sprintf("Action “%s” of the extension “%s” failed: %s", rl.Action, rl.Extension, rl.Result)),
		Detail:  detail,
	}
	if err := a.Service.Store.AppendChange(context.WithoutCancel(ctx), e); err != nil {
		a.log().Error("writing the change log failed", "extension", rl.Extension, "err", err)
	}
}
