package hubs

import (
	"context"
	"errors"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// "Continue watching": the box's own player keeps where a recording was left
// in its cut list (.ts.cuts, the resume entry), so a recording stopped
// halfway can be taken up again from DreamHub — in the browser or on the TV —
// without a second place that remembers it. Read only; nothing is written.

const (
	// minResume: a few seconds in is "just opened", not "watching".
	minResume = 60 * time.Second
	// finishedShare: past this much of the recording it counts as seen — people
	// stop in the credits or the trailing ads (a resume position
	// of 92–95 % is the usual end).
	finishedShare = 0.9
	// finishedLeft: or when less than this is left.
	finishedLeft = 2 * time.Minute
	// maxContinue caps the "continue watching" row.
	maxContinue = 12
)

// resumeOf reads a recording's resume position and when it was set (the cut
// list's modification time). ok is false when there is none worth offering.
func (h *Media) resumeOf(p string) (sec float64, at time.Time, ok bool) {
	raw, err := h.FS.ReadFile(p + ".cuts")
	if err != nil {
		return 0, time.Time{}, false
	}
	cuts, err := adscan.ParseCuts(raw)
	if err != nil {
		return 0, time.Time{}, false
	}
	sec, found := adscan.ResumeSeconds(cuts)
	if !found || sec < minResume.Seconds() {
		return 0, time.Time{}, false
	}
	if fi, err := h.FS.Lstat(p + ".cuts"); err == nil {
		at = fi.ModTime()
	}
	return sec, at, true
}

// lengthOf is a recording's length in seconds from its access-point list
// (first to last), 0 when unknown.
func (h *Media) lengthOf(p string) float64 {
	raw, err := h.FS.ReadFile(p + ".ap")
	if err != nil {
		return 0
	}
	aps, err := adscan.ParseAP(raw)
	if err != nil || len(aps) < 2 {
		return 0
	}
	return float64(aps[len(aps)-1].PTS-aps[0].PTS) / 90000
}

// lengthSeconds prefers the length WebControl lists ("MM:SS") and falls back
// to the access-point list; 0 when neither is known.
func (h *Media) lengthSeconds(p, listed string) float64 {
	if d, ok := parseMovieLength(listed); ok && d > 0 {
		return d.Seconds()
	}
	return h.lengthOf(p)
}

// worthOffering: the recording was left part-way. Without a known length
// nothing is offered — a position at the very end (seen to the credits) looks
// the same as one in the middle, and a finished episode offered as "continue"
// is worse than a half-seen one that is only found in the list (an imported recording without .ts.ap or .ts.meta,
// stopped at its last second).
func worthOffering(resume, length float64) bool {
	return length > 0 && resume < length*finishedShare && length-resume >= finishedLeft.Seconds()
}

type continueItem struct {
	Path      string  `json:"path"`
	Title     string  `json:"title"`
	Folder    string  `json:"folder"`
	Resume    int     `json:"resume"`           // seconds from the start
	Length    int     `json:"length,omitempty"` // seconds; 0 unknown
	WatchedAt int64   `json:"watchedAt"`        // Unix seconds, UTC
	Share     float64 `json:"share,omitempty"`  // resume / length, 0–1, when the length is known
}

// continueList answers GET /api/v1/media/continue: the recordings left
// part-way, the most recently watched first. {available: false} when DreamHub
// does not run on the box (it cannot read the cut lists).
func (h *Media) continueList(w http.ResponseWriter, r *http.Request) {
	items, ok := h.continueItems(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": ok, "items": items})
}

// continueItems is the list behind GET /api/v1/media/continue and the
// recordings.continue capability; ok is false off the box.
func (h *Media) continueItems(ctx context.Context) ([]continueItem, bool) {
	entries, ok := h.recordingIndex(ctx)
	if !ok {
		return []continueItem{}, false
	}
	busy, _ := h.inUseSet(ctx)
	items := []continueItem{}
	for _, e := range entries {
		if busy[path.Clean(e.Path)] != "" {
			continue
		}
		sec, at, ok := h.resumeOf(e.Path)
		if !ok {
			continue
		}
		it := continueItem{Path: e.Path, Title: e.Title, Folder: e.Folder, Resume: int(sec), WatchedAt: at.Unix()}
		l := h.lengthOf(e.Path) // the index has no listed length
		if !worthOffering(sec, l) {
			continue
		}
		it.Length, it.Share = int(l), sec/l
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].WatchedAt > items[j].WatchedAt })
	if len(items) > maxContinue {
		items = items[:maxContinue]
	}
	return items, true
}

// playOnTV starts a recording in the box's movie player, at startSec if
// given — a live input like the remote, not a change, so no preview. A TV
// plugin from before the movie player falls back to a plain zap, which the
// player answers with its own "continue from where you stopped?".
func (h *Media) playOnTV(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path     string  `json:"path"`
		Title    string  `json:"title"`
		StartSec float64 `json:"startSec"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Path == "" || req.StartSec < 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"path", "title"?, "startSec"?}`)
		return
	}
	ctx := r.Context()
	roots, err := h.roots(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	p := path.Clean("/" + strings.TrimLeft(req.Path, "/"))
	if !strings.HasSuffix(strings.ToLower(p), ".ts") || !insideOrAt(p, roots) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such recording")
		return
	}
	if onBox(ctx, h.FS, roots) {
		if cp, err := recfs.CleanIn(h.FS, p, roots); err != nil || func() bool { _, e := h.FS.Lstat(cp); return e != nil }() {
			httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such recording")
			return
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSuffix(path.Base(p), ".ts")
	}
	ref := "1:0:0:0:0:0:0:0:0:0:" + p
	err = h.WC.PlayMovie(ctx, ref, title, int64(req.StartSec*1000))
	if errors.Is(err, webcontrol.ErrNotFound) {
		err = h.WC.Zap(ctx, ref)
	}
	if err != nil {
		writeControlError(w, r, "play", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"playing": title, "startSec": req.StartSec})
}
