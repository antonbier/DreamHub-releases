// Package iptv reads an M3U playlist and turns its channels into the plain
// 4097 service references enigma2 plays itself (docs/archive/NETCAST_PLAN.md, N1).
// It only parses and builds strings; fetching a list is in fetch.go and
// putting channels into a bouquet is ChannelHub's job (internal/hubs).
//
// A stream address often carries a login ("user:pass@host", "?password=…").
// Nothing in this package writes an address into an error or a log line,
// and Display gives the form that may be shown to people.
package iptv

import (
	"bufio"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Alt is one of a channel's streams.
type Alt struct {
	Name string
	URL  string
}

// MaxEntries is how many channels one list may hold; provider lists with
// more are cut here and Playlist.Truncated says so.
const MaxEntries = 30000

// ErrNotPlaylist: the text is not an M3U (an HTML page, an empty answer).
var ErrNotPlaylist = errors.New("iptv: not an M3U playlist")

// Entry is one channel of a list.
type Entry struct {
	Name    string
	URL     string
	TvgID   string
	TvgName string
	Logo    string // tvg-logo, an address on the list's own server
	Group   string // group-title (or #EXTGRP)
	Radio   bool
	// Chno is the channel number the list gives (tvg-chno), 0 for none.
	Chno int
	// Options are the #EXTVLCOPT and #KODIPROP lines of the entry (headers,
	// user agent). enigma2's player cannot take them; they are kept so the
	// UI can say the channel may not play on the box.
	Options []string
	Line    int // line of the #EXTINF (or of the address), for messages
	// Netcast is the id of the Netcast source the entry came from, and
	// NetcastURL what follows "netcastserver_<id>://" in the entry the plugin
	// itself writes for it (docs/archive/NETCAST_PLAN.md, N3c). Both empty for a list
	// from anywhere else: the entry is then a plain 4097 stream.
	Netcast    string
	NetcastURL string
	// Ident is the identity part of the reference a hand-made stream is to
	// get ("4097:0:19:283D:3FB:1:C00000:0:0:0": type, flags, DVB identity),
	// read from the `dh-ident` attribute DreamHub's own "My streams" list
	// writes; "" for every other list. Label is room for a later name of the
	// kind of stream ("Camera"); nothing reads it yet.
	Ident string
	Label string
	// Alts are other streams of the same channel (Vavoo keeps several per
	// channel); the first is the one URL holds. Only NetcastHub uses them.
	Alts []Alt
}

// Skip is an entry that was left out, and why.
type Skip struct {
	Line   int
	Reason string // "scheme" (not a stream address enigma2 plays), "invalid"
}

// Playlist is a parsed list.
type Playlist struct {
	Entries   []Entry
	Skipped   []Skip
	Truncated bool
}

// schemes enigma2's player (gstreamer or exteplayer3) opens as a stream.
var schemes = map[string]bool{"http": true, "https": true, "rtsp": true, "rtmp": true, "udp": true}

// Parse reads an M3U list. Lists without the #EXTM3U header are accepted
// when they hold at least one stream address.
func Parse(r io.Reader) (*Playlist, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	pl := &Playlist{}
	var (
		cur     *Entry // the #EXTINF waiting for its address
		group   string // #EXTGRP, for the entry after it
		options []string
		line    int
		sawAny  bool // a header, an #EXTINF or an address
		header  bool // #EXTM3U or an #EXTINF: it is meant as a playlist
	)
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if line == 1 {
			text = strings.TrimPrefix(text, "\xef\xbb\xbf")
		}
		if text == "" {
			continue
		}
		if !sawAny && (text[0] == '<' || !utf8.ValidString(text)) {
			return nil, ErrNotPlaylist
		}
		switch {
		case strings.HasPrefix(text, "#EXTM3U"):
			sawAny, header = true, true
		case strings.HasPrefix(text, "#EXTINF:"):
			sawAny, header = true, true
			e := parseExtinf(text[len("#EXTINF:"):])
			e.Line = line
			if e.Group == "" {
				e.Group = group
			}
			cur = &e
			cur.Options = options
			options = nil
		case strings.HasPrefix(text, "#EXTGRP:"):
			group = strings.TrimSpace(text[len("#EXTGRP:"):])
			if cur != nil && cur.Group == "" {
				cur.Group = group
			}
		case strings.HasPrefix(text, "#EXTVLCOPT:"), strings.HasPrefix(text, "#KODIPROP:"):
			if cur != nil {
				cur.Options = append(cur.Options, text)
			} else {
				options = append(options, text)
			}
		case text[0] == '#':
			// a comment or a tag this reader does not use
		default:
			sawAny = true
			e := Entry{Line: line}
			if cur != nil {
				e = *cur
			}
			cur, options = nil, nil
			if len(pl.Entries) >= MaxEntries {
				pl.Truncated = true
				return pl, nil
			}
			if reason := checkURL(text); reason != "" {
				pl.Skipped = append(pl.Skipped, Skip{Line: e.Line, Reason: reason})
				continue
			}
			e.URL = text
			// A list is somebody else's text; a control character in a name
			// or group would end up in a bouquet file and in a log line.
			e.Name, e.TvgName, e.Group = CleanText(e.Name), CleanText(e.TvgName), CleanText(e.Group)
			if e.Name == "" {
				e.Name = e.TvgName
			}
			if e.Name == "" {
				e.Name = nameFromURL(text)
			}
			pl.Entries = append(pl.Entries, e)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, ErrNotPlaylist
	}
	if !sawAny || (!header && len(pl.Entries) == 0) {
		return nil, ErrNotPlaylist
	}
	return pl, nil
}

// parseExtinf reads what follows "#EXTINF:" — the duration, attributes
// (key="value", the value may hold commas) and, after the first comma outside
// quotes, the channel's name.
func parseExtinf(s string) Entry {
	var e Entry
	i := 0
	// the duration: up to the first space or comma
	for i < len(s) && s[i] != ' ' && s[i] != ',' && s[i] != '\t' {
		i++
	}
	attrs := map[string]string{}
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == ',' {
			e.Name = strings.TrimSpace(s[i+1:])
			break
		}
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ',' && s[i] != ' ' {
			i++
		}
		if i >= len(s) || s[i] != '=' {
			// no attribute here: the rest up to a comma is noise; look for the name
			if c := strings.IndexByte(s[start:], ','); c >= 0 {
				e.Name = strings.TrimSpace(s[start+c+1:])
			}
			break
		}
		key := strings.ToLower(s[start:i])
		i++ // '='
		var val string
		if i < len(s) && s[i] == '"' {
			i++
			end := strings.IndexByte(s[i:], '"')
			if end < 0 {
				val, i = s[i:], len(s)
			} else {
				val, i = s[i:i+end], i+end+1
			}
		} else {
			vs := i
			for i < len(s) && s[i] != ' ' && s[i] != ',' {
				i++
			}
			val = s[vs:i]
		}
		attrs[key] = strings.TrimSpace(val)
	}
	e.TvgID = attrs["tvg-id"]
	e.TvgName = attrs["tvg-name"]
	e.Logo = attrs["tvg-logo"]
	e.Group = attrs["group-title"]
	if id := attrs["dh-ident"]; ValidIdent(id) {
		e.Ident = id
	}
	e.Label = CleanText(attrs["dh-label"])
	e.Radio = strings.EqualFold(attrs["radio"], "true") || strings.EqualFold(attrs["tvg-type"], "radio")
	if n, err := strconv.Atoi(strings.TrimSpace(attrs["tvg-chno"])); err == nil && n > 0 && n < 100000 {
		e.Chno = n
	}
	return e
}

