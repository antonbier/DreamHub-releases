package naming

import (
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Kodi's local information (docs/RENAME_PLAN.md, R6): the .nfo files and
// artwork names Kodi reads next to the videos, so a library scan there finds
// the right show or film without scraping. Only the file contents and names
// are made here; which recordings get them, and what TMDB and fanart.tv know,
// is the hub's (internal/hubs/media_kodi.go).
//
//	film:    "<base>.nfo" (<movie>), "<base>-poster.jpg", "<base>-fanart.jpg", "<base>-clearlogo.png"
//	series:  "<show>/tvshow.nfo", "<show>/poster.jpg", "<show>/fanart.jpg", "<show>/clearlogo.png",
//	         "<show>/season01-poster.jpg" ("season-specials-poster.jpg" for season 0)
//	episode: "<base>.nfo" (<episodedetails>)

// KodiInfo is what an .nfo says about a film or a series. Zero values are
// left out of the file.
type KodiInfo struct {
	Title         string
	OriginalTitle string
	Year          int
	Premiered     string // YYYY-MM-DD
	Plot          string
	Genres        []string
	Rating        float64 // TMDB's, 0–10
	Votes         int
	TMDB          int64
	TVDB          int64
	IMDb          string // "tt0133093"
}

// KodiEpisode is what an episode's .nfo says.
type KodiEpisode struct {
	Title     string
	ShowTitle string
	Season    int
	Episode   int
	Plot      string
	Aired     string // YYYY-MM-DD
	TMDB      int64  // the episode's own TMDB id
}

type nfoRating struct {
	Name    string `xml:"name,attr"`
	Max     int    `xml:"max,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:"value"`
	Votes   int    `xml:"votes,omitempty"`
}

type nfoRatings struct {
	Rating []nfoRating `xml:"rating"`
}

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoInfo struct {
	XMLName       xml.Name
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	ShowTitle     string        `xml:"showtitle,omitempty"`
	Season        *int          `xml:"season,omitempty"`
	Episode       *int          `xml:"episode,omitempty"`
	Year          int           `xml:"year,omitempty"`
	Premiered     string        `xml:"premiered,omitempty"`
	Aired         string        `xml:"aired,omitempty"`
	Plot          string        `xml:"plot,omitempty"`
	Genres        []string      `xml:"genre,omitempty"`
	Ratings       *nfoRatings   `xml:"ratings,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid,omitempty"`
}

// MovieNFO is a film's "<base>.nfo".
func MovieNFO(k KodiInfo) []byte {
	return encodeNFO(infoNFO("movie", k, false))
}

// ShowNFO is a series' "tvshow.nfo".
func ShowNFO(k KodiInfo) []byte {
	return encodeNFO(infoNFO("tvshow", k, true))
}

// EpisodeNFO is an episode's "<base>.nfo".
func EpisodeNFO(e KodiEpisode) []byte {
	season, episode := e.Season, e.Episode
	n := nfoInfo{
		XMLName: xml.Name{Local: "episodedetails"}, Title: clean(e.Title), ShowTitle: clean(e.ShowTitle),
		Season: &season, Episode: &episode, Aired: validDate(e.Aired), Plot: cleanText(e.Plot),
	}
	if e.TMDB > 0 {
		n.UniqueIDs = []nfoUniqueID{{Type: "tmdb", Default: true, Value: strconv.FormatInt(e.TMDB, 10)}}
	}
	return encodeNFO(n)
}

func infoNFO(root string, k KodiInfo, show bool) nfoInfo {
	n := nfoInfo{
		XMLName: xml.Name{Local: root}, Title: clean(k.Title), Year: k.Year, Premiered: validDate(k.Premiered), Plot: cleanText(k.Plot),
	}
	if o := clean(k.OriginalTitle); o != n.Title {
		n.OriginalTitle = o
	}
	if k.Year < 1800 || k.Year > 2200 {
		n.Year = 0
	}
	for _, g := range k.Genres {
		if g = clean(g); g != "" {
			n.Genres = append(n.Genres, g)
		}
	}
	if k.Rating > 0 && k.Rating <= 10 {
		n.Ratings = &nfoRatings{[]nfoRating{{Name: "themoviedb", Max: 10, Default: true, Value: strconv.FormatFloat(k.Rating, 'f', 1, 64), Votes: max(k.Votes, 0)}}}
	}
	// TMDB is the default id: it is where DreamHub found the title.
	if k.TMDB > 0 {
		n.UniqueIDs = append(n.UniqueIDs, nfoUniqueID{Type: "tmdb", Default: true, Value: strconv.FormatInt(k.TMDB, 10)})
	}
	if show && k.TVDB > 0 {
		n.UniqueIDs = append(n.UniqueIDs, nfoUniqueID{Type: "tvdb", Value: strconv.FormatInt(k.TVDB, 10)})
	}
	if imdbRe.MatchString(k.IMDb) {
		n.UniqueIDs = append(n.UniqueIDs, nfoUniqueID{Type: "imdb", Value: k.IMDb})
	}
	return n
}

var (
	imdbRe = regexp.MustCompile(`^tt\d{5,10}$`)
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	// A season folder as the folder schemes make it, in the languages the
	// presets and SerienRecorder use: "Season 01", "Staffel 5", "Stagione 2",
	// "Saison 3", "S01", "Specials".
	seasonDirRe = regexp.MustCompile(`(?i)^(season|staffel|stagione|saison|s)\s*\d{1,4}$|^specials$`)
)

func validDate(s string) string {
	if dateRe.MatchString(s) {
		return s
	}
	return ""
}

// clean is one line of text: control characters (which XML 1.0 can't hold)
// and repeated spaces go.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(xmlSafe, s)), " ")
}

