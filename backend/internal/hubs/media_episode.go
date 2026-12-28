package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/tvmaze"
)

// Recognising the episode of a series recording (docs/RENAME_PLAN.md, R2).
// For a bare title the show is looked up on TMDB (TVmaze as the second
// source), its season list fetched, and the recording held against it
// (naming.MatchEpisode). Only an exact or clear match fills season and
// episode; anything else leaves the row unclear, with the episodes it came
// close to as candidates. Which show a title is stays remembered per box
// (store.ShowMatch), so a show is asked about once, and the person can
// correct it from the preview (setShowMatch).

// batchShow is the show a row's title was matched to, for the preview to
// show and the person to correct.
type batchShow struct {
	Source string `json:"source"` // SourceTMDB or SourceTVmaze
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	// Title is the recording's title the match is remembered for; Manual says
	// the person chose it.
	Title  string `json:"title"`
	Manual bool   `json:"manual,omitempty"`
}

// episodeCandidate is an episode a recording might be, from a source.
type episodeCandidate struct {
	source string
	ep     naming.EpisodeInfo
}

const (
	maxEpisodeSearch = 8 // results of a show search the person picks from
)

// showGuide is a show with its season list.
type showGuide struct {
	show batchShow
	eps  []naming.EpisodeInfo
}

// recogniseEpisodes fills season, episode and episode title of the rows that
// are a bare title, where TMDB or TVmaze settles them. Rows are grouped by
// title, so a show is looked up once however many episodes are in the batch;
// whatever doesn't answer within the batch's time budget stays as it was.
func (h *Media) recogniseEpisodes(ctx context.Context, v settings.Values, tmdbKey, lang string, items []batchItem) {
	if h.Store == nil {
		return
	}
	tvmazeOn := h.TVmaze != nil && v.Bool(connector.KeyTVmazeEnabled)
	groups := map[string][]*batchItem{}
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped || it.Fields.IsEpisode() || it.Fields.Year != 0 || it.Fields.Title == "" {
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
			title := group[0].Fields.Title
			var guides []*showGuide
			if tmdbKey != "" && h.TMDB != nil {
				if g := h.tmdbGuide(ctx, key, tmdbKey, lang, title); g != nil {
					guides = append(guides, g)
				}
			}
			h.matchGroup(group, guides, SourceTMDB)
			if !tvmazeOn || ctx.Err() != nil {
				return
			}
			var open []*batchItem // the rows TMDB left unmatched
			for _, it := range group {
				if !it.Fields.IsEpisode() {
					open = append(open, it)
				}
			}
			if len(open) == 0 {
				return
			}
			if g := h.tvmazeGuide(ctx, key, title); g != nil {
				h.matchGroup(open, []*showGuide{g}, SourceTVmaze)
			}
		}()
	}
	wg.Wait()
}

// matchGroup holds each row against the guides' season lists.
func (h *Media) matchGroup(group []*batchItem, guides []*showGuide, source string) {
	for _, g := range guides {
		for _, it := range group {
			if it.Show == nil {
				show := g.show
				it.Show = &show
			}
			if len(g.eps) == 0 {
				continue
			}
			rec := naming.Recording{Title: it.recTitle, Description: it.recDesc, Aired: h.extraFor(it.Path, nil).Date}
			m := naming.MatchEpisode(it.Fields.Title, rec, g.eps)
			if m.Level != naming.MatchNone {
				it.Fields.Season, it.Fields.Episode, it.Fields.EpisodeTitle = m.Episode.Season, m.Episode.Number, m.Episode.Name
				it.fillSource, it.fillClear = source, m.Level == naming.MatchClear
				it.Show = &batchShow{Source: g.show.Source, ID: g.show.ID, Name: g.show.Name, Title: g.show.Title, Manual: g.show.Manual}
				continue
			}
			for _, c := range m.Candidates {
				it.episodeCands = append(it.episodeCands, episodeCandidate{source: source, ep: c})
			}
		}
	}
}

// tmdbGuide is the TMDB series a title is (remembered, else the one exact
// title match) with its season list; nil when there is none.
func (h *Media) tmdbGuide(ctx context.Context, key, apiKey, lang, title string) *showGuide {
	show, ok := h.tmdbShow(ctx, key, apiKey, lang, title)
	if !ok {
		return nil
	}
	g := &showGuide{show: show}
	for _, e := range h.tmdbEpisodes(ctx, apiKey, lang, show.ID) {
		g.eps = append(g.eps, naming.EpisodeInfo{Season: e.Season, Number: e.Number, Name: e.Name, AirDate: e.AirDate, Overview: e.Overview, Still: e.StillPath})
	}
	return g
}

