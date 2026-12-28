package iptv

import (
	"regexp"
	"strings"
)

// Adult groups (docs/archive/IPTV_PLAN.md, decision 12): a display choice that the
// backend enforces — a profile that may not see them gets answers without
// them. Providers have no flag for it, so it is the group's name (and, for a
// list that puts everything in one group, a channel's name) that is read. The
// words are those playlists really use; a false positive costs a click (an
// admin allows the profile), a miss costs more, so the match errs wide.
var adultWords = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(xxx|porn|porno|pornos|pornographie|pornstar|pornstars|adult|adults|adulto|adulti|erotic|erotik|erotica|erotico|erotici|hentai|playboy|hustler|penthouse|brazzers|sexy|sex|sexo|nsfw|18\+|\+18|r18|xxx18)([^\p{L}\p{N}]|$)`)

// IsAdultGroup says whether a group's name marks adult content.
func IsAdultGroup(name string) bool {
	return adultWords.MatchString(strings.TrimSpace(name))
}

// IsAdultChannel says whether a channel is adult content: its group is, or its
// own name plainly is.
func IsAdultChannel(group, name string) bool {
	return IsAdultGroup(group) || IsAdultGroup(name)
}
