package hubs

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

// The places that know the library (search, "already in the library",
// rows for the start page), from the cache like Plex's, so they work while
// the server is off too.

// jellyfinSourcePrefix + a library ID is that library's view source.
const jellyfinSourcePrefix = "jellyfin.library."

// shownLibraries returns the cached libraries that are shown (films and
// series, the chosen ones); ok is false when the server is not set up.
func (h *Jellyfin) shownLibraries(ctx context.Context) ([]jellyfin.Library, jellyfinConfig, bool) {
	c, err := h.config(ctx)
	if err != nil || !c.configured() {
		return nil, c, false
	}
	var libs, out []jellyfin.Library
	h.cacheGet(ctx, "libraries", &libs)
	for _, l := range libs {
		if jfShown(l, c) {
			out = append(out, l)
		}
	}
	return out, c, true
}

// Search implements hub.SearchProvider over the cached films and series of
// the shown libraries.
func (h *Jellyfin) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	libs, _, ok := h.shownLibraries(ctx)
	if !ok {
		return nil, nil
	}
	q := strings.ToLower(query)
	var out []hub.SearchResult
	for _, l := range libs {
		var items []jellyfin.Item
		h.cacheGet(ctx, "items:"+l.ID, &items)
		for _, it := range items {
			if !foldContains(it.Title, q) {
				continue
			}
			sub := l.Title
			if it.Year > 0 {
				sub += " · " + strconv.Itoa(it.Year)
			}
			out = append(out, hub.SearchResult{Title: it.Title, Subtitle: sub, Path: "/jellyfin?item=" + it.ID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}

// InLibrary returns a check for whether a film with exactly this title is
// in a shown film library (the guide's and the recommendations' "already in
// the library" flag; exact match only, as Plex's). The cache is read once
// per call, not once per title. A nil hub or one not set up never matches.
func (h *Jellyfin) InLibrary(ctx context.Context) func(title string) bool {
	never := func(string) bool { return false }
	if h == nil {
		return never
	}
	libs, _, ok := h.shownLibraries(ctx)
	if !ok {
		return never
	}
	titles := map[string]bool{}
	for _, l := range libs {
		if l.Kind != jellyfin.KindMovies {
			continue
		}
		var items []jellyfin.Item
		h.cacheGet(ctx, "items:"+l.ID, &items)
		for _, it := range items {
			titles[strings.ToLower(it.Title)] = true
		}
	}
	return func(title string) bool { return title != "" && titles[strings.ToLower(title)] }
}

// ViewSources implements hub.ViewProvider: one source per shown library,
// named by the library's own title.
func (h *Jellyfin) ViewSources() []hub.ViewSource {
	libs, _, ok := h.shownLibraries(context.Background())
	if !ok {
		return nil
	}
	out := []hub.ViewSource{}
	for _, l := range libs {
		out = append(out, hub.ViewSource{
			ID: jellyfinSourcePrefix + l.ID, Label: "dashboard.source.jellyfinLibrary", Name: l.Title,
			Filters: []string{hub.FilterText, hub.FilterNewerThanDays, hub.FilterUnwatched},
			Sorts:   []string{hub.SortNewest, hub.SortOldest},
		})
	}
	return out
}

// View implements hub.ViewProvider: a library's films or series, Time being
// when they were added to the server. Image is the id of the item whose
// primary picture the row shows.
func (h *Jellyfin) View(ctx context.Context, sourceID string, _ hub.ViewQuery, _ time.Time) ([]hub.ViewItem, error) {
	id, ok := strings.CutPrefix(sourceID, jellyfinSourcePrefix)
	if !ok {
		return nil, hub.ErrUnknownSource
	}
	var items []jellyfin.Item
	h.cacheGet(ctx, "items:"+id, &items)
	out := make([]hub.ViewItem, 0, len(items))
	for _, it := range items {
		sub := ""
		if it.Year > 0 {
			sub = strconv.Itoa(it.Year)
		}
		out = append(out, hub.ViewItem{
			Title: it.Title, Subtitle: sub, Time: it.AddedAt, Path: "/jellyfin?item=" + it.ID,
			Image: it.ThumbID, Unwatched: !it.Watched(),
		})
	}
	return out, nil
}
