package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Batch rename: many recordings renamed by the user's naming scheme
// (media_naming.go) in one go — the "rename this whole season" case. Still
// preview and confirm (PRINCIPLES.md): the plan lists every recording
// before → after, and what it leaves alone and why; one confirm applies
// all of it, all or nothing (a failure rolls every recording back).

type batchRenameRequest struct {
	Paths []string `json:"paths"`
	// Source of the fields: "metadata" (the recording's own .ts.meta and
	// folder names, default) or "tmdb" (metadata, completed by TMDB: a
	// film's year, an episode's title — only on an exact title match).
	Source string `json:"source"`
	// Folders also sorts recordings into folders by the folder schemes
	// (Settings → Recordings), relative to their recording folder;
	// missing folders are created on apply.
	Folders bool `json:"folders"`
	// Names are names the person chose in the preview — a candidate or one
	// typed by hand — by path: {path: base name, without .ts}. The preview is
	// worked out again with them; they go through the same name check,
	// sanitizer and duplicate handling as every other name.
	Names map[string]string `json:"names"`
	// AI asks the AI about the rows that are still unclear (one call for all
	// of them, counted against the daily limit). AIAnswers are the answers a
	// previous preview carried, sent back so planning again doesn't ask again.
	AI        bool                     `json:"ai"`
	AIAnswers map[string]batchAIAnswer `json:"aiAnswers"`
	// PlexScan adds a step to the plan: after the files moved, ask the
	// connected Plex to scan its library (media_plex.go). Off by default.
	PlexScan bool `json:"plexScan"`
	// JellyfinScan is the same for the connected Jellyfin or Emby server
	// (media_jellyfin.go). Off by default.
	JellyfinScan bool `json:"jellyfinScan"`
}

// Where a name comes from (batchItem.Source and batchCandidate.Source).
// TVmaze and the AI are filled in by R2 and R4 (docs/RENAME_PLAN.md).
const (
	SourceMetadata = "metadata" // the recording's own .ts.meta and folders
	SourceFilename = "filename" // the title read from the box's file name
	SourceTMDB     = "tmdb"
	SourceTVmaze   = "tvmaze"
	SourceAI       = "ai"
	SourceManual   = "manual" // typed or chosen by the person
)

// How sure a name is.
const (
	ConfidenceSure    = "sure"    // season and episode, or a year, are known
	ConfidenceLikely  = "likely"  // known, but read from a file name
	ConfidenceUnclear = "unclear" // a bare title, or a name made unique by the day
)

// batchCandidate is another name a recording could get, and where it comes from.
type batchCandidate struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// Batch item states.
const (
	BatchRename    = "rename"
	BatchUnchanged = "unchanged" // already named by the scheme
	BatchSkipped   = "skipped"   // see Reason
)

type batchItem struct {
	Path   string `json:"path"`
	Before string `json:"before"` // base name, without .ts
	After  string `json:"after,omitempty"`
	// Folder is the new folder relative to the recording folder, set when
	// the recording moves ("FBI - Most Wanted/Staffel 05").
	Folder string        `json:"folder,omitempty"`
	Files  int           `json:"files,omitempty"`
	Fields naming.Fields `json:"fields"`
	Status string        `json:"status"`
	// Reason for a skip: an error code under error.media (target_exists,
	// duplicate_target, invalid_name, media_in_use, not_a_recording).
	Reason string `json:"reason,omitempty"`
	// Source and Confidence tell where After comes from and how sure it is;
	// Candidates are the other names the sources gave.
	Source     string           `json:"source,omitempty"`
	Confidence string           `json:"confidence,omitempty"`
	Candidates []batchCandidate `json:"candidates,omitempty"`
	// Show is the series the title was matched to (R2), when it was looked up.
	Show *batchShow `json:"show,omitempty"`
	// AI is the AI's answer for the row (R4): the fields it read from the
	// recording and why. Source is "ai" while the row carries its name.
	AI *batchAIAnswer `json:"ai,omitempty"`

	recTitle     string // the broadcast title and guide text, to match episodes with
	recDesc      string
	fillSource   string             // SourceTMDB or SourceTVmaze when the episode was recognised
	ai           *batchAIAnswer     // the AI's answer taken into Fields
	preAI        naming.Fields      // the fields before the AI's
	fillClear    bool               // ... by a clear (not exact) match
	episodeCands []episodeCandidate // episodes a recording came close to
	raw          string             // the path as the request had it
	base         naming.Fields      // before TMDB completed it
	baseSource   string             // SourceMetadata or SourceFilename
	tmdbID       int64              // the film's or show's TMDB id, when known (media_plex.go)
	facts        showFacts          // the show's year and TheTVDB id
}

