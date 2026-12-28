package iptv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"
)

// Watch here (docs/IPTV_REWORK.md §6): an internet channel plays in the
// browser when the stream needs no conversion — HLS, a plain video file, an
// audio stream. The backend finds out what the address serves (Sniff) and
// relays the bytes (Open); it never converts anything, and the address, with
// whatever login it carries, stays here.

// Kinds a stream can be sniffed as (WatchResult.Kind).
const (
	WatchHLS   = "hls"   // an HLS playlist (hls.js, or the browser's own player)
	WatchVideo = "video" // MP4 / WebM / Ogg file or progressive stream
	WatchAudio = "audio" // MP3 / AAC / Ogg radio stream
	WatchTS    = "ts"    // MPEG-TS: DVB-style, the browser cannot play it as it is
	WatchOther = "other" // something else, or an HTML page
)

// Reasons a stream cannot play in the browser (WatchResult.Why).
const (
	WhyTS        = "ts"
	WhyEncrypted = "encrypted" // HLS with DRM / SAMPLE-AES
	WhyOther     = "other"
	WhyPlaylist  = "playlist" // a list of channels, not a stream
)

// WatchResult is what Sniff found out. Kind is set when the stream answered;
// Why names the reason the browser cannot play it, Probe how the server
// answered when it did not.
type WatchResult struct {
	Kind  string
	Why   string
	Probe ProbeResult
}

// Playable reports whether the browser can be offered the stream.
func (r WatchResult) Playable() bool {
	return r.Why == "" && (r.Kind == WatchHLS || r.Kind == WatchVideo || r.Kind == WatchAudio)
}

// WatchHint says, without asking the server, whether the address could be
// something the browser plays: an http(s) address that does not name a kind
// the browser cannot play (.ts, .flv, .mpd). It only decides whether the
// "Watch here" button is shown; Sniff has the last word.
func WatchHint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".ts", ".flv", ".mpd", ".mkv", ".avi", ".wmv", ".asf":
		return false
	}
	return true
}

// Open starts a request for a stream through the fetcher's host rules and
// returns the answer with its body unread: no size cap and no overall time
// limit — the caller closes the body, or cancels ctx, when it is done.
func (f *Fetcher) Open(ctx context.Context, rawURL string, hdr http.Header) (*http.Response, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, &FetchError{Kind: KindInvalidURL}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	ua := f.UserAgent
	if ua == "" {
		ua = "DreamHub"
	}
	req.Header.Set("User-Agent", ua)
	f.httpClient() // builds both clients
	return f.streamClient.Do(req)
}

// Sniff asks a stream address what it serves, reading at most the first 4 KB:
// the content type and the first bytes decide. Nothing is converted or kept.
func (f *Fetcher) Sniff(ctx context.Context, rawURL string) WatchResult {
	resp, err := f.Open(ctx, rawURL, nil)
	if err != nil {
		var fe *FetchError
		switch {
		case errors.As(err, &fe) && fe.Kind == KindBlocked:
			return WatchResult{Probe: ProbeResult{Kind: ProbeBlocked}}
		case errors.As(err, &fe) && fe.Kind == KindInvalidURL:
			return WatchResult{Probe: ProbeResult{Kind: ProbeUnchecked}}
		}
		return WatchResult{Probe: ProbeResult{Kind: ProbeNoAnswer}}
	}
	defer resp.Body.Close()
	switch c := resp.StatusCode; {
	case c == http.StatusOK, c == http.StatusPartialContent:
	case c == http.StatusUnauthorized, c == http.StatusForbidden, c == http.StatusProxyAuthRequired:
		return WatchResult{Probe: ProbeResult{Kind: ProbeLogin, Status: c}}
	case c == http.StatusNotFound, c == http.StatusGone:
		return WatchResult{Probe: ProbeResult{Kind: ProbeGone, Status: c}}
	default:
		return WatchResult{Probe: ProbeResult{Kind: ProbeError, Status: c}}
	}
	head := make([]byte, 4096)
	n, _ := io.ReadFull(resp.Body, head)
	return sniffBytes(resp.Header.Get("Content-Type"), head[:n])
}

func sniffBytes(contentType string, head []byte) WatchResult {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	text := strings.TrimLeft(strings.TrimPrefix(string(head), "\xef\xbb\xbf"), " \t\r\n")
	ok := WatchResult{Probe: ProbeResult{Kind: ProbeOK}}
	switch {
	case strings.HasPrefix(text, "#EXTM3U") || strings.Contains(ct, "mpegurl"):
		if !strings.Contains(text, "#EXT-X-") {
			// A list of channels (or an empty reply), not a stream.
			ok.Kind, ok.Why = WatchOther, WhyPlaylist
			return ok
		}
		ok.Kind = WatchHLS
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, "#EXT-X-KEY") || strings.HasPrefix(l, "#EXT-X-SESSION-KEY") {
				if strings.Contains(l, "SAMPLE-AES") || strings.Contains(l, "KEYFORMAT=") && !strings.Contains(l, `KEYFORMAT="identity"`) {
					ok.Why = WhyEncrypted
				}
			}
		}
	case len(head) >= 12 && string(head[4:8]) == "ftyp", ct == "video/mp4", ct == "video/webm", ct == "video/ogg", ct == "video/x-m4v":
		ok.Kind = WatchVideo
	case strings.HasPrefix(ct, "audio/") && !strings.Contains(ct, "mpegurl"), ct == "application/ogg":
		ok.Kind = WatchAudio
	case ct == "video/mp2t" || ct == "video/mpeg" || (len(head) > 188 && head[0] == 0x47 && head[188] == 0x47):
		ok.Kind, ok.Why = WatchTS, WhyTS
	default:
		ok.Kind, ok.Why = WatchOther, WhyOther
	}
	return ok
}

// IsPlaylist peeks at a body to say whether it is an HLS/M3U text: the
// reader returned carries the peeked bytes along.
func IsPlaylist(body io.Reader) (bool, *bufio.Reader) {
	br := bufio.NewReaderSize(body, 4096)
	head, _ := br.Peek(7)
	return bytes.Equal(head, []byte("#EXTM3U")), br
}

// HostBlocked says whether the address leads to this box itself or another
// address the fetcher refuses (the stream would never open), from a quick
// lookup of its host: the sheet can leave "Watch here" out then. A lookup that
// fails or takes too long says false — the stream is asked for anyway.
func (f *Fetcher) HostBlocked(ctx context.Context, rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return f.blocked(ip)
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(c, "ip", u.Hostname())
	if err != nil {
		return false
	}
	for _, ip := range ips {
		if f.blocked(ip.Unmap()) {
			return true
		}
	}
	return false
}
