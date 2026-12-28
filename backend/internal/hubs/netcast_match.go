package hubs

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// "The same channel from several sources" (docs/IPTV_REWORK.md): the channel
// sheet lists, for one channel, the entries of the other sources that are the
// same channel (internal/iptv/match.go), each with its own stream to play or
// test. The entries of every source are read once and kept, like what search
// keeps; the stream addresses stay here and are never sent to the browser.

const (
	matchTTL    = 10 * time.Minute
	matchFailed = time.Minute
	matchLoadIn = time.Minute
)

type matchLoad struct {
	done    chan struct{}
	at      time.Time
	ttl     time.Duration
	ref     string // "netcast:<source>" or "p:<id>"
	name    string
	entries []iptv.Entry
	ids     []string
}

// matchSource is one source's kept entries.
type matchSource struct {
	ref, name string
	entries   []iptv.Entry
	ids       []string
}

// matchSources reads (or takes from the kept copy) the entries of every
// source whose list can be read, waiting for them until ctx ends. A source
// that cannot be read is left out, not an error.
func (h *Netcast) matchSources(ctx context.Context) []matchSource {
	type job struct {
		key, ref, name string
		load           func(context.Context) (*iptv.Playlist, []string, error)
	}
	var jobs []job
	if rd, ok := h.Channels.WC.(webcontrol.BoxFileReader); ok {
		if sources, err := h.readySources(ctx); err == nil {
			for _, s := range sources {
				s := s
				jobs = append(jobs, job{key: "n/" + s.ID, ref: "netcast:" + s.ID, name: s.Name,
					load: func(c context.Context) (*iptv.Playlist, []string, error) {
						var pl *iptv.Playlist
						var err error
						if s.ID == netcastVavooID {
							pl, err = h.Channels.vavooList(c, rd)
						} else {
							pl, err = netcastCachedList(c, rd, s.ID)
						}
						if err != nil {
							return nil, nil, err
						}
						return pl, iptvprovider.ChannelIDs(pl), nil
					}})
			}
		}
	}
	have := map[string]bool{}
	for _, j := range jobs {
		have[j.ref] = true
	}
	for _, f := range h.Channels.fetchedLists(ctx) {
		if have["netcast:"+f.id] {
			continue
		}
		f := f
		jobs = append(jobs, job{key: "f/" + f.id, ref: "netcast:" + f.id, name: f.name,
			load: func(context.Context) (*iptv.Playlist, []string, error) {
				return f.pl, iptvprovider.ChannelIDs(f.pl), nil
			}})
	}
	for _, p := range h.storedSearchProviders(ctx) {
		jobs = append(jobs, job{key: p.key, ref: p.ref, name: p.name, load: p.loadIDs})
	}
	loads := make([]*matchLoad, len(jobs))
	for i, j := range jobs {
		key := box.Key(ctx) + "/" + j.key
		h.mu.Lock()
		l := h.matchLoads[key]
		if l == nil || (isClosed(l.done) && time.Since(l.at) >= l.ttl) {
			l = &matchLoad{done: make(chan struct{}), ref: j.ref, name: j.name}
			if h.matchLoads == nil {
				h.matchLoads = map[string]*matchLoad{}
			}
			h.matchLoads[key] = l
			go func(l *matchLoad, load func(context.Context) (*iptv.Playlist, []string, error)) {
				c, cancel := context.WithTimeout(context.WithoutCancel(ctx), matchLoadIn)
				defer cancel()
				pl, ids, err := load(c)
				l.ttl = matchTTL
				if err != nil || pl == nil || len(ids) != len(pl.Entries) {
					l.ttl = matchFailed
				} else {
					l.entries, l.ids = pl.Entries, ids
				}
				l.at = time.Now()
				close(l.done)
			}(l, j.load)
		}
		h.mu.Unlock()
		loads[i] = l
	}
	var out []matchSource
	for _, l := range loads {
		select {
		case <-l.done:
			if len(l.entries) > 0 {
				out = append(out, matchSource{ref: l.ref, name: l.name, entries: l.entries, ids: l.ids})
			}
		case <-ctx.Done():
			return out
		}
	}
	return out
}

