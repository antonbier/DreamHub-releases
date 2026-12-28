package hubs

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Export and import of one bouquet (docs/PLAN_CHANNEL_LIST.md, B4).
//
// Export writes the bouquet as the box's own bouquet file (userbouquet.*.tv),
// as an M3U list or as a CSV table. A stream address often carries a login, so
// the default export masks what DreamHub recognises (user name and password in
// the address, well known query parameters, the user and password of an Xtream
// path) as USER and PASS; the full version is asked for on purpose and the
// screen warns. Anything DreamHub does not recognise stays as it is, and the
// answer says how many addresses still carry a query that was left alone.
//
// Import reads such a file and makes a plan (a preview with counts) that puts
// its entries into a new or an existing bouquet through the BouquetEditor
// API, like every other change here: one plan, one backup, restore on failure.
// A tuner channel the box does not know is left out and counted, an entry the
// bouquet holds already is not added twice.

const (
	CodeChannelsImportEmpty  = "channels_import_empty"  // nothing in the file could be added
	CodeChannelsImportFormat = "channels_import_format" // not a bouquet file, M3U or CSV
	importMaxBytes           = 4 << 20
	importMaxEntries         = 2000
	importSkippedShown       = 60
	maskUser                 = "USER"
	maskPass                 = "PASS"
)

// --- masking ----------------------------------------------------------------------

var secretQuery = map[string]string{
	"username": maskUser, "user": maskUser, "login": maskUser, "uname": maskUser,
	"password": maskPass, "pass": maskPass, "passwd": maskPass, "pwd": maskPass,
	"token": maskPass, "key": maskPass, "apikey": maskPass, "api_key": maskPass, "auth": maskPass,
	"secret": maskPass, "sig": maskPass, "signature": maskPass, "session": maskPass, "access_token": maskPass,
}

// maskAddress hides what an address says about who is logged in: the login in
// front of the host, the secret query parameters and the user and password of
// an Xtream-style path (/live/USER/PASS/1234.ts). changed says whether
// anything was hidden; a name that is only a placeholder already stays.
func maskAddress(raw string) (masked string, changed bool) {
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw, false
	}
	scheme, rest := raw[:i+3], raw[i+3:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	auth, tail := rest[:end], rest[end:]
	if at := strings.LastIndex(auth, "@"); at >= 0 {
		m := maskUser
		if strings.Contains(auth[:at], ":") {
			m = maskUser + ":" + maskPass
		}
		if auth[:at] != m {
			changed = true
		}
		auth = m + auth[at:]
	}
	frag := ""
	if h := strings.Index(tail, "#"); h >= 0 {
		tail, frag = tail[:h], tail[h:]
	}
	path, query := tail, ""
	if q := strings.Index(tail, "?"); q >= 0 {
		path, query = tail[:q], tail[q:]
	}
	segs := strings.Split(path, "/")
	for k, s := range segs {
		if (s == "live" || s == "movie" || s == "series" || s == "timeshift") && k+3 < len(segs) && segs[k+1] != "" && segs[k+2] != "" {
			if segs[k+1] != maskUser || segs[k+2] != maskPass {
				changed = true
			}
			segs[k+1], segs[k+2] = maskUser, maskPass
			break
		}
	}
	path = strings.Join(segs, "/")
	if query != "" {
		pairs := strings.Split(query[1:], "&")
		for k, p := range pairs {
			name, val, has := strings.Cut(p, "=")
			if m, secret := secretQuery[strings.ToLower(name)]; secret && has && val != "" && val != m {
				pairs[k] = name + "=" + m
				changed = true
			}
		}
		query = "?" + strings.Join(pairs, "&")
	}
	return scheme + auth + path + query + frag, changed
}

// maskRef masks the address inside a reference (its eleventh field).
func maskRef(ref string) (string, bool) {
	p, ok := splitEntry(ref)
	if !ok || p.addr == "" {
		return ref, false
	}
	m, changed := maskAddress(iptv.UnescapeAddress(p.addr))
	if !changed {
		return ref, false
	}
	out := strings.Join(p.ident, ":") + ":" + iptv.EscapeAddress(m)
	if p.name != "" {
		out += ":" + p.name
	}
	return out, true
}

// --- what a bouquet holds, as the formats see it -----------------------------------

// xEntry is one line of an export or an import, whatever the format.
type xEntry struct {
	Marker bool
	Name   string
	Ref    string // the reference without a name; "" for a heading
	URL    string // the address of an internet entry
	Group  string // the heading it sits under (M3U's group-title)
	Line   int
}