// checkURL returns "" for an address enigma2 plays, else why not.
func checkURL(s string) string {
	if strings.ContainsAny(s, " \t\r\n") {
		return "invalid"
	}
	u, err := url.Parse(s)
	if err != nil {
		return "invalid"
	}
	if !schemes[strings.ToLower(u.Scheme)] {
		return "scheme"
	}
	if u.Host == "" {
		return "invalid"
	}
	return ""
}

func nameFromURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "Channel"
	}
	if base := path.Base(u.Path); base != "." && base != "/" && base != "" {
		return base
	}
	return u.Hostname()
}

// loginKeys are query parameters that carry a login or a key.
var loginKeys = map[string]bool{
	"username": true, "user": true, "password": true, "pass": true, "pwd": true,
	"token": true, "auth": true, "key": true, "apikey": true, "api_key": true,
}

// HasLogin reports whether the address carries credentials, in its user info
// or in a query parameter like password= or token=.
func HasLogin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.User != nil {
		return true
	}
	for k := range u.Query() {
		if loginKeys[strings.ToLower(k)] {
			return true
		}
	}
	return false
}

// Display is the address in a form that may be shown and logged: scheme,
// host and path, with no user info, no query and no fragment.
func Display(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host + u.Path
}

// Host is the host name alone, for a list row.
func Host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Scheme is the address's scheme in lower case.
func Scheme(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme)
}

