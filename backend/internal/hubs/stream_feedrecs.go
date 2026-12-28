package hubs

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// The recordings of a feed's boxes (docs/archive/PLAN_FEEDS.md, X3), for the feed's
// Xtream account: films and series. Like the channels they are read in the
// background, folder by folder through WebControl with the cache's pause in
// between (the box answers one request at a time, ARCHITECTURE.md), and kept
// as part of the box's copy; a player's request never lists a folder.

const (
	// feedRecordingsEvery: the folders are walked at most this often per box
	// (a walk is one call per folder); a new recording shows up within it.
	feedRecordingsEvery = time.Hour
	// feedRecFoldersMax and feedRecMax are a runaway guard, far above a
	// real disk.
	feedRecFoldersMax = 400
	feedRecMax        = 5000
	// feedRecTopGroup is the category of the recordings in a recording
	// folder itself. The account is read by players, not DreamHub's
	// screens, so no locale (as radioGroup).
	feedRecTopGroup = "Recordings"
)

// feedRec is one recording of a box's copy.
type feedRec struct {
	Path    string // the .ts file, absolute
	Folder  string // below the recording folder ("" for the folder itself), "/"-separated
	Title   string
	Desc    string // the short description (often the episode's title)
	Plot    string // the long description, else the short one
	Channel string
	Time    int64 // the recording's start, from WebControl (never from the file name)
	Secs    int   // its length
	Size    int64
	// Cover is the poster next to the recording on disk (another plugin
	// put it there, media_cover.go); only known for the box DreamHub runs on.
	Cover string
	// Season and Episode, where the title, the descriptions or the file
	// name carry them (feeds.ParseEpisode); Season 0: a film.
	Season, Episode int
}

// readRecordings walks the box's recording folders. A failure ends the walk
// with an error; the caller keeps the earlier copy then.
func (c *FeedCache) readRecordings(ctx context.Context, e boxes.Entry, id string) ([]feedRec, error) {
	roots, err := e.WC.Locations(ctx)
	if err != nil {
		c.logf("feed refresh: the box's recording folders could not be read", "box", id, "error", err)
		return nil, err
	}
	covers := e.Local && c.FS != nil && recfs.Available(c.FS, roots)
	type dir struct {
		path, root string
		depth      int
	}
	var queue []dir
	for _, r := range roots {
		r = strings.TrimSuffix(path.Clean("/"+r), "/") + "/"
		queue = append(queue, dir{r, r, 0})
	}
	out := []feedRec{}
	seen := map[string]bool{}
	for folders := 0; len(queue) > 0 && folders < feedRecFoldersMax && len(out) < feedRecMax; folders++ {
		d := queue[0]
		queue = queue[1:]
		if seen[d.path] {
			continue
		}
		seen[d.path] = true
		c.pause(ctx)
		f, err := e.WC.MovieDir(ctx, d.path)
		if err != nil {
			c.logf("feed refresh: a recording folder could not be read", "box", id, "error", err)
			return nil, err
		}
		folder := strings.Trim(strings.TrimPrefix(d.path, d.root), "/")
		for _, m := range f.Movies {
			if !isRecording(m.Filename) || len(out) >= feedRecMax {
				continue
			}
			p := path.Clean("/" + strings.TrimLeft(m.Filename, "/"))
			if !underAny(p, roots) {
				continue
			}
			r := feedRec{Path: p, Folder: folder, Title: strings.TrimSpace(m.Title), Desc: strings.TrimSpace(m.Description),
				Channel: m.ServiceName, Time: int64(m.Time), Size: int64(m.FileSize)}
			if r.Title == "" {
				r.Title = recfs.Base(p)
			}
			r.Title = feeds.CleanRecTitle(r.Title)
			r.Plot = strings.TrimSpace(m.DescriptionExt)
			if r.Plot == "" {
				r.Plot = r.Desc
			}
			if l, ok := parseMovieLength(m.Length); ok {
				r.Secs = int(l / time.Second)
			}
			if s, ep, ok := feeds.ParseEpisode(r.Title, r.Desc, r.Plot, recfs.Base(p)); ok {
				r.Season, r.Episode = s, ep
			}
			if covers {
				if cp, err := recfs.CleanIn(c.FS, p, roots); err == nil {
					r.Cover, _ = recfs.Covers(c.FS, cp)
				}
			}
			out = append(out, r)
		}
		if d.depth >= indexMaxDepth {
			continue
		}
		subs := append([]string(nil), f.Subfolders...)
		sort.Strings(subs)
		for _, sf := range subs {
			p := strings.TrimSuffix(path.Clean("/"+sf), "/") + "/"
			name := path.Base(strings.TrimSuffix(p, "/"))
			// The old AMS trash folder and hidden folders hold nothing to watch.
			if (name == "trashcan" && d.depth == 0) || strings.HasPrefix(name, ".") || !strings.HasPrefix(p, d.root) {
				continue
			}
			queue = append(queue, dir{p, d.root, d.depth + 1})
		}
	}
	return out, nil
}

// recordingsFor fills snap's recordings: the old copy while it is fresh,
// else a new walk (the old copy again when that fails).
func (c *FeedCache) recordingsFor(ctx context.Context, e boxes.Entry, id string, old, snap *boxSnap) {
	if old != nil && old.recAt != (time.Time{}) && c.now().Sub(old.recAt) < feedRecordingsEvery {
		snap.recs, snap.recAt = old.recs, old.recAt
		return
	}
	recs, err := c.readRecordings(ctx, e, id)
	if err != nil {
		if old != nil {
			snap.recs, snap.recAt = old.recs, old.recAt
		}
		return
	}
	snap.recs, snap.recAt = recs, c.now()
}

