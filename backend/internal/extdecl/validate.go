package extdecl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/capability"
)

// Catalog is what validation needs from the capability registry (optional:
// with nil, capability sources are accepted by shape only).
type Catalog interface {
	Get(id string) (capability.Entry, bool)
}

// Issue is one problem with the exact path in the manifest ("$" is the root).
type Issue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError lists every problem found, in document order (at most
// MaxIssues).
type ValidationError struct{ Issues []Issue }

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		parts[i] = is.Path + ": " + is.Message
	}
	return "invalid extension manifest: " + strings.Join(parts, "; ")
}

var (
	idRe      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`) // secrets, pick fields, event ids, actions, sources
	secretRe  = regexp.MustCompile(`\{secret:([^}]*)\}`)
	macRe     = regexp.MustCompile(`^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$`)
	hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// looksNumeric catches IPv4 spellings that are not dotted decimal:
	// 2130706433, 0x7f.1, 017700000001. Every label is digits/hex.
	looksNumeric = regexp.MustCompile(`^(0x[0-9a-f]*|[0-9]+)(\.(0x[0-9a-f]*|[0-9]+))*$`)
	sensitiveHdr = regexp.MustCompile(`(?i)key|token|secret|auth|password|passwd|cookie`)
	pathSeg      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

var allowedHeaders = map[string]bool{"Accept": true, "Content-Type": true, "User-Agent": true, "Authorization": true}

var widgetTypes = map[string]bool{
	"status": true, "meter": true, "list": true, "action": true, // existing contract
	"value": true, "toggle": true, "buttons": true, "table": true, "chips": true, "text": true, "qr": true, "timeline": true,
}

var tileTypes = map[string]bool{"value": true, "toggle": true, "status": true, "meter": true, "list": true}

type validator struct {
	cat    Catalog
	issues []Issue
	m      Manifest
	hosts  map[string]bool
	secs   map[string]bool
	// fields[source] = picked field names
	fields  map[string]map[string]bool
	sources map[string]bool
	actions map[string]bool
	events  map[string]bool
	// icsSources are the sources with format ics (they have the one field "events").
	icsSources map[string]bool
	// rowSources are the sources with a `rows` spec (the field "rows").
	rowSources map[string]bool
	// switchActions are the actions with value kind "switch".
	switchActions map[string]bool
}

func (v *validator) add(path, format string, a ...any) {
	if len(v.issues) < MaxIssues {
		v.issues = append(v.issues, Issue{path, fmt.Sprintf(format, a...)})
	}
}

// Parse validates raw and returns the manifest in canonical form. Every
// problem is reported with its path; unknown fields are refused. It does not
// touch the network.
func Parse(raw []byte, cat Catalog) (Manifest, error) {
	if len(raw) > MaxManifestBytes {
		return Manifest{}, &ValidationError{[]Issue{{"$", fmt.Sprintf("manifest is larger than %d bytes", MaxManifestBytes)}}}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return Manifest{}, &ValidationError{[]Issue{{"$", "not valid JSON: " + err.Error()}}}
	}
	if dec.More() {
		return Manifest{}, &ValidationError{[]Issue{{"$", "trailing data after the manifest"}}}
	}
	v := &validator{cat: cat, hosts: map[string]bool{}, secs: map[string]bool{},
		fields: map[string]map[string]bool{}, sources: map[string]bool{}, actions: map[string]bool{}, events: map[string]bool{}, icsSources: map[string]bool{}, rowSources: map[string]bool{}, switchActions: map[string]bool{}}
	v.manifest(doc)
	if len(v.issues) > 0 {
		return Manifest{}, &ValidationError{v.issues}
	}
	return v.m, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (v *validator) object(path string, x any, allowed ...string) (map[string]any, bool) {
	m, ok := x.(map[string]any)
	if !ok {
		v.add(path, "expected an object")
		return nil, false
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(allowed, k) {
			v.add(path+"."+k, "unknown field")
		}
	}
	return m, true
}

// text reads an optional/required string: no control characters, at most
// max runes.
func (v *validator) text(path string, m map[string]any, key string, max int, required bool) string {
	x, present := m[key]
	if !present {
		if required {
			v.add(path+"."+key, "required")
		}
		return ""
	}
	s, ok := x.(string)
	if !ok {
		v.add(path+"."+key, "expected text")
		return ""
	}
	if strings.TrimSpace(s) == "" && required {
		v.add(path+"."+key, "must not be empty")
	}
	if utf8.RuneCountInString(s) > max {
		v.add(path+"."+key, "at most %d characters", max)
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		v.add(path+"."+key, "must not contain control characters")
	}
	return s
}

func (v *validator) boolean(path string, m map[string]any, key string) bool {
	x, present := m[key]
	if !present {
		return false
	}
	b, ok := x.(bool)
	if !ok {
		v.add(path+"."+key, "expected true or false")
	}
	return b
}

func (v *validator) integer(path string, m map[string]any, key string, min, max int, required bool) int {
	x, present := m[key]
	if !present {
		if required {
			v.add(path+"."+key, "required")
		}
		return 0
	}
	n, ok := x.(json.Number)
	if !ok {
		v.add(path+"."+key, "expected a whole number")
		return 0
	}
	i, err := strconv.Atoi(n.String())
	if err != nil || i < min || i > max {
		v.add(path+"."+key, "must be a whole number from %d to %d", min, max)
		return 0
	}
	return i
}

func (v *validator) number(path string, m map[string]any, key string) *float64 {
	x, present := m[key]
	if !present {
		return nil
	}
	n, ok := x.(json.Number)
	if !ok {
		v.add(path+"."+key, "expected a number")
		return nil
	}
	f, err := n.Float64()
	if err != nil {
		v.add(path+"."+key, "expected a number")
		return nil
	}
	return &f
}

func (v *validator) list(path string, m map[string]any, key string, max int) []any {
	x, present := m[key]
	if !present {
		return nil
	}
	l, ok := x.([]any)
	if !ok {
		v.add(path+"."+key, "expected a list")
		return nil
	}
	if len(l) > max {
		v.add(path+"."+key, "at most %d entries", max)
		return l[:max]
	}
	return l
}

// scalar accepts a string, bool or number constant.
func (v *validator) scalar(path string, x any) (any, bool) {
	switch t := x.(type) {
	case string:
		if utf8.RuneCountInString(t) > 100 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			v.add(path, "text up to 100 characters without control characters")
			return nil, false
		}
		return t, true
	case bool, json.Number:
		return t, true
	}
	v.add(path, "expected text, true/false or a number")
	return nil, false
}

func (v *validator) manifest(doc any) {
	m, ok := v.object("$", doc, "manifest", "id", "name", "description", "hosts", "internet", "acceptSelfSigned",
		"secrets", "sources", "events", "actions", "webhook", "widgets", "layout", "tv")
	if !ok {
		return
	}
	if n, ok := m["manifest"].(json.Number); !ok || n.String() != strconv.Itoa(SchemaVersion) {
		v.add("$.manifest", "required: %d (the only format this version knows)", SchemaVersion)
	}
	v.m.Manifest = SchemaVersion
	if id := v.text("$", m, "id", 40, true); id != "" {
		if !idRe.MatchString(id) {
			v.add("$.id", "2-40 characters: lowercase letters, digits and '-', starting with a letter")
		}
		v.m.ID = id
	}
	if s := v.text("$", m, "name", MaxNameRunes, true); s != "" {
		v.m.Name = s
	}
	v.m.Description = v.text("$", m, "description", MaxTextRunes, false)
	v.m.Internet = v.boolean("$", m, "internet")
	v.m.AcceptSelfSigned = v.boolean("$", m, "acceptSelfSigned")
	v.hostList(m)
	v.secretList(m)
	v.sourceList(m)
	v.webhook(m)
	v.eventList(m)
	v.actionList(m)
	v.widgetList(m)
	v.tvPage(m)
	if x, ok := m["layout"]; ok {
		if lm, ok := v.object("$.layout", x, "columns"); ok {
			v.m.Layout = &Layout{Columns: v.integer("$.layout", lm, "columns", 1, 3, true)}
		}
	}
}

// ---- hosts ----

func (v *validator) hostList(m map[string]any) {
	l := v.list("$", m, "hosts", MaxHosts)
	if _, present := m["hosts"]; !present {
		v.add("$.hosts", "required: every host the extension may contact (an empty list is allowed)")
	}
	v.m.Hosts = []string{}
	for i, x := range l {
		path := fmt.Sprintf("$.hosts[%d]", i)
		s, ok := x.(string)
		if !ok {
			v.add(path, "expected text")
			continue
		}
		h := strings.ToLower(s)
		if msg := checkHost(h, v.m.Internet); msg != "" {
			v.add(path, "%s", msg)
			continue
		}
		if v.hosts[h] {
			v.add(path, "listed twice")
			continue
		}
		v.hosts[h] = true
		v.m.Hosts = append(v.m.Hosts, h)
	}
}

// checkHost refuses a host that is wrong on its face. It does not resolve
// names: that is the network layer's job, at connect time (X2). Private
// addresses are fine; loopback, link-local, unspecified and multicast are
// never; a public address needs the internet flag; ambiguous IPv4 spellings
// (decimal, hex, octal) are refused so nothing depends on how a library
// reads them.
func checkHost(h string, internet bool) string {
	if h == "" || len(h) > 253 {
		return "not a host name or address"
	}
	if a, err := netip.ParseAddr(h); err == nil {
		a = a.Unmap()
		switch {
		case a.Zone() != "":
			return "an address with a zone is not allowed"
		case a.IsLoopback(), a.IsUnspecified(), a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(), a.IsMulticast(), a.IsInterfaceLocalMulticast():
			return "loopback, link-local, unspecified and multicast addresses are never allowed"
		case !a.IsPrivate() && !internet:
			return "a public address needs \"internet\": true"
		}
		return ""
	}
	if net.ParseIP(h) != nil {
		return "not a plain address"
	}
	if looksNumeric.MatchString(h) {
		return "write an IPv4 address as four decimal numbers (a.b.c.d)"
	}
	if strings.ContainsAny(h, "/@?#:[] \t\\") {
		return "give only a host name or address: no scheme, port, path or credentials"
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return "localhost is never allowed"
	}
	for _, l := range strings.Split(h, ".") {
		if !hostLabel.MatchString(l) {
			return "not a valid host name"
		}
	}
	return ""
}

// ---- secrets ----

func (v *validator) secretList(m map[string]any) {
	if x, present := m["secrets"]; present {
		if _, isObj := x.(map[string]any); isObj {
			v.add("$.secrets", "list the secret names only; values are entered later in the extension's settings, never in the manifest")
			return
		}
	}
	l := v.list("$", m, "secrets", MaxSecrets)
	for i, x := range l {
		path := fmt.Sprintf("$.secrets[%d]", i)
		s, ok := x.(string)
		if !ok || !nameRe.MatchString(s) {
			v.add(path, "a name: lowercase letters, digits and '_', starting with a letter (up to 32)")
			continue
		}
		if v.secs[s] {
			v.add(path, "listed twice")
			continue
		}
		v.secs[s] = true
		v.m.Secrets = append(v.m.Secrets, s)
	}
}

// noSecretRef refuses "{secret:" in a value that may not carry one.
func (v *validator) noSecretRef(path, s string) {
	if strings.Contains(s, "{secret:") {
		v.add(path, "secret references are only allowed in header values and the request body")
	}
}

// secretRefs checks every {secret:name} in s names a declared secret.
func (v *validator) secretRefs(path, s string) int {
	n := 0
	rest := s
	for {
		i := strings.Index(rest, "{secret:")
		if i < 0 {
			return n
		}
		loc := secretRe.FindStringSubmatchIndex(rest[i:])
		if loc == nil {
			v.add(path, "unterminated secret reference")
			return n
		}
		name := rest[i+loc[2] : i+loc[3]]
		if !v.secs[name] {
			v.add(path, "secret %q is not declared in \"secrets\"", name)
		}
		n++
		rest = rest[i+loc[1]:]
	}
}

// ---- requests ----

func (v *validator) request(path string, x any, allowBody bool, sourceReq bool) *HTTPRequest {
	m, ok := v.object(path, x, "method", "url", "headers", "body")
	if !ok {
		return nil
	}
	r := &HTTPRequest{}
	r.Method = strings.ToUpper(v.text(path, m, "method", 8, false))
	if r.Method == "" {
		r.Method = "GET"
	}
	if sourceReq {
		if r.Method != "GET" {
			v.add(path+".method", "a source only reads: GET")
		}
	} else if r.Method != "GET" && r.Method != "POST" && r.Method != "PUT" {
		v.add(path+".method", "GET, POST or PUT")
	}
	r.URL = v.text(path, m, "url", MaxURLBytes, true)
	if r.URL != "" {
		v.checkURL(path+".url", r.URL)
	}
	if h, ok := m["headers"]; ok {
		hm, ok := h.(map[string]any)
		if !ok {
			v.add(path+".headers", "expected an object")
		} else {
			if len(hm) > MaxHeaders {
				v.add(path+".headers", "at most %d headers", MaxHeaders)
			}
			names := make([]string, 0, len(hm))
			for k := range hm {
				names = append(names, k)
			}
			sort.Strings(names)
			r.Headers = map[string]string{}
			for _, k := range names {
				hp := path + ".headers." + k
				canon := canonicalHeader(k)
				if !allowedHeaders[canon] && !strings.HasPrefix(canon, "X-") {
					v.add(hp, "header not allowed (Accept, Content-Type, User-Agent, Authorization and X-… only; never Host)")
					continue
				}
				val, ok := hm[k].(string)
				if !ok || len(val) > 300 || strings.ContainsAny(val, "\r\n\x00") {
					v.add(hp, "text up to 300 characters on one line")
					continue
				}
				refs := v.secretRefs(hp, val)
				if (canon == "Authorization" || sensitiveHdr.MatchString(canon)) && refs == 0 {
					v.add(hp, "a credential must be a secret reference such as {secret:token}, never written into the manifest")
				}
				r.Headers[canon] = val
			}
		}
	}
	if b, ok := m["body"]; ok {
		s, isStr := b.(string)
		switch {
		case !isStr:
			v.add(path+".body", "expected text")
		case !allowBody || r.Method == "GET":
			v.add(path+".body", "only POST and PUT carry a body")
		case len(s) > MaxBodyBytes:
			v.add(path+".body", "at most %d bytes", MaxBodyBytes)
		default:
			v.secretRefs(path+".body", s)
			r.Body = s
		}
	}
	return r
}

func canonicalHeader(k string) string {
	parts := strings.Split(strings.ToLower(k), "-")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}

func (v *validator) checkURL(path, raw string) {
	v.noSecretRef(path, raw)
	if strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		v.add(path, "no spaces or control characters (encode them)")
		return
	}
	u, err := url.Parse(raw)
	if err != nil {
		v.add(path, "not a valid URL")
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		v.add(path, "must start with http:// or https://")
		return
	}
	if u.User != nil {
		v.add(path, "no credentials in the URL; use a header with a secret reference")
		return
	}
	if u.Fragment != "" || u.Opaque != "" {
		v.add(path, "no fragment")
		return
	}
	h := strings.ToLower(u.Hostname())
	if h == "" {
		v.add(path, "no host")
		return
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			v.add(path, "invalid port")
			return
		}
	}
	if !v.hosts[h] {
		v.add(path, "host %q is not in \"hosts\"; list every host the extension may contact", h)
	}
}

// ---- sources ----

func (v *validator) sourceList(m map[string]any) {
	l := v.list("$", m, "sources", MaxSources)
	for i, x := range l {
		path := fmt.Sprintf("$.sources[%d]", i)
		sm, ok := v.object(path, x, "id", "http", "capability", "format", "every", "pick", "rows")
		if !ok {
			continue
		}
		var s Source
		s.ID = v.text(path, sm, "id", 32, true)
		if s.ID != "" && !nameRe.MatchString(s.ID) {
			v.add(path+".id", "lowercase letters, digits and '_', starting with a letter")
		}
		if v.sources[s.ID] {
			v.add(path+".id", "used twice")
		}
		v.sources[s.ID] = true
		_, hasHTTP := sm["http"]
		_, hasCap := sm["capability"]
		if hasHTTP == hasCap {
			v.add(path, "exactly one of \"http\" or \"capability\"")
		}
		s.Every = v.integer(path, sm, "every", MinEvery, MaxEvery, true)
		s.Format = v.text(path, sm, "format", 8, false)
		textSrc, icsSrc := false, false
		if hasHTTP {
			s.HTTP = v.request(path+".http", sm["http"], false, true)
			switch s.Format {
			case "", "json":
			case "text":
				textSrc = true
			case "ics":
				icsSrc = true
			default:
				v.add(path+".format", "json, text or ics")
			}
		} else if s.Format != "" {
			v.add(path+".format", "only for http sources")
		}
		if hasCap {
			s.Capability = v.capability(path+".capability", sm["capability"])
		}
		rowsX, hasRows := sm["rows"]
		if hasRows {
			if textSrc || icsSrc {
				v.add(path+".rows", "only for json and capability sources")
			} else if s.Rows = v.rowsSpec(path+".rows", rowsX); s.Rows != nil {
				v.rowSources[s.ID] = true
			}
		}
		_, hasPick := sm["pick"]
		if icsSrc { // a calendar feed: the events are the one field, nothing is picked
			if _, has := sm["pick"]; has {
				v.add(path+".pick", "an ics source takes no pick: its events are the field \"events\"")
			}
			v.icsSources[s.ID] = true
		} else if hasRows && !hasPick { // a list source needs no picked value
			s.Pick = nil
		} else {
			s.Pick = v.pick(path+".pick", sm["pick"], textSrc)
		}
		fields := map[string]bool{}
		for k := range s.Pick {
			fields[k] = true
		}
		v.fields[s.ID] = fields
		v.m.Sources = append(v.m.Sources, s)
	}
}

func (v *validator) capability(path string, x any) *CapabilityRead {
	cm, ok := v.object(path, x, "id", "input")
	if !ok {
		return nil
	}
	c := &CapabilityRead{ID: v.text(path, cm, "id", 64, true)}
	if in, ok := cm["input"]; ok {
		if _, isObj := in.(map[string]any); !isObj {
			v.add(path+".input", "expected an object")
		} else if b, err := json.Marshal(in); err == nil && len(b) <= 1024 {
			c.Input = b
		} else {
			v.add(path+".input", "at most 1024 bytes")
		}
	}
	if c.ID != "" && v.cat != nil {
		e, found := v.cat.Get(c.ID)
		switch {
		case !found:
			v.add(path+".id", "no such capability")
		case e.Kind != capability.Read:
			v.add(path+".id", "only read capabilities can be a source")
		case e.Sensitive:
			v.add(path+".id", "a sensitive capability cannot be a source")
		}
	}
	return c
}

func (v *validator) pick(path string, x any, text bool) map[string]string {
	pm, ok := x.(map[string]any)
	if !ok {
		v.add(path, "required: the fields to take, as {\"name\": \"$.path\"}")
		return nil
	}
	if len(pm) == 0 || len(pm) > MaxPick {
		v.add(path, "between 1 and %d fields", MaxPick)
	}
	keys := make([]string, 0, len(pm))
	for k := range pm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]string{}
	for _, k := range keys {
		fp := path + "." + k
		if !nameRe.MatchString(k) {
			v.add(fp, "field names use lowercase letters, digits and '_'")
			continue
		}
		s, ok := pm[k].(string)
		if !ok {
			v.add(fp, "expected text")
			continue
		}
		if text {
			if len(s) > MaxRegexBytes {
				v.add(fp, "regex up to %d bytes", MaxRegexBytes)
				continue
			}
			re, err := regexp.Compile(s)
			if err != nil {
				v.add(fp, "not a valid regular expression")
				continue
			}
			if re.NumSubexp() != 1 {
				v.add(fp, "the regex needs exactly one capture group")
				continue
			}
		} else if _, err := ParsePath(s); err != nil {
			v.add(fp, "%s", err.Error())
			continue
		}
		out[k] = s
	}
	return out
}

// fieldRef checks "source.field" names a picked field.
func (v *validator) fieldRef(path, ref string) bool {
	i := strings.IndexByte(ref, '.')
	if i < 0 || !v.sources[ref[:i]] {
		v.add(path, "must be \"source.field\" naming one of this extension's sources")
		return false
	}
	if !v.fields[ref[:i]][ref[i+1:]] {
		v.add(path, "source %q does not pick a field %q", ref[:i], ref[i+1:])
		return false
	}
	return true
}

// ---- webhook, events ----

func (v *validator) webhook(m map[string]any) {
	x, ok := m["webhook"]
	if !ok {
		return
	}
	wm, ok := v.object("$.webhook", x, "event", "params")
	if !ok {
		return
	}
	w := &Webhook{Event: v.text("$.webhook", wm, "event", 32, true)}
	if w.Event != "" && !nameRe.MatchString(w.Event) {
		v.add("$.webhook.event", "lowercase letters, digits and '_', starting with a letter")
	}
	for i, p := range v.list("$.webhook", wm, "params", 6) {
		s, ok := p.(string)
		if !ok || !nameRe.MatchString(s) {
			v.add(fmt.Sprintf("$.webhook.params[%d]", i), "a parameter name: lowercase letters, digits and '_'")
			continue
		}
		w.Params = append(w.Params, s)
	}
	v.events[w.Event] = true
	v.m.Webhook = w
}

func (v *validator) eventList(m map[string]any) {
	for i, x := range v.list("$", m, "events", MaxEvents) {
		path := fmt.Sprintf("$.events[%d]", i)
		em, ok := v.object(path, x, "id", "when", "debounce")
		if !ok {
			continue
		}
		e := Event{ID: v.text(path, em, "id", 32, true)}
		if e.ID != "" && !nameRe.MatchString(e.ID) {
			v.add(path+".id", "lowercase letters, digits and '_', starting with a letter")
		}
		if v.events[e.ID] {
			v.add(path+".id", "used twice (the webhook's event counts too)")
		}
		v.events[e.ID] = true
		e.Debounce = v.integer(path, em, "debounce", 0, MaxDebounce, false)
		wx, present := em["when"]
		if !present {
			v.add(path+".when", "required")
			continue
		}
		wp := path + ".when"
		wm, ok := v.object(wp, wx, "source", "field", "becomes", "above", "below")
		if !ok {
			continue
		}
		e.When.Source = v.text(wp, wm, "source", 32, true)
		e.When.Field = v.text(wp, wm, "field", 32, true)
		if e.When.Source != "" && e.When.Field != "" {
			v.fieldRef(wp, e.When.Source+"."+e.When.Field)
		}
		n := 0
		if b, ok := wm["becomes"]; ok {
			n++
			if c, ok := v.scalar(wp+".becomes", b); ok {
				e.When.Becomes = c
			}
		}
		if e.When.Above = v.number(wp, wm, "above"); e.When.Above != nil {
			n++
		}
		if e.When.Below = v.number(wp, wm, "below"); e.When.Below != nil {
			n++
		}
		if n != 1 {
			v.add(wp, "exactly one of \"becomes\", \"above\", \"below\"")
		}
		v.m.Events = append(v.m.Events, e)
	}
}

// ---- actions ----

func (v *validator) actionList(m map[string]any) {
	for i, x := range v.list("$", m, "actions", MaxActions) {
		path := fmt.Sprintf("$.actions[%d]", i)
		am, ok := v.object(path, x, "id", "title", "steps", "permission", "safeToAutomate", "preview", "params", "value")
		if !ok {
			continue
		}
		a := Action{ID: v.text(path, am, "id", 32, true), Title: v.text(path, am, "title", MaxLabelRunes, true)}
		if a.ID != "" && !nameRe.MatchString(a.ID) {
			v.add(path+".id", "lowercase letters, digits and '_', starting with a letter")
		}
		if v.actions[a.ID] {
			v.add(path+".id", "used twice")
		}
		if v.events[a.ID] {
			v.add(path+".id", "an event has this id (actions and events share one catalog namespace)")
		}
		v.actions[a.ID] = true
		a.Permission = v.text(path, am, "permission", 16, false)
		if a.Permission != "" && a.Permission != "control" && a.Permission != "system" {
			v.add(path+".permission", "control (default) or system")
		}
		a.SafeToAutomate = v.boolean(path, am, "safeToAutomate")
		a.Preview = v.text(path, am, "preview", MaxTextRunes, false)
		v.noSecretRef(path+".preview", a.Preview)
		a.Params = v.actionParams(path, am)
		a.Value = v.actionValue(path, am)
		if a.Value != nil && a.Value.Kind == ValueSwitch {
			v.switchActions[a.ID] = true
		}
		steps := v.list(path, am, "steps", MaxSteps)
		if _, present := am["steps"]; !present || len(steps) == 0 {
			v.add(path+".steps", "1 to %d steps", MaxSteps)
		}
		wait := 0
		for j, sx := range steps {
			sp := fmt.Sprintf("%s.steps[%d]", path, j)
			sm, ok := v.object(sp, sx, "http", "wol", "wait", "notify")
			if !ok {
				continue
			}
			if len(sm) != 1 {
				v.add(sp, "exactly one of http, wol, wait, notify")
				continue
			}
			var st Step
			switch {
			case sm["http"] != nil:
				st.HTTP = v.request(sp+".http", sm["http"], true, false)
			case sm["wol"] != nil:
				st.WOL = v.wol(sp+".wol", sm["wol"])
			case sm["wait"] != nil:
				st.Wait = v.integer(sp, sm, "wait", 1, MaxWait, true)
				wait += st.Wait
			case sm["notify"] != nil:
				st.Notify = v.text(sp, sm, "notify", 200, true)
				v.noSecretRef(sp+".notify", st.Notify)
			default:
				v.add(sp, "exactly one of http, wol, wait, notify")
			}
			a.Steps = append(a.Steps, st)
		}
		if wait > MaxTotalWait {
			v.add(path+".steps", "waits add up to at most %d seconds", MaxTotalWait)
		}
		v.templateRefs(path, a)
		v.m.Actions = append(v.m.Actions, a)
	}
}

func (v *validator) wol(path string, x any) *WOL {
	wm, ok := v.object(path, x, "mac", "broadcast")
	if !ok {
		return nil
	}
	w := &WOL{MAC: strings.ToLower(v.text(path, wm, "mac", 17, true))}
	if w.MAC != "" && !macRe.MatchString(w.MAC) {
		v.add(path+".mac", "a MAC address such as aa:bb:cc:dd:ee:ff")
	}
	w.MAC = strings.ReplaceAll(w.MAC, "-", ":")
	if b := strings.ToLower(v.text(path, wm, "broadcast", 64, false)); b != "" {
		if !v.hosts[b] {
			v.add(path+".broadcast", "must be one of \"hosts\"")
		}
		w.Broadcast = b
	}
	return w
}

// ---- widgets ----

func (v *validator) widgetList(m map[string]any) {
	for i, x := range v.list("$", m, "widgets", MaxWidgets) {
		path := fmt.Sprintf("$.widgets[%d]", i)
		wm, ok := v.object(path, x, "type", "label", "source", "unit", "on", "off", "actions", "items",
			"text", "min", "max", "events", "tile", "section", "showIf")
		if !ok {
			continue
		}
		w := Widget{Type: v.text(path, wm, "type", 16, true)}
		if w.Type != "" && !widgetTypes[w.Type] {
			v.add(path+".type", "unknown widget type")
			continue
		}
		w.Label = v.text(path, wm, "label", MaxLabelRunes, false)
		w.Unit = v.text(path, wm, "unit", 8, false)
		w.Section = v.text(path, wm, "section", 40, false)
		w.Tile = v.boolean(path, wm, "tile")
		if w.Tile && !tileTypes[w.Type] {
			v.add(path+".tile", "a %s widget cannot be a start-page tile", w.Type)
		}
		w.Source = v.text(path, wm, "source", 65, false)
		w.Text = v.text(path, wm, "text", MaxTextRunes, false)
		v.noSecretRef(path+".text", w.Text)
		w.On = v.text(path, wm, "on", 32, false)
		w.Off = v.text(path, wm, "off", 32, false)
		w.Min, w.Max = v.number(path, wm, "min"), v.number(path, wm, "max")
		w.Actions = v.nameList(path, wm, "actions", 4)
		w.Events = v.nameList(path, wm, "events", MaxEvents+1)
		w.Items = v.items(path, wm)

		allow := map[string][]string{
			"status": {"source"}, "meter": {"source", "unit", "min", "max"}, "list": {"source"},
			"action": {"actions"}, "value": {"source", "unit"}, "toggle": {"source", "on", "off"},
			"buttons": {"actions"}, "table": {"items"}, "chips": {"items"}, "text": {"text", "source"},
			"qr": {"text", "source"}, "timeline": {"events"},
		}
		v.onlyFields(path, wm, w.Type, allow[w.Type])
		switch w.Type {
		case "status", "meter", "list", "value", "toggle":
			if w.Source == "" {
				v.add(path+".source", "required")
			}
		case "action", "buttons":
			if len(w.Actions) == 0 || (w.Type == "action" && len(w.Actions) != 1) {
				v.add(path+".actions", "action ids (exactly one for an action widget)")
			}
		case "table", "chips":
			if len(w.Items) == 0 {
				v.add(path+".items", "at least one {label, source}")
			}
		case "text", "qr":
			if (w.Text == "") == (w.Source == "") {
				v.add(path, "exactly one of \"text\" or \"source\"")
			}
			if w.Type == "qr" && utf8.RuneCountInString(w.Text) > 200 {
				v.add(path+".text", "at most 200 characters")
			}
		}
		if w.Type == "meter" && (w.Min == nil || w.Max == nil || *w.Min >= *w.Max) {
			v.add(path, "a meter needs \"min\" below \"max\"")
		}
		if w.Source != "" {
			v.fieldRef(path+".source", w.Source)
		}
		if w.On != "" {
			v.actionRef(path+".on", w.On)
		}
		if w.Off != "" {
			v.actionRef(path+".off", w.Off)
		}
		if w.Type == "toggle" && w.On == "" {
			v.add(path+".on", "required: the action that switches it")
		}
		for j, a := range w.Actions {
			v.actionRef(fmt.Sprintf("%s.actions[%d]", path, j), a)
		}
		for j, e := range w.Events {
			if !v.events[e] {
				v.add(fmt.Sprintf("%s.events[%d]", path, j), "no such event")
			}
		}
		for j, it := range w.Items {
			v.fieldRef(fmt.Sprintf("%s.items[%d].source", path, j), it.Source)
		}
		if sx, ok := wm["showIf"]; ok {
			w.ShowIf = v.showIf(path+".showIf", sx)
		}
		v.m.Widgets = append(v.m.Widgets, w)
	}
}

func (v *validator) onlyFields(path string, m map[string]any, typ string, allowed []string) {
	common := []string{"type", "label", "tile", "section", "showIf"}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(common, k) && !contains(allowed, k) {
			v.add(path+"."+k, "not used by a %s widget", typ)
		}
	}
}

func (v *validator) actionRef(path, id string) {
	if !v.actions[id] {
		v.add(path, "no such action")
	}
}

func (v *validator) nameList(path string, m map[string]any, key string, max int) []string {
	var out []string
	for i, x := range v.list(path, m, key, max) {
		s, ok := x.(string)
		if !ok {
			v.add(fmt.Sprintf("%s.%s[%d]", path, key, i), "expected text")
			continue
		}
		out = append(out, s)
	}
	return out
}

func (v *validator) items(path string, m map[string]any) []Item {
	var out []Item
	for i, x := range v.list(path, m, "items", 8) {
		ip := fmt.Sprintf("%s.items[%d]", path, i)
		im, ok := v.object(ip, x, "label", "source")
		if !ok {
			continue
		}
		out = append(out, Item{Label: v.text(ip, im, "label", MaxLabelRunes, true), Source: v.text(ip, im, "source", 65, true)})
	}
	return out
}

func (v *validator) showIf(path string, x any) *ShowIf {
	sm, ok := v.object(path, x, "source", "op", "value")
	if !ok {
		return nil
	}
	s := &ShowIf{Source: v.text(path, sm, "source", 65, true), Op: v.text(path, sm, "op", 2, true)}
	if s.Op != "eq" && s.Op != "ne" && s.Op != "gt" && s.Op != "lt" {
		v.add(path+".op", "eq, ne, gt or lt")
	}
	if s.Source != "" {
		v.fieldRef(path+".source", s.Source)
	}
	val, present := sm["value"]
	if !present {
		v.add(path+".value", "required")
	} else if c, ok := v.scalar(path+".value", val); ok {
		s.Value = c
		if _, isNum := c.(json.Number); !isNum && (s.Op == "gt" || s.Op == "lt") {
			v.add(path+".op", "gt and lt compare numbers")
		}
	}
	return s
}

// ---- the TV page ----

var (
	langRe = regexp.MustCompile(`^[a-z]{2}$`)
	iconRe = regexp.MustCompile(`^[a-z][a-z0-9]{0,19}$`)
)

// TVBlocks are the blocks an extension's page may name, with what each needs
// from its source (docs/TV_CONTRACT.md).
var TVBlocks = map[string]bool{"month": true, "switch": true, "list": true, "values": true}

// tvPage reads the optional `tv` object: one page on the TV, drawn by a block
// the plugin knows, filled from one source. The page carries no layout.
func (v *validator) tvPage(m map[string]any) {
	x, ok := m["tv"]
	if !ok {
		return
	}
	tm, ok := v.object("$.tv", x, "title", "icon", "block", "source", "status", "start", "switch", "measures")
	if !ok {
		return
	}
	var p TVPage
	if tx, ok := tm["title"]; ok {
		raw, _ := tx.(map[string]any)
		langs := make([]string, 0, len(raw))
		for l := range raw {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		if titles, ok := v.object("$.tv.title", tx, langs...); ok {
			p.Title = map[string]string{}
			if len(titles) == 0 || len(titles) > 8 {
				v.add("$.tv.title", "between 1 and 8 languages")
			}
			for lang := range titles {
				if !langRe.MatchString(lang) {
					v.add("$.tv.title."+lang, "language codes are two lowercase letters")
					continue
				}
				if s := v.text("$.tv.title", titles, lang, MaxLabelRunes, true); s != "" {
					p.Title[lang] = s
				}
			}
			if _, has := p.Title["en"]; !has && len(titles) > 0 {
				v.add("$.tv.title.en", "required: the fallback for languages without a title")
			}
		}
	} else {
		v.add("$.tv.title", "required: {\"en\": \"…\", \"de\": \"…\"}")
	}
	p.Icon = v.text("$.tv", tm, "icon", 20, false)
	if p.Icon != "" && !iconRe.MatchString(p.Icon) {
		v.add("$.tv.icon", "lowercase letters and digits")
	}
	p.Block = v.text("$.tv", tm, "block", 16, true)
	if p.Block != "" && !TVBlocks[p.Block] {
		v.add("$.tv.block", "month, switch, list or values")
	}
	p.Source = v.text("$.tv", tm, "source", 32, true)
	if p.Source != "" {
		switch {
		case !v.sources[p.Source]:
			v.add("$.tv.source", "no source with this id")
		case p.Block == "month" && !v.icsSources[p.Source]:
			v.add("$.tv.source", "the month block needs a source with format \"ics\"")
		case p.Block == "list" && !v.rowSources[p.Source]:
			v.add("$.tv.source", "the list block needs a source with a \"rows\" spec")
		}
	}
	if p.Status = v.text("$.tv", tm, "status", 40, false); p.Status != "" {
		v.fieldRef("$.tv.status", p.Status)
	}
	p.Start = v.boolean("$.tv", tm, "start")
	v.tvSwitch(&p, tm)
	if p.Block == "values" && len(p.Measures) == 0 {
		v.add("$.tv.measures", "required for the values block: the figures to show, {\"label\", \"source\": \"source.field\", \"unit\"}")
	}
	if p.Block != "values" && p.Block != "switch" && len(p.Measures) > 0 {
		v.add("$.tv.measures", "only for the switch and values blocks")
	}
	v.m.TV = &p
}

// ---- action values and parameters ----

var (
	paramRe    = regexp.MustCompile(`\{param:([^}]*)\}`)
	paramValRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{0,100}$`)
)