// tmdbShow is the TMDB series a title is: the remembered match, else the one
// exact title match (two shows of one name are not guessed).
func (h *Media) tmdbShow(ctx context.Context, key, apiKey, lang, title string) (batchShow, bool) {
	return h.rememberedShow(ctx, key, SourceTMDB, title, func() (int64, string, bool) {
		results, err := h.TMDB.Search(ctx, apiKey, title, lang)
		if err != nil {
			return 0, "", false
		}
		var hit []tmdb.Result
		for _, r := range results {
			if r.Kind == "tv" && (titles.Normalize(r.Title) == key || titles.Normalize(r.OriginalTitle) == key) {
				hit = append(hit, r)
			}
		}
		if len(hit) != 1 {
			return 0, "", false
		}
		return hit[0].ID, hit[0].Title, true
	})
}

// tvmazeGuide is the same for TVmaze.
func (h *Media) tvmazeGuide(ctx context.Context, key, title string) *showGuide {
	show, ok := h.rememberedShow(ctx, key, SourceTVmaze, title, func() (int64, string, bool) {
		shows, err := h.TVmaze.SearchShows(ctx, title)
		if err != nil {
			return 0, "", false
		}
		var best *tvmaze.Show
		for i := range shows {
			if titles.Normalize(shows[i].Name) == key && (best == nil || shows[i].Score > best.Score) {
				best = &shows[i]
			}
		}
		if best == nil {
			return 0, "", false
		}
		return best.ID, best.Name, true
	})
	if !ok {
		return nil
	}
	g := &showGuide{show: show}
	for _, e := range h.tvmazeEpisodes(ctx, show.ID) {
		g.eps = append(g.eps, naming.EpisodeInfo{Season: e.Season, Number: e.Number, Name: e.Name, AirDate: e.Airdate})
	}
	return g
}

// rememberedShow answers from the remembered match, else asks search once and
// remembers what it found (a miss is remembered for a few days).
func (h *Media) rememberedShow(ctx context.Context, key, source, title string, search func() (int64, string, bool)) (batchShow, bool) {
	m, ok, err := h.Store.ShowMatch(ctx, key, source)
	if err == nil && ok {
		if m.ID == 0 {
			return batchShow{}, false // the person said: not a show there
		}
		return batchShow{Source: source, ID: m.ID, Name: m.Name, Title: title, Manual: m.Manual}, true
	}
	missKey := "showmiss|" + source + "|" + key
	if _, at, ok, err := h.Store.Enrichment(ctx, missKey); err == nil && ok && h.now().Sub(time.Unix(at, 0)) < showMissTTL {
		return batchShow{}, false
	}
	id, name, found := search()
	if ctx.Err() != nil {
		return batchShow{}, false
	}
	if !found {
		_ = h.Store.PutEnrichment(ctx, missKey, "", h.now().Unix())
		return batchShow{}, false
	}
	_ = h.Store.PutShowMatch(ctx, key, source, store.ShowMatch{ID: id, Name: name})
	return batchShow{Source: source, ID: id, Name: name, Title: title}, true
}

func (h *Media) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// tmdbEpisodes is a series' season list, cached for half a day; a stale list
// serves while TMDB is down.
func (h *Media) tmdbEpisodes(ctx context.Context, apiKey, lang string, id int64) []tmdb.Episode {
	key := "tmdb|eps2|" + strconv.FormatInt(id, 10) + "|" + lang // eps2: the list now carries the still
	var cached []tmdb.Episode
	have := false
	if raw, at, ok, err := h.Store.Enrichment(ctx, key); err == nil && ok && json.Unmarshal([]byte(raw), &cached) == nil {
		have = true
		if h.now().Sub(time.Unix(at, 0)) < episodesCacheTTL {
			return cached
		}
	}
	eps, err := h.TMDB.Episodes(ctx, apiKey, id, lang)
	if err != nil {
		if have {
			return cached
		}
		return nil
	}
	if b, err := json.Marshal(eps); err == nil {
		_ = h.Store.PutEnrichment(ctx, key, string(b), h.now().Unix())
	}
	return eps
}

