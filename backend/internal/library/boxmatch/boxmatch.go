// Package boxmatch turns the recordings of one box into library entries
// (docs/LIBRARY_MODEL.md, "Title key and matching", parts 5 and 6).
//
// A recording has no stored kind, year or id. Both kind and year are guessed
// from the guide text the box saved with it, so a recording is at best a
// *probable* entry: it never carries an id into the index, never joins a
// title on a server by itself (only a sure id or the person's correction
// merges), and a recording whose kind cannot be told stays unmatched — it is
// then only under *Recordings*. The package is pure: no database, no clock,
// no network; a lookup (TMDB) and the series markers are passed in.
package boxmatch

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/match"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// Recording is what the box knows about one recording file.
type Recording struct {
	Path   string
	Folder string // with a trailing slash
	Title  string // the .ts.meta title (never the file name when a title exists)
	Text   string // the short guide text (e2description): genre, country, year, an episode sign
	More   string // the extended text (the plot): only a last resort for the kind, never for the year
	// Short is the broadcast's short text from its .eit, given only for a recording whose .meta has no guide text
	// (an import, a recording made without one): a last look for a film's genre, country and year, never more.
	Short    string
	Time     int64 // UTC seconds, from the meta file
	Size     int64
	Duration time.Duration // 0 = unknown
	// Resume is where the box's own player stopped (its cut list), 0 = never
	// played or not read. Length is the recording's length when the box knows it.
	Resume time.Duration
	Length time.Duration
}

// Candidate is one title a lookup knows.
type Candidate struct {
	Title   string
	Year    int
	Runtime time.Duration // 0 = unknown
	IDs     []string
	Poster  string // the picture's path at the database; "" = none
}

// Lookup finds the titles that carry a name (and, when the year is known,
// that year). It may be nil: films without a year then stay unmatched.
type Lookup interface {
	Find(ctx context.Context, kind, title string, year int) ([]Candidate, error)
}

// PosterLookup is what a Lookup may also be: it names a picture for an entry
// (a film or a series, by its name). A picture is only shown, it never makes
// two titles one.
type PosterLookup interface {
	Poster(ctx context.Context, kind, title string, year int) string
}

// Options are what the matcher is given besides the recordings.
type Options struct {
	Year    int      // the current year (a guessed year must not lie beyond the next one)
	Markers []string // the series SerienRecorder records, by name
	Lookup  Lookup
}

// Certainty of an entry. Only probable entries are listed in the library;
// nothing here is ever sure.
const (
	Probable = "probable"
)

// How an entry was recognised (Entry.Via).
const (
	ViaMarker = "marker" // a SerienRecorder marker names the series
	ViaText   = "text"   // the guide text says so (an episode sign, a year range, a year after a country)
	ViaLookup = "lookup" // one candidate of the lookup, by title and runtime
)

// Entry is one title of the box: a film, or a series with its recordings.
type Entry struct {
	Ref       string // stable: the same title and year always give the same ref
	Kind      string // film | series
	Title     string
	Year      int
	Time      int64 // the newest recording
	Files     int
	Size      int64
	Folder    string // the folder of the newest recording
	Certainty string
	Via       string
	IDs       []string // from the lookup; shown, never used as a key
	// Recs are the recordings of the entry, newest first: what a box page and
	// the episode boxes of a joined series show.
	Recs   []Rec
	Poster string // a picture path of the lookup's database; "" = none
}

// Rec is one recording of an entry. Season and Episode are 0 where the guide
// text names none.
type Rec struct {
	Path     string
	Title    string
	Text     string
	Time     int64
	Size     int64
	Duration time.Duration
	Season   int
	Episode  int
	Resume   time.Duration
	Length   time.Duration
}

// Why a recording is in no entry.
const (
	ReasonStub     = "stub"      // a short copy next to a longer one of the same title
	ReasonNoTitle  = "no_title"  // nothing to match by ("=", "???")
	ReasonUnknown  = "unknown"   // the guide text shows neither a film nor a series (news, shows, sport …)
	ReasonFilmOpen = "film_open" // a film without a year that the lookup could not settle
)

// Left is one recording that is in no entry, and why. The list is bounded
// (MaxLeft): it is for a screen, the counts in Result stay exact.
type Left struct {
	Path   string
	Folder string
	Title  string
	Time   int64
	Reason string
}