// refName is the name a reference carries (its twelfth field).
func refName(ref string) string {
	if p, ok := splitEntry(ref); ok {
		return p.bakedName()
	}
	return ""
}

// entriesOf turns a bouquet as the box lists it into export entries.
func entriesOf(list []webcontrol.Service) []xEntry {
	var out []xEntry
	group := ""
	for _, s := range list {
		name := strings.TrimSpace(s.ServiceName)
		if webcontrol.IsMarker(s.ServiceReference) {
			if name == "" {
				name = refName(s.ServiceReference)
			}
			group = name
			out = append(out, xEntry{Marker: true, Name: name})
			continue
		}
		if name == "" {
			name = refName(s.ServiceReference)
		}
		e := xEntry{Name: name, Ref: s.ServiceReference, Group: group}
		if p, ok := splitEntry(s.ServiceReference); ok {
			e.Ref = p.base()
			if k := entryKind(s.ServiceReference); k == "iptv" {
				e.URL = iptv.UnescapeAddress(p.addr)
			}
		}
		out = append(out, e)
	}
	return out
}

var lineBreaks = strings.NewReplacer("\r", " ", "\n", " ")

func oneLine(s string) string { return strings.TrimSpace(lineBreaks.Replace(s)) }

type exportResult struct {
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Content   string `json:"content"`
	Format    string `json:"format"`
	Entries   int    `json:"entries"`   // channels written
	Headings  int    `json:"headings"`  // headings written
	Left      int    `json:"left"`      // channels the format cannot carry (a tuner channel in an M3U)
	Streams   int    `json:"streams"`   // internet entries written
	Masked    int    `json:"masked"`    // addresses whose login was hidden
	Unchecked int    `json:"unchecked"` // addresses with a query nothing was masked in: look at them before sharing
	Full      bool   `json:"full"`
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func fileSlug(name string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(iptv.NormalizeName(name)), "_"), "_")
	if s == "" {
		return "bouquet"
	}
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// buildExport writes the entries in the chosen format.
func buildExport(b BouquetSummary, entries []xEntry, format string, full bool) (exportResult, error) {
	res := exportResult{Format: format, Full: full, Mime: "text/plain; charset=utf-8"}
	slug := fileSlug(b.Name)
	// What the address of an entry is in the file, and what it cost to hide.
	addr := func(raw string) string {
		if raw == "" {
			return ""
		}
		if full {
			return raw
		}
		m, changed := maskAddress(raw)
		if changed {
			res.Masked++
		} else if strings.Contains(m, "?") {
			res.Unchecked++
		}
		return m
	}
	var buf bytes.Buffer
	switch format {
	case "bouquet":
		ext := "tv"
		if b.Kind == "radio" {
			ext = "radio"
		}
		res.Filename = "userbouquet." + slug + "." + ext
		fmt.Fprintf(&buf, "#NAME %s\n", oneLine(b.Name))
		n := 0
		for _, e := range entries {
			if e.Marker {
				n++
				res.Headings++
				fmt.Fprintf(&buf, "#SERVICE 1:64:%d:0:0:0:0:0:0:0::%s\n#DESCRIPTION %s\n", n, oneLine(e.Name), oneLine(e.Name))
				continue
			}
			ref := e.Ref
			if p, ok := splitEntry(ref); ok && p.addr != "" {
				// an entry with an address carries its name in its reference, as the box writes it
				if e.URL != "" {
					ref = strings.Join(p.ident, ":") + ":" + iptv.EscapeAddress(addr(e.URL))
					res.Streams++
				}
				ref += ":" + oneLine(e.Name)
			}
			res.Entries++
			fmt.Fprintf(&buf, "#SERVICE %s\n", ref)
			if e.Name != "" {
				fmt.Fprintf(&buf, "#DESCRIPTION %s\n", oneLine(e.Name))
			}
		}
	case "m3u":
		res.Filename = slug + ".m3u"
		res.Mime = "audio/x-mpegurl; charset=utf-8"
		buf.WriteString("#EXTM3U\n")
		for _, e := range entries {
			if e.Marker {
				res.Headings++
				continue
			}
			if e.URL == "" {
				res.Left++
				continue
			}
			res.Streams++
			res.Entries++
			attrs := ""
			if p, ok := splitEntry(e.Ref); ok && p.base() != "" {
				if id := strings.Join(p.ident, ":"); id != "4097:0:1:0:0:0:0:0:0:0" {
					attrs += fmt.Sprintf(` dh-ident="%s"`, id)
				}
			}
			if g := oneLine(e.Group); g != "" {
				attrs += fmt.Sprintf(` group-title="%s"`, strings.ReplaceAll(g, `"`, "'"))
			}
			if b.Kind == "radio" {
				attrs += ` radio="true"`
			}
			fmt.Fprintf(&buf, "#EXTINF:-1%s,%s\n%s\n", attrs, oneLine(e.Name), oneLine(addr(e.URL)))
		}
	case "csv":
		res.Filename = slug + ".csv"
		res.Mime = "text/csv; charset=utf-8"
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"position", "kind", "name", "type", "group", "address", "reference"})
		pos := 0
		for _, e := range entries {
			if e.Marker {
				res.Headings++
				_ = w.Write([]string{"", "heading", e.Name, "", "", "", ""})
				continue
			}
			pos++
			res.Entries++
			kind, typ, ref, shown := "tuner", "1", e.Ref, ""
			if p, ok := splitEntry(e.Ref); ok {
				typ = p.typ
				switch entryKind(e.Ref) {
				case "iptv":
					kind = "stream"
					res.Streams++
					shown = addr(e.URL) // once, so the count is of addresses
					ref = strings.Join(p.ident, ":") + ":" + iptv.EscapeAddress(shown)
				case "netcast":
					kind = "netcast"
				}
			}
			_ = w.Write([]string{strconv.Itoa(pos), kind, e.Name, typ, e.Group, shown, ref})
		}
		w.Flush()
	default:
		return res, errors.New("format")
	}
	res.Content = buf.String()
	return res, nil
}