// Ref is the service reference enigma2 plays for a stream address: service
// type 4097 (the gstreamer player) and the address with '%' and ':' escaped,
// the form the box itself writes (ARCHITECTURE.md, "Netcast, EPG and playing
// 4097 streams"). It has no name: the box appends ":<name>" when the entry
// is added with one.
func Ref(streamURL string) string {
	return "4097:0:1:0:0:0:0:0:0:0:" + escapeURL(streamURL)
}

func escapeURL(streamURL string) string {
	esc := strings.ReplaceAll(streamURL, "%", "%25")
	return strings.ReplaceAll(esc, ":", "%3a")
}

// EntryRef is the reference an entry is added with: the plugin's own kind for
// an entry of a Netcast source (type 8193, so Netcast keeps refreshing the
// address — checked on the One 2026-10-24: the plugin plays one DreamHub
// built), else a plain 4097 stream.
func EntryRef(e Entry) string {
	if e.Ident != "" {
		return e.Ident + ":" + escapeURL(e.URL)
	}
	if e.Netcast == "" || e.NetcastURL == "" {
		return Ref(e.URL)
	}
	return NativeRef(e.Netcast, nativeKey(e), e.NetcastURL)
}

func nativeKey(e Entry) string {
	if e.TvgID != "" {
		return e.TvgID
	}
	return e.NetcastURL
}

// NativeRef is "8193:256:0:<made-up identity>:netcastserver_<id>%3a//<rest>".
// The identity comes from the channel (key), so the same channel always gets
// the same one; the plugin makes up its own the same way (sid, tsid, onid and
// a namespace, none of a real service of the box).
func NativeRef(id, key, rest string) string {
	h := fnv.New64a()
	h.Write([]byte(id + "|" + key))
	v := h.Sum64()
	sid := 0x100 + v&0xFEFF
	tsid := 1 + (v>>16)&0xFF
	onid := 0x14 + (v>>24)%0x60
	ns := 0x400000 + (v>>32)&0x3FFFFF
	return fmt.Sprintf("8193:256:0:%X:%X:%X:%X:0:0:0:netcastserver_%s%%3a//%s", sid, tsid, onid, ns, id, escapeURL(rest))
}

// TwinEntryRef is TwinRef for an entry: a native Netcast reference carries
// the twin's identity the same way (the guide shown is the twin's, checked on
// the One 2026-10-24), a plain one is a 4097 stream.
func TwinEntryRef(dvbRef string, e Entry) (string, bool) {
	if e.Netcast == "" || e.NetcastURL == "" {
		return TwinRef(dvbRef, e.URL)
	}
	plain, ok := TwinRef(dvbRef, e.NetcastURL)
	if !ok {
		return "", false
	}
	parts := strings.SplitN(plain, ":", 11) // 4097:flags:type:sid:tsid:onid:ns:0:0:0:<url>
	return "8193:256:0:" + strings.Join(parts[3:7], ":") + ":0:0:0:netcastserver_" + e.Netcast + "%3a//" + escapeURL(e.NetcastURL), true
}

