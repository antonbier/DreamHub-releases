package hubs

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Playing a Jellyfin or Emby film on the box: as with Plex (plex_play.go),
// Enigma2's own media player fetches the server's file untouched (direct
// play, never a transcode) from DreamHub on the same machine, which passes
// the request on with the key, Range header included. The key never ends up
// in a service reference the box keeps in its history. The ticket table,
// the loopback check and the stall handling are Plex's (copyUntilStall,
// serviceRefForURL, rangeStart, randomHex); the dialect is not branched on
// here — Conn.Kind does it inside internal/jellyfin.

// jfTicket lets the box fetch one file for a while, without credentials. The
// duration and size let the stream proxy turn the box's Range requests into
// an approximate playback position for the server's progress report.
type jfTicket struct {
	conn          jellyfin.Conn
	itemID        string
	mediaSourceID string
	expires       time.Time
	durationMs    int64
	size          int64
	// lastReportAt throttles progress reports; started is set once the
	// server was told playback began (later reports are progress).
	lastReportAt time.Time
	started      bool
}

// Error codes.
const (
	CodeJellyfinPlayUnavailable = "jellyfin_play_unavailable"
	CodeJellyfinNoFile          = "jellyfin_no_file"
)

func (h *Jellyfin) play(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !requireJellyfinID(w, r, id) {
		return
	}
	base := h.streamBase(r.Context())
	if !c.playOnBox || base == "" || h.WC == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinPlayUnavailable, "playing on the box needs DreamHub on the box and Settings → Jellyfin / Emby → play on the box")
		return
	}
	var req playRequest
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {} or {"media": <index>}`)
			return
		}
	}
	it, err := h.Client.Item(r.Context(), c.conn, id)
	h.note(err)
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	if it.Type != jellyfin.TypeMovie && it.Type != jellyfin.TypeEpisode {
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinNoFile, "nothing playable: not a film or episode")
		return
	}
	if req.Media < 0 || req.Media >= len(it.Media) {
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinNoFile, "no such version of this item")
		return
	}
	media := it.Media[req.Media]
	// Resume where the server left off; close to the start or the end isn't
	// worth resuming for.
	var startMs int64
	if it.ViewOffset > resumeMargin && it.ViewOffset < it.Duration-resumeMargin {
		startMs = it.ViewOffset
	}
	ticketID := h.newTicket(jfTicket{conn: c.conn, itemID: it.ID, mediaSourceID: media.ID,
		expires: h.Now().Add(ticketLife), durationMs: it.Duration, size: media.Size})
	ext := media.Container
	if ext == "" {
		ext = "mkv"
	}
	streamURL := base + "/api/v1/jellyfin/stream/" + ticketID + "/file." + ext
	name := jfDisplayTitle(it)
	ref := serviceRefForURL(streamURL, name)
	// The movie player (seeking, pause) through DreamHub's TV plugin; an
	// older plugin falls back to a plain zap, as with Plex.
	err = h.WC.PlayMovie(r.Context(), ref, name, startMs)
	if errors.Is(err, webcontrol.ErrNotFound) {
		err = h.WC.Zap(r.Context(), ref)
	}
	if err != nil {
		writeControlError(w, r, "play", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"playing": name})
}

func (h *Jellyfin) newTicket(t jfTicket) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tickets == nil {
		h.tickets = map[string]jfTicket{}
	}
	now := h.Now()
	for id, old := range h.tickets {
		if now.After(old.expires) {
			delete(h.tickets, id)
		}
	}
	for len(h.tickets) >= maxTickets {
		var oldest string
		for id, old := range h.tickets {
			if oldest == "" || old.expires.Before(h.tickets[oldest].expires) {
				oldest = id
			}
		}
		delete(h.tickets, oldest)
	}
	id := randomHex(24)
	h.tickets[id] = t
	return id
}

// Stream passes one ticket's file on to the box's player. Public route (no
// DreamHub login: the box's player has none) but only for requests from the
// machine itself, with a valid ticket.
func (h *Jellyfin) Stream(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "only the box itself plays from here")
		return
	}
	id := r.PathValue("ticket")
	h.mu.Lock()
	t, ok := h.tickets[id]
	report := ok && h.Now().Sub(t.lastReportAt) > progressThrottle
	first := report && !t.started
	if report {
		t.lastReportAt, t.started = h.Now(), true
		h.tickets[id] = t
	}
	h.mu.Unlock()
	if !ok || h.Now().After(t.expires) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "unknown or expired ticket")
		return
	}
	if report {
		h.reportProgress(id, t, first, r.Header.Get("Range"))
	}
	resp, err := h.Client.Open(r.Context(), t.conn, t.itemID, t.mediaSourceID, r.Header.Get("Range"))
	if err != nil {
		h.note(err)
		if errors.Is(err, jellyfin.ErrUnauthorized) { // a revoked key is not an offline server (R4-4-01)
			httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinUnauthorized, "the server rejected the API key")
			return
		}
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinOffline, "the Jellyfin / Emby server doesn't answer")
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		copyUntilStall(w, resp.Body, streamStallTimeout)
	}
}

// reportProgress turns the byte offset the box just asked for into an
// approximate playback position (constant-bitrate assumption) and tells the
// server, so its "continue watching" follows. Fire-and-forget: a server that
// went away mid-film must not slow down or break the stream. The box never
// says playback ended, so no "stopped" is sent.
func (h *Jellyfin) reportProgress(ticketID string, t jfTicket, first bool, rangeHeader string) {
	if t.size <= 0 || t.durationMs <= 0 || t.itemID == "" {
		return
	}
	start := rangeStart(rangeHeader)
	if start < 0 {
		start = 0
	}
	pos := int64(float64(start) / float64(t.size) * float64(t.durationMs))
	if pos > t.durationMs {
		pos = t.durationMs
	}
	state := jellyfin.StateProgress
	if first {
		state = jellyfin.StateStart
	}
	ev := jellyfin.PlayEvent{ItemID: t.itemID, MediaSourceID: t.mediaSourceID, PlaySessionID: ticketID, PositionMs: pos}
	conn := t.conn
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = h.Client.Report(ctx, conn, state, ev)
	}()
}
