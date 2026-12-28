package hubs

import (
	"context"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// recentItem is one recording of the flat list the simple view shows: no
// folders, no file names — a title, a day, and what is worth knowing.
type recentItem struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Folder string `json:"folder"`
	Time   int64  `json:"time"`
	Cover  bool   `json:"cover,omitempty"`
	Resume int    `json:"resume,omitempty"` // seconds; where the player stopped
	Marked bool   `json:"marked,omitempty"` // ad breaks are marked: the player skips them
}

const (
	recentDefault = 30
	recentMax     = 100
)

// recent answers GET /api/v1/media/recent?q=&offset=&limit=: every finished
// recording below the recording folders, newest first, optionally those whose
// title holds q. Only when DreamHub runs on the box (it needs the recording
// index): otherwise {available: false}.
func (h *Media) recent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > recentMax {
		limit = recentDefault
	}
	items, total, ok := h.recentItems(r.Context(), q, offset, limit)
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": false, "items": []recentItem{}, "total": 0})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"available": true, "items": items, "total": total})
}

// recentItems is the page behind GET /api/v1/media/recent and the
// recordings.search capability; limit must already be in range.
func (h *Media) recentItems(ctx context.Context, query string, offset, limit int) ([]recentItem, int, bool) {
	entries, ok := h.recordingIndex(ctx)
	if !ok {
		return nil, 0, false
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if offset < 0 {
		offset = 0
	}
	busy, _ := h.inUseSet(ctx)
	var found []indexEntry
	for _, e := range entries {
		if !isRecording(e.Path) || busy[path.Clean(e.Path)] == "recording" || (q != "" && !foldContains(e.Title, q)) {
			continue
		}
		found = append(found, e)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Time > found[j].Time })
	total := len(found)
	if offset > total {
		offset = total
	}
	if end := offset + limit; end < total {
		found = found[offset:end]
	} else {
		found = found[offset:]
	}
	items := make([]recentItem, 0, len(found))
	for _, e := range found {
		it := recentItem{Path: e.Path, Title: e.Title, Folder: e.Folder, Time: e.Time}
		if poster, _ := recfs.Covers(h.FS, e.Path); poster != "" {
			it.Cover = true
		}
		if sec, _, ok := h.resumeOf(e.Path); ok {
			if worthOffering(sec, h.lengthOf(e.Path)) {
				it.Resume = int(sec)
			}
		}
		if a := h.adSummary(ctx, e.Path); a != nil && a.Marked {
			it.Marked = true
		}
		items = append(items, it)
	}
	return items, total, true
}