// exportBouquet: POST {bouquet, format, full} → the file's text and what was
// done to it. It changes nothing on the box.
func (h *Channels) exportBouquet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bouquet string `json:"bouquet"`
		Format  string `json:"format"` // "bouquet", "m3u", "csv"
		Full    bool   `json:"full"`   // the addresses as they are, logins included
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"bouquet", "format": "bouquet"|"m3u"|"csv", "full"}`)
		return
	}
	errs := map[string]httpx.FieldError{}
	if req.Format != "bouquet" && req.Format != "m3u" && req.Format != "csv" {
		errs["format"] = httpx.FieldError{Code: "invalid"}
	}
	if req.Bouquet == "" {
		errs["bouquet"] = httpx.FieldError{Code: "required"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was exported", errs)
		return
	}
	ctx := r.Context()
	all, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	var b *BouquetSummary
	for i := range all {
		if all[i].Ref == req.Bouquet {
			b = &all[i]
		}
	}
	if b == nil {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was exported", map[string]httpx.FieldError{"bouquet": {Code: "not_found"}})
		return
	}
	list, err := h.WC.Services(ctx, b.Ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	res, err := buildExport(*b, entriesOf(list), req.Format, req.Full)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown format")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// --- reading a file ---------------------------------------------------------------

var errNotFormat = errors.New("channels: the file is not a bouquet file, an M3U list or a CSV table")

// detectFormat tells which of the three a file is.
func detectFormat(raw []byte) string {
	s := strings.TrimLeft(strings.TrimPrefix(string(raw), "\ufeff"), " \t\r\n")
	switch {
	case strings.HasPrefix(s, "#NAME"), strings.HasPrefix(s, "#SERVICE"):
		return "bouquet"
	case strings.HasPrefix(s, "#EXTM3U"), strings.HasPrefix(s, "#EXTINF"):
		return "m3u"
	}
	if strings.Contains("\n"+s, "\n#SERVICE ") {
		return "bouquet"
	}
	first, _, _ := strings.Cut(s, "\n")
	if strings.Contains(strings.ToLower(first), "name") && strings.ContainsAny(first, ",;\t") {
		return "csv"
	}
	return ""
}

// readBouquetFile reads the box's own bouquet file. A line it cannot take
// (a nested bouquet, an address the box does not play) is returned as a skip.
func readBouquetFile(raw string) (name string, entries []xEntry, skipped []importSkip) {
	var last *xEntry
	for n, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#NAME"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "#NAME"))
		case strings.HasPrefix(line, "#DESCRIPTION"):
			if last != nil && last.Name == "" {
				last.Name = iptv.CleanText(strings.TrimSpace(strings.TrimPrefix(line, "#DESCRIPTION")))
			}
		case strings.HasPrefix(line, "#SERVICE"):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "#SERVICE"))
			entries = append(entries, xEntry{Line: n + 1})
			last = &entries[len(entries)-1]
			if strings.Contains(ref, "FROM BOUQUET") {
				entries = entries[:len(entries)-1]
				last = nil
				skipped = append(skipped, importSkip{Name: ref, Reason: "nested"})
				continue
			}
			p, ok := splitEntry(ref)
			if !ok {
				entries = entries[:len(entries)-1]
				last = nil
				skipped = append(skipped, importSkip{Name: ref, Reason: "invalid"})
				continue
			}
			last.Name = iptv.CleanText(p.bakedName())
			if webcontrol.IsMarker(ref) {
				last.Marker = true
				continue
			}
			last.Ref = p.base()
			last.URL = iptvAddress(ref)
		}
	}
	return name, entries, skipped
}

// readM3U reads an M3U list; with groupHeadings every change of group becomes
// a heading.
func readM3U(raw []byte, groupHeadings bool) ([]xEntry, []importSkip, error) {
	pl, err := iptv.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	var out []xEntry
	var skipped []importSkip
	group := ""
	for _, e := range pl.Entries {
		g := iptv.CleanText(e.Group)
		if groupHeadings && g != "" && g != group {
			out = append(out, xEntry{Marker: true, Name: g, Line: e.Line})
		}
		group = g
		out = append(out, xEntry{Name: iptv.CleanText(e.Name), Ref: iptv.EntryRef(e), URL: e.URL, Group: g, Line: e.Line})
	}
	for _, s := range pl.Skipped {
		skipped = append(skipped, importSkip{Reason: s.Reason, Line: s.Line})
	}
	return out, skipped, nil
}

// readCSV reads the table this package writes, and what resembles it: a
// "name" column and either a "reference" or an "address" (with an optional
// "type"). A row of kind "heading" is a heading.
func readCSV(raw []byte) ([]xEntry, []importSkip, error) {
	text := strings.TrimPrefix(string(raw), "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	if first, _, _ := strings.Cut(text, "\n"); strings.Count(first, ";") > strings.Count(first, ",") {
		r.Comma = ';'
	} else if strings.Count(first, "\t") > strings.Count(first, ",") {
		r.Comma = '\t'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, nil, errNotFormat
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(row []string, k string) string {
		if i, ok := col[k]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	if _, ok := col["name"]; !ok {
		return nil, nil, errNotFormat
	}
	var out []xEntry
	var skipped []importSkip
	for n, row := range rows[1:] {
		name := iptv.CleanText(get(row, "name"))
		kind := strings.ToLower(get(row, "kind"))
		if kind == "heading" || kind == "marker" {
			if name != "" {
				out = append(out, xEntry{Marker: true, Name: name, Line: n + 2})
			}
			continue
		}
		ref, addr := get(row, "reference"), get(row, "address")
		e := xEntry{Name: name, Group: get(row, "group"), Line: n + 2}
		switch {
		case ref != "":
			p, ok := splitEntry(ref)
			if !ok {
				skipped = append(skipped, importSkip{Name: name, Reason: "invalid", Line: n + 2})
				continue
			}
			e.Ref = p.base()
			if e.Name == "" {
				e.Name = iptv.CleanText(p.bakedName())
			}
			if entryKind(ref) == "iptv" {
				e.URL = iptv.UnescapeAddress(p.addr)
			}
		case addr != "":
			typ := "4097"
			if t := get(row, "type"); t == "1" || t == "4097" {
				typ = t
			}
			e.URL = addr
			e.Ref = typ + ":0:1:0:0:0:0:0:0:0:" + iptv.EscapeAddress(addr)
		default:
			skipped = append(skipped, importSkip{Name: name, Reason: "invalid", Line: n + 2})
			continue
		}
		out = append(out, e)
	}
	return out, skipped, nil
}

// --- the import plan ----------------------------------------------------------------

type importSkip struct {
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"` // "unknown" (a tuner channel this box does not have), "in_bouquet", "duplicate", "scheme", "invalid", "nested"
	Line   int    `json:"line,omitempty"`
}

