package hubs

import (
	"context"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
)

// TMDBBoxLookup finds the ids, the year and the picture of a box recording's
// title at TMDB (boxmatch.Lookup and boxmatch.PosterLookup). A title counts
// only when its name is the recording's name (no loose matches); whether it is
// *the* title is boxmatch's to decide (one candidate, a year or a fitting
// runtime). Answers are remembered for a day, also the empty ones, because the
// box is read again on every change and a library of hundreds of recordings
// must not ask TMDB hundreds of times each time.
type TMDBBoxLookup struct {
	Client tmdb.Client
	// Config gives the key and language; ok is false while TMDB is not set up
	// or the person switched enrichment off (nothing is asked then).
	Config func(ctx context.Context) (apiKey, language string, ok bool)
	Now    func() time.Time

	mu    sync.Mutex
	found map[string]boxFound
}

type boxFound struct {
	at      time.Time
	results []tmdb.Result
}

const boxLookupTTL = 24 * time.Hour

func (l *TMDBBoxLookup) search(ctx context.Context, title string) []tmdb.Result {
	key, lang, ok := l.Config(ctx)
	if !ok || key == "" {
		return nil
	}
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	// The question as asked: the words (case and spacing aside) and the language, as in the shared search.
	name := lang + "|" + strings.Join(strings.Fields(strings.ToLower(title)), " ")
	l.mu.Lock()
	if f, hit := l.found[name]; hit && now.Sub(f.at) < boxLookupTTL {
		l.mu.Unlock()
		return f.results
	}
	l.mu.Unlock()
	rs, err := l.Client.Search(ctx, key, title, lang)
	if err != nil {
		return nil // not remembered: the next read asks again
	}
	l.mu.Lock()
	if l.found == nil {
		l.found = map[string]boxFound{}
	}
	l.found[name] = boxFound{at: now, results: rs}
	l.mu.Unlock()
	return rs
}

// named keeps the results of one kind whose name is the title (tmdb.Result.NameIs) and, for a film, whose year
// is the asked one when there is one (tmdb.Result.YearFits).
func named(rs []tmdb.Result, kind, title string, year int) []tmdb.Result {
	var out []tmdb.Result
	for _, r := range rs {
		if r.Kind == kind && r.NameIs(title) && r.YearFits(year) {
			out = append(out, r)
		}
	}
	return out
}

// identify is the one title a name (and a film's year) stands for: the best-known of the matching results, the
// same way the web interface chooses (tmdb.Best). Poster and Detail both ask it, so one title gets one picture
// and the text of the same result. A film without a year is not told from its namesakes by the name: with more
// than one film of that name there is no answer (no picture is better than the remake's).
func (l *TMDBBoxLookup) identify(ctx context.Context, kind, title string, year int) (tmdb.Result, bool) {
	k := "movie"
	if kind == "series" {
		k = "tv"
	}
	rs := named(l.search(ctx, title), k, title, year)
	if k == "movie" && year <= 0 && len(rs) > 1 {
		return tmdb.Result{}, false
	}
	return tmdb.Best(rs)
}

// Find implements boxmatch.Lookup (films only; a year narrows it).
func (l *TMDBBoxLookup) Find(ctx context.Context, kind, title string, year int) ([]boxmatch.Candidate, error) {
	if kind != "film" || l == nil || l.Client == nil || l.Config == nil {
		return nil, nil
	}
	var cs []boxmatch.Candidate
	for _, r := range named(l.search(ctx, title), "movie", title, year) {
		cs = append(cs, boxmatch.Candidate{Title: r.Title, Year: r.Year, IDs: []string{"tmdb:" + itoa64(r.ID)}, Poster: r.PosterPath})
	}
	// Without a year the runtime decides, which only the details know; asked
	// only when exactly one candidate is left.
	if year == 0 && len(cs) == 1 {
		if key, lang, ok := l.Config(ctx); ok {
			if d, err := l.Client.Details(ctx, key, "movie", parseTMDB(cs[0].IDs[0]), lang); err == nil {
				cs[0].Runtime = time.Duration(d.Runtime) * time.Minute
			}
		}
	}
	return cs, nil
}

// Poster implements boxmatch.PosterLookup: the picture of the title the name (and a film's year) stands for.
func (l *TMDBBoxLookup) Poster(ctx context.Context, kind, title string, year int) string {
	if l == nil || l.Client == nil || l.Config == nil {
		return ""
	}
	if r, ok := l.identify(ctx, kind, title, year); ok {
		return r.PosterPath
	}
	return ""
}