func matchRef(provider, channel string) string { return provider + "\x00" + channel }

// ChannelSource is one source's entry of a channel.
type ChannelSource struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"providerName"`
	Channel      string `json:"channel"`
	Name         string `json:"name"`
	Group        string `json:"group,omitempty"`
	GuideID      string `json:"guideId,omitempty"`
	Radio        bool   `json:"radio,omitempty"`
	Streams      int    `json:"streams"`
	Split        bool   `json:"split,omitempty"` // told apart by hand
	// LogoRef stands for the reference the channel's own picon (the one a
	// person chose, DreamHub's choice) is kept under, without the stream
	// address; the channel sheet's picker uses it (channel_logos.go).
	LogoRef string `json:"logoRef,omitempty"`
	// NoWeb: the address is no kind of stream the browser plays (rtsp, udp,
	// .ts …), so "Watch here" is not offered.
	NoWeb bool `json:"noWeb,omitempty"`
}

type matchHit struct {
	src   matchSource
	index int
}

// matchCandidates is every entry of every source the profile may see as the
// matching sees it, with where each one is, and the splits made by hand.
func (h *Netcast) matchCandidates(ctx context.Context) (cands []iptv.Candidate, hits []matchHit, split func(string) bool) {
	user, _ := httpx.User(ctx)
	adultOK := canSeeAdult(user)
	splits := map[string]bool{}
	if h.Channels.Store != nil {
		if list, err := h.Channels.Store.IPTVSplits(ctx); err == nil {
			for _, x := range list {
				splits[matchRef(x.Provider, x.Channel)] = true
			}
		}
	}
	for _, s := range h.matchSources(ctx) {
		for i, e := range s.entries {
			if !adultOK && iptv.IsAdultChannel(e.Group, e.Name) {
				continue
			}
			cands = append(cands, iptv.Candidate{Ref: matchRef(s.ref, s.ids[i]), Name: e.Name, GuideID: e.TvgID, Radio: e.Radio})
			hits = append(hits, matchHit{s, i})
		}
	}
	return cands, hits, func(ref string) bool { return splits[ref] }
}

// matchGroup finds the group of entries that are the same channel as
// provider/channel, over every source the profile may see.
func (h *Netcast) matchGroup(ctx context.Context, provider, channel string) (members []matchHit, splitSelf bool, found bool) {
	h.ensureProvider(ctx, provider)
	cands, hits, split := h.matchCandidates(ctx)
	self := matchRef(provider, channel)
	for _, g := range iptv.SameChannel(cands, split) {
		for _, i := range g {
			if cands[i].Ref == self {
				for _, j := range g {
					members = append(members, hits[j])
				}
				return members, split(self), true
			}
		}
	}
	return nil, split(self), false
}

// channelsSame: GET → every channel that is in more than one source, as
// groups of {provider, channel}, so the page can show each once with "from n
// sources" in "All", in a search and in folders. A channel in one source only
// is not listed. Read once per kept copy of the sources (matchTTL).
func (h *Netcast) channelsSame(w http.ResponseWriter, r *http.Request) {
	cands, hits, split := h.matchCandidates(r.Context())
	type member struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
	}
	groups := [][]member{}
	for _, g := range iptv.SameChannel(cands, split) {
		if len(g) < 2 {
			continue
		}
		ms := make([]member, 0, len(g))
		for _, i := range g {
			ms = append(ms, member{hits[i].src.ref, hits[i].src.ids[hits[i].index]})
		}
		groups = append(groups, ms)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

// channelSources: POST {provider, channel} → the sources that have this
// channel, itself included. A channel the lists do not hold (a favourite of a
// source that is gone) answers an empty list.
func (h *Netcast) channelSources(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel"}`)
		return
	}
	members, splitSelf, _ := h.matchGroup(r.Context(), body.Provider, body.Channel)
	fetcher := h.Channels.fetcher()
	out := make([]ChannelSource, 0, len(members))
	for _, m := range members {
		e := m.src.entries[m.index]
		n := max(1, len(e.Alts)) // Alts lists every stream, the first one included
		out = append(out, ChannelSource{Provider: m.src.ref, ProviderName: m.src.name, Channel: m.src.ids[m.index], Name: e.Name,
			Group: e.Group, GuideID: e.TvgID, Radio: e.Radio, Streams: n, NoWeb: !iptv.WatchHint(e.URL) || fetcher.HostBlocked(r.Context(), e.URL), LogoRef: h.Channels.logoAlias(iptv.EntryRef(e))})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": out, "split": splitSelf})
}

