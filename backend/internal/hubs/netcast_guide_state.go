package hubs

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// "Guide ✓ / ✗" per channel (docs/IPTV_REWORK.md, K2). One probe answers, for
// a channel, whether a programme is to be found for it, the way the channel
// sheet finds it: a loaded guide file (by a remembered match, the guide id or
// the name), a remembered twin, the box's own guide — and, for an Xtream
// account, the account's own programme, which is asked per channel and is why
// the account's channels were not part of the first look (K1). Reading
// changes nothing; the answer is the K1 sheet's ✓ / ✗ and the page's marks.

const (
	guideStateMax = 200 // channels one check covers (a source of up to about 200 has a programme grid)
	// guideStateAsk is how many channels one check asks an Xtream account about
	// (each is one request to the provider; answers are kept five minutes). The
	// rest are "unknown", so a big account is checked in several rounds.
	guideStateAsk     = 40
	guideStateWorkers = 6
)

// guideProbe holds what a check reads once: the guide files, the box's own
// guide and the accounts it was asked about.
type guideProbe struct {
	h        *Netcast
	loaded   []loadedGuide
	loading  bool
	matches  map[string]store.IPTVGuideMatch
	boxIndex map[string]webcontrol.NowNext
	now      time.Time

	mu       sync.Mutex
	accounts map[string]*probeAccount // by provider ref
	asked    map[string][]iptv.Programme
	budget   int
}

type probeAccount struct {
	x    *iptvprovider.Xtream // nil: not an Xtream account
	name string
}

func (h *Netcast) newGuideProbe(ctx context.Context) *guideProbe {
	loaded, loading := h.ensureGuide(h.guideSources(ctx))
	return &guideProbe{h: h, loaded: loaded, loading: loading, matches: h.guideMatches(ctx), boxIndex: h.boxGuideIndex(ctx),
		now: h.Channels.now(), accounts: map[string]*probeAccount{}, asked: map[string][]iptv.Programme{}, budget: guideStateAsk}
}

// account is the Xtream account behind a provider ref ("p:<id>"), if it is one.
func (p *guideProbe) account(ctx context.Context, provider string) *probeAccount {
	p.mu.Lock()
	defer p.mu.Unlock()
	if a, ok := p.accounts[provider]; ok {
		return a
	}
	a := &probeAccount{}
	p.accounts[provider] = a
	st := p.h.Channels.Store
	id, err := strconv.ParseInt(strings.TrimPrefix(provider, "p:"), 10, 64)
	if st == nil || !strings.HasPrefix(provider, "p:") || err != nil {
		return a
	}
	rec, err := st.IPTVProvider(ctx, id)
	if err != nil || rec.Kind != iptvprovider.KindXtream {
		return a
	}
	if prov, err := iptvprovider.FromRecord(p.h.Channels.fetcher(), rec.Kind, rec.Config); err == nil {
		if x, ok := prov.(*iptvprovider.Xtream); ok {
			a.x, a.name = x, rec.Name
		}
	}
	return a
}

type probeItem struct {
	provider, channel string
	e                 iptv.Entry
	twin              bool // a twin is remembered
}

// files is the programme a loaded guide file has for the channel.
func (p *guideProbe) files(it probeItem) (guideResolved, bool) {
	res := resolveGuide(p.loaded, p.matches[it.provider+"\x00"+it.channel], it.e.TvgID, it.e.Name, p.now)
	return res, res.list != nil
}

// prefetch asks the Xtream accounts, a few channels at a time and at most the
// budget, for the channels no guide file covers; state then reads the answers.
func (p *guideProbe) prefetch(ctx context.Context, items []probeItem) {
	var todo []probeItem
	for _, it := range items {
		if _, ok := p.files(it); ok {
			continue
		}
		if a := p.account(ctx, it.provider); a.x != nil && len(todo) < p.budget {
			todo = append(todo, it)
		}
	}
	p.budget -= len(todo)
	var wg sync.WaitGroup
	sem := make(chan struct{}, guideStateWorkers)
	for _, it := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(it probeItem) {
			defer wg.Done()
			defer func() { <-sem }()
			a := p.account(ctx, it.provider)
			list := p.h.xtreamProgrammesOf(ctx, a.x, it.provider, it.channel, it.e.Name, it.e.TvgID, p.now)
			p.mu.Lock()
			p.asked[it.provider+"\x00"+it.channel] = list
			p.mu.Unlock()
		}(it)
	}
	wg.Wait()
}

// state is the programme state of one channel: ok, twin, box, loading, none —
// or unknown, when it is an account's channel the check did not get to.
func (p *guideProbe) state(ctx context.Context, it probeItem) reviewGuide {
	if res, ok := p.files(it); ok {
		return reviewGuide{State: "ok", Source: res.src.Name}
	}
	key := it.provider + "\x00" + it.channel
	p.mu.Lock()
	list, asked := p.asked[key]
	p.mu.Unlock()
	if len(list) > 0 {
		return reviewGuide{State: "ok", Source: p.account(ctx, it.provider).name}
	}
	switch {
	case it.twin:
		return reviewGuide{State: "twin"}
	case func() bool { _, on := p.boxIndex[iptv.URLPart(iptv.EntryRef(it.e))]; return on }():
		return reviewGuide{State: "box"}
	case p.loading:
		return reviewGuide{State: "loading"}
	case !asked && p.account(ctx, it.provider).x != nil:
		return reviewGuide{State: "unknown"}
	}
	return reviewGuide{State: "none"}
}

// guideState: POST {items:[{provider,channel}]} says per channel whether a
// programme is found. Nothing is saved.
func (h *Netcast) guideState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []reviewRef `json:"items"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Items) == 0 || len(body.Items) > guideStateMax {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"items": [{"provider","channel"}]} with 1 to %d channels`, guideStateMax))
		return
	}
	for _, it := range body.Items {
		if !validChannelRef(it.Provider, it.Channel) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown channel")
			return
		}
	}
	ctx := r.Context()
	remembered, _ := h.Channels.Store.IPTVTwins(ctx)
	var items []probeItem
	for _, it := range body.Items {
		if e, ok := h.entryOf(ctx, it.Provider, it.Channel); ok {
			_, twin := remembered[iptvIdentHex(iptvKey(e))]
			items = append(items, probeItem{provider: it.Provider, channel: it.Channel, e: e, twin: twin})
		}
	}
	p := h.newGuideProbe(ctx)
	p.prefetch(ctx, items)
	type row struct {
		reviewRef
		State string `json:"state"`
	}
	out := make([]row, 0, len(items))
	for _, it := range items {
		out = append(out, row{reviewRef{it.provider, it.channel}, p.state(ctx, it).State})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"channels": out, "guideLoading": p.loading})
}