// Detail gives a box recording's page the text and rating TMDB has for the title (the same result Poster takes):
// what a server would have told about a title it holds.
func (l *TMDBBoxLookup) Detail(ctx context.Context, kind, title string, year int) (overview string, rating float64) {
	if l == nil || l.Client == nil || l.Config == nil {
		return "", 0
	}
	if r, ok := l.identify(ctx, kind, title, year); ok {
		return r.Overview, r.Rating
	}
	return "", 0
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func parseTMDB(id string) int64 {
	n, _ := strconv.ParseInt(strings.TrimPrefix(id, "tmdb:"), 10, 64)
	return n
}

// tmdbPath is what a stored picture path of the database looks like
// ("/abc123.jpg"); nothing else is ever sent to its image server.
var tmdbPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|png)$`)

// TMDBPictures is the shared TMDB picture cache (enrich.Service): what is stored, and one fetch that stores.
type TMDBPictures interface {
	CachedImage(size, path string) ([]byte, string, bool)
	Image(ctx context.Context, size, path string) ([]byte, string, error)
	// FetchImage fetches without storing (pictures named by a plugin on the box).
	FetchImage(ctx context.Context, size, path string) ([]byte, string, error)
}

// serveBoxImage answers with the poster of a box entry from TMDB's image
// server (no key needed), cached on disk like every library picture.
func (h *LibraryHub) serveBoxImage(w http.ResponseWriter, r *http.Request, instance, path string, width int) {
	// A picture a plugin on the box named is fetched but never stored on disk: it is kept in memory, bounded.
	fromPlugin := false
	if rest, ok := strings.CutPrefix(path, pluginPoster); ok {
		path, fromPlugin = rest, true
		// The reference may have been issued before the person switched the plugin data off.
		if h.Plugin == nil || !h.Plugin.allowed(r.Context(), instance) {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "plugin data is switched off")
			return
		}
	}
	// A picture a plugin named is never kept by the browser, whichever cache it came from.
	send := writeImage
	if fromPlugin {
		send = writePluginImage
	}
	if (h.BoxImages == nil && h.Pictures == nil) || !tmdbPath.MatchString(path) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
		return
	}
	size := "w185"
	switch {
	case width > 360:
		size = "w780"
	case width > 240:
		size = "w342"
	}
	key := "/tmdb" + path
	if h.Pictures != nil {
		if b, ct, ok := h.Pictures.CachedImage(size, path); ok {
			send(w, b, ct)
			return
		}
	}
	if h.Images != nil {
		if b, _, ok := h.Images.Get(size, key); ok {
			send(w, b, http.DetectContentType(b))
			return
		}
	}
	if fromPlugin && h.Plugin != nil {
		if b, ct, ok := h.Plugin.Images.get(size, path); ok {
			writePluginImage(w, b, ct)
			return
		}
	}
	// Not stored: it is fetched from TMDB's image server only while pictures from TMDB are switched on
	// (the same switch as the web interface's; a key is not needed and does not turn it on).
	if !h.picturesFromTMDB(r.Context()) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "pictures from TMDB are switched off")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var b []byte
	var ctype string
	var err error
	switch {
	case fromPlugin:
		if h.Pictures != nil {
			b, ctype, err = h.Pictures.FetchImage(ctx, size, path)
		} else {
			b, ctype, err = h.BoxImages.Image(ctx, size, path)
		}
		// A fetch that was under way when the source was switched off must not refill what was dropped.
		if err == nil && h.Plugin != nil && h.Plugin.allowed(r.Context(), instance) {
			h.Plugin.Images.put(size, path, b, ctype)
		}
	case h.Pictures != nil:
		b, ctype, err = h.Pictures.Image(ctx, size, path) // stored in the shared cache
	default:
		b, ctype, err = h.BoxImages.Image(ctx, size, path)
		if err == nil && h.Images != nil {
			h.Images.Put(size, key, b)
		}
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
		return
	}
	if fromPlugin {
		// Asked again at the very end: the switch may have been turned off while the picture was on its way.
		if h.Plugin == nil || !h.Plugin.allowed(r.Context(), instance) {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "plugin data is switched off")
			return
		}
		writePluginImage(w, b, ctype)
		return
	}
	writeImage(w, b, ctype)
}

// picturesFromTMDB reports whether a picture that is not stored may be fetched from TMDB's image server: the
// picture switch (tmdb.pictures; connector.PicturesOn). A hub without settings (a test) allows it.
func (h *LibraryHub) picturesFromTMDB(ctx context.Context) bool {
	if h.Settings == nil {
		return true
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		return false
	}
	return connector.PicturesOn(v)
}