// TwinRef is the reference for a stream that carries the identity of a DVB
// service of the box (type, sid, tsid, onid, namespace), so enigma2 shows
// that service's guide for it: the same stream address with the identity of
// an existing channel of the same station (ARCHITECTURE.md, "The identity is
// what carries the guide"). ok is false when dvbRef is not a DVB service.
func TwinRef(dvbRef, streamURL string) (string, bool) {
	parts := strings.SplitN(dvbRef, ":", 11)
	// the second field is the flags: 0 for a service, 7 for a bouquet, 64 for a heading
	if len(parts) < 10 || parts[0] != "1" || parts[1] != "0" {
		return "", false
	}
	for _, f := range parts[1:10] {
		if f == "" || len(f) > 8 || strings.Trim(f, "0123456789abcdefABCDEF") != "" {
			return "", false
		}
	}
	return "4097:" + strings.Join(parts[1:10], ":") + ":" + escapeURL(streamURL), true
}

// WithURL gives a 4097 reference a new stream address and keeps its identity
// (and so its guide); "" when ref is not a 4097 reference.
func WithURL(ref, streamURL string) string {
	parts := strings.SplitN(ref, ":", 11)
	if len(parts) < 10 || parts[0] != "4097" {
		return ""
	}
	return strings.Join(parts[:10], ":") + ":" + escapeURL(streamURL)
}

// URLPart returns the escaped address of a 4097 reference ("" for any other
// reference), so an entry already in a bouquet can be compared with Ref's
// output whatever name the box added after it.
func URLPart(ref string) string {
	parts := strings.SplitN(ref, ":", 12)
	if !streamHolder(parts) {
		return ""
	}
	return lowerEscapes(parts[10])
}

// streamHolder says whether the fields of a reference (split at most into 12)
// are one that carries a stream address in field 11: the 4097, 8193 and 8739
// types, and a type 1 reference whose address is a URL (the "service type 1"
// of My streams). An ordinary DVB reference has no address there, a recording
// has a path, so neither counts (review finding F-049).
func streamHolder(parts []string) bool {
	if len(parts) < 11 {
		return false
	}
	switch parts[0] {
	case "4097", "8193", "8739":
		return true
	case "1":
		tail := strings.ToLower(parts[10])
		return strings.Contains(tail, "%3a//") || strings.Contains(tail, "://")
	}
	return false
}

// lowerEscapes writes the hex digits of every %XX in lower case, so the same
// address compares equal however the box spells it.
func lowerEscapes(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' {
			for k := 1; k <= 2; k++ {
				if c := b[i+k]; c >= 'A' && c <= 'F' {
					b[i+k] = c + ('a' - 'A')
				}
			}
			i += 2
		}
	}
	return string(b)
}

// RedactRef hides the address of a 4097 reference for messages and logs.
func RedactRef(ref string) string {
	parts := strings.SplitN(ref, ":", 12)
	if !streamHolder(parts) || parts[10] == "" || parts[0] == "8193" || parts[0] == "8739" {
		return ref
	}
	return strings.Join(parts[:10], ":") + ":<stream>"
}

// Kinds of internet stream (StreamKind).
const (
	StreamIPTV    = "iptv"    // a plain stream address: any receiver plays it
	StreamNetcast = "netcast" // an entry of the Gemini Netcast plugin
)

// StreamKind tells whether a service reference of a bouquet entry is an
// internet stream rather than a channel with a tuner: a 4097 (or 8193, 8739)
// reference with a stream address, or one of Netcast's placeholders. For a
// Netcast entry that names its source (`netcastserver_<id>://…`) source is the
// id. A recording played from the disk (a path or file:// address) is not an
// internet stream. kind is "" for everything else.
func StreamKind(ref string) (kind, source string) {
	parts := strings.SplitN(ref, ":", 12)
	if !streamHolder(parts) {
		return "", ""
	}
	tail := strings.ToLower(parts[10])
	switch {
	case tail == "":
		return "", ""
	case tail == "none":
		return StreamNetcast, ""
	case strings.HasPrefix(tail, "/"), strings.HasPrefix(tail, "%2f"), strings.HasPrefix(tail, "file%3a"):
		return "", ""
	case strings.HasPrefix(tail, "netcastserver_"):
		id := tail[len("netcastserver_"):]
		if i := strings.Index(id, "%3a"); i >= 0 {
			id = id[:i]
		}
		return StreamNetcast, id
	}
	return StreamIPTV, ""
}

