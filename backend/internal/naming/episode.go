package naming

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// Recognising the episode of a series recording (docs/RENAME_PLAN.md, R2):
// the recording is held against the season list a database (TMDB, TVmaze)
// gave for the show. The functions here are pure — the lookups that fetch the
// list live in internal/hubs.
//
// Only an exact or a clear match fills season and episode. Anything else
// gives no match, and the candidates it came close to, so the person can pick.

// EpisodeInfo is one episode of a show's season list.
type EpisodeInfo struct {
	Season  int
	Number  int
	Name    string
	AirDate string // YYYY-MM-DD, the first broadcast; "" when unknown
	// Overview and Still (a TMDB picture path) are what a library page shows
	// of an episode; empty when the source has none.
	Overview string
	Still    string
}

// Recording is what the box knows of a recording, to match with.
type Recording struct {
	Title       string    // the broadcast title, as in .ts.meta
	Description string    // the guide text
	Aired       time.Time // the broadcast's day (in the box's zone); zero when unknown
}

// MatchLevel says how a recording was matched to an episode.
type MatchLevel string

const (
	MatchNone  MatchLevel = ""      // nothing certain
	MatchExact MatchLevel = "exact" // the guide names the episode: its title, or its season and number
	MatchClear MatchLevel = "clear" // one episode fits a clue: "Folge 7", the broadcast day, the title in the text
)

// Why a match was made.
const (
	ReasonTitle  = "title"  // the episode title is in the guide text
	ReasonNumber = "number" // "Folge 7" / "Staffel 2, Folge 7"
	ReasonDate   = "date"   // the broadcast day is the episode's air date
)

// EpisodeMatch is the result of MatchEpisode.
type EpisodeMatch struct {
	Level   MatchLevel
	Reason  string
	Episode EpisodeInfo
	// Candidates are the episodes that fit a clue but not alone (at most
	// maxEpisodeCandidates); empty on a match.
	Candidates []EpisodeInfo
}

const maxEpisodeCandidates = 5

var (
	// "Staffel 2, Folge 7", "Season 2 Episode 7", "S2 F7".
	seasonNumberRe = regexp.MustCompile(`(?i)\b(?:staffel|season|st\.)\s*(\d{1,4})\D{1,12}?(?:folge|episode|ep\.|f)\s*(\d{1,5})\b`)
	// "Folge 7", "Episode 7", "Ep. 7". Not "Teil 2": that is the part of a
	// two-part story ("Der Fall, Teil 2"), not the episode's number.
	numberRe = regexp.MustCompile(`(?i)\b(?:folge|episode|ep\.)\s*(\d{1,5})\b`)
	// An episode title that says nothing: "Folge 7", "Episode 12".
	genericNameRe = regexp.MustCompile(`^(folge|episode|teil|part|ep)? ?\d+$`)
)

