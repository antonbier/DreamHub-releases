package feeds

import (
	"bytes"
	"strconv"
	"strings"
)

// PlaylistOptions are the file-wide settings of a playlist.
type PlaylistOptions struct {
	// GuideURL is written as url-tvg so a player finds the guide by itself.
	GuideURL string
}

// Playlist writes an extended M3U in the entries' order. An entry without a
// stream address is skipped (a player cannot do anything with it).
func Playlist(entries []Entry, opt PlaylistOptions) []byte {
	var b bytes.Buffer
	b.WriteString("#EXTM3U")
	if opt.GuideURL != "" {
		b.WriteString(` url-tvg="` + attr(opt.GuideURL) + `"`)
	}
	b.WriteByte('\n')
	for _, e := range entries {
		c := e.Channel
		if clean(c.URL) == "" {
			continue
		}
		name := clean(c.Name)
		b.WriteString("#EXTINF:-1")
		if c.ID != "" {
			b.WriteString(` tvg-id="` + attr(c.ID) + `"`)
		}
		b.WriteString(` tvg-name="` + attr(name) + `"`)
		if c.Logo != "" {
			b.WriteString(` tvg-logo="` + attr(c.Logo) + `"`)
		}
		if c.Number > 0 {
			b.WriteString(` tvg-chno="` + strconv.Itoa(c.Number) + `"`)
		}
		if g := clean(e.Group); g != "" {
			b.WriteString(` group-title="` + attr(g) + `"`)
		}
		if c.Radio {
			b.WriteString(` radio="true"`)
		}
		b.WriteString("," + name + "\n")
		b.WriteString(clean(c.URL) + "\n")
	}
	return b.Bytes()
}

// attr: M3U has no escaping inside an attribute, so a quote becomes an
// apostrophe.
func attr(s string) string {
	return strings.ReplaceAll(clean(s), `"`, "'")
}
