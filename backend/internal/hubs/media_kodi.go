package hubs

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Write Kodi files (docs/RENAME_PLAN.md, R6): the .nfo files and artwork
// Kodi reads next to the videos (naming/kodi.go), for recordings already
// named and sorted by the scheme — its own plan, after the rename.
//
// Which show or film a recording is comes the way the batch rename finds it
// (the Plex id tag in its name, the show remembered in R2, else one exact
// TMDB match); what's in the files comes from TMDB, the logo from fanart.tv
// (when its key is set). A recording that isn't settled that way gets
// nothing — no guessing. Never overwrites: a file that is there stays as it
// is, checked at preview and again at write time (recfs.Create refuses an
// existing file). Preview and confirm, all or nothing.

// Kodi item states and reasons.
const (
	KodiWrite    = "write"
	KodiHasFiles = "has_files" // everything Kodi reads is there already
	KodiSkipped  = "skipped"
	// CodeNoEpisode: a series recording without season and episode (rename it
	// by the scheme first); CodeNoShowFolder: an episode not in a series
	// folder of its own (Kodi needs one for tvshow.nfo).
	CodeNoEpisode    = "no_episode"
	CodeNoShowFolder = "no_show_folder"
	// kodiImageSize is the TMDB width written for Kodi: posters and backdrops
	// large enough for a TV's library view.
	kodiImageSize = "w780"
)

type kodiRequest struct {
	Paths []string `json:"paths"`
}

type kodiItem struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Kind    string `json:"kind,omitempty"` // "movie" or "episode"
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	// Show is the series folder (relative to the recording folder), whose
	// files are listed under shows.
	Show string `json:"show,omitempty"`
	// Files are the names written next to the recording; Kept the ones Kodi
	// reads that are there already and stay as they are.
	Files []string `json:"files,omitempty"`
	Kept  []string `json:"kept,omitempty"`
}

// kodiShow is one series folder's own files.
type kodiShow struct {
	Folder string   `json:"folder"`
	Title  string   `json:"title"`
	Files  []string `json:"files,omitempty"`
	Kept   []string `json:"kept,omitempty"`
}

// kodiWrite is one file the plan writes: an .nfo's text, or a picture from
// TMDB ("tmdb") or fanart.tv ("fanart").
type kodiWrite struct {
	To     string `json:"to"`
	Source string `json:"source"` // "nfo", "tmdb", "fanart"
	From   string `json:"from,omitempty"`
	data   []byte
}

// kodiTitle is what TMDB (and fanart.tv) know of one film or series.
type kodiTitle struct {
	res  tmdb.Result
	imdb string
	tvdb int64
	logo string
	eps  []tmdb.Episode
	ok   bool
}

