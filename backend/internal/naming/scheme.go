package naming

import "time"

// The scheme editor (Settings → Recordings, docs/RENAME_PLAN.md R7): the
// presets it offers, the checks it shows while typing, the examples that
// show every placeholder filled in, and which real recordings it previews.

// Preset is a named set of the four schemes.
type Preset struct {
	ID string // "default", "plex", "jellyfin", "kodi", "ams"
	Templates
}

// The "Kodi" preset: Kodi's own naming for its scrapers — a film in a
// folder of its name and year, a series in "Show (Year)/Season 01" with
// "Show S01E01" in the file name. The folder is what KodiShowFolder looks
// for (R6), so "Write Kodi files" puts tvshow.nfo next to the seasons.
const (
	KodiMovieTemplate   = "{title}[ ({year})]"
	KodiEpisodeTemplate = "{title} S{season:02}E{episode:02}[ - {episodeTitle}]"
	KodiFolderMovie     = "{title}[ ({year})]"
	KodiFolderEpisode   = "{title}[ ({year})]/Season {season:02}"
)

// The "AdvancedMovieSelection" preset: for watching on the box itself with
// the remote. One folder per series and no season folders (one level less
// to go through in the movie list), films stay in the recording folder,
// and names that read well on the TV.
const (
	AMSMovieTemplate   = "{title}[ ({year})]"
	AMSEpisodeTemplate = "{title} - S{season:02}E{episode:02}[ - {episodeTitle}]"
	AMSFolderMovie     = ""
	AMSFolderEpisode   = "{title}"
)

// Presets in the order the editor offers them.
var Presets = []Preset{
	{ID: "default", Templates: Templates{Movie: DefaultMovieTemplate, Episode: DefaultEpisodeTemplate}},
	{ID: "plex", Templates: Templates{Movie: PlexMovieTemplate, Episode: PlexEpisodeTemplate, FolderMovie: PlexFolderMovie, FolderEpisode: PlexFolderEpisode}},
	{ID: "jellyfin", Templates: Templates{Movie: JellyfinMovieTemplate, Episode: JellyfinEpisodeTemplate, FolderMovie: JellyfinFolderMovie, FolderEpisode: JellyfinFolderEpisode}},
	{ID: "kodi", Templates: Templates{Movie: KodiMovieTemplate, Episode: KodiEpisodeTemplate, FolderMovie: KodiFolderMovie, FolderEpisode: KodiFolderEpisode}},
	{ID: "ams", Templates: Templates{Movie: AMSMovieTemplate, Episode: AMSEpisodeTemplate, FolderMovie: AMSFolderMovie, FolderEpisode: AMSFolderEpisode}},
}

// Names of the four schemes, as Check keys them.
const (
	SchemeMovie         = "movie"
	SchemeEpisode       = "episode"
	SchemeFolderMovie   = "folderMovie"
	SchemeFolderEpisode = "folderEpisode"
)

// Check validates all four schemes: the error of each one that is wrong,
// nil when all are fine.
func (ts Templates) Check() map[string]error {
	errs := map[string]error{}
	if err := CheckTemplate(ts.Movie, false); err != nil {
		errs[SchemeMovie] = err
	}
	if err := CheckTemplate(ts.Episode, true); err != nil {
		errs[SchemeEpisode] = err
	}
	if err := CheckFolderTemplate(ts.FolderMovie); err != nil {
		errs[SchemeFolderMovie] = err
	}
	if err := CheckFolderTemplate(ts.FolderEpisode); err != nil {
		errs[SchemeFolderEpisode] = err
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

// Example is a made-up recording with every placeholder known — what the
// editor shows next to the real ones, whose ids and show year are only
// known once a rename has asked TMDB.
type Example struct {
	Fields Fields
	Extra  Extra
}

// Examples: an episode and a film.
var Examples = []Example{
	{
		Fields: Fields{Title: "Bones", Season: 3, Episode: 7, EpisodeTitle: "Der Mann im Keller"},
		Extra:  Extra{Channel: "RTL", Date: time.Date(2023, 10, 5, 20, 15, 0, 0, time.UTC), ShowYear: 2005, TMDBID: 1911, TVDBID: 75682},
	},
	{
		Fields: Fields{Title: "Heat", Year: 1995},
		Extra:  Extra{Channel: "ARD", Date: time.Date(2023, 10, 20, 20, 15, 0, 0, time.UTC), TMDBID: 949},
	},
}

// PickSamples chooses up to n of the recordings (newest first) to preview a
// scheme with: different titles before a second of the same, and episodes
// and films taken in turn, so both schemes show when there are both. The
// indexes come back in the order given.
func PickSamples(recs []Fields, n int) []int {
	if n <= 0 {
		return nil
	}
	taken := make([]bool, len(recs))
	titles := map[string]bool{}
	var eps, films []int
	for i, f := range recs {
		if titles[f.Title] {
			continue
		}
		titles[f.Title] = true
		if f.IsEpisode() {
			eps = append(eps, i)
		} else {
			films = append(films, i)
		}
	}
	count := 0
	take := func(i int) {
		taken[i] = true
		count++
	}
	// In turn, starting with the kind of the newest.
	queues := [2][]int{eps, films}
	if len(films) > 0 && (len(eps) == 0 || films[0] < eps[0]) {
		queues = [2][]int{films, eps}
	}
	for k := 0; count < n && (len(queues[0]) > 0 || len(queues[1]) > 0); k++ {
		q := &queues[k%2]
		if len(*q) == 0 {
			continue
		}
		take((*q)[0])
		*q = (*q)[1:]
	}
	// Too few titles: the newest of the rest.
	for i := range recs {
		if count >= n {
			break
		}
		if !taken[i] {
			take(i)
		}
	}
	out := make([]int, 0, count)
	for i, t := range taken {
		if t {
			out = append(out, i)
		}
	}
	return out
}