// MaxParams is how many fixed parameters an action may have.
const MaxParams = 8

func (v *validator) actionParams(path string, am map[string]any) map[string]string {
	x, ok := am["params"]
	if !ok {
		return nil
	}
	raw, ok := x.(map[string]any)
	if !ok {
		v.add(path+".params", "expected an object")
		return nil
	}
	if len(raw) > MaxParams {
		v.add(path+".params", "at most %d parameters", MaxParams)
	}
	names := make([]string, 0, len(raw))
	for k := range raw {
		names = append(names, k)
	}
	sort.Strings(names)
	out := map[string]string{}
	for _, k := range names {
		pp := path + ".params." + k
		if !nameRe.MatchString(k) {
			v.add(pp, "lowercase letters, digits and '_', starting with a letter")
			continue
		}
		s, ok := raw[k].(string)
		if !ok || !paramValRe.MatchString(s) {
			v.add(pp, "text of letters, digits and . _ : - (up to 100 characters)")
			continue
		}
		out[k] = s
	}
	return out
}

func (v *validator) actionValue(path string, am map[string]any) *ActionValue {
	x, ok := am["value"]
	if !ok {
		return nil
	}
	vp := path + ".value"
	vm, ok := v.object(vp, x, "kind", "min", "max", "step", "unit", "choices")
	if !ok {
		return nil
	}
	out := &ActionValue{Kind: v.text(vp, vm, "kind", 8, true)}
	switch out.Kind {
	case ValueSwitch:
		for _, k := range []string{"min", "max", "step", "unit", "choices"} {
			if _, has := vm[k]; has {
				v.add(vp+"."+k, "a switch has no %s", k)
			}
		}
	case ValueNumber:
		out.Min, out.Max, out.Step = v.number(vp, vm, "min"), v.number(vp, vm, "max"), v.number(vp, vm, "step")
		out.Unit = v.text(vp, vm, "unit", 8, false)
		if out.Min == nil || out.Max == nil || *out.Min >= *out.Max {
			v.add(vp, "a number needs min and max with min below max")
		}
		if out.Step != nil && *out.Step <= 0 {
			v.add(vp+".step", "above 0")
		}
	case ValueChoice:
		for _, c := range v.list(vp, vm, "choices", 12) {
			s, ok := c.(string)
			if !ok || !paramValRe.MatchString(s) || s == "" {
				v.add(vp+".choices", "texts of letters, digits and . _ : -")
				continue
			}
			out.Choices = append(out.Choices, s)
		}
		if len(out.Choices) < 2 {
			v.add(vp+".choices", "at least two choices")
		}
	case "":
	default:
		v.add(vp+".kind", "switch, number or choice")
	}
	return out
}

