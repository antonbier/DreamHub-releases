package hubs

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"github.com/antonbier/DreamHub/backend/internal/edm"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// pluginPoster marks a picture path that a plugin on the box named: the path alone says nothing of where it came
// from, so the mark travels with it from the row to the image route, which keeps such a picture in memory only.
const pluginPoster = "plugin:"

// PluginTitles is what another plugin on the receiver knows about titles
// (EventDataManager, internal/edm). Its answers are kept in memory only.
type PluginTitles interface {
	Find(ctx context.Context, kind, title string) []edm.Entry
	Status() edm.Status
	Forget()
}

// PluginPosters names a picture for a box entry from the data of a plugin on
// the same receiver. It is the identity rule of the plan applied to pictures:
// the title's name must be exactly the plugin's, the kind must be the entry's
// own, a film needs its year to be the plugin's too, and exactly one title may
// answer; anything else gives no picture rather than a wrong one. The answer
// is a TMDB image path only. It is asked while a row is read and never stored.
type PluginPosters struct {
	Source PluginTitles
	// Titles is DreamMediaInfo's saved TMDB details (internal/dmi): the text and rating of a title it
	// knows. nil: none.
	Titles TitleDetails
	// Images keeps the pictures named by a plugin: in memory, bounded, never on disk.
	Images memImages
	// Asked and Denied count the questions the rows put and those the receiver/switch check turned away (status).
	Asked, Denied atomic.Int64
	// Allowed says whether the switch is on and the box is the one the plugin runs on.
	Allowed func(ctx context.Context, instance string) bool
}

// allowed says whether plugin data may be used for this box right now (no check set: yes).
func (p *PluginPosters) allowed(ctx context.Context, instance string) bool {
	return p != nil && (p.Allowed == nil || p.Allowed(ctx, instance))
}

// Poster is index.Index.PosterFill.
func (p *PluginPosters) Poster(ctx context.Context, r index.Row) string {
	if p == nil || p.Source == nil {
		return ""
	}
	if p.Allowed != nil && !p.Allowed(ctx, r.Instance) {
		p.Denied.Add(1)
		return ""
	}
	p.Asked.Add(1)
	switch r.Kind {
	case "film":
		if r.Year <= 0 {
			return "" // a film without a year is not told from its remake by the name
		}
		// The same year first; the programme text often gives the production year and a database the release
		// year, so a year apart counts when exactly one film of that name is that near (never two).
		var exact, near []edm.Entry
		known := knownTMDB(r.IDs)
		for _, e := range p.Source.Find(ctx, "movie", r.Title) {
			if known != 0 && e.TMDBID != known {
				continue // the entry is a title TMDB named already: another id is another film
			}
			switch d := e.Year - r.Year; {
			case d == 0:
				exact = append(exact, e)
			case d == 1 || d == -1:
				near = append(near, e)
			}
		}
		switch {
		case len(exact) == 1:
			return pluginMark(exact[0].Cover)
		case len(exact) == 0 && len(near) == 1:
			return pluginMark(near[0].Cover)
		}
	case "series":
		es := p.Source.Find(ctx, "tv", r.Title)
		if known := knownTMDB(r.IDs); known != 0 {
			for _, e := range es { // the entry's own id picks the series among namesakes
				if e.TMDBID == known {
					return pluginMark(e.Cover)
				}
			}
			return ""
		}
		if len(es) == 1 {
			return pluginMark(es[0].Cover)
		}
	}
	return ""
}

// TitleDetails is what DreamMediaInfo can say about a title.
type TitleDetails interface {
	Lookup(ctx context.Context, title, kind string) (dmi.Entry, bool)
	// LookupFilm asks for a film by name and year (the year-marked key first).
	LookupFilm(ctx context.Context, title string, year int) (dmi.Entry, bool)
}

// Detail gives a box entry the text and rating DreamMediaInfo saved for the title, by the same identity rule as
// the pictures: the title's exact name (DreamMediaInfo's own key), the entry's own kind, and for a film the same
// year. It reads the plugin's file at the moment of the question and keeps nothing.
func (p *PluginPosters) Detail(ctx context.Context, instance, kind, title string, year int) (overview string, rating float64) {
	e, ok := p.Entry(ctx, instance, kind, title, year)
	if !ok {
		return "", 0
	}
	return e.Overview, e.Rating
}

// Entry is DreamMediaInfo's whole saved entry for a title by the rule of Detail (its genres too), read from the file at the
// moment of the question; false when there is none or the plugin data is off for the box.
func (p *PluginPosters) Entry(ctx context.Context, instance, kind, title string, year int) (dmi.Entry, bool) {
	if p == nil || p.Titles == nil || (p.Allowed != nil && !p.Allowed(ctx, instance)) {
		return dmi.Entry{}, false
	}
	k := "movie"
	if kind == "series" {
		k = "tv"
	} else if year <= 0 {
		return dmi.Entry{}, false // a film without a year is not told from its remake by the name
	}
	var e dmi.Entry
	var ok bool
	if k == "movie" {
		// The same year, else a year apart when exactly one of the two neighbours is there.
		if e, ok = p.Titles.LookupFilm(ctx, title, year); !ok {
			before, okB := p.Titles.LookupFilm(ctx, title, year-1)
			after, okA := p.Titles.LookupFilm(ctx, title, year+1)
			switch {
			case okB && !okA:
				e, ok = before, true
			case okA && !okB:
				e, ok = after, true
			}
			if ok {
				year = e.Year
			}
		}
	} else {
		e, ok = p.Titles.Lookup(ctx, title, k)
	}
	if !ok || e.Kind != k || (k == "movie" && e.Year != year) {
		return dmi.Entry{}, false
	}
	return e, true
}

func pluginMark(path string) string {
	if path == "" {
		return ""
	}
	return pluginPoster + path
}

// Forget drops everything held from the plugins: what EventDataManager answered and the pictures it named.
func (p *PluginPosters) Forget() {
	if p == nil {
		return
	}
	if p.Source != nil {
		p.Source.Forget()
	}
	p.Images.clear()
}

// memImages is a small image cache in memory: a few dozen posters at most, a bounded number of bytes, the
// oldest dropped first.
type memImages struct {
	mu    sync.Mutex
	m     map[string]memImage
	order []string
	bytes int
}

type memImage struct {
	b  []byte
	ct string
}

const (
	memImagesMax   = 48
	memImagesBytes = 12 << 20
)

func (c *memImages) get(size, path string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[size+path]
	return v.b, v.ct, ok
}

func (c *memImages) put(size, path string, b []byte, ct string) {
	if len(b) == 0 || len(b) > memImagesBytes/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]memImage{}
	}
	k := size + path
	if old, ok := c.m[k]; ok {
		c.bytes -= len(old.b)
	} else {
		c.order = append(c.order, k)
	}
	c.m[k] = memImage{b, ct}
	c.bytes += len(b)
	for (len(c.order) > memImagesMax || c.bytes > memImagesBytes) && len(c.order) > 0 {
		old := c.order[0]
		c.order = c.order[1:]
		c.bytes -= len(c.m[old].b)
		delete(c.m, old)
	}
}

func (c *memImages) clear() {
	c.mu.Lock()
	c.m, c.order, c.bytes = nil, nil, 0
	c.mu.Unlock()
}

func (c *memImages) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

// knownTMDB is the TMDB id an entry already carries ("tmdb:603"), 0 when it has none.
func knownTMDB(ids []string) int64 {
	for _, id := range ids {
		if rest, ok := strings.CutPrefix(id, "tmdb:"); ok {
			if n, err := strconv.ParseInt(rest, 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}