type importCounts struct {
	Total    int `json:"total"`    // channels in the file
	New      int `json:"new"`      // to be added
	Already  int `json:"already"`  // the bouquet holds them already
	Unknown  int `json:"unknown"`  // tuner channels this box does not have
	Invalid  int `json:"invalid"`  // not an address the box plays, a nested bouquet
	Twice    int `json:"twice"`    // the file holds them twice
	Headings int `json:"headings"` // headings added
	Masked   int `json:"masked"`   // addresses that are only USER and PASS: they will not play until the login is put in
	Streams  int `json:"streams"`  // of the new ones, internet entries
}

// loginPlaceholder reports an address that still has the masked login.
func loginPlaceholder(raw string) bool {
	return strings.Contains(raw, "//"+maskUser+":"+maskPass+"@") || strings.Contains(raw, "//"+maskUser+"@") ||
		strings.Contains(raw, "/"+maskUser+"/"+maskPass+"/") || placeholderQuery.MatchString(raw)
}

var placeholderQuery = regexp.MustCompile(`[?&][A-Za-z_]+=(USER|PASS)(&|#|$)`)

// planImport: POST the file as the body, the target in the query:
// ?bouquet=<ref> (an existing one) or ?newName=…&kind=tv|radio (a new one),
// ?format=auto|bouquet|m3u|csv, ?headings=1 (an M3U's groups become
// headings). The answer is a plan and the counts.
func (h *Channels) planImport(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, importMaxBytes+1))
	if err != nil || len(raw) > importMaxBytes {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{"file": {Code: "too_large"}})
		return
	}
	targetRef, newName, kind := q.Get("bouquet"), strings.TrimSpace(q.Get("newName")), q.Get("kind")
	errs := map[string]httpx.FieldError{}
	if (targetRef == "") == (newName == "") {
		errs["bouquet"] = httpx.FieldError{Code: "required"}
	}
	if newName != "" && (utf8.RuneCountInString(newName) > 60 || strings.IndexFunc(newName, unicode.IsControl) >= 0) {
		errs["newName"] = httpx.FieldError{Code: "invalid"}
	}
	if newName != "" && kind != "tv" && kind != "radio" {
		errs["kind"] = httpx.FieldError{Code: "invalid"}
	}
	format := q.Get("format")
	if format == "" || format == "auto" {
		format = detectFormat(raw)
	}
	var entries []xEntry
	var skipped []importSkip
	switch format {
	case "bouquet":
		_, entries, skipped = readBouquetFile(string(raw))
	case "m3u":
		entries, skipped, err = readM3U(raw, q.Get("headings") == "1")
	case "csv":
		entries, skipped, err = readCSV(raw)
	default:
		err = errNotFormat
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeChannelsImportFormat, "the file is not a bouquet file, an M3U list or a CSV table")
		return
	}
	if len(entries) > importMaxEntries {
		errs["file"] = httpx.FieldError{Code: "too_many"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", errs)
		return
	}

	ctx := r.Context()
	bouquets, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	var target *BouquetSummary
	var current []webcontrol.Service
	bouquetName := newName
	if targetRef != "" {
		for i := range bouquets {
			if bouquets[i].Ref == targetRef {
				target = &bouquets[i]
			}
		}
		if target == nil {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{"bouquet": {Code: "not_found"}})
			return
		}
		kind, bouquetName = target.Kind, target.Name
		if current, err = h.WC.Services(ctx, target.Ref); err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
	} else if hasBouquetNamed(bouquets, webcontrol.BouquetDisplayName(newName, kind == "radio")) {
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVNameTaken, "a bouquet with that name exists; choose it as the target instead")
		return
	}
	known, err := h.knownChannels(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}

	have := map[string]bool{}
	for _, s := range current {
		if !webcontrol.IsMarker(s.ServiceReference) {
			have[draftKey(s.ServiceReference)] = true
		}
	}
	// What the file itself could not give (a nested bouquet, an address the
	// box does not play) is counted before the box is asked about the rest.
	counts := importCounts{Invalid: len(skipped), Total: len(skipped)}
	var add []DraftEntry
	added := map[string]bool{}
	pendingHeading := -1 // index in add of a heading no channel followed yet
	skip := func(e xEntry, reason string) {
		skipped = append(skipped, importSkip{Name: e.Name, Reason: reason, Line: e.Line})
	}
	for _, e := range entries {
		if e.Marker {
			if pendingHeading >= 0 { // two headings in a row: the first is empty
				add = append(add[:pendingHeading], add[pendingHeading+1:]...)
			}
			name := e.Name
			if utf8.RuneCountInString(name) > 100 {
				name = string([]rune(name)[:100])
			}
			if name == "" {
				pendingHeading = -1
				continue
			}
			add = append(add, DraftEntry{Name: name, Marker: true})
			pendingHeading = len(add) - 1
			continue
		}
		counts.Total++
		ref := e.Ref
		name := e.Name
		switch entryKind(ref) {
		case "iptv":
			if iptv.CheckStreamURL(e.URL) != "" {
				counts.Invalid++
				skip(e, "scheme")
				continue
			}
		case "tuner":
			svc, found := known.byKey[channelKey(ref)]
			if !found {
				counts.Unknown++
				skip(e, "unknown")
				continue
			}
			if name == "" {
				name = svc.ServiceName
			}
		}
		if name == "" {
			name = iptv.Host(e.URL)
		}
		if name == "" {
			name = ref
		}
		name = iptv.CleanText(name)
		if utf8.RuneCountInString(name) > 100 {
			name = string([]rune(name)[:100])
		}
		key := draftKey(ref)
		switch {
		case added[key]:
			counts.Twice++
			skip(e, "duplicate")
			continue
		case have[key]:
			counts.Already++
			skip(e, "in_bouquet")
			continue
		}
		have[key], added[key] = true, true
		if pendingHeading >= 0 {
			counts.Headings++
			pendingHeading = -1
		}
		counts.New++
		if e.URL != "" {
			counts.Streams++
			if loginPlaceholder(e.URL) {
				counts.Masked++
			}
		}
		add = append(add, DraftEntry{Ref: ref, Name: name})
	}
	if pendingHeading >= 0 { // a heading with nothing under it
		add = add[:pendingHeading]
	}
	if counts.New == 0 {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeChannelsImportEmpty, "nothing in the file can be added", map[string]any{"counts": counts, "skipped": firstSkips(skipped)})
		return
	}

	draft := make([]DraftEntry, 0, len(current)+len(add))
	for _, s := range current {
		draft = append(draft, DraftEntry{Ref: s.ServiceReference, Name: s.ServiceName, Marker: webcontrol.IsMarker(s.ServiceReference)})
	}
	draft = append(draft, add...)
	diff := diffBouquet(current, draft)
	var changes []plan.Change
	if target == nil {
		changes = append(changes, plan.Change{Type: "bouquet.create", After: ChannelChange{Name: webcontrol.BouquetDisplayName(bouquetName, kind == "radio")}})
	}
	changes = append(changes, diff.changes...)
	user, _ := httpx.User(ctx)
	summary := fmt.Sprintf("Imported %d channel(s) into bouquet %q", counts.New, bouquetName)
	d := plan.Draft{
		Serialize: channelListLock,
		Action:    "channels.import",
		Changes:   changes,
		Summary:   summary,
		Detail:    map[string]any{"bouquet": bouquetName, "new": target == nil, "count": counts.New, "format": format},
	}
	if target != nil {
		bref := target.Ref
		d.Fingerprint = listFingerprint(current)
		d.Current = func(ctx context.Context) (string, error) {
			now, err := h.WC.Services(ctx, bref)
			if err != nil {
				return "", err
			}
			return listFingerprint(now), nil
		}
		d.Execute = func(ctx context.Context) error {
			return h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				return h.applyBouquet(ctx, editor, bouquetDraft{Ref: bref, Kind: kind, Entries: draft}, current, diff)
			})
		}
	} else {
		d.Fingerprint = bouquetsFingerprint(bouquets)
		d.Current = func(ctx context.Context) (string, error) {
			now, err := h.allBouquets(ctx)
			if err != nil {
				return "", err
			}
			return bouquetsFingerprint(now), nil
		}
		d.Execute = func(ctx context.Context) error {
			return h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				ref, err := h.createBouquet(ctx, editor, newName, kind)
				if err != nil {
					return err
				}
				return h.applyBouquet(ctx, editor, bouquetDraft{Ref: ref, Kind: kind, Entries: add}, nil, diffBouquet(nil, add))
			})
		}
	}
	pl := h.Plans.Create(ctx, user, d)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl, "counts": counts, "skipped": firstSkips(skipped), "format": format})
}

// firstSkips is the few the screen lists by name; the counts say the rest.
func firstSkips(l []importSkip) []importSkip {
	if len(l) > importSkippedShown {
		return l[:importSkippedShown]
	}
	if l == nil {
		return []importSkip{}
	}
	return l
}
