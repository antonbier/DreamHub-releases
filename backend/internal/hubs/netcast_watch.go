package hubs

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

// Watch here (docs/IPTV_REWORK.md §6): an internet channel plays in the
// browser when the stream needs no conversion. channelWatch asks the stream
// what it serves (HLS, a video file, an audio stream) and, if the browser can
// play that, hands back a relay address under a ticket. The relay is a public
// route — a <video> element cannot send the login — so the ticket is the
// key: 128 random bits, bound to this one stream, gone after a few idle
// minutes. The stream's own address, and any login in it, never reaches the
// browser; an HLS playlist is rewritten so that every segment, key and
// sub-playlist comes back through the ticket too. Every request goes through
// the fetcher's host rules. Nothing is converted, kept or written.

const (
	watchTicketIdle   = 10 * time.Minute
	watchTicketsMax   = 32
	watchURLsMax      = 8192    // addresses one ticket may name (a live playlist keeps adding)
	watchPlaylistMax  = 2 << 20 // largest playlist rewritten
	watchSniffTimeout = 10 * time.Second
)

type watchTicket struct {
	urls []string       // 0 is the stream itself; the rest were named by its playlists
	idx  map[string]int // address → index in urls
	seen time.Time
}

type watchTickets struct {
	mu sync.Mutex
	m  map[string]*watchTicket
}

func (c *watchTickets) mint(rawURL string, now time.Time) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*watchTicket{}
	}
	for k, t := range c.m {
		if now.Sub(t.seen) > watchTicketIdle {
			delete(c.m, k)
		}
	}
	for len(c.m) >= watchTicketsMax {
		oldest, at := "", now
		for k, t := range c.m {
			if oldest == "" || t.seen.Before(at) {
				oldest, at = k, t.seen
			}
		}
		delete(c.m, oldest)
	}
	c.m[id] = &watchTicket{urls: []string{rawURL}, idx: map[string]int{rawURL: 0}, seen: now}
	return id
}

// resolve returns the address behind index n of a ticket and keeps it alive.
func (c *watchTickets) resolve(id string, n int, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.m[id]
	if !ok || now.Sub(t.seen) > watchTicketIdle || n < 0 || n >= len(t.urls) {
		return "", false
	}
	t.seen = now
	return t.urls[n], true
}

// name registers an address named by a playlist and returns its index.
func (c *watchTickets) name(id, abs string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.m[id]
	if !ok {
		return 0, false
	}
	if n, ok := t.idx[abs]; ok {
		return n, true
	}
	if len(t.urls) >= watchURLsMax {
		return 0, false
	}
	t.urls = append(t.urls, abs)
	t.idx[abs] = len(t.urls) - 1
	return len(t.urls) - 1, true
}

const watchPath = "/api/v1/netcast/watch/"

// channelWatch: POST {provider, channel, variant?} → {playable, kind, url} or
// {playable: false, why}. why is one of ts, encrypted, playlist, other (the
// browser cannot play what the stream serves) or login, gone, unreachable,
// blocked, unchecked, error (the stream does not answer).
func (h *Netcast) channelWatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Variant  int    `json:"variant"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel"}`)
		return
	}
	e, ok := h.entryOf(r.Context(), body.Provider, body.Channel)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
		return
	}
	addr := e.URL
	if body.Variant > 0 {
		if body.Variant >= len(e.Alts) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown stream")
			return
		}
		addr = e.Alts[body.Variant].URL
	}
	c, cancel := context.WithTimeout(r.Context(), watchSniffTimeout)
	defer cancel()
	res := h.Channels.fetcher().Sniff(c, addr)
	if !res.Playable() {
		why := res.Why
		if why == "" {
			why = res.Probe.Kind
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"playable": false, "why": why})
		return
	}
	id := h.watch.mint(addr, h.Channels.now())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"playable": true, "kind": res.Kind, "url": watchPath + id + "/0"})
}

var watchURIAttr = regexp.MustCompile(`URI="([^"]*)"`)

// Relay: GET /api/v1/netcast/watch/{ticket}/{n} (a public route; the ticket is
// the key) streams what the ticket's n-th address serves. A playlist comes
// back rewritten, everything else as it is, Range passed on for video files.
func (h *Netcast) Relay(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such stream")
		return
	}
	id := r.PathValue("ticket")
	addr, ok := h.watch.resolve(id, n, h.Channels.now())
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such stream")
		return
	}
	hdr := http.Header{}
	if rg := r.Header.Get("Range"); rg != "" {
		hdr.Set("Range", rg)
	}
	resp, err := h.Channels.fetcher().Open(r.Context(), addr, hdr)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "stream_unreachable", "the stream does not answer")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		httpx.WriteError(w, r, http.StatusBadGateway, "stream_unreachable", "the stream does not answer")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	isList, br := iptv.IsPlaylist(resp.Body)
	if isList {
		raw, err := io.ReadAll(io.LimitReader(br, watchPlaylistMax))
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "stream_unreachable", "the stream does not answer")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, h.rewritePlaylist(id, resp.Request.URL, string(raw)))
		return
	}
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	copyFlushing(w, br, make([]byte, 64*1024))
}

// rewritePlaylist points every address a playlist names (segments, keys,
// sub-playlists, init maps) at the ticket, resolved against the playlist's own
// address. An address the ticket cannot take (not http(s), too many) is
// dropped, which makes the player stop rather than leave the relay.
func (h *Netcast) rewritePlaylist(id string, base *url.URL, text string) string {
	point := func(ref string) (string, bool) {
		u, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return "", false
		}
		u.Fragment = ""
		n, ok := h.watch.name(id, u.String())
		if !ok {
			return "", false
		}
		return strconv.Itoa(n), true
	}
	var out strings.Builder
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), watchPlaylistMax)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, "#"):
			line = watchURIAttr.ReplaceAllStringFunc(line, func(m string) string {
				if p, ok := point(m[len(`URI="`) : len(m)-1]); ok {
					return `URI="` + p + `"`
				}
				return `URI=""`
			})
		default:
			p, ok := point(line)
			if !ok {
				continue
			}
			line = p
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}
