package hubs

import (
	"net/http"
	"path"
	"sort"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// The scheme editor's live preview (Settings → Recordings,
// docs/RENAME_PLAN.md R7): the schemes as typed — not saved yet — checked
// and applied to a few real recordings and to made-up examples with every
// placeholder known. Read-only: nothing is renamed or looked up, the fields
// are the recordings' own (.ts.meta and folders), as the batch rename's
// "metadata" source reads them.

type schemeJSON struct {
	Movie         string `json:"movie"`
	Episode       string `json:"episode"`
	FolderMovie   string `json:"folderMovie"`
	FolderEpisode string `json:"folderEpisode"`
}

func (s schemeJSON) templates() naming.Templates {
	return naming.Templates{Movie: s.Movie, Episode: s.Episode, FolderMovie: s.FolderMovie, FolderEpisode: s.FolderEpisode}
}

type schemePreset struct {
	ID string `json:"id"`
	schemeJSON
}

// schemeSample is a recording (or example) named by the schemes.
type schemeSample struct {
	Path   string `json:"path,omitempty"`
	Kind   string `json:"kind"`             // "episode" | "movie"
	Before string `json:"before,omitempty"` // base name, without .ts
	After  string `json:"after"`
	Folder string `json:"folder,omitempty"` // relative to the recording folder
}

const (
	schemeSamples = 5
	// schemeScan: how many of the newest recordings are read to choose the
	// samples from (each is a .ts.meta read).
	schemeScan = 60
)

func schemePresets() []schemePreset {
	out := make([]schemePreset, 0, len(naming.Presets))
	for _, p := range naming.Presets {
		out = append(out, schemePreset{ID: p.ID, schemeJSON: schemeJSON{Movie: p.Movie, Episode: p.Episode, FolderMovie: p.FolderMovie, FolderEpisode: p.FolderEpisode}})
	}
	return out
}

func kindOf(f naming.Fields) string {
	if f.IsEpisode() {
		return "episode"
	}
	return "movie"
}

// previewScheme answers POST /api/v1/media/naming/preview {movie, episode,
// folderMovie, folderEpisode} with {errors, presets, examples, available,
// samples}. errors are the settings error codes by scheme name; a scheme
// that is wrong renders by the default meanwhile, as a rename would.
// available is false off the box (no recording index): no samples then.
func (h *Media) previewScheme(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req schemeJSON
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Movie)+len(req.Episode)+len(req.FolderMovie)+len(req.FolderEpisode) > 2000 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"movie", "episode", "folderMovie", "folderEpisode"}`)
		return
	}
	ts := req.templates()
	errs := map[string]string{}
	for scheme, err := range ts.Check() {
		errs[scheme] = templateErrorCode(err)
	}
	examples := make([]schemeSample, 0, len(naming.Examples))
	emby := h.tagEmby(ctx)
	for _, ex := range naming.Examples {
		ex.Extra.Emby = emby
		examples = append(examples, schemeSample{Kind: kindOf(ex.Fields), After: ts.Render(ex.Fields, ex.Extra), Folder: ts.Folder(ex.Fields, ex.Extra)})
	}
	out := map[string]any{"errors": errs, "presets": schemePresets(), "examples": examples, "available": false, "samples": []schemeSample{}}

	entries, ok := h.recordingIndex(ctx)
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	roots, err := h.roots(ctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	busy, _ := h.inUseSet(ctx)
	var recs []indexEntry
	for _, e := range entries {
		if isRecording(e.Path) && busy[path.Clean(e.Path)] != "recording" {
			recs = append(recs, e)
		}
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Time > recs[j].Time })
	if len(recs) > schemeScan {
		recs = recs[:schemeScan]
	}
	fields := make([]naming.Fields, len(recs))
	for i, e := range recs {
		meta := h.readMeta(e.Path, roots)
		fields[i] = naming.FromMetadata(meta.title, meta.description, meta.folders)
	}
	channels := map[string]map[string]string{}
	samples := []schemeSample{}
	for _, i := range naming.PickSamples(fields, schemeSamples) {
		p, f := path.Clean(recs[i].Path), fields[i]
		dir := path.Dir(p)
		if channels[dir] == nil {
			channels[dir] = h.channelsIn(ctx, dir)
		}
		x := h.extraFor(p, channels[dir])
		x.Emby = emby
		samples = append(samples, schemeSample{Path: p, Kind: kindOf(f), Before: recfs.Base(p), After: ts.Render(f, x), Folder: ts.Folder(f, x)})
	}
	out["available"], out["samples"] = true, samples
	httpx.WriteJSON(w, http.StatusOK, out)
}
