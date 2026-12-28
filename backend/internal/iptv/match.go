package iptv

import (
	"sort"
	"strings"
	"unicode"
)

// The same channel is often in several sources (Das Erste from three lists).
// The page shows it once in search, "All" and folders, with "from 3 sources"
// (docs/IPTV_REWORK.md, "Browsing"). Two entries are the same channel when they
// have the same guide id; an entry with no guide id joins the channel its
// normalised name belongs to, but only when that is unambiguous. A radio
// station is never a television channel. A person can split a wrong match.

// foldLatin maps the accented letters lists use to the plain ones.
var foldLatin = strings.NewReplacer(
	"ä", "a", "à", "a", "á", "a", "â", "a", "ã", "a", "å", "a", "ö", "o", "ò", "o", "ó", "o", "ô", "o", "õ", "o",
	"ü", "u", "ù", "u", "ú", "u", "û", "u", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i",
	"ç", "c", "ñ", "n", "ß", "ss", "ý", "y", "ÿ", "y")

// qualityTags: words at the end of a name that say how a stream looks, not
// which channel it is.
var qualityTags = map[string]bool{"hd": true, "fhd": true, "uhd": true, "sd": true, "4k": true, "hevc": true, "h265": true, "1080p": true, "720p": true}

// NormalizeName is a channel name reduced to what identifies it: lower case,
// accents and punctuation gone, white space collapsed, quality words at the
// end dropped. Digits stay: "Hafen News 2" is another channel than "Hafen News".
func NormalizeName(name string) string {
	s := foldLatin.Replace(strings.ToLower(name))
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for len(words) > 1 && qualityTags[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// Candidate is one entry of one source as the matching sees it. Ref identifies
// it ("<provider>\x00<channel>"); the matching never looks inside.
type Candidate struct {
	Ref     string
	Name    string
	GuideID string
	Radio   bool
}

// SameChannel groups candidates that are the same channel. Each group holds
// the indexes into cands, in the order of cands; groups come in the order of
// their first member. split reports an entry a person has taken out of its
// group: it stays alone.
func SameChannel(cands []Candidate, split func(ref string) bool) [][]int {
	group := make([]int, len(cands)) // group number per candidate; -1 while undecided
	var members [][]int
	var ids []string // the guide id of a group, "" for one without
	join := func(g, i int) {
		group[i] = g
		members[g] = append(members[g], i)
	}
	newGroup := func(i int, id string) {
		members = append(members, nil)
		ids = append(ids, id)
		join(len(members)-1, i)
	}
	byID := map[string]int{}
	for i, c := range cands {
		group[i] = -1
		if split != nil && split(c.Ref) {
			newGroup(i, "")
			continue
		}
		if id := idKey(c); id != "" {
			if g, ok := byID[id]; ok {
				join(g, i)
			} else {
				byID[id] = len(members)
				newGroup(i, id)
			}
		}
	}
	// What has no guide id joins the group its name belongs to, if exactly
	// one group with that name has an id (or, with no such group, an earlier
	// entry with the same name and no id).
	byName := map[string][]int{} // name key → groups that hold it
	nameKey := func(c Candidate) string {
		k := NormalizeName(c.Name)
		if c.Radio {
			k = "radio:" + k
		}
		return k
	}
	for g, m := range members {
		seen := map[string]bool{}
		for _, i := range m {
			k := nameKey(cands[i])
			if k != "" && !seen[k] && ids[g] != "" {
				seen[k] = true
				byName[k] = append(byName[k], g)
			}
		}
	}
	bare := map[string]int{} // name key → the group of the first id-less entry
	for i, c := range cands {
		if group[i] >= 0 {
			continue
		}
		k := nameKey(c)
		if k == "" || k == "radio:" {
			newGroup(i, "")
			continue
		}
		if gs := byName[k]; len(gs) == 1 {
			join(gs[0], i)
		} else if len(gs) == 0 {
			if g, ok := bare[k]; ok {
				join(g, i)
			} else {
				bare[k] = len(members)
				newGroup(i, "")
			}
		} else {
			newGroup(i, "") // two channels with this name: do not guess
		}
	}
	for _, m := range members {
		sort.Ints(m)
	}
	sort.SliceStable(members, func(a, b int) bool { return members[a][0] < members[b][0] })
	return members
}

// idKey: a guide id as a key; radio and television never share one.
func idKey(c Candidate) string {
	id := strings.ToLower(strings.TrimSpace(c.GuideID))
	if id == "" {
		return ""
	}
	if c.Radio {
		return "radio:" + id
	}
	return id
}