// MaxLeft bounds Result.Left.
const MaxLeft = 500

// Result is what a box gives the library.
type Result struct {
	Entries []Entry
	// Recordings is how many files were looked at, Unmatched how many of
	// them are in no entry (kind unknown, a film without a year, a stub).
	Recordings int
	Unmatched  int
	// Reasons splits Unmatched by why (the Reason… constants), so the
	// screen can say what is left and what would recognise more.
	Reasons map[string]int
	// Left names the recordings counted in Unmatched, newest first (at most MaxLeft).
	Left []Left
}

// stubLimit: a recording shorter than this next to another of the same title
// is a cut-off start, not a copy.
const stubLimit = 5 * time.Minute

// Ref is the stable name of an entry.
func Ref(kind, title string, year int) string {
	h := sha1.Sum([]byte(kind + "|" + titles.Normalize(title) + "|" + itoa(year)))
	return "rec-" + hex.EncodeToString(h[:6])
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

type verdict struct {
	kind   string
	year   int
	via    string
	ids    []string
	title  string
	poster string
}

// Build groups the recordings into entries. Order of the input does not
// matter; the entries come newest first.
func Build(ctx context.Context, recs []Recording, o Options) Result {
	now := o.Year
	if now == 0 {
		now = time.Now().UTC().Year()
	}
	// A box that does not know a recording's time says -1 (found on a Basic box: "1 Jan");
	// 0 is how this package says unknown.
	recs = slices.Clone(recs)
	for i := range recs {
		if recs[i].Time < 0 {
			recs[i].Time = 0
		}
	}
	markers := map[string]string{} // normalised name -> the marker's own name
	for _, m := range o.Markers {
		if n := titles.Normalize(m); n != "" {
			markers[n] = strings.TrimSpace(m)
		}
	}
	// A short recording next to another of the same title is a stub.
	byTitle := map[string][]int{}
	for i, r := range recs {
		n := titles.Normalize(r.Title)
		byTitle[n] = append(byTitle[n], i)
	}
	stub := map[int]bool{}
	for _, idx := range byTitle {
		if len(idx) < 2 {
			continue
		}
		for _, i := range idx {
			if d := recs[i].Duration; d > 0 && d < stubLimit {
				stub[i] = true
			}
		}
	}

	res := Result{Recordings: len(recs), Reasons: map[string]int{}}
	entries := map[string]*Entry{}
	left := func(r Recording, why string) {
		res.Unmatched++
		res.Reasons[why]++
		res.Left = append(res.Left, Left{Path: r.Path, Folder: r.Folder, Title: r.Title, Time: r.Time, Reason: why})
	}
	for i, r := range recs {
		if stub[i] {
			left(r, ReasonStub)
			continue
		}
		v, why := judge(ctx, r, markers, now, o.Lookup)
		if why != "" {
			left(r, why)
			continue
		}
		ref := Ref(v.kind, v.title, v.year)
		e := entries[ref]
		if e == nil {
			e = &Entry{Ref: ref, Kind: v.kind, Title: v.title, Year: v.year, Certainty: Probable, Via: v.via, IDs: v.ids, Poster: v.poster}
			entries[ref] = e
		}
		e.Files++
		e.Size += r.Size
		rec := Rec{Path: r.Path, Title: r.Title, Text: r.Text, Time: r.Time, Size: r.Size, Duration: r.Duration, Resume: r.Resume, Length: r.Length}
		if v.kind == "series" {
			rec.Season, rec.Episode = match.GuessEpisode(r.Text, r.Title, r.Path)
		}
		e.Recs = append(e.Recs, rec)
		if r.Time >= e.Time {
			e.Time, e.Folder = r.Time, r.Folder
		}
	}
	sort.SliceStable(res.Left, func(i, j int) bool { return res.Left[i].Time > res.Left[j].Time })
	if len(res.Left) > MaxLeft {
		res.Left = res.Left[:MaxLeft]
	}
	pl, _ := o.Lookup.(PosterLookup)
	for _, e := range entries {
		if e.Poster == "" && pl != nil {
			e.Poster = pl.Poster(ctx, e.Kind, e.Title, e.Year)
		}
		sort.SliceStable(e.Recs, func(i, j int) bool { return e.Recs[i].Time > e.Recs[j].Time })
		res.Entries = append(res.Entries, *e)
	}
	sort.Slice(res.Entries, func(i, j int) bool {
		a, b := res.Entries[i], res.Entries[j]
		if a.Time != b.Time {
			return a.Time > b.Time
		}
		return a.Ref < b.Ref
	})
	return res
}

func judge(ctx context.Context, r Recording, markers map[string]string, now int, lk Lookup) (verdict, string) {
	title := match.StripBoxStamp(r.Title)
	norm := titles.Normalize(title)
	if norm == "" { // "=", "!", "???": nothing to match by
		return verdict{}, ReasonNoTitle
	}
	// A recording is a marker's series when it carries the marker's name, also
	// with an episode title after it ("Tatort: Borowski …"); the entry is then
	// the series by the marker's name, so its episodes are one entry.
	markerName, marker := markers[norm]
	if !marker {
		for _, name := range markers {
			if titles.Matches(title, name) {
				markerName, marker = name, true
				break
			}
		}
	}
	text := ownTitleDropped(r.Text, title)
	kind := match.GuessKind(text, marker)
	year, span := match.GuessYear(text, now)
	if kind == "" {
		// The plot may say "Folge 3" or "Spielfilm" when the short text
		// does not; it never gives a year (it names years of the story).
		kind = match.GuessKind(r.More, false)
	}
	if kind == "" {
		// The title itself may name the episode (a recording renamed to
		// "Show - S13E08 - Name"); that is a series, by the words before it.
		if name, ok := match.SeriesOfTitle(title); ok && !marker {
			kind, title = "series", name
		}
	}
	if (kind == "" || kind == "film") && year == 0 {
		// Many channels put the genre, country and year on the first line of
		// the plot ("(Komödie, DEU 2023)", "Fernsehfilm, Deutschland 2024")
		// and only a genre in the short text. That line is the same sign the
		// short text would carry, so it is read the same way.
		if head := plotHead(r.More); head != "" {
			if hy, hspan := match.GuessYear(head, now); hy > 0 && !hspan && !isShow(head) {
				kind, year, span = "film", hy, false
			}
		}
	}
	if kind == "" && year > 0 && !span && !isShow(text) {
		// A year after a country and no sign of an episode or of a show: a
		// film (Spurensucher "Deutschland 2021", Fabled "Drama, USA 2011").
		kind = "film"
	}
	if kind == "" && strings.TrimSpace(r.Text) == "" && r.Short != "" {
		// No guide text in the .meta, but the broadcast's short text is there: a facts line "Thriller, USA 1998" says
		// film and year. Only a line that names a film word, one place and one year, and no sign of a show or an
		// episode; a concert's "Osaka Dome Hall, Osaka, Japan 2013" and "Reportage, D 2023" are not.
		if fy := shortFilmYear(r.Short, now); fy > 0 {
			kind, year, span = "film", fy, false
		}
	}
	switch kind {
	case "series":
		via := ViaText
		if marker {
			via = ViaMarker
		}
		// A series' year is its first year; a single year in an episode's
		// guide text is the episode's production year, which is not it.
		if !span {
			year = 0
		}
		if marker {
			title = markerName
		}
		return verdict{kind: "series", year: year, via: via, title: title}, ""
	case "film":
		if year > 0 {
			v := verdict{kind: "film", year: year, via: ViaText, title: title}
			if c, ok := lookupOne(ctx, lk, title, year, 0); ok {
				v.ids, v.poster = c.IDs, c.Poster
			}
			return v, ""
		}
		if c, ok := lookupOne(ctx, lk, title, 0, r.Duration); ok {
			return verdict{kind: "film", year: c.Year, via: ViaLookup, ids: c.IDs, title: title, poster: c.Poster}, ""
		}
		return verdict{}, ReasonFilmOpen
	}
	return verdict{}, ReasonUnknown
}

// lookupOne asks the lookup for one film. With a year the candidate must be
// the only one of that year; without, it must be the only candidate at all
// and its runtime must fit the recording (minus the padding of ten minutes,
// within 15 %).
func lookupOne(ctx context.Context, lk Lookup, title string, year int, dur time.Duration) (Candidate, bool) {
	if lk == nil {
		return Candidate{}, false
	}
	cs, err := lk.Find(ctx, "film", title, year)
	if err != nil || len(cs) != 1 {
		return Candidate{}, false
	}
	c := cs[0]
	if year > 0 {
		return c, c.Year == year
	}
	if dur <= 0 || c.Runtime <= 0 {
		return Candidate{}, false
	}
	net := dur - 10*time.Minute
	lo, hi := time.Duration(float64(c.Runtime)*0.85), time.Duration(float64(c.Runtime)*1.15)
	if net < lo || net > hi {
		return Candidate{}, false
	}
	return c, true
}

// showWord names what a series or a show says about itself in its short
// text; such a recording is never taken for a film on its year alone.
var showWord = regexp.MustCompile(`(?i)\b(show|serie|sitcom|soap|magazin|reportage|reality|real life|talk|quiz|comedy|doku-?serie)\b`)

// ownTitleDropped removes the title the guide text starts with: some
// channels repeat it glued to the genre ("FabledDrama, USA 2011"), which
// must not read as an episode title in front of the genre.
func ownTitleDropped(text, title string) string {
	t := strings.TrimSpace(text)
	if title != "" && strings.HasPrefix(t, title) && len(t) > len(title) {
		return strings.TrimSpace(t[len(title):])
	}
	return t
}

// plotHeadRe is a plot's first line when it is a facts line: genre, country
// and year, optionally in brackets ("(Drama, DEU 2022)", "Dokumentarfilm,
// Deutschland 2018"). A sentence of the plot never has this shape.
var plotHeadRe = regexp.MustCompile(`^\(?[\p{L}][^,.()]{0,60},\s*[\p{L}][\p{L} .]{1,30}\s\d{4}\)?$`)

// plotHead returns the first line of the extended text (the box separates
// lines with U+008A or a newline) when it is a facts line, else "".
func plotHead(more string) string {
	line, _, _ := strings.Cut(more, "\u008a")
	line, _, _ = strings.Cut(line, "\n")
	line = strings.TrimSpace(line)
	if plotHeadRe.MatchString(line) {
		return line
	}
	return ""
}

// romcomFacts is the whole facts line of a film that calls itself a comedy: "Romantic Comedy, USA/CDN 2018".
var romcomFacts = regexp.MustCompile(`(?i)^(?:romantic|action)[ \t]+comedy[ \t]*,[ \t]+[\p{L}][\p{L}./ -]{0,30}[ \t]+(?:19|20)[0-9]{2}[ \t]*$`)

// factsLines splits a guide text into its lines: the box writes a line break as the two characters \n in a .meta
// file, and as U+008A in an extended text.
func factsLines(s string) []string {
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, "\u008a", "\n")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// comedyFilmFacts reports whether a line is a complete facts line of a romantic or action comedy, alone or in
// brackets after the title ("(Lucky Rich Dreams - Romantic Comedy, USA 2018)"). Such a line is no sign of a show.
func comedyFilmFacts(line string) bool {
	line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "()"))
	if i := strings.LastIndex(line, " - "); i >= 0 {
		line = line[i+3:]
	}
	return romcomFacts.MatchString(strings.TrimSpace(line))
}

// isShow reports whether a guide text names a show or a series about itself (showWord). A complete facts line of a
// romantic or action comedy is left out: "Comedy-Serie", "Stand-up Comedy" and "Comedy, USA 2023" still count.
func isShow(text string) bool {
	for _, l := range factsLines(text) {
		if comedyFilmFacts(l) {
			continue
		}
		if showWord.MatchString(l) {
			return true
		}
	}
	return false
}

// shortFilmYear is the year of the one line of a broadcast's short text that is a film's facts line, or 0.
func shortFilmYear(short string, now int) int {
	year, found := 0, 0
	for _, l := range factsLines(short) {
		// Any line that speaks of an episode or a show takes the text out of this rule altogether: it is then
		// not the short text of a film.
		if k := match.GuessKind(l, false); k == "series" || isShow(l) {
			return 0
		}
		// A facts line is "Genre, Country Year": one comma, not a bare "Thriller 1998".
		if strings.Count(l, ",") != 1 || match.GuessKind(l, false) != "film" {
			continue
		}
		if y, span := match.GuessYear(l, now); y > 0 && !span {
			year, found = y, found+1
		}
	}
	if found != 1 {
		return 0
	}
	return year
}
