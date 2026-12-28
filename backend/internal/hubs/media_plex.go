package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// Plex naming and the library scan (docs/RENAME_PLAN.md, R5).
//
// Plex's folder names can carry its id tags ("Show (2000) {tvdb-71663}", the
// scheme placeholders {tmdbId} / {tvdbId}) and a series folder carries the
// first-aired year. Neither is in a recording, so — only when a scheme uses
// them (naming.Templates.UsesShowFacts) and a TMDB key is set — the batch asks
// TMDB for the show's year and TheTVDB id, through the show the title was
// matched to in R2 (media_episode.go); a film's TMDB id comes from the lookup
// that completes its year. What stays unknown is left out of the name, never
// guessed.

// PlexScanner is what the batch rename needs of PlexHub: the libraries a scan
// would ask Plex to look at, and the scan. nil, or a Plex that isn't set up,
// leaves the step out.
type PlexScanner interface {
	ScanTargets(ctx context.Context, shows, movies bool) ([]plex.Library, error)
	Scan(ctx context.Context, libs []plex.Library) error
}

// batchPlexScan is the batch plan's answer to "plexScan": the libraries that
// will be scanned after the rename, or why none will.
type batchPlexScan struct {
	Libraries []batchPlexLibrary `json:"libraries,omitempty"`
	// Error: plex_not_configured, plex_offline, plex_unauthorized or
	// plex_no_library (the server has no shown library of the kind).
	Error string `json:"error,omitempty"`
}

type batchPlexLibrary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// CodePlexNoLibrary: Plex answers, but has no (shown) library for the renamed
// recordings.
const CodePlexNoLibrary = "plex_no_library"

// showFacts is what a database knows of a show that a file name can use.
type showFacts struct {
	Year int   `json:"year,omitempty"`
	TVDB int64 `json:"tvdb,omitempty"`
}

const showFactsTTL = 7 * 24 * time.Hour

// resolveShowFacts fills the show year and the TMDB / TheTVDB ids of the
// episode rows. Rows are grouped by title (a show is asked about once); the
// show is the one R2 matched, else the single exact TMDB match.
func (h *Media) resolveShowFacts(ctx context.Context, apiKey, lang string, items []batchItem) {
	if h.Store == nil || h.TMDB == nil {
		return
	}
	groups := map[string][]*batchItem{}
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped || !it.Fields.IsEpisode() || it.Fields.Title == "" {
			continue
		}
		key := titles.Normalize(it.Fields.Title)
		groups[key] = append(groups[key], it)
	}
	ctx, cancel := context.WithTimeout(ctx, batchTMDBTimeout)
	defer cancel()
	sem := make(chan struct{}, maxBatchTMDB)
	var wg sync.WaitGroup
	for key, group := range groups {
		if key == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			var id int64
			for _, it := range group {
				if it.Show != nil && it.Show.Source == SourceTMDB {
					id = it.Show.ID
					break
				}
			}
			if id == 0 {
				show, ok := h.tmdbShow(ctx, key, apiKey, lang, group[0].Fields.Title)
				if !ok {
					return
				}
				id = show.ID
			}
			f := h.tmdbShowFacts(ctx, apiKey, lang, id)
			for _, it := range group {
				it.tmdbID, it.facts = id, f
			}
		}()
	}
	wg.Wait()
}

// tmdbShowFacts is a series' first-aired year and TheTVDB id, cached for a
// week; a stale answer serves while TMDB is down, and each half is simply
// missing when TMDB doesn't give it.
func (h *Media) tmdbShowFacts(ctx context.Context, apiKey, lang string, id int64) showFacts {
	key := "tmdb|showfacts|" + strconv.FormatInt(id, 10) + "|" + lang
	var cached showFacts
	have := false
	if raw, at, ok, err := h.Store.Enrichment(ctx, key); err == nil && ok && json.Unmarshal([]byte(raw), &cached) == nil {
		have = true
		if h.now().Sub(time.Unix(at, 0)) < showFactsTTL {
			return cached
		}
	}
	var f showFacts
	res, derr := h.TMDB.Details(ctx, apiKey, "tv", id, lang)
	_, tvdb, eerr := h.TMDB.ExternalIDs(ctx, apiKey, "tv", id)
	if derr != nil && eerr != nil {
		if have {
			return cached
		}
		return f
	}
	f.Year, f.TVDB = res.Year, tvdb
	if b, err := json.Marshal(f); err == nil {
		_ = h.Store.PutEnrichment(ctx, key, string(b), h.now().Unix())
	}
	return f
}

// withFacts adds what the databases told about the row's show or film to the
// scheme's extras.
func (it *batchItem) withFacts(x naming.Extra) naming.Extra {
	x.TMDBID, x.TVDBID, x.ShowYear = it.tmdbID, it.facts.TVDB, it.facts.Year
	return x
}

// planPlexScan works out the plan's Plex step for the recordings it renames:
// the libraries to scan, or the reason there are none. The step is only
// offered when asked for and is always listed in the preview.
func (h *Media) planPlexScan(ctx context.Context, items []batchItem) (*batchPlexScan, []plex.Library) {
	if h.PlexScan == nil {
		return &batchPlexScan{Error: CodePlexNotConfigured}, nil
	}
	shows, movies := false, false
	for _, it := range items {
		if it.Status != BatchRename {
			continue
		}
		if it.Fields.IsEpisode() {
			shows = true
		} else {
			movies = true
		}
	}
	libs, err := h.PlexScan.ScanTargets(ctx, shows, movies)
	switch {
	case err != nil:
		return &batchPlexScan{Error: plexScanCode(err)}, nil
	case len(libs) == 0:
		return &batchPlexScan{Error: CodePlexNoLibrary}, nil
	}
	out := &batchPlexScan{}
	for _, l := range libs {
		out.Libraries = append(out.Libraries, batchPlexLibrary{ID: l.ID, Title: l.Title})
	}
	return out, libs
}

func plexScanCode(err error) string {
	switch {
	case errors.Is(err, errNotConfigured):
		return CodePlexNotConfigured
	case errors.Is(err, plex.ErrUnauthorized):
		return CodePlexUnauthorized
	}
	return CodePlexOffline
}

// scanPlexAfter asks Plex to scan after the files moved. The rename is done
// by then and stays done: a Plex that went away in between is a note in the
// change log and in the apply answer, not a failure of the rename.
func (h *Media) scanPlexAfter(ctx context.Context, libs []plex.Library) string {
	user, _ := httpx.User(ctx)
	err := h.PlexScan.Scan(ctx, libs)
	entry := store.ChangeEntry{UserID: user.ID, Action: "media.plexScan", Summary: "Asked Plex to scan " + strconv.Itoa(len(libs)) + " library(ies) after the rename"}
	state := "done"
	if err != nil {
		state, entry.Summary = "failed", "Asked Plex to scan after the rename, but it did not answer: "+plexScanCode(err)
	}
	if h.Store != nil {
		_ = h.Store.AppendChange(ctx, entry)
	}
	return state
}

// plexScanChanges are the plan's lines for the scan step.
func plexScanChanges(libs []plex.Library) []plan.Change {
	var out []plan.Change
	for _, l := range libs {
		out = append(out, plan.Change{Type: "plex.scan", After: l.Title})
	}
	return out
}