// channelSplit: POST {provider, channel, split} takes the channel out of its
// group (or puts it back). A box setting.
func (h *Netcast) channelSplit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Split    bool   `json:"split"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) || h.Channels.Store == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel","split"}`)
		return
	}
	if n, err := h.Channels.Store.IPTVSplits(r.Context()); err == nil && body.Split && len(n) >= 2000 {
		httpx.WriteError(w, r, http.StatusConflict, "too_many", "too many channels are told apart already")
		return
	}
	if err := h.Channels.Store.SetIPTVSplit(r.Context(), body.Provider, body.Channel, body.Split); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save that")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"split": body.Split})
}

// entryOf finds an entry of the kept lists by its identity.
func (h *Netcast) entryOf(ctx context.Context, provider, channel string) (iptv.Entry, bool) {
	h.ensureProvider(ctx, provider)
	user, _ := httpx.User(ctx)
	adultOK := canSeeAdult(user)
	for _, s := range h.matchSources(ctx) {
		if s.ref != provider {
			continue
		}
		for i, e := range s.entries {
			if s.ids[i] == channel && (adultOK || !iptv.IsAdultChannel(e.Group, e.Name)) {
				return e, true
			}
		}
	}
	return iptv.Entry{}, false
}

// channelTest: POST {provider, channel, variant?} opens that stream for a
// moment and says whether it answers, like the Bouquets tab's stream test.
func (h *Netcast) channelTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Variant  int    `json:"variant"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel"}`)
		return
	}
	e, ok := h.entryOf(r.Context(), body.Provider, body.Channel)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
		return
	}
	url := e.URL
	if body.Variant > 0 {
		if body.Variant >= len(e.Alts) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown stream")
			return
		}
		url = e.Alts[body.Variant].URL
	}
	c, cancel := context.WithTimeout(r.Context(), iptvProbeEach)
	defer cancel()
	res := h.Channels.fetcher().Probe(c, url)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"result": res.Kind, "status": res.Status})
}

