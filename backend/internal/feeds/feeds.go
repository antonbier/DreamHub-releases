// Package feeds writes the two standard files other players read: an M3U
// playlist and an XMLTV guide (docs/archive/PLAN_FEEDS.md, F1). It only formats; where
// the channels and the guide come from (a cache refreshed in the background,
// never the box on a request) is the caller's business.
//
// Everything is a pure function of its input, so the output can be compared
// with golden files.
package feeds

import (
	"fmt"
	"strings"
	"unicode"
)

// Entry is one line of a playlist: a channel in one group. A channel that is
// in two bouquets is two entries with the same Channel.ID and another Group.
type Entry struct {
	Channel Channel
	Group   string // group-title, usually the bouquet's name
}

// Channel is what a player needs to know about a channel.
type Channel struct {
	// ID is the channel's identity in both files (M3U tvg-id, XMLTV
	// <channel id>). It must not change when a channel is renamed; use
	// SafeID on the service reference (with the box in front for several boxes).
	ID     string
	Name   string
	Logo   string // absolute address a player can reach; empty for none
	Number int    // tvg-chno, 0 for none
	URL    string // the stream address (port 8001 of the box)
	// Radio marks a radio station (M3U radio="true"), so a player lists it
	// apart from TV. The guide does not tell them apart.
	Radio bool
}

// SafeID makes a service reference (or box and reference) usable as an XML
// and M3U identifier: letters, digits, '.' and '-' stay, ':' and '_' become
// '_', anything else becomes '~' and its code in hex. Two different input
// strings never give the same result.
func SafeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ':':
			b.WriteByte('_')
		case r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-'):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "~%x~", r)
		}
	}
	return b.String()
}

// clean turns line breaks and tabs into spaces (a new line would end an M3U
// line early), drops other control characters (XML 1.0 cannot hold them) and
// trims the ends.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r) || r == 0xFFFD:
			return -1
		}
		return r
	}, s))
}
