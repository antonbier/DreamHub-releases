package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Search needs the channel names of every source Netcast has cached. A list
// is read from the box once and kept for searchNamesTTL; the read goes on in
// the background when the search that asked for it gives up, so the next
// keystroke finds it. Nothing is fetched from the internet: a source Netcast
// has not downloaded is not searched.
const (
	searchNamesTTL    = 10 * time.Minute
	searchNamesFailed = time.Minute // how long a failed read is not repeated
	searchNamesLoad   = time.Minute // the longest a read may take
	searchSourcesTTL  = time.Minute
)

type netcastNames struct {
	done chan struct{} // closed once names or failure is set
	at   time.Time
	ttl  time.Duration
	list []string
	// adult are the names (lower case) of channels of an adult group: a
	// profile that may not see those gets no search result for them.
	adult map[string]bool
}

type netcastReady struct {
	at   time.Time
	list []NetcastSourceView
}

// Search implements hub.SearchProvider: channels of the box's cached Netcast
// sources by name, the best matches first; a result opens the Netcast page at
// that source with the name typed into its search.
func (h *Netcast) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	type hit struct {
		hub.SearchResult
		rank int
	}
	var hits []hit
	user, _ := httpx.User(ctx)
	adultOK := canSeeAdult(user)
	add := func(srcID, srcName string, names []string, adult map[string]bool) {
		for _, name := range names {
			if !adultOK && adult[strings.ToLower(name)] {
				continue
			}
			if rank := searchRank(name, q); rank > 0 {
				hits = append(hits, hit{hub.SearchResult{Title: name, Subtitle: srcName,
					Path: "/iptv?" + url.Values{"source": {srcID}, "q": {name}}.Encode()}, rank})
			}
		}
	}
	var firstErr error
	set := h.Channels.sourceSettings(ctx)
	shown := func(ref string) bool { c, ok := set[ref]; return !ok || c.SeenBy(user.ID) }
	if rd, ok := h.Channels.WC.(webcontrol.BoxFileReader); ok {
		if sources, err := h.readySources(ctx); err != nil {
			firstErr = err
		} else {
			for _, s := range sources {
				if !shown(s.Ref) {
					continue
				}
				names, adult := h.sourceNames(ctx, "n/"+s.ID, func(c context.Context) (*iptv.Playlist, error) {
					if s.ID == netcastVavooID {
						return h.Channels.vavooList(c, rd)
					}
					return netcastCachedList(c, rd, s.ID)
				})
				add(s.ID, s.Name, names, adult)
			}
		}
	}
	// The providers added in the Providers tab (a playlist, an Xtream
	// account); their lists are read through the fetcher, kept like the rest.
	for _, p := range h.storedSearchProviders(ctx) {
		if !shown(p.ref) {
			continue
		}
		names, adult := h.sourceNames(ctx, p.key, p.load)
		add(p.ref, p.name, names, adult)
	}
	if len(hits) == 0 && firstErr != nil {
		return nil, firstErr
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank > hits[j].rank })
	out := make([]hub.SearchResult, 0, len(hits))
	for _, x := range hits {
		out = append(out, x.SearchResult)
	}
	return out, nil
}

// readySources is the sources of this box whose list Netcast has cached,
// kept for searchSourcesTTL (listing them asks the box a file at a time).
func (h *Netcast) readySources(ctx context.Context) ([]NetcastSourceView, error) {
	key := box.Key(ctx)
	h.mu.Lock()
	c, seen := h.searchSources[key]
	h.mu.Unlock()
	if seen && time.Since(c.at) < searchSourcesTTL {
		return c.list, nil
	}
	_, all, err := h.sourceViews(ctx)
	if err != nil {
		return nil, err
	}
	var ready []NetcastSourceView
	for _, s := range all {
		if s.State == "ready" {
			ready = append(ready, s)
		}
	}
	h.mu.Lock()
	if h.searchSources == nil {
		h.searchSources = map[string]netcastReady{}
	}
	h.searchSources[key] = netcastReady{at: time.Now(), list: ready}
	h.mu.Unlock()
	return ready, nil
}