// templateRefs checks the {param:name} and {value} references of an action:
// a parameter must be declared, {value} needs a value, and nothing may sit in
// the scheme or host of a URL (a reference there could redirect the request).
func (v *validator) templateRefs(path string, a Action) {
	check := func(p, s string) {
		for _, m := range paramRe.FindAllStringSubmatch(s, -1) {
			if _, ok := a.Params[m[1]]; !ok {
				v.add(p, "{param:%s} is not declared in \"params\"", m[1])
			}
		}
		if strings.Contains(s, "{value}") && a.Value == nil {
			v.add(p, "{value} needs a \"value\" on the action")
		}
	}
	for i, st := range a.Steps {
		if st.HTTP == nil {
			continue
		}
		sp := fmt.Sprintf("%s.steps[%d].http", path, i)
		check(sp+".url", st.HTTP.URL)
		check(sp+".body", st.HTTP.Body)
		for k, val := range st.HTTP.Headers {
			check(sp+".headers."+k, val)
		}
		if j := strings.Index(st.HTTP.URL, "://"); j >= 0 {
			rest := st.HTTP.URL[j+3:]
			end := strings.IndexAny(rest, "/?#")
			if end < 0 {
				end = len(rest)
			}
			if strings.ContainsAny(rest[:end], "{}") {
				v.add(sp+".url", "no {param:…} or {value} in the host; only in the path or query")
			}
		}
	}
	check(path+".preview", a.Preview)
}

