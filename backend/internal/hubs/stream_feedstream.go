package hubs

import (
	"net/http"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The stream endpoint of a feed (docs/archive/PLAN_FEEDS.md, X1):
// /feeds/<key>/stream/<channel id>.ts. A feed whose streams go "redirect"
// writes it into its playlist and answers it with a redirect to the box's
// port 8001; a feed that goes "relay" passes the box's stream through
// DreamHub, with the box's login, for a player that does not follow a
// redirect or a box that asks LAN clients for one. Only channels the feed
// holds are served; everything else is the door's one 404.

// serveFeedStream answers one channel's stream. name is "<channel id>.ts".
func (h *Stream) serveFeedStream(w http.ResponseWriter, r *http.Request, f store.Feed, built *builtFeed, ready bool, name string) {
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	id, ok := strings.CutSuffix(name, ".ts")
	if !ok || id == "" {
		notFound()
		return
	}
	if !ready {
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "feed_preparing", "the feed is being prepared")
		return
	}
	st, ok := built.streams[id]
	if !ok {
		notFound()
		return
	}
	// A box that is off is switched on first for a feed that wakes (X5);
	// a HEAD probe wakes nothing.
	waking := func() bool {
		if r.Method == http.MethodHead || h.FeedCache.wakeFor(r.Context(), f, st.box) {
			return false
		}
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusServiceUnavailable, CodeBoxWaking, "the box is being switched on")
		return true
	}
	if f.StreamVia != feedViaRelay {
		// The box's own address, as the playlist of a "box" feed has it.
		if f.StreamVia == feedViaRedirect && waking() {
			return
		}
		http.Redirect(w, r, st.direct, http.StatusFound)
		return
	}
	if _, ok := h.FeedCache.Boxes.Get(st.box); !ok {
		notFound()
		return
	}
	if r.Method == http.MethodHead {
		// A player probing the address: no tuner is taken for it.
		streamHeaders(w)
		w.WriteHeader(http.StatusOK)
		return
	}
	release, ok := h.acquireFeedRelay(f)
	if !ok {
		w.Header().Set("Retry-After", "10")
		httpx.WriteError(w, r, http.StatusTooManyRequests, CodeStreamBusy, "this feed already relays as many streams as it may")
		return
	}
	defer release()
	if waking() {
		return
	}
	// Read again: the box's clients may have been replaced while it woke.
	e, ok := h.FeedCache.Boxes.Get(st.box)
	if !ok {
		notFound()
		return
	}
	h.pipeLive(w, r, e.WC, st.ref)
}

// acquireFeedRelay takes one of the feed's relayed streams; MaxStreams 0
// sets no limit of DreamHub's (the box's tuners still do). The browser's
// limit per box (maxLiveStreams) is not touched: a TV player is not a tab.
func (h *Stream) acquireFeedRelay(f store.Feed) (release func(), ok bool) {
	h.feedRelaysMu.Lock()
	defer h.feedRelaysMu.Unlock()
	if h.feedRelays == nil {
		h.feedRelays = map[int64]int{}
	}
	if f.MaxStreams > 0 && h.feedRelays[f.ID] >= f.MaxStreams {
		return nil, false
	}
	h.feedRelays[f.ID]++
	return func() {
		h.feedRelaysMu.Lock()
		defer h.feedRelaysMu.Unlock()
		if h.feedRelays[f.ID]--; h.feedRelays[f.ID] <= 0 {
			delete(h.feedRelays, f.ID)
		}
	}, true
}
