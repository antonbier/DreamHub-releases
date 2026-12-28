package iptv

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// icyMetaMax is the largest metadata interval accepted: servers use 8000 to
// 32768 bytes of audio between two blocks, so this is a generous cut-off.
const icyMetaMax = 65536

// StreamTitle asks an http(s) radio stream which title it plays now (ICY
// metadata, docs/IPTV_REWORK.md §2): the request carries Icy-MetaData: 1, the
// server then puts a metadata block after every icy-metaint bytes of audio,
// and the first block holds StreamTitle='…'. The stream is read only up to
// that block and closed; it goes through the fetcher's host rules like every
// other request. "" and no error: the stream sends no title. The caller sets
// the time limit with ctx.
func (f *Fetcher) StreamTitle(ctx context.Context, rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("iptv: not an http(s) stream")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	ua := f.UserAgent
	if ua == "" {
		ua = "DreamHub"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Icy-MetaData", "1")
	resp, err := f.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("iptv: stream answers " + strconv.Itoa(resp.StatusCode))
	}
	every, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Icy-Metaint")))
	if err != nil || every <= 0 || every > icyMetaMax {
		return "", nil
	}
	if _, err := io.CopyN(io.Discard, resp.Body, int64(every)); err != nil {
		return "", err
	}
	var n [1]byte
	if _, err := io.ReadFull(resp.Body, n[:]); err != nil {
		return "", err
	}
	if n[0] == 0 {
		return "", nil
	}
	block := make([]byte, int(n[0])*16)
	if _, err := io.ReadFull(resp.Body, block); err != nil {
		return "", err
	}
	return ParseStreamTitle(string(block)), nil
}

// ParseStreamTitle takes the title out of an ICY metadata block
// ("StreamTitle='Artist - Song';StreamUrl=”;"). The title ends at the first
// "';" so a title with an apostrophe in it survives.
func ParseStreamTitle(block string) string {
	block = strings.TrimRight(block, "\x00")
	const key = "StreamTitle='"
	i := strings.Index(block, key)
	if i < 0 {
		return ""
	}
	rest := block[i+len(key):]
	end := strings.Index(rest, "';")
	if end < 0 {
		end = strings.LastIndex(rest, "'")
	}
	if end < 0 {
		end = len(rest)
	}
	title := strings.TrimSpace(strings.ToValidUTF8(rest[:end], ""))
	if r := []rune(title); len(r) > 160 {
		title = string(r[:160])
	}
	return title
}
