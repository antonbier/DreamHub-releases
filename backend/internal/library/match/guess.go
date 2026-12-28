package match

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	yearRe     = regexp.MustCompile(`(\p{L}[\p{L}.\-]*),?\s+((?:19|20)\d\d)`)
	notAYear   = map[string]bool{"jahr": true, "jahre": true, "jahres": true, "year": true, "in": true, "im": true, "seit": true, "bis": true, "von": true, "um": true, "ab": true, "nach": true, "vor": true, "anno": true, "ende": true, "mitte": true, "anfang": true, "den": true, "dem": true}
	rangeRe    = regexp.MustCompile(`^-(?:19|20)\d\d\b`)
	dateBefore = regexp.MustCompile(`\d{1,2}\.\d{1,2}\.$`)
)

// GuessYear reads the production year out of a guide text: the year that
// follows a country or genre word ("Deutschland 2021", "Teenagerkomödie, USA
// 2007"). A year inside a date ("17.12.2024") is a rerun note and dropped; a
// year after "im Jahr", "seit" … is plot, not production. Two different
// candidates give no year. span is true for a range ("USA 2021-2025"): the
// first year is returned and the entry is a series.
func GuessYear(text string, now int) (year int, span bool) {
	found := map[int]bool{}
	first := 0
	for _, m := range yearRe.FindAllStringSubmatchIndex(text, -1) {
		word := strings.ToLower(text[m[2]:m[3]])
		y, _ := strconv.Atoi(text[m[4]:m[5]])
		if notAYear[word] || y > now+1 || dateBefore.MatchString(text[:m[4]]) {
			continue
		}
		rest := text[m[5]:]
		if len(rest) > 2 && rest[0] == '-' && rest[1] >= '0' && rest[1] <= '9' && rest[2] >= '0' && rest[2] <= '9' && !rangeRe.MatchString(rest) {
			continue // 2024-12-17, an ISO date
		}
		if rangeRe.MatchString(rest) || strings.HasPrefix(rest, "-") {
			span = true
		}
		if !found[y] {
			found[y] = true
			if first == 0 {
				first = y
			}
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	return first, span
}

var (
	seriesSign = regexp.MustCompile(`(?i)\bfolge\s+\d+|\bstaffel\b|\bepisode\b|\bepisode\s+\d+|\bseason\b`)
	filmSign   = regexp.MustCompile(`(?i)\b(spielfilm|tv-film|fernsehfilm|dokumentarfilm|film|thriller|horror|actionfilm|liebesfilm|kinofilm)\b|\p{L}*komödie`)
	glued      = regexp.MustCompile(`[a-zäöüß][A-ZÄÖÜ]\p{L}+,\s+[A-Z]`)
)

// GuessKind says what a recording probably is from its guide text: "series"
// when the text has an episode sign, a year range, a glued episode-title
// heading ("Die letzte KlappeFamilie, USA 2006") or a SerienRecorder marker
// matched its title; "film" for the words of a film; "" when unknown (the
// recording stays unmatched). Any guess is at best probable.
func GuessKind(text string, markerMatch bool) string {
	if markerMatch || seriesSign.MatchString(text) || glued.MatchString(text) {
		return "series"
	}
	if _, span := GuessYear(text, 3000); span {
		return "series"
	}
	if filmSign.MatchString(text) {
		return "film"
	}
	return ""
}

var (
	// The stamp the box puts before a recording's name: "20220712 2011 - RTLup - ".
	boxStamp   = regexp.MustCompile(`^\d{8}\s+\d{4}\s+-\s+.+?\s+-\s+`)
	epSxE      = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*E(\d{1,3})\b`)
	epNxM      = regexp.MustCompile(`\b(\d{1,2})x(\d{2,3})\b`)
	epSeason   = regexp.MustCompile(`(?i)\b(?:staffel|season)\s+(\d{1,2})\b`)
	epSeasonDe = regexp.MustCompile(`(?i)\b(\d{1,2})\.\s*staffel\b`)
	epNumber   = regexp.MustCompile(`(?i)\b(?:folge|episode)\s+(\d{1,3})\b`)
)

// SeriesOfTitle is the series name of a title that names its own episode
// ("Sing deinen Song - S13E08 - Dein Cousin" is "Sing deinen Song"): the
// words before an "S02E05" or "2x05", without the dash or colon joining them.
// ok is false when the title has no such mark or nothing stands before it.
func SeriesOfTitle(title string) (name string, ok bool) {
	loc := epSxE.FindStringIndex(title)
	if l := epNxM.FindStringIndex(title); loc == nil || (l != nil && l[0] < loc[0]) {
		loc = l
	}
	if loc == nil {
		return "", false
	}
	name = strings.TrimRight(strings.TrimSpace(title[:loc[0]]), " -–—:·|")
	// The box's own date, time and channel are not part of the series' name.
	if m := boxStamp.FindString(name); m != "" && len(m) < len(name) {
		name = name[len(m):]
	}
	name = strings.TrimSpace(name)
	return name, name != ""
}

// GuessEpisode reads the season and episode number a recording's guide text
// (or its title) names: "S02E05", "2x05", "Staffel 2, Folge 5", "Folge 5".
// A part that is not named is 0; an episode alone says nothing of its season,
// so a caller matches against a server only when both are known.
func GuessEpisode(texts ...string) (season, episode int) {
	for _, t := range texts {
		if m := epSxE.FindStringSubmatch(t); m != nil {
			return atoi(m[1]), atoi(m[2])
		}
		if m := epNxM.FindStringSubmatch(t); m != nil {
			return atoi(m[1]), atoi(m[2])
		}
	}
	for _, t := range texts {
		if m := epNumber.FindStringSubmatch(t); m != nil {
			episode = atoi(m[1])
		}
		if m := epSeason.FindStringSubmatch(t); m != nil {
			season = atoi(m[1])
		} else if m := epSeasonDe.FindStringSubmatch(t); m != nil {
			season = atoi(m[1])
		}
		if episode > 0 {
			return season, episode
		}
	}
	return season, 0
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// StripBoxStamp removes the stamp the box puts before a recording's name
// ("20230423 2115 - ORF1 HD - ") and a ".ts" ending, for a recording that
// has no title of its own and so is named by its file. Other titles are
// returned as they are.
func StripBoxStamp(title string) string {
	if m := boxStamp.FindString(title); m != "" && len(m) < len(title) {
		title = title[len(m):]
		title = strings.TrimSuffix(title, ".ts")
	}
	return strings.TrimSpace(title)
}