// sourceNames is the channel names of source id (each once), from the kept
// copy; with none, the read is started and waited for until ctx ends.
func (h *Netcast) sourceNames(ctx context.Context, id string, load func(context.Context) (*iptv.Playlist, error)) ([]string, map[string]bool) {
	key := box.Key(ctx) + "/" + id
	h.mu.Lock()
	n := h.searchNames[key]
	if n == nil || (isClosed(n.done) && time.Since(n.at) >= n.ttl) {
		n = &netcastNames{done: make(chan struct{})}
		if h.searchNames == nil {
			h.searchNames = map[string]*netcastNames{}
		}
		h.searchNames[key] = n
		go h.loadNames(context.WithoutCancel(ctx), load, n)
	}
	h.mu.Unlock()
	select {
	case <-n.done:
		return n.list, n.adult
	case <-ctx.Done():
		return nil, nil
	}
}

func (h *Netcast) loadNames(ctx context.Context, load func(context.Context) (*iptv.Playlist, error), n *netcastNames) {
	ctx, cancel := context.WithTimeout(ctx, searchNamesLoad)
	defer cancel()
	pl, err := load(ctx)
	n.ttl = searchNamesTTL
	if err != nil {
		n.ttl = searchNamesFailed
	} else {
		seen := map[string]bool{}
		for _, e := range pl.Entries {
			if k := strings.ToLower(e.Name); !seen[k] && strings.TrimSpace(e.Name) != "" {
				seen[k] = true
				n.list = append(n.list, e.Name)
				if iptv.IsAdultChannel(e.Group, e.Name) {
					if n.adult == nil {
						n.adult = map[string]bool{}
					}
					n.adult[k] = true
				}
			}
		}
	}
	n.at = time.Now()
	close(n.done)
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

type searchProvider struct {
	key, ref, name string
	load           func(context.Context) (*iptv.Playlist, error)
	// loadIDs is load with the identity of each entry, in the list's order
	// (what a favourite names the channel by).
	loadIDs func(context.Context) (*iptv.Playlist, []string, error)
}

// storedSearchProviders is the playlist and Xtream providers of this box with
// the way to read each one's channel names. The login stays inside load; a
// removed provider is gone from the next search, an edited address gets a new
// cache key.
func (h *Netcast) storedSearchProviders(ctx context.Context) []searchProvider {
	st := h.Channels.Store
	if st == nil {
		return nil
	}
	list, err := st.IPTVProviders(ctx)
	if err != nil {
		return nil
	}
	var out []searchProvider
	for _, p := range list {
		if !iptvprovider.IsStored(p.Kind) {
			continue
		}
		rec, err := st.IPTVProvider(ctx, p.ID)
		if err != nil {
			continue
		}
		prov, err := iptvprovider.FromRecord(h.Channels.fetcher(), rec.Kind, rec.Config)
		if err != nil {
			continue
		}
		ref := "p:" + strconv.FormatInt(p.ID, 10)
		loadIDs := func(c context.Context) (*iptv.Playlist, []string, error) {
			switch pp := prov.(type) {
			case *iptvprovider.Playlist:
				pl, err := pp.Read(c)
				if err != nil {
					return nil, nil, err
				}
				return pl, iptvprovider.ChannelIDs(pl), nil
			case *iptvprovider.File:
				pl, err := pp.Read(c)
				if err != nil {
					return nil, nil, err
				}
				return pl, iptvprovider.ChannelIDs(pl), nil
			case *iptvprovider.Xtream:
				chs, err := pp.Channels(c)
				if err != nil {
					return nil, nil, err
				}
				pl, ids := xtreamPlaylist(chs)
				return pl, ids, nil
			}
			return nil, nil, iptvprovider.ErrNoGuide
		}
		out = append(out, searchProvider{key: "p/" + ref + "/" + p.DisplayURL + configStamp(rec), ref: ref, name: p.Name,
			load: func(c context.Context) (*iptv.Playlist, error) {
				pl, _, err := loadIDs(c)
				return pl, err
			},
			loadIDs: loadIDs})
	}
	return out
}

// configStamp changes when a source from a file gets another file, so a
// cached search over the old list is not reused.
func configStamp(rec store.IPTVProvider) string {
	if rec.Kind != iptvprovider.KindFile && rec.Kind != iptvprovider.KindStreams {
		return ""
	}
	sum := sha256.Sum256([]byte(rec.Config))
	return "/" + hex.EncodeToString(sum[:6])
}