// MatchEpisode finds rec's episode among eps. show is the series title the
// recording carries (stripped from the front of a title like "Tatort:
// Borowski und das Haus am Meer"). The clues, strongest first:
//
//  1. the guide gives season and number ("Staffel 2, Folge 7"), or its episode
//     title is the recording's subtitle — exact;
//  2. the episode title is in the guide text — clear, when only one is;
//  3. "Folge 7" — clear, when one episode has that number (or one of them aired
//     the day of the broadcast);
//  4. the broadcast day is one episode's air date — clear, when only one is.
//
// A repeat of an old episode matches by 1–3 only; a date that fits no episode
// (or two) leaves it unmatched rather than guessed.
func MatchEpisode(show string, rec Recording, eps []EpisodeInfo) EpisodeMatch {
	if len(eps) == 0 {
		return EpisodeMatch{}
	}
	day := ""
	if !rec.Aired.IsZero() {
		day = rec.Aired.Format("2006-01-02")
	}
	text := titles.Normalize(rec.Title + " " + rec.Description)

	// 1a. Season and number in the text.
	for _, s := range []string{rec.Description, rec.Title} {
		if m := seasonNumberRe.FindStringSubmatch(s); m != nil {
			season, _ := strconv.Atoi(m[1])
			number, _ := strconv.Atoi(m[2])
			if found := pick(eps, func(e EpisodeInfo) bool { return e.Season == season && e.Number == number }); len(found) == 1 {
				return EpisodeMatch{Level: MatchExact, Reason: ReasonNumber, Episode: found[0]}
			}
		}
	}

	// 1b. The subtitle (or the first sentence of the text) is the episode title.
	subs := subtitles(show, rec)
	if len(subs) > 0 {
		found := pick(eps, func(e EpisodeInfo) bool {
			n := titles.Normalize(e.Name)
			return n != "" && !genericName(n) && contains(subs, n)
		})
		if len(found) == 1 {
			return EpisodeMatch{Level: MatchExact, Reason: ReasonTitle, Episode: found[0]}
		}
		if len(found) > 1 {
			return EpisodeMatch{Candidates: capped(found, day)}
		}
	}

	// 2. The title somewhere in the guide text.
	if found := pick(eps, func(e EpisodeInfo) bool {
		n := titles.Normalize(e.Name)
		return len(n) >= 8 && !genericName(n) && strings.Contains(" "+text+" ", " "+n+" ")
	}); len(found) == 1 {
		return EpisodeMatch{Level: MatchClear, Reason: ReasonTitle, Episode: found[0]}
	} else if len(found) > 1 {
		return EpisodeMatch{Candidates: capped(found, day)}
	}

	// 3. "Folge 7".
	for _, s := range []string{rec.Description, rec.Title} {
		m := numberRe.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		number, _ := strconv.Atoi(m[1])
		found := pick(eps, func(e EpisodeInfo) bool { return e.Number == number })
		if len(found) == 1 {
			return EpisodeMatch{Level: MatchClear, Reason: ReasonNumber, Episode: found[0]}
		}
		if len(found) > 1 {
			// The same number in several seasons: the one that aired that day.
			if day != "" {
				if on := pick(found, func(e EpisodeInfo) bool { return e.AirDate == day }); len(on) == 1 {
					return EpisodeMatch{Level: MatchClear, Reason: ReasonNumber, Episode: on[0]}
				}
			}
			return EpisodeMatch{Candidates: capped(found, day)}
		}
	}

	// 4. The broadcast day.
	if day != "" {
		found := pick(eps, func(e EpisodeInfo) bool { return e.AirDate == day })
		if len(found) == 1 {
			return EpisodeMatch{Level: MatchClear, Reason: ReasonDate, Episode: found[0]}
		}
		if len(found) > 1 { // a double episode, or two on one day
			return EpisodeMatch{Candidates: capped(found, day)}
		}
	}
	return EpisodeMatch{}
}

// subtitles are the normalized strings an episode title is looked for as a
// whole: the title without the show's name, and the guide text's first
// sentence.
func subtitles(show string, rec Recording) []string {
	var out []string
	add := func(s string) {
		if n := titles.Normalize(s); n != "" {
			out = append(out, n)
		}
	}
	title := titles.Normalize(rec.Title)
	if sh := titles.Normalize(show); sh != "" && strings.HasPrefix(title, sh+" ") {
		add(strings.TrimPrefix(title, sh+" "))
	}
	if i := strings.IndexAny(rec.Description, ".\n"); i > 0 {
		add(rec.Description[:i])
	} else {
		add(rec.Description)
	}
	return out
}

func genericName(normalized string) bool { return genericNameRe.MatchString(normalized) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func pick(eps []EpisodeInfo, keep func(EpisodeInfo) bool) []EpisodeInfo {
	var out []EpisodeInfo
	for _, e := range eps {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}

// capped orders candidates by how close their air date is to the broadcast
// day (undated last) and keeps the first few.
func capped(found []EpisodeInfo, day string) []EpisodeInfo {
	out := append([]EpisodeInfo(nil), found...)
	dist := func(e EpisodeInfo) float64 {
		a, err1 := time.Parse("2006-01-02", e.AirDate)
		b, err2 := time.Parse("2006-01-02", day)
		if err1 != nil || err2 != nil {
			return 1e12
		}
		d := a.Sub(b).Hours()
		if d < 0 {
			d = -d
		}
		return d
	}
	sort.SliceStable(out, func(i, j int) bool {
		if di, dj := dist(out[i]), dist(out[j]); di != dj {
			return di < dj
		}
		if out[i].Season != out[j].Season {
			return out[i].Season < out[j].Season
		}
		return out[i].Number < out[j].Number
	})
	if len(out) > maxEpisodeCandidates {
		out = out[:maxEpisodeCandidates]
	}
	return out
}