// The account's view of the recordings.

// xtreamRec is one recording in the account: a film or an episode.
type xtreamRec struct {
	id       int
	box      string
	rec      feedRec
	cat      int    // the film's category (films only)
	series   int    // the series id (episodes only)
	cover    string // the address of its poster, "" for none
	genres   []string
	overview string
}

type xtreamSeries struct {
	id       int
	name     string
	cat      int
	cover    string
	genres   []string
	overview string
	episodes []*xtreamRec // by season, episode, time
	latest   int64
}

// addRecordings puts the feed's recordings into its account. Called from
// build with c.mu held.
func (c *FeedCache) addRecordings(x *xtreamIndex, f store.Feed, base string, b *builtFeed) {
	multi := len(f.Boxes) > 1
	recTaken, vodCatTaken, serCatTaken, serTaken := map[int]bool{}, map[int]bool{}, map[int]bool{}, map[int]bool{}
	vodCatOf, serCatOf := map[string]int{}, map[string]int{}
	seriesOf := map[string]*xtreamSeries{}
	group := func(boxName, folder string) string {
		g := folder
		if g == "" {
			g = feedRecTopGroup
		}
		if multi {
			g = boxName + ": " + g
		}
		return g
	}
	for _, fb := range f.Boxes {
		s := c.snaps[fb.Box]
		if s == nil {
			continue
		}
		boxName := fb.Box
		if e, ok := c.Boxes.Get(fb.Box); ok && e.Name != "" {
			boxName = e.Name
		}
		recs := append([]feedRec(nil), s.recs...)
		// Newest first, as a recordings list is read.
		sort.SliceStable(recs, func(i, j int) bool { return recs[i].Time > recs[j].Time })
		for _, r := range recs {
			xr := &xtreamRec{id: xtreamNumber("rec:"+fb.Box+":"+r.Path, recTaken), box: fb.Box, rec: r}
			if r.Cover != "" {
				xr.cover = base + FeedsPrefix + f.Key + "/cover/" + strconv.Itoa(xr.id) + ".jpg"
				b.covers[xr.id] = r.Cover
			}
			name := r.Title
			if r.Season > 0 {
				name = feeds.StripEpisode(r.Title)
			}
			if f.Enrich {
				if ex, ok := c.extras[titles.Normalize(name)]; ok {
					xr.genres, xr.overview = ex.Genres, ex.Overview
					if xr.cover == "" && ex.Poster != "" {
						xr.cover = base + FeedsPrefix + f.Key + "/art/" + ex.Poster
						b.art[ex.Poster] = true
					}
				}
			}
			x.recByID[xr.id] = xr
			g := group(boxName, r.Folder)
			if r.Season == 0 {
				cid, ok := vodCatOf[g]
				if !ok {
					cid = xtreamNumber("vod:"+g, vodCatTaken)
					vodCatOf[g] = cid
					x.vodCats = append(x.vodCats, xtreamCat{cid, g})
				}
				xr.cat = cid
				x.films = append(x.films, xr)
				continue
			}
			k := titles.Normalize(name)
			if k == "" {
				k = name
			}
			se := seriesOf[k]
			if se == nil {
				cid, ok := serCatOf[g]
				if !ok {
					cid = xtreamNumber("series:"+g, serCatTaken)
					serCatOf[g] = cid
					x.seriesCats = append(x.seriesCats, xtreamCat{cid, g})
				}
				se = &xtreamSeries{id: xtreamNumber("series:"+k, serTaken), name: name, cat: cid}
				seriesOf[k] = se
				x.series = append(x.series, se)
			}
			xr.series = se.id
			se.episodes = append(se.episodes, xr)
			if r.Time > se.latest {
				se.latest = r.Time
			}
			if se.cover == "" {
				se.cover = xr.cover
			}
			if len(se.genres) == 0 {
				se.genres = xr.genres
			}
			if se.overview == "" {
				se.overview = xr.overview
			}
		}
	}
	for _, se := range x.series {
		x.seriesByID[se.id] = se
		sort.SliceStable(se.episodes, func(i, j int) bool {
			a, b := se.episodes[i].rec, se.episodes[j].rec
			if a.Season != b.Season {
				return a.Season < b.Season
			}
			if a.Episode != b.Episode {
				return a.Episode < b.Episode
			}
			return a.Time < b.Time
		})
	}
	b.recCnt = len(x.recByID)
	b.seriesCnt = len(x.series)
}

// recCandidates are the titles of the recordings of the feeds with
// enrichment and recordings, newest first: a film's title, a series' name.
// Called with c.mu held.
func (c *FeedCache) recCandidates(list []store.Feed, seen map[string]bool) []enrichCand {
	var out []enrichCand
	for _, f := range list {
		if !f.Enrich || !f.Recordings {
			continue
		}
		for _, fb := range f.Boxes {
			s := c.snaps[fb.Box]
			if s == nil {
				continue
			}
			for _, r := range s.recs {
				name, kind := r.Title, ""
				if r.Season > 0 {
					name, kind = feeds.StripEpisode(r.Title), "tv"
				}
				k := titles.Normalize(name)
				if k == "" || seen[k+"|"+kind] {
					continue
				}
				seen[k+"|"+kind] = true
				out = append(out, enrichCand{q: enrich.Query{Title: name, Kind: kind}, key: k, start: -r.Time})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}