// tvmazeEpisodes shares SeriesHub's cache entry (same key, same format).
func (h *Media) tvmazeEpisodes(ctx context.Context, id int64) []tvmaze.Episode {
	key := "tvmaze|eps|" + strconv.FormatInt(id, 10)
	var cached []tvmaze.Episode
	have := false
	if raw, at, ok, err := h.Store.Enrichment(ctx, key); err == nil && ok && json.Unmarshal([]byte(raw), &cached) == nil {
		have = true
		if h.now().Sub(time.Unix(at, 0)) < episodesCacheTTL {
			return cached
		}
	}
	eps, err := h.TVmaze.Episodes(ctx, id)
	if err != nil {
		if have {
			return cached
		}
		return nil
	}
	if b, err := json.Marshal(eps); err == nil {
		_ = h.Store.PutEnrichment(ctx, key, string(b), h.now().Unix())
	}
	return eps
}

// episodeCandidateNames turns the episodes a row came close to into names, by
// the scheme, without the one already shown and the ones already offered.
func episodeCandidateNames(it *batchItem, tpls naming.Templates, extra naming.Extra, name string, have []batchCandidate) []batchCandidate {
	seen := map[string]bool{name: true}
	for _, c := range have {
		seen[c.Name] = true
	}
	var out []batchCandidate
	for _, c := range it.episodeCands {
		f := it.Fields
		f.Season, f.Episode, f.EpisodeTitle = c.ep.Season, c.ep.Number, c.ep.Name
		if n := tpls.Render(f, extra); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, batchCandidate{Name: n, Source: c.source})
		}
	}
	return out
}

// ---- Correcting the show -------------------------------------------------

type showSearchRequest struct {
	Title string `json:"title"`
}

type showHit struct {
	Source string `json:"source"`
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Year   int    `json:"year,omitempty"`
}

// searchShows lists the series TMDB and TVmaze know under a title, for the
// person to pick the right one in the preview. Read-only despite the POST.
func (h *Media) searchShows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req showSearchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || strings.TrimSpace(req.Title) == "" || len([]rune(req.Title)) > 200 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"title"}`)
		return
	}
	v, err := h.Settings.Values(ctx, user)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	out := []showHit{}
	if key := v.String(connector.KeyTMDBAPIKey); key != "" && h.TMDB != nil {
		if results, err := h.TMDB.Search(ctx, key, req.Title, tmdbLanguage(v)); err == nil {
			for _, res := range results {
				if res.Kind == "tv" && len(out) < maxEpisodeSearch {
					out = append(out, showHit{Source: SourceTMDB, ID: res.ID, Name: res.Title, Year: res.Year})
				}
			}
		}
	}
	if h.TVmaze != nil && v.Bool(connector.KeyTVmazeEnabled) {
		if shows, err := h.TVmaze.SearchShows(ctx, req.Title); err == nil {
			n := 0
			for _, s := range shows {
				if n++; n > maxEpisodeSearch {
					break
				}
				year, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(s.Premiered, "-", 2)[0]))
				out = append(out, showHit{Source: SourceTVmaze, ID: s.ID, Name: s.Name, Year: year})
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": out})
}

type showMatchRequest struct {
	Title  string `json:"title"`
	Source string `json:"source"` // tmdb | tvmaze
	// ID is the show on that source; 0 says "this title is not a show there".
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Forget removes the remembered match, and the next preview searches again.
	Forget bool `json:"forget"`
}

// setShowMatch remembers which show a recording title is, for this box. It
// changes no recording: the next batch preview uses it (and still shows what
// would happen before anything is renamed).
func (h *Media) setShowMatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req showMatchRequest
	key := ""
	if err := httpx.DecodeJSON(r, &req); err == nil {
		key = titles.Normalize(req.Title)
	}
	if key == "" || len([]rune(req.Title)) > 200 || (req.Source != SourceTMDB && req.Source != SourceTVmaze) ||
		req.ID < 0 || len([]rune(req.Name)) > 200 || (req.ID > 0 && strings.TrimSpace(req.Name) == "") {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"title", "source": "tmdb"|"tvmaze", "id", "name"} or {"title", "source", "forget": true}`)
		return
	}
	if h.Store == nil {
		httpx.WriteError(w, r, http.StatusConflict, "unavailable", "nothing to remember matches with")
		return
	}
	var err error
	if req.Forget {
		err = h.Store.ForgetShowMatch(ctx, key, req.Source)
	} else {
		err = h.Store.PutShowMatch(ctx, key, req.Source, store.ShowMatch{ID: req.ID, Name: strings.TrimSpace(req.Name), Manual: true})
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not remember the match")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