// CleanText is what a name or group from somebody else's list is shown as: no
// control characters, and the HTML entities some lists carry ("Crime &amp;
// Mystery" from Rakuten's list) turned into the text they stand for. Only a
// name with both an "&" and a ";" is looked at, so "AT&T" or "R&B" stay as
// they are.
func CleanText(s string) string {
	s = stripControl(s)
	if strings.Contains(s, "&") && strings.Contains(s, ";") {
		s = stripControl(html.UnescapeString(s))
	}
	return s
}

// stripControl drops control characters (tab and carriage return included)
// and trims what is left.
func stripControl(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// vavooProxyMark is what every Vavoo entry of a bouquet carries in its stream
// address: the addon's proxy on the box (internal/vavooproxy).
const vavooProxyMark = "127.0.0.1:4323/vavoo"

// ViaVavoo tells whether an entry plays through the Vavoo proxy, so the proxy
// has to be running for it to play at the TV. The address is percent-encoded
// in a reference ("http%3a//127.0.0.1%3a4323/vavoo?url=…").
func ViaVavoo(ref string) bool {
	if kind, _ := StreamKind(ref); kind == "" {
		return false
	}
	tail := strings.ToLower(ref)
	if i := strings.Index(tail, "%3a//"); i >= 0 {
		tail = tail[i+len("%3a//"):]
	} else if i := strings.Index(tail, "://"); i >= 0 {
		tail = tail[i+3:]
	}
	tail = strings.Replace(tail, "%3a", ":", 1)
	return strings.HasPrefix(tail, vavooProxyMark)
}

// Stream types a hand-made stream may have: 4097 (the gstreamer player, the
// default) and 1 (a plain transport stream). Netcast's own types (8193, 8739)
// are never made here.
const (
	TypeStream = 4097
	TypePlain  = 1
)

// ValidIdent reports whether s is the first ten fields of a reference of a
// hand-made stream: type 4097 or 1, flags, service type, sid, tsid, onid,
// namespace (hex, at most eight digits) and three zeros.
func ValidIdent(s string) bool {
	parts := strings.Split(s, ":")
	if len(parts) != 10 || (parts[0] != "4097" && parts[0] != "1") {
		return false
	}
	for i, f := range parts[1:] {
		if i >= 6 {
			if f != "0" {
				return false
			}
			continue
		}
		if f == "" || len(f) > 8 || strings.Trim(f, "0123456789abcdefABCDEF") != "" {
			return false
		}
	}
	return true
}

// StreamIdent is the identity part for a hand-made stream: the type, and with
// guideRef (a DVB service of the box, "1:0:19:283D:...") its identity so the
// box shows that channel's guide; ok is false for an unknown type or a
// guideRef that is not a DVB service.
func StreamIdent(typ int, guideRef string) (string, bool) {
	if typ != TypeStream && typ != TypePlain {
		return "", false
	}
	if guideRef == "" {
		return strconv.Itoa(typ) + ":0:1:0:0:0:0:0:0:0", true
	}
	tr, ok := TwinRef(guideRef, "")
	if !ok {
		return "", false
	}
	return strconv.Itoa(typ) + strings.TrimSuffix(strings.TrimPrefix(tr, "4097"), ":"), true
}

// StreamRef is the reference that is stored for a hand-made stream: the
// identity, the escaped address and the name, as the mock shows it.
func StreamRef(typ int, guideRef, streamURL, name string) (string, bool) {
	id, ok := StreamIdent(typ, guideRef)
	if !ok {
		return "", false
	}
	return id + ":" + escapeURL(streamURL) + ":" + name, true
}

// CheckStreamURL returns "" for an address enigma2 plays, else "scheme" or "invalid".
func CheckStreamURL(s string) string { return checkURL(s) }

// EscapeAddress writes a stream address the way a reference carries it.
func EscapeAddress(streamURL string) string { return escapeURL(streamURL) }

// unescapeAddress turns the escaped address of a reference back into the
// address ("%3a" is ":", "%25" is "%"), in one pass.
var addressUnescaper = strings.NewReplacer("%3a", ":", "%3A", ":", "%25", "%")

// UnescapeAddress is the reverse of EscapeAddress.
func UnescapeAddress(escaped string) string { return addressUnescaper.Replace(escaped) }