// cleanText keeps a plot's line breaks.
func cleanText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var out []string
	for _, l := range lines {
		out = append(out, clean(l))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func xmlSafe(r rune) rune {
	switch {
	case r == '\t' || r == '\n' || r == '\r':
		return ' '
	case r < 0x20 || r == 0xFFFE || r == 0xFFFF:
		return -1
	}
	return r
}

func encodeNFO(n nfoInfo) []byte {
	b, err := xml.MarshalIndent(n, "", "  ")
	if err != nil {
		// Only strings and numbers that were cleaned above: can't happen.
		panic(fmt.Sprintf("naming: nfo: %v", err))
	}
	return append([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes" ?>`+"\n"), append(b, '\n')...)
}

// KodiShowFolder is the series folder an episode in dir belongs to: the
// parent of a season folder ("…/The Rookie (2018)/Season 01" → "…/The Rookie
// (2018)"), else dir itself. Whether that is a folder of its own, and not the
// recording folder, is for the caller to check.
func KodiShowFolder(dir string) string {
	dir = path.Clean(dir)
	if seasonDirRe.MatchString(path.Base(dir)) {
		return path.Dir(dir)
	}
	return dir
}

// KodiSeasonPoster is the name of a season's poster in the series folder.
func KodiSeasonPoster(season int, ext string) string {
	if season == 0 {
		return "season-specials-poster" + ext
	}
	return fmt.Sprintf("season%02d-poster%s", season, ext)
}

// Kodi's file names for a film's artwork, next to "<base>.ts".
func KodiMoviePoster(base, ext string) string { return base + "-poster" + ext }
func KodiMovieFanart(base, ext string) string { return base + "-fanart" + ext }
func KodiMovieLogo(base string) string        { return base + "-clearlogo.png" }

// The series folder's artwork.
const (
	KodiShowNFO  = "tvshow.nfo"
	KodiShowLogo = "clearlogo.png"
)

func KodiShowPoster(ext string) string { return "poster" + ext }
func KodiShowFanart(ext string) string { return "fanart" + ext }

// ImageExt is the extension a picture from a database gets on disk: ".png"
// for a PNG, ".jpg" for anything else (TMDB serves JPEG).
func ImageExt(src string) string {
	if strings.EqualFold(path.Ext(src), ".png") {
		return ".png"
	}
	return ".jpg"
}

var idTagRe = regexp.MustCompile(`\{(tmdb|tvdb)-(\d{1,10})\}`)

// IDTags reads Plex's id tags ("{tmdb-1396}", "{tvdb-71663}", R5) from a name
// — the ids a recording renamed by the Plex preset carries, so nothing has to
// be looked up by title again.
func IDTags(names ...string) (tmdbID, tvdbID int64) {
	for _, n := range names {
		for _, m := range idTagRe.FindAllStringSubmatch(n, -1) {
			id, _ := strconv.ParseInt(m[2], 10, 64)
			if m[1] == "tmdb" && tmdbID == 0 {
				tmdbID = id
			} else if m[1] == "tvdb" && tvdbID == 0 {
				tvdbID = id
			}
		}
	}
	return tmdbID, tvdbID
}

// FromFileName reads the fields from a recording's own base name, as the
// schemes write it ("The Rookie - s01e07 - Pilot", "Heat (1995)", Plex's
// "{tmdb-…}" tag dropped) — for recordings renamed earlier, whose .meta still
// carries only the broadcast title.
func FromFileName(base string) Fields {
	base = strings.TrimSpace(idTagRe.ReplaceAllString(base, ""))
	f := FromMetadata(base, "", nil)
	if !f.IsEpisode() {
		if m := yearRe.FindStringSubmatch(base); m != nil {
			f.Title = strings.TrimSpace(yearRe.ReplaceAllString(base, ""))
			f.Year, _ = strconv.Atoi(m[1])
		}
	}
	return f
}