func (h *Media) planKodiFiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req kodiRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Paths) == 0 || len(req.Paths) > maxPathsPerPlan {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"paths": [...] (1–%d)}`, maxPathsPerPlan))
		return
	}
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	v, err := h.Settings.Values(ctx, user)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	key := v.String(connector.KeyTMDBAPIKey)
	if key == "" || h.TMDB == nil || h.Enrich == nil {
		httpx.WriteError(w, r, http.StatusConflict, "tmdb_not_configured", "configure a TMDB API key in Settings first")
		return
	}
	fanartKey := v.String(connector.KeyFanartAPIKey)
	lang := tmdbLanguage(v)

	// What each recording is: the fields its metadata and its own name give,
	// then the same lookups as the batch rename.
	items := make([]batchItem, 0, len(req.Paths))
	skipped := []kodiItem{}
	seen := map[string]bool{}
	for _, raw := range req.Paths {
		p, err := recfs.CleanIn(h.FS, raw, roots)
		if err == nil {
			_, err = recfs.Files(h.FS, p)
		}
		if err != nil {
			skipped = append(skipped, kodiItem{Path: raw, Title: recfs.Base(raw), Status: KodiSkipped, Reason: recfsCode(err)})
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		meta := h.readMeta(p, roots)
		f := kodiFields(naming.FromMetadata(meta.title, meta.description, meta.folders), recfs.Base(p))
		recTitle, _ := naming.TitleFromFileName(meta.title)
		it := batchItem{Path: p, Before: recfs.Base(p), Fields: f, base: f, raw: raw, recTitle: recTitle, recDesc: meta.description}
		if tm, _ := naming.IDTags(append([]string{recfs.Base(p)}, meta.folders...)...); tm > 0 {
			it.tmdbID = tm
			if f.IsEpisode() {
				it.Show = &batchShow{Source: SourceTMDB, ID: tm}
			}
		}
		items = append(items, it)
	}
	tagged := map[string]int64{}
	for _, it := range items {
		if it.tmdbID > 0 && !it.Fields.IsEpisode() {
			tagged[it.Path] = it.tmdbID
		}
	}
	h.recogniseEpisodes(ctx, v, key, lang, items)
	h.completeFromTMDB(ctx, key, lang, items)
	h.resolveShowFacts(ctx, key, lang, items)
	for i := range items {
		if id, ok := tagged[items[i].Path]; ok && !items[i].Fields.IsEpisode() {
			items[i].tmdbID = id // the film's own tag wins over a title search
		}
	}

	// What TMDB knows of each film and series, once per title.
	titles := h.kodiTitles(ctx, key, fanartKey, lang, items)

	out := map[string]any{"fanart": fanartKey != ""}
	var writes []kodiWrite
	var changes []plan.Change
	var watched []string // the recordings, which must still be where they are
	considered := map[string]bool{}
	exists := func(p string) bool { _, err := h.FS.Lstat(p); return err == nil }
	add := func(dir, name, source, from string, data []byte, files, kept *[]string) {
		to := path.Join(dir, name)
		switch {
		case considered[to]:
			return // a show's files, already listed by an earlier episode
		case (source != "nfo" && from == "") || (source == "nfo" && data == nil):
			return // nothing to write it from
		case exists(to):
			considered[to] = true
			*kept = append(*kept, name)
			return
		}
		considered[to] = true
		*files = append(*files, name)
		writes = append(writes, kodiWrite{To: to, Source: source, From: from, data: data})
		changes = append(changes, plan.Change{Type: "file.create", After: to})
	}

	shows := map[string]*kodiShow{}
	var showOrder []string
	genres := h.Enrich.GenreNames(ctx, key, lang)
	kodiItems := make([]kodiItem, 0, len(items)+len(skipped))
	for i := range items {
		it := &items[i]
		ki := kodiItem{Path: it.Path, Title: it.Fields.Title, Status: KodiSkipped}
		dir, base := path.Dir(it.Path), recfs.Base(it.Path)
		root := rootOf(it.Path, roots)
		t := titles[kodiKey(it)]
		switch {
		case it.Fields.IsEpisode():
			ki.Kind, ki.Season, ki.Episode = "episode", it.Fields.Season, it.Fields.Episode
		case it.Show != nil:
			ki.Kind = "episode" // the show is known, its episode isn't
		case it.tmdbID > 0:
			ki.Kind = "movie"
		}
		switch {
		case ki.Kind == "episode" && !it.Fields.IsEpisode():
			ki.Reason = CodeNoEpisode
		case t == nil || it.tmdbID == 0:
			ki.Reason = CodeNoMatch
		case !t.ok:
			ki.Reason = "tmdb_unavailable"
		}
		if ki.Reason != "" {
			kodiItems = append(kodiItems, ki)
			continue
		}
		if t.res.Title != "" {
			ki.Title = t.res.Title
		}
		info := kodiInfo(t, it.tmdbID, genres)
		if ki.Kind == "movie" {
			add(dir, base+".nfo", "nfo", "", naming.MovieNFO(info), &ki.Files, &ki.Kept)
			add(dir, naming.KodiMoviePoster(base, naming.ImageExt(t.res.PosterPath)), "tmdb", t.res.PosterPath, nil, &ki.Files, &ki.Kept)
			add(dir, naming.KodiMovieFanart(base, naming.ImageExt(t.res.BackdropPath)), "tmdb", t.res.BackdropPath, nil, &ki.Files, &ki.Kept)
			add(dir, naming.KodiMovieLogo(base), "fanart", pngOnly(t.logo), nil, &ki.Files, &ki.Kept)
		} else {
			showDir := naming.KodiShowFolder(dir)
			if showDir == root || !strings.HasPrefix(showDir, root+"/") {
				ki.Reason = CodeNoShowFolder
				kodiItems = append(kodiItems, ki)
				continue
			}
			ki.Show = strings.TrimPrefix(showDir, root+"/")
			ep := kodiEpisode(it, t, ki.Title)
			add(dir, base+".nfo", "nfo", "", naming.EpisodeNFO(ep), &ki.Files, &ki.Kept)
			s := shows[showDir]
			if s == nil {
				s = &kodiShow{Folder: ki.Show, Title: ki.Title}
				shows[showDir] = s
				showOrder = append(showOrder, showDir)
				add(showDir, naming.KodiShowNFO, "nfo", "", naming.ShowNFO(info), &s.Files, &s.Kept)
				add(showDir, naming.KodiShowPoster(naming.ImageExt(t.res.PosterPath)), "tmdb", t.res.PosterPath, nil, &s.Files, &s.Kept)
				add(showDir, naming.KodiShowFanart(naming.ImageExt(t.res.BackdropPath)), "tmdb", t.res.BackdropPath, nil, &s.Files, &s.Kept)
				add(showDir, naming.KodiShowLogo, "fanart", pngOnly(t.logo), nil, &s.Files, &s.Kept)
			}
			for _, season := range t.res.Seasons {
				if season.Number == it.Fields.Season {
					add(showDir, naming.KodiSeasonPoster(season.Number, naming.ImageExt(season.PosterPath)), "tmdb", season.PosterPath, nil, &s.Files, &s.Kept)
				}
			}
		}
		ki.Status = KodiHasFiles
		if len(ki.Files) > 0 {
			ki.Status = KodiWrite
		}
		watched = append(watched, it.Path)
		kodiItems = append(kodiItems, ki)
	}
	kodiItems = append(kodiItems, skipped...)
	showList := make([]*kodiShow, 0, len(showOrder))
	for _, d := range showOrder {
		showList = append(showList, shows[d])
	}
	out["items"], out["shows"] = kodiItems, showList
	if len(writes) == 0 {
		httpx.WriteJSON(w, http.StatusOK, out) // nothing to do: no plan
		return
	}

	nfos := 0
	targets := append([]string(nil), watched...)
	for _, kw := range writes {
		targets = append(targets, kw.To)
		if kw.Source == "nfo" {
			nfos++
		}
	}
	fp := func(context.Context) (string, error) { return h.filesFingerprint(targets), nil }
	current, _ := fp(ctx)
	out["plan"] = h.Plans.Create(ctx, user, plan.Draft{
		Action:      "media.writeKodi",
		Changes:     changes,
		Summary:     fmt.Sprintf("Wrote %d Kodi file(s) next to recordings (%d .nfo, %d pictures)", len(writes), nfos, len(writes)-nfos),
		Detail:      map[string]any{"writes": writes},
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			return h.writeKodiFiles(ctx, writes)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, out)
}

// kodiFields takes what a recording's own name says when its metadata says
// less: a recording renamed by the scheme keeps the broadcast title in its
// .meta, and its season and episode (or year) only in its name.
func kodiFields(meta naming.Fields, base string) naming.Fields {
	ff := naming.FromFileName(base)
	switch {
	case meta.IsEpisode():
		return meta
	case ff.IsEpisode():
		return ff
	case meta.Year == 0 && ff.Year != 0 && strings.EqualFold(ff.Title, meta.Title):
		meta.Year = ff.Year
	}
	return meta
}

// kodiKey groups the rows that are one film or one series.
func kodiKey(it *batchItem) string {
	if it.Fields.IsEpisode() || it.Show != nil {
		return fmt.Sprintf("tv|%d", it.tmdbID)
	}
	return fmt.Sprintf("movie|%d", it.tmdbID)
}

// kodiTitles asks TMDB (and fanart.tv) about each film and series once, a few
// at a time within the batch's time budget.
func (h *Media) kodiTitles(ctx context.Context, key, fanartKey, lang string, items []batchItem) map[string]*kodiTitle {
	out := map[string]*kodiTitle{}
	want := map[string]*batchItem{}
	for i := range items {
		it := &items[i]
		if it.tmdbID > 0 && (it.Fields.IsEpisode() || it.Show == nil) {
			if k := kodiKey(it); out[k] == nil {
				out[k], want[k] = &kodiTitle{}, it
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, batchTMDBTimeout)
	defer cancel()
	sem := make(chan struct{}, maxBatchTMDB)
	var wg sync.WaitGroup
	for k, it := range want {
		t := out[k]
		kind := "movie"
		if it.Fields.IsEpisode() {
			kind = "tv"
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
			res, err := h.TMDB.Details(ctx, key, kind, it.tmdbID, lang)
			if err != nil {
				return
			}
			t.res, t.ok = res, true
			t.imdb, t.tvdb, _ = h.TMDB.ExternalIDs(ctx, key, kind, it.tmdbID)
			if t.tvdb == 0 {
				t.tvdb = it.facts.TVDB
			}
			if kind == "tv" {
				t.eps = h.tmdbEpisodes(ctx, key, lang, it.tmdbID)
			}
			if fanartKey != "" {
				if x := h.Enrich.Extras(ctx, enrich.ExtrasKeys{TMDB: key, Fanart: fanartKey}, lang, kind, it.tmdbID); x != nil {
					t.logo = x.Logo
				}
			}
		}()
	}
	wg.Wait()
	return out
}

// kodiInfo is the .nfo's view of a film or series.
func kodiInfo(t *kodiTitle, id int64, genres map[int]string) naming.KodiInfo {
	k := naming.KodiInfo{
		Title: t.res.Title, OriginalTitle: t.res.OriginalTitle, Year: t.res.Year, Premiered: t.res.Date,
		Plot: t.res.Overview, Rating: t.res.Rating, Votes: t.res.Votes, TMDB: id, TVDB: t.tvdb, IMDb: t.imdb,
	}
	for _, g := range t.res.GenreIDs {
		if n, ok := genres[g]; ok {
			k.Genres = append(k.Genres, n)
		}
	}
	return k
}

// kodiEpisode is the episode's .nfo: TMDB's episode where its season list has
// it, else what the recording itself says.
func kodiEpisode(it *batchItem, t *kodiTitle, show string) naming.KodiEpisode {
	e := naming.KodiEpisode{
		Title: it.Fields.EpisodeTitle, ShowTitle: show, Season: it.Fields.Season, Episode: it.Fields.Episode, Plot: it.recDesc,
	}
	for _, ep := range t.eps {
		if ep.Season == e.Season && ep.Number == e.Episode {
			if ep.Name != "" {
				e.Title = ep.Name
			}
			if ep.Overview != "" {
				e.Plot = ep.Overview
			}
			e.Aired, e.TMDB = ep.AirDate, ep.ID
			break
		}
	}
	if e.Title == "" {
		e.Title = fmt.Sprintf("S%02dE%02d", e.Season, e.Episode)
	}
	return e
}

// pngOnly keeps a fanart.tv logo only as the PNG Kodi's clearlogo is.
func pngOnly(p string) string {
	if strings.HasSuffix(p, ".png") {
		return p
	}
	return ""
}

// writeKodiFiles fetches every picture first (through enrichment's image
// cache), checks it is the kind its name says, then creates the files — all
// or nothing: a failure removes the files this call created.
func (h *Media) writeKodiFiles(ctx context.Context, writes []kodiWrite) error {
	data := make([][]byte, len(writes))
	for i, kw := range writes {
		if kw.Source == "nfo" {
			data[i] = kw.data
			continue
		}
		var b []byte
		var ct string
		var err error
		if kw.Source == "fanart" {
			b, ct, err = h.Enrich.Logo(ctx, kw.From)
		} else {
			b, ct, err = h.Enrich.Image(ctx, kodiImageSize, kw.From)
		}
		if err != nil {
			return err
		}
		want := "image/jpeg"
		if strings.HasSuffix(kw.To, ".png") {
			want = "image/png"
		}
		if http.DetectContentType(b) != want || (ct != "" && ct != want) {
			return fmt.Errorf("kodi %s: not a %s", kw.From, want)
		}
		data[i] = b
	}
	var made []string
	for i, kw := range writes {
		if err := h.FS.Create(kw.To, data[i]); err != nil {
			for _, f := range made {
				_ = h.FS.Remove(f)
			}
			return err
		}
		made = append(made, kw.To)
	}
	return nil
}