// channelPlay: POST {provider, channel, variant?} plays that source's stream
// on the TV, the way a click in the list does; the address stays here.
func (h *Netcast) channelPlay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Variant  int    `json:"variant"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel"}`)
		return
	}
	ctx := r.Context()
	e, ok := h.entryOf(ctx, body.Provider, body.Channel)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
		return
	}
	ref := iptv.EntryRef(e)
	if body.Variant > 0 {
		if body.Variant >= len(e.Alts) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown stream")
			return
		}
		ref = iptv.Ref(e.Alts[body.Variant].URL)
	}
	out := map[string]any{"played": e.Name}
	if h.VavooProxy != nil && strings.HasPrefix(iptv.URLPart(ref), iptv.URLPart(iptv.Ref(netcastVavooProxy))) {
		if err := h.VavooProxy(ctx); err != nil {
			out["warning"] = "vavoo_proxy"
		}
	}
	if err := h.Channels.WC.Zap(ctx, ref); err != nil {
		writeControlError(w, r, "zap", err)
		return
	}
	if user, _ := httpx.User(ctx); h.Channels.Store != nil && user.ID != 0 {
		p := store.IPTVPlay{Provider: body.Provider, Channel: body.Channel, Name: e.Name}
		if len(e.Alts) > 1 {
			p.Variant = body.Variant
		}
		_ = h.Channels.Store.RecordIPTVPlay(ctx, user.ID, p)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// fetchedList is a Netcast source's list DreamHub loaded itself because the
// box had not (state "fetch"), kept as it was opened.
type fetchedList struct {
	id, name string
	pl       *iptv.Playlist
	at       time.Time
}

const (
	fetchedKeep = 6
	fetchedFor  = 6 * time.Hour
)

// keepFetchedList remembers a list opened from its own address, a few of them
// (the oldest goes first), for the channel sheet of this box.
func (h *Channels) keepFetchedList(ctx context.Context, id, name string, pl *iptv.Playlist) {
	key := box.Key(ctx) + "/" + id
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	if h.fetched == nil {
		h.fetched = map[string]fetchedList{}
	}
	h.fetched[key] = fetchedList{id: id, name: name, pl: pl, at: h.now()}
	for len(h.fetched) > fetchedKeep*2 {
		oldest := ""
		for k, f := range h.fetched {
			if oldest == "" || f.at.Before(h.fetched[oldest].at) {
				oldest = k
			}
		}
		delete(h.fetched, oldest)
	}
}

// fetchedLists are this box's kept lists that are not too old.
func (h *Channels) fetchedLists(ctx context.Context) []fetchedList {
	prefix := box.Key(ctx) + "/"
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	var out []fetchedList
	for k, f := range h.fetched {
		if strings.HasPrefix(k, prefix) && h.now().Sub(f.at) < fetchedFor {
			out = append(out, f)
		}
	}
	return out
}

// ensureProvider makes sure the list of a source the box has not downloaded
// (state "fetch") is known to the sheet: after a restart nothing is kept, so
// the one list the channel belongs to is loaded from the source's own address,
// once, when the sheet asks for it. A source the box has (ready), a list that
// is kept already and one that failed a moment ago are left alone.
func (h *Netcast) ensureProvider(ctx context.Context, provider string) {
	id, ok := strings.CutPrefix(provider, "netcast:")
	if !ok || !netcastIDPattern.MatchString(id) {
		return
	}
	c := h.Channels
	if c.hasFetchedList(ctx, id) {
		return
	}
	if ready, err := h.readySources(ctx); err != nil {
		return
	} else {
		for _, s := range ready {
			if s.ID == id {
				return
			}
		}
	}
	rd, ok := c.WC.(webcontrol.BoxFileReader)
	if !ok {
		return
	}
	c.ensureMu.Lock() // one download at a time; a second asker finds it kept
	defer c.ensureMu.Unlock()
	if c.hasFetchedList(ctx, id) || c.fetchFailedRecently(ctx, id) {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	view, err := readNetcast(fctx, rd)
	if err != nil {
		return
	}
	src, ok := netcastSourceByID(view, id)
	if !ok || src.Fetch == "" || !strings.HasPrefix(src.MediaType, "playlist") {
		return
	}
	raw, err := c.fetcher().Fetch(fctx, src.Fetch)
	var pl *iptv.Playlist
	if err == nil {
		pl, err = parseNetcastPlaylist(id, raw)
	}
	if err != nil {
		c.noteFetchFailed(ctx, id)
		return
	}
	c.keepFetchedList(ctx, id, src.Name, pl)
}

// providerOfRef is the source a bouquet entry's stream belongs to:
// "netcastserver_<id>%3a//…" names it.
func providerOfRef(ref string) string {
	_, rest, ok := strings.Cut(ref, "netcastserver_")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "%3a")
	if !netcastIDPattern.MatchString(id) {
		return ""
	}
	return "netcast:" + id
}

func (h *Channels) hasFetchedList(ctx context.Context, id string) bool {
	key := box.Key(ctx) + "/" + id
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	f, ok := h.fetched[key]
	return ok && h.now().Sub(f.at) < fetchedFor
}

func (h *Channels) fetchFailedRecently(ctx context.Context, id string) bool {
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	t, ok := h.fetchFailed[box.Key(ctx)+"/"+id]
	return ok && h.now().Sub(t) < time.Minute
}

func (h *Channels) noteFetchFailed(ctx context.Context, id string) {
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	if h.fetchFailed == nil {
		h.fetchFailed = map[string]time.Time{}
	}
	h.fetchFailed[box.Key(ctx)+"/"+id] = h.now()
}