// maxBatchTMDB caps parallel TMDB lookups, and batchTMDBTimeout the whole
// batch's, so 200 recordings don't hang the preview.
const (
	maxBatchTMDB     = 4
	batchTMDBTimeout = 15 * time.Second
)

func (h *Media) planBatchRename(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	var req batchRenameRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Paths) == 0 || len(req.Paths) > maxPathsPerPlan ||
		(req.Source != "" && req.Source != "metadata" && req.Source != "tmdb") || len(req.Names) > maxPathsPerPlan || len(req.AIAnswers) > maxPathsPerPlan {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"paths": [...] (1–%d), "source": "metadata"|"tmdb"}`, maxPathsPerPlan))
		return
	}
	res, err := h.buildBatchRename(ctx, user, req)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	out := map[string]any{"items": res.Items}
	if res.Plan != nil {
		out["folders"] = res.Folders
		if res.PlexScan != nil {
			out["plexScan"] = res.PlexScan
		}
		if res.JellyfinScan != nil {
			out["jellyfinScan"] = res.JellyfinScan
		}
		out["plan"] = *res.Plan
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// batchRenameResult is a batch rename worked out: a row per recording, and
// the plan when there is anything to do (nil when every row is unchanged or
// skipped).
type batchRenameResult struct {
	Items        []batchItem
	Folders      []string
	PlexScan     *batchPlexScan
	JellyfinScan *batchJellyfinScan
	Plan         *plan.Plan
}

// buildBatchRename is the batch rename's preview, shared by the REST route
// and the recordings.rename capability (media_rename_capability.go). A
// refusal is a planError.
func (h *Media) buildBatchRename(ctx context.Context, user store.User, req batchRenameRequest) (batchRenameResult, error) {
	roots, err := h.fileOpsRoots(ctx)
	if err != nil {
		return batchRenameResult{}, err
	}

	var tmdbKey, tmdbLang string
	var vals settings.Values
	if req.Source == "tmdb" {
		v, err := h.Settings.Values(ctx, user)
		if err != nil {
			return batchRenameResult{}, newPlanError(http.StatusInternalServerError, "internal", "could not read settings")
		}
		vals = v
		if tmdbKey = v.String(connector.KeyTMDBAPIKey); tmdbKey == "" || h.TMDB == nil {
			return batchRenameResult{}, newPlanError(http.StatusConflict, "tmdb_not_configured", "configure a TMDB API key in Settings first")
		}
		tmdbLang = tmdbLanguage(v)
	}

	inUse, err := h.inUseChecker(ctx)
	if err != nil {
		return batchRenameResult{}, newPlanError(http.StatusBadGateway, "webcontrol_unavailable", "could not check whether the recordings are in use")
	}
	tpls := h.templates(ctx)
	tagEmby := h.tagEmby(ctx)
	channels := map[string]map[string]string{} // folder → file → channel

	items := make([]batchItem, 0, len(req.Paths))
	seen := map[string]bool{}
	for _, raw := range req.Paths {
		p, err := recfs.CleanIn(h.FS, raw, roots)
		if err == nil {
			_, err = recfs.Files(h.FS, p)
		}
		if err != nil {
			items = append(items, batchItem{Path: raw, Before: recfs.Base(raw), Status: BatchSkipped, Reason: recfsCode(err)})
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		meta := h.readMeta(p, roots)
		fields := naming.FromMetadata(meta.title, meta.description, meta.folders)
		src := SourceMetadata
		if _, fromName := naming.TitleFromFileName(meta.title); fromName {
			src = SourceFilename
		}
		recTitle, _ := naming.TitleFromFileName(meta.title)
		items = append(items, batchItem{Path: p, Before: recfs.Base(p), Fields: fields, raw: raw, base: fields, baseSource: src,
			recTitle: recTitle, recDesc: meta.description})
	}

	if req.Source == "tmdb" {
		h.recogniseEpisodes(ctx, vals, tmdbKey, tmdbLang, items)
		h.completeFromTMDB(ctx, tmdbKey, tmdbLang, items)
		if tpls.UsesShowFacts() {
			h.resolveShowFacts(ctx, tmdbKey, tmdbLang, items)
		}
	}

	if req.AI || len(req.AIAnswers) > 0 {
		if vals == nil {
			v, err := h.Settings.Values(ctx, user)
			if err != nil {
				return batchRenameResult{}, newPlanError(http.StatusInternalServerError, "internal", "could not read settings")
			}
			vals = v
		}
		if code, _ := h.aiPrepare(ctx, vals, req.AI, req.AIAnswers, req.Names, items); code != "" {
			return batchRenameResult{}, aiGateError(code)
		}
	}

	// Names, then everything that would make a rename go wrong.
	var moves []recfs.Move
	var changes []plan.Change
	var renamed []string
	targets := map[string]bool{}
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped {
			continue
		}
		dir := path.Dir(it.Path)
		if channels[dir] == nil {
			channels[dir] = h.channelsIn(ctx, dir)
		}
		extra := it.withFacts(h.extraFor(it.Path, channels[dir]))
		extra.Emby = tagEmby
		name := tpls.Render(it.Fields, extra)
		// The names the sources give, and the one the person chose over them.
		tmdbUsed := it.Fields != it.base
		it.Source, it.Candidates = it.baseSource, nil
		if tmdbUsed {
			it.Source = SourceTMDB
			if it.fillSource != "" {
				it.Source = it.fillSource
			}
			if alt := tpls.Render(it.base, extra); alt != "" && alt != name {
				it.Candidates = append(it.Candidates, batchCandidate{Name: alt, Source: it.baseSource})
			}
		}
		it.Confidence = confidenceOf(it.Fields, it.baseSource, tmdbUsed)
		if it.fillClear && it.Confidence == ConfidenceSure {
			it.Confidence = ConfidenceLikely // a clear match, not an exact one
		}
		it.Candidates = append(it.Candidates, episodeCandidateNames(it, tpls, extra, name, it.Candidates)...)
		if it.ai != nil {
			// The AI's name is shown; the one the rules had stays offered. Never
			// "sure": the person checks what the AI read.
			if prior := tpls.Render(it.preAI, extra); prior != "" && prior != name {
				it.Candidates = append([]batchCandidate{{Name: prior, Source: aiOrigin(it)}}, it.Candidates...)
			}
			it.Source, it.Confidence = SourceAI, ConfidenceUnclear
			if it.Fields.IsEpisode() || it.Fields.Year != 0 {
				it.Confidence = ConfidenceLikely
			}
		}
		manual := false
		chosen, ok := req.Names[it.Path]
		if !ok {
			chosen, ok = req.Names[it.raw] // keyed by the path as it was sent
		}
		if ok {
			if chosen = naming.Sanitize(chosen); chosen != name {
				it.Candidates = append(it.Candidates, batchCandidate{Name: name, Source: it.Source})
				it.Source, it.Confidence, manual, name = SourceManual, ConfidenceSure, true, chosen
				for i, c := range it.Candidates {
					if c.Name == chosen { // one of the candidates: keep its source
						it.Source = c.Source
						it.Candidates = append(it.Candidates[:i], it.Candidates[i+1:]...)
						break
					}
				}
			}
		}
		targetDir := dir
		if req.Folders {
			if folder := tpls.Folder(it.Fields, extra); folder != "" {
				root := rootOf(it.Path, roots)
				if _, err := recfs.Clean(path.Join(root, folder, "x"), roots); err == nil {
					targetDir = path.Join(root, folder)
				}
			}
		}
		if targetDir != dir {
			it.Folder = strings.TrimPrefix(targetDir, rootOf(it.Path, roots)+"/")
		}
		switch {
		case (!manual && !it.Fields.Valid()) || name == "":
			it.Status, it.Reason = BatchSkipped, recfs.ErrInvalidName.Error()
			continue
		case name == it.Before && targetDir == dir:
			it.Status, it.After = BatchUnchanged, name
			continue
		case targets[path.Join(targetDir, name)] || h.nameOnDisk(targetDir, name):
			// Two recordings that would get the same name — episodes of a show
			// the guide gives no season and episode for, the same film twice,
			// or a repeat of an episode recorded and named before. The second
			// keeps apart by the day (and time) it was recorded, then by a
			// number, instead of being left out.
			taken := name
			it.Confidence = ConfidenceUnclear // a day added is a guess at what tells them apart
			if name = uniqueName(name, extra, func(n string) bool { return targets[path.Join(targetDir, n)] || h.nameOnDisk(targetDir, n) }); name == "" {
				it.Status, it.After, it.Reason = BatchSkipped, taken, "duplicate_target"
				continue
			}
		}
		if why := inUse(it.Path); why != "" {
			it.Status, it.Reason = BatchSkipped, CodeMediaInUse
			continue
		}
		ms, err := recfs.PlanRenameTo(h.FS, it.Path, targetDir, name)
		if err != nil {
			it.Status, it.After, it.Reason = BatchSkipped, name, recfsCode(err)
			continue
		}
		targets[path.Join(targetDir, name)] = true
		it.Status, it.After, it.Files = BatchRename, name, len(ms)
		moves = append(moves, ms...)
		renamed = append(renamed, it.Path)
		changes = append(changes, plan.Change{Type: "recording.rename", Before: it.Path, After: ms[len(ms)-1].To})
	}

	// Folders the moves need: listed in the preview, created on apply. A
	// path through a link is refused outright.
	dirs, err := recfs.MissingDirs(h.FS, moves)
	if err != nil {
		return batchRenameResult{}, recfsPlanError(err)
	}
	for _, d := range dirs {
		changes = append(changes, plan.Change{Type: "folder.create", After: d})
	}

	res := batchRenameResult{Items: items}
	if len(moves) == 0 {
		return res, nil // nothing to do: no plan
	}
	res.Folders = dirs
	var scanLibs []plex.Library
	if req.PlexScan {
		res.PlexScan, scanLibs = h.planPlexScan(ctx, items)
		changes = append(changes, plexScanChanges(scanLibs)...)
	}
	var jfScan string // the server to scan after, "" for none
	if req.JellyfinScan {
		var ok bool
		res.JellyfinScan, ok = h.planJellyfinScan(ctx)
		if ok {
			jfScan = res.JellyfinScan.Server
			changes = append(changes, jellyfinScanChange(jfScan))
		}
	}
	scanState, jfScanState := "", ""
	fp := h.movesFingerprint(moves)
	current, _ := fp(ctx)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "media.batchRename",
		Changes:     changes,
		Summary:     fmt.Sprintf("Renamed %d recording(s) by the naming scheme (%d files, %d new folders)", len(renamed), len(moves), len(dirs)),
		Detail:      h.undoDetail(ctx, moves, dirs),
		Fingerprint: current,
		Current:     fp,
		Execute: func(ctx context.Context) error {
			if h.ReadOnly {
				return webcontrol.ErrWritesDisabled
			}
			if err := h.inUseFailure(ctx, renamed); err != nil {
				return err
			}
			defer h.refreshIndex(context.WithoutCancel(ctx))
			// Everything at once: a failure halfway renames every recording
			// back and removes the folders made for them.
			dirs, err := recfs.MissingDirs(h.FS, moves)
			if err != nil {
				return err
			}
			if err := recfs.ApplyInto(h.FS, dirs, moves); err != nil {
				return err
			}
			h.followMoves(ctx, moves)
			if len(scanLibs) > 0 {
				scanState = h.scanPlexAfter(ctx, scanLibs)
			}
			if jfScan != "" {
				jfScanState = h.scanJellyfinAfter(ctx, jfScan)
			}
			return nil
		},
		Result: func() any {
			out := map[string]string{}
			if scanState != "" {
				out["plexScan"] = scanState
			}
			if jfScanState != "" {
				out["jellyfinScan"] = jfScanState
			}
			if len(out) == 0 {
				return nil
			}
			return out
		},
	})
	res.Plan = &pl
	return res, nil
}

// completeFromTMDB fills in what the metadata lacks — a film's year, an
// episode's title — from TMDB, only on an exact title match (a wrong year
// in a file name is worse than none). Lookups run a few at a time within
// a time budget; whatever doesn't answer in time keeps its metadata.
func (h *Media) completeFromTMDB(ctx context.Context, key, lang string, items []batchItem) {
	ctx, cancel := context.WithTimeout(ctx, batchTMDBTimeout)
	defer cancel()
	sem := make(chan struct{}, maxBatchTMDB)
	var wg sync.WaitGroup
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped || it.Fields.Title == "" {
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
			results, err := h.TMDB.Search(ctx, key, it.Fields.Title, lang)
			if err != nil {
				return
			}
			want := titles.Normalize(it.Fields.Title)
			for _, res := range results {
				if titles.Normalize(res.Title) != want && titles.Normalize(res.OriginalTitle) != want {
					continue
				}
				if it.Fields.IsEpisode() && res.Kind == "tv" {
					if it.Fields.EpisodeTitle == "" {
						if t, err := h.TMDB.EpisodeTitle(ctx, key, res.ID, it.Fields.Season, it.Fields.Episode, lang); err == nil {
							it.Fields.EpisodeTitle = t
						}
					}
					return
				}
				if !it.Fields.IsEpisode() && res.Kind == "movie" {
					if it.Fields.Year == 0 {
						it.Fields.Year = res.Year
					}
					it.tmdbID = res.ID
					return
				}
			}
		}()
	}
	wg.Wait()
}

// confidenceOf is how sure the rules are of a name's fields: sure when they
// carry season and episode or a year, likely when they do but the title was
// read from the box's file name, unclear when there is a bare title only
// (a series without season and episode, a film without a year).
func confidenceOf(f naming.Fields, baseSource string, tmdb bool) string {
	switch {
	case !f.IsEpisode() && f.Year == 0:
		return ConfidenceUnclear
	case baseSource == SourceFilename && !tmdb:
		return ConfidenceLikely
	}
	return ConfidenceSure
}

// inUseChecker reads the box's timers and what's playing once, then
// answers "recording"/"playing"/"" per path — a batch of 200 would
// otherwise cost 400 requests to the box.
func (h *Media) inUseChecker(ctx context.Context) (func(string) string, error) {
	timers, err := h.WC.TimerList(ctx)
	if err != nil {
		return nil, err
	}
	playing, err := h.WC.CurrentServiceReference(ctx)
	if err != nil {
		return nil, err
	}
	writing := map[string]bool{}
	for _, t := range timers {
		if t.State == webcontrol.TimerRunning && !t.Disabled && !t.JustPlay && t.Filename != "" {
			writing[path.Clean("/"+strings.TrimLeft(t.Filename, "/"))] = true
		}
	}
	played := ""
	if i := strings.Index(playing, ":/"); i >= 0 {
		played = path.Clean(playing[i+1:])
	}
	return func(p string) string {
		switch {
		case writing[p]:
			return "recording"
		case p == played:
			return "playing"
		}
		return ""
	}, nil
}

// nameOnDisk reports whether a recording named base is in dir already.
func (h *Media) nameOnDisk(dir, base string) bool {
	_, err := h.FS.Lstat(path.Join(dir, base+".ts"))
	return err == nil
}

// rootOf is the recording folder p lies in.
func rootOf(p string, roots []string) string {
	for _, r := range roots {
		r = path.Clean(r)
		if strings.HasPrefix(p, r+"/") {
			return r
		}
	}
	return path.Dir(p)
}

// recfsCode is a recfs error as the API's error code.
func recfsCode(err error) string {
	for _, e := range []error{recfs.ErrNotARecording, recfs.ErrOutsideFolders, recfs.ErrInvalidName, recfs.ErrSameName, recfs.ErrTargetExists} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return recfs.ErrNotARecording.Error()
}

// uniqueName makes name unique among what taken says is used: " (2026-10-31)",
// then " (2026-10-31 2142)", then " (2)", " (3)" … It returns "" when nothing
// below 100 is free.
func uniqueName(name string, x naming.Extra, taken func(string) bool) string {
	var tries []string
	if !x.Date.IsZero() {
		tries = append(tries, name+" ("+x.Date.Format("2006-01-02")+")", name+" ("+x.Date.Format("2006-01-02 1504")+")")
	}
	for n := 2; n < 100; n++ {
		tries = append(tries, name+" ("+strconv.Itoa(n)+")")
	}
	for _, t := range tries {
		if !taken(t) {
			return t
		}
	}
	return ""
}