// MaxMeasures is how many figures an app may show.
const MaxMeasures = 6

// tvSwitch reads the switch binding and the measures of the TV page.
func (v *validator) tvSwitch(p *TVPage, tm map[string]any) {
	if p.Block == "switch" {
		sx, ok := tm["switch"]
		if !ok {
			v.add("$.tv.switch", "required for the switch block: {\"action\": \"…\", \"state\": \"source.field\"}")
		} else if sm, ok := v.object("$.tv.switch", sx, "action", "state"); ok {
			sw := &TVSwitch{Action: v.text("$.tv.switch", sm, "action", 32, true), State: v.text("$.tv.switch", sm, "state", 40, true)}
			if sw.Action != "" && !v.switchActions[sw.Action] {
				v.add("$.tv.switch.action", "must be an action with the value kind \"switch\"")
			}
			if sw.State != "" {
				v.fieldRef("$.tv.switch.state", sw.State)
			}
			p.Switch = sw
		}
	} else if _, has := tm["switch"]; has {
		v.add("$.tv.switch", "only for the switch block")
	}
	list := v.list("$.tv", tm, "measures", MaxMeasures)
	for i, x := range list {
		mp := fmt.Sprintf("$.tv.measures[%d]", i)
		mm, ok := v.object(mp, x, "label", "source", "unit")
		if !ok {
			continue
		}
		me := TVMeasure{Label: v.text(mp, mm, "label", 30, true), Source: v.text(mp, mm, "source", 40, true), Unit: v.text(mp, mm, "unit", 8, false)}
		if me.Source != "" {
			v.fieldRef(mp+".source", me.Source)
		}
		p.Measures = append(p.Measures, me)
	}
}

// rowsSpec reads a source's `rows`: the array and the paths inside each row.
func (v *validator) rowsSpec(path string, x any) *RowsSpec {
	rm, ok := v.object(path, x, "items", "title", "line")
	if !ok {
		return nil
	}
	r := &RowsSpec{Items: v.text(path, rm, "items", 64, true), Title: v.text(path, rm, "title", 64, true), Line: v.text(path, rm, "line", 64, false)}
	for name, expr := range map[string]string{"items": r.Items, "title": r.Title, "line": r.Line} {
		if expr == "" {
			continue
		}
		if _, err := ParsePath(expr); err != nil {
			v.add(path+"."+name, "%s", err.Error())
		}
	}
	return r
}
