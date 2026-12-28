package hubs

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/mediainfo"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// Codes of GET /media/info (error.media.* in the UI).
const (
	CodeMediaInfoUnavailable = "media_info_unavailable"
	CodeMediaInfoFailed      = "media_info_failed"
)

// infoCacheMax bounds the answers kept in memory.
const infoCacheMax = 256

// infoRequestMax is the longest one request waits for its turn and reads;
// infoLookupMax the longest the box is asked about the recording afterwards.
const (
	infoRequestMax = 30 * time.Second
	infoLookupMax  = 5 * time.Second
)

// info: GET /media/info?path= → the container, length and tracks of one
// recording or video file, read when a person opens its details (docs/PLAN_RC113_FEEDBACK.md,
// M3c). Never for a list: one probe at a time, 15 s at most, at low
// priority, and the answer is kept by path, size and modification time.
func (h *Media) info(w http.ResponseWriter, r *http.Request) {
	roots, ok := h.requireFileOps(w, r)
	if !ok {
		return
	}
	if h.Info == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeMediaInfoUnavailable, "reading what is inside a file needs ffprobe or ffmpeg on the box")
		return
	}
	p, err := recfs.CleanIn(h.FS, r.URL.Query().Get("path"), roots)
	if err != nil {
		writeRecfsError(w, r, err)
		return
	}
	fi, err := h.FS.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || !recfs.IsMainFile(p) {
		writeRecfsError(w, r, recfs.ErrNotARecording)
		return
	}
	key := fmt.Sprintf("%s|%d|%d", p, fi.Size(), fi.ModTime().UnixNano())
	h.infoMu.Lock()
	if h.infoSem == nil {
		h.infoSem = make(chan struct{}, 1)
		h.infoSeen = map[string]mediainfo.Info{}
	}
	got, seen := h.infoSeen[key]
	sem := h.infoSem
	h.infoMu.Unlock()
	if !seen {
		// Waiting and probing share one deadline: a queue of requests must not hold the box.
		ctx, cancel := context.WithTimeout(r.Context(), infoRequestMax)
		defer cancel()
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			httpx.WriteError(w, r, http.StatusServiceUnavailable, CodeMediaInfoFailed, "the box is busy reading another file")
			return
		}
		// The slot is only for the probe: it is given back before anything else is asked.
		var perr error
		func() {
			defer func() { <-sem }()
			// Somebody asked for the same file while this request waited for the slot.
			h.infoMu.Lock()
			got, seen = h.infoSeen[key]
			h.infoMu.Unlock()
			if seen {
				return
			}
			if got, perr = h.Info.Probe(ctx, p); perr != nil {
				return
			}
			// Kept only when the file is still the one the key names.
			if now, err := h.FS.Lstat(p); err == nil && now.Mode().IsRegular() && now.Size() == fi.Size() && now.ModTime().UnixNano() == fi.ModTime().UnixNano() {
				h.infoMu.Lock()
				if len(h.infoSeen) >= infoCacheMax {
					h.infoSeen = map[string]mediainfo.Info{}
				}
				h.infoSeen[key] = got
				h.infoMu.Unlock()
			}
		}()
		if perr != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, CodeMediaInfoFailed, "could not read the file")
			return
		}
	}
	out := map[string]any{"path": p, "size": fi.Size(), "info": got}
	// A finished recording that is far shorter than its programme (the .eit says
	// how long it was announced), by the length measured in the file. Said only
	// when everything it depends on is known: the recording is not in use (the box
	// answered), was not cut by DreamHub, and the file gives a length.
	if strings.HasSuffix(p, ".ts") && got.Duration > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), infoLookupMax)
		defer cancel()
		if busy, err := h.inUse(ctx, p); err == nil && busy == "" {
			ads := h.adSummary(ctx, p)
			if sched := h.scheduledLength(p); (ads == nil || !ads.Trimmed) && sched > 0 {
				rec := time.Duration(got.Duration * float64(time.Second))
				out["scheduled"] = int(sched / time.Second)
				out["short"] = cutShort(rec, sched)
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
