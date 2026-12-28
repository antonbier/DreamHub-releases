package feeds

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	episodeSxE  = regexp.MustCompile(`(?i)\bS(\d{1,2})\s?E(\d{1,5})\b`)
	episodeText = regexp.MustCompile(`(?i)\b(?:Staffel|Season|Stagione|Saison)\s+(\d{1,2})\W{1,4}(?:Folge|Episode|Episodio|Épisode|Ep\.?)\s+(\d{1,3})\b`)
	episodeSeq  = regexp.MustCompile(`(?i)\b(\d{1,2})\.\s*Staffel\W{1,4}Folge\s+(\d{1,3})\b`)
)

// absoluteFrom is the episode number from which an S00E marker counts as an
// absolute number (a daily soap) and not as a special: S00E01 stays unknown.
const absoluteFrom = 100

var recFileTitle = regexp.MustCompile(`^\d{8}\s+\d{4}\s+-\s+[^-]+?\s+-\s+(\S.*)$`)

// CleanRecTitle is the title of a recording whose title is its file name
// ("20220712 2011 - RTLup - Law & Order_ Special Victims Unit"): without the
// date, the time and the channel, "_ " (a colon the file system cannot hold)
// back to ": ". Any other title is returned as it was.
func CleanRecTitle(title string) string {
	m := recFileTitle.FindStringSubmatch(strings.TrimSpace(title))
	if m == nil {
		return title
	}
	return strings.ReplaceAll(strings.TrimSpace(m[1]), "_ ", ": ")
}

// ParseEpisode finds a season and episode number a broadcaster wrote into
// the title or the description: "S01E02", "S1 E2", "Staffel 1, Folge 2",
// "Season 1 Episode 2", "1. Staffel, Folge 2". It never guesses from a bare
// number ("Folge 2" alone, "(3)") because that may be a part of a film.
// ok is false when nothing was found.
func ParseEpisode(texts ...string) (season, episode int, ok bool) {
	for _, t := range texts {
		for _, re := range []*regexp.Regexp{episodeSxE, episodeText, episodeSeq} {
			if m := re.FindStringSubmatch(t); m != nil {
				s, _ := strconv.Atoi(m[1])
				e, _ := strconv.Atoi(m[2])
				if s == 0 && e >= absoluteFrom && re == episodeSxE {
					// A soap numbered absolutely (S00E8650): one season.
					return 1, e, true
				}
				if s > 0 && e > 0 {
					return s, e, true
				}
			}
		}
	}
	return 0, 0, false
}

// StripEpisode is a title without a season and episode marker
// ParseEpisode would find: what comes before the marker ("Bones s3e12 -
// Der Knochen" is "Bones"), or, for a title that starts with it, what comes
// after ("S01E02 Tatort" is "Tatort"). A title that is nothing but the
// marker stays as it was.
func StripEpisode(title string) string {
	const seps = " -–—:,|([/"
	for _, re := range []*regexp.Regexp{episodeSxE, episodeText, episodeSeq} {
		loc := re.FindStringIndex(title)
		if loc == nil {
			continue
		}
		if before := strings.TrimRight(title[:loc[0]], seps); strings.TrimSpace(before) != "" {
			return strings.Join(strings.Fields(before), " ")
		}
		if after := strings.Trim(title[loc[1]:], seps+")]"); after != "" {
			return strings.Join(strings.Fields(after), " ")
		}
		break
	}
	return strings.Join(strings.Fields(title), " ")
}
