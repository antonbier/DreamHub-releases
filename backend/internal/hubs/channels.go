package hubs

import (
	"context"
	"encoding/json"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/logosearch"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Channels is ChannelHub (docs/archive/CHANNELHUB_PLAN.md): the box's channel list
// for the phone — bouquets, every channel the box knows with "new since"
// and "in no bouquet", a channel check, and the picon sets. This file is
// the reading side (C1, C4); editing, through the optional BouquetEditor
// plugin, is in channels_edit.go.
type Channels struct {
	// fetched keeps the lists of Netcast sources the box has not downloaded
	// (state "fetch") that a person opened, so the channel sheet knows their
	// channels too (netcast_match.go); never downloaded for that alone.
	fetchedMu sync.Mutex
	// vavooKeptAt: when each box's Vavoo list was last copied into the store.
	vavooKeptAt map[string]time.Time
	fetched     map[string]fetchedList
	// fetchFailed: when a list could not be loaded for the sheet, so it is
	// not asked again at once; ensureMu lets one download run at a time.
	fetchFailed map[string]time.Time
	ensureMu    sync.Mutex

	logoAliasMu sync.Mutex
	logoAliases map[string]string

	WC       webcontrol.Client
	Plans    *plan.Service
	Store    *store.Store
	Settings *settings.Service
	// User reads the global settings (the chosen picon set).
	User store.User
	// PiconDirs: as Guide's; nil means DefaultPiconDirs.
	PiconDirs []string
	// GPSettings is the file that names the picon set the TV shows (Gemini's
	// gpsettings); StandardPicons are enigma2's own picon folders. "" and nil
	// mean the defaults (channel_logos_active.go).
	GPSettings     string
	StandardPicons []string
	// LogoDir is where hand-chosen channel logos are kept (channel_logos.go);
	// "" turns choosing one off. Logos finds one online; nil hides that.
	LogoDir string
	Logos   logosearch.Source
	Now     func() time.Time
	// ProviderPause is the wait between two provider reads of the daily
	// background refresh, so a box that answers one request at a time (every
	// enigma2) can serve the people using it in between; 0 means none
	// (tests). A refresh a request waits for is not slowed down by it.
	ProviderPause time.Duration

	// Boxes lists the box IDs the daily refresh visits; nil means just the
	// first box.
	Boxes func() []string

	// IPTV reads playlists from an address (channels_iptv.go); nil means a
	// default one.
	IPTV *iptv.Fetcher

	// Vavoo keeps the addon's proxy up for Vavoo entries (channels_vavoo.go);
	// nil turns that off. VavooHere says whether the box is the machine
	// DreamHub runs on (the addon's script is there only); nil means yes.
	// MemAvailable reads the free memory in MB (nil: /proc/meminfo).
	Vavoo        VavooProxy
	VavooHere    func(ctx context.Context) bool
	MemAvailable func() int

	mu          sync.Mutex
	refreshedAt map[string]time.Time      // per box
	accessCache map[string]boxAccess      // per box: pay marks and locks (channels_access.go)
	satNames    map[string]satelliteNames // per box: names from satellites.xml (channels_satellites.go)

	iptvMu   sync.Mutex
	iptvSess []*iptvSession // playlists read so far, kept for a while
	logoWG   sync.WaitGroup // logos being fetched in the background (tests wait for it)
}

// KeyPiconSet is the picon set an admin chose for DreamHub's logos (a
// subfolder's name of a picon pool); "" keeps the default order.
const KeyPiconSet = "channels.piconSet"

// ChannelsSettingsSection is ChannelHub's own setting, edited from the hub
// itself (hidden in the generic settings form).
func ChannelsSettingsSection() settings.Section {
	return settings.Section{
		ID: "channels", Label: "settings.channels", Tab: settings.TabHubs,
		Fields: []settings.Field{
			{Key: KeyPiconSet, Type: settings.TypeString, Scope: settings.ScopeGlobal, Label: "settings.channels.piconSet", Default: "", Hidden: true},
			vavooSettingsField(),
		},
	}
}

// channelsRefreshEvery: how old the channel snapshot may get before
// opening ChannelHub reads the box's list again.
const channelsRefreshEvery = time.Hour

// Mount registers ChannelHub's routes.
func (h *Channels) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/channels/bouquets", h.bouquets)
	mux.HandleFunc("GET /api/v1/channels/bouquet", h.bouquet)
	mux.HandleFunc("GET /api/v1/channels/all", h.all)
	mux.HandleFunc("GET /api/v1/channels/satellites", h.satelliteRows)
	mux.HandleFunc("GET /api/v1/channels/satellites/{key}/transponders", h.satelliteTransponders)
	mux.HandleFunc("GET /api/v1/channels/check", h.check)
	mux.HandleFunc("GET /api/v1/channels/picons", h.picons)
	mux.HandleFunc("PUT /api/v1/channels/picons", h.choosePicons)
	mux.HandleFunc("GET /api/v1/channels/picon", h.channelPicon)
	mux.HandleFunc("GET /api/v1/channels/logo/sets", h.logoSets)
	mux.HandleFunc("GET /api/v1/channels/logo/custom", h.customLogos)
	mux.HandleFunc("GET /api/v1/channels/logo/search", h.searchLogos)
	mux.HandleFunc("GET /api/v1/channels/logo/preview", h.previewLogo)
	mux.HandleFunc("PUT /api/v1/channels/logo", h.chooseLogo)
	mux.HandleFunc("POST /api/v1/channels/logo/upload", h.uploadLogo)
	mux.HandleFunc("POST /api/v1/channels/logo/online", h.fetchLogo)
	mux.HandleFunc("DELETE /api/v1/channels/logo", h.resetLogo)
	mux.HandleFunc("GET /api/v1/channels/logo/active", h.activeView)
	mux.HandleFunc("POST /api/v1/channels/logo/reapply", h.reapplyLogos)
	mux.HandleFunc("GET /api/v1/channels/vavoo-proxy", h.vavooProxyStatus)
	mux.HandleFunc("POST /api/v1/channels/vavoo-proxy/start", h.startVavooProxy)
	mux.HandleFunc("GET /api/v1/channels/access", h.accessStatus)
	mux.HandleFunc("POST /api/v1/channels/lock/plan", h.planLock)
	mux.HandleFunc("POST /api/v1/channels/bouquet/plan", h.planBouquet)
	mux.HandleFunc("POST /api/v1/channels/bouquets/draft/plan", h.planBouquetDrafts)
	mux.HandleFunc("POST /api/v1/channels/bouquets/plan", h.planBouquets)
	mux.HandleFunc("POST /api/v1/channels/entries/info", h.entryInfos)
	mux.HandleFunc("POST /api/v1/channels/entries/guide-proposals", h.entryGuideProposals)
	mux.HandleFunc("POST /api/v1/channels/entries/plan", h.entryPlan)
	mux.HandleFunc("POST /api/v1/channels/bouquets/export", h.exportBouquet)
	mux.HandleFunc("POST /api/v1/channels/bouquets/import/plan", h.planImport)
	mux.HandleFunc("POST /api/v1/channels/tidy/duplicates", h.scanDuplicates)
	mux.HandleFunc("POST /api/v1/channels/sync/plan", h.planSync)
	mux.HandleFunc("POST /api/v1/channels/iptv/read", h.readIPTV)
	mux.HandleFunc("POST /api/v1/channels/iptv/upload", h.uploadIPTV)
	mux.HandleFunc("POST /api/v1/channels/iptv/plan", h.planIPTV)
	mux.HandleFunc("POST /api/v1/channels/iptv/test", h.probeIPTV)
	mux.HandleFunc("POST /api/v1/channels/iptv/twins", h.suggestIPTVTwins)
	mux.HandleFunc("GET /api/v1/channels/iptv/twins/search", h.searchIPTVTwins)
	mux.HandleFunc("GET /api/v1/channels/iptv/sources", h.iptvSources)
	mux.HandleFunc("GET /api/v1/channels/iptv/providers", h.iptvProviders)
	mux.HandleFunc("POST /api/v1/channels/iptv/providers", h.addIPTVProvider)
	mux.HandleFunc("POST /api/v1/channels/iptv/providers/file", h.addIPTVFileProvider)
	mux.HandleFunc("POST /api/v1/channels/iptv/streams", h.addIPTVStream)
	mux.HandleFunc("PUT /api/v1/channels/iptv/providers/{id}/file", h.replaceIPTVFile)
	mux.HandleFunc("PUT /api/v1/channels/iptv/providers/{id}", h.editIPTVProvider)
	mux.HandleFunc("DELETE /api/v1/channels/iptv/providers/{id}", h.removeIPTVProvider)
	mux.HandleFunc("POST /api/v1/channels/iptv/providers/{id}/check", h.checkIPTVProvider)
	mux.HandleFunc("POST /api/v1/channels/iptv/sources/{id}/compare", h.compareIPTV)
	mux.HandleFunc("POST /api/v1/channels/iptv/sources/{id}/plan", h.planIPTVCompare)
	mux.HandleFunc("DELETE /api/v1/channels/iptv/sources/{id}", h.forgetIPTV)
	mux.HandleFunc("GET /api/v1/channels/netcast/sources", h.netcastSources)
	mux.HandleFunc("POST /api/v1/channels/netcast/plan", h.planNetcast)
	mux.HandleFunc("POST /api/v1/channels/netcast/read", h.readNetcastList)
	mux.HandleFunc("GET /api/v1/channels/iptv/guide-sources", h.guideSources)
	mux.HandleFunc("POST /api/v1/channels/iptv/github", h.githubFiles)
	mux.HandleFunc("POST /api/v1/channels/iptv/guide-coverage", h.guideCoverage)
	mux.HandleFunc("GET /api/v1/channels/backups", h.backups)
	mux.HandleFunc("POST /api/v1/channels/backups/restore/plan", h.planRestore)
}

// Perms are ChannelHub's route permissions beyond the hub's own.
func (h *Channels) Perms() map[string]perm.Perm {
	return map[string]perm.Perm{
		"PUT /api/v1/channels/picons":                     perm.ChannelsManage,
		"PUT /api/v1/channels/logo":                       perm.ChannelsManage,
		"POST /api/v1/channels/logo/upload":               perm.ChannelsManage,
		"POST /api/v1/channels/logo/online":               perm.ChannelsManage,
		"DELETE /api/v1/channels/logo":                    perm.ChannelsManage,
		"POST /api/v1/channels/logo/reapply":              perm.ChannelsManage,
		"GET /api/v1/channels/logo/search":                perm.ChannelsManage,
		"GET /api/v1/channels/logo/preview":               perm.ChannelsManage,
		"POST /api/v1/channels/vavoo-proxy/start":         perm.ChannelsManage,
		"POST /api/v1/channels/lock/plan":                 perm.ChannelsManage,
		"POST /api/v1/channels/bouquet/plan":              perm.ChannelsManage,
		"POST /api/v1/channels/bouquets/plan":             perm.ChannelsManage,
		"POST /api/v1/channels/bouquets/draft/plan":       perm.ChannelsManage,
		"POST /api/v1/channels/entries/info":              perm.ChannelsManage,
		"POST /api/v1/channels/entries/guide-proposals":   perm.ChannelsManage,
		"POST /api/v1/channels/entries/plan":              perm.ChannelsManage,
		"POST /api/v1/channels/bouquets/export":           perm.ChannelsManage,
		"POST /api/v1/channels/bouquets/import/plan":      perm.ChannelsManage,
		"POST /api/v1/channels/tidy/duplicates":           perm.ChannelsManage,
		"POST /api/v1/channels/sync/plan":                 perm.ChannelsManage,
		"POST /api/v1/channels/iptv/read":                 perm.ChannelsManage,
		"POST /api/v1/channels/iptv/upload":               perm.ChannelsManage,
		"POST /api/v1/channels/iptv/plan":                 perm.ChannelsManage,
		"POST /api/v1/channels/iptv/test":                 perm.ChannelsManage,
		"POST /api/v1/channels/iptv/twins":                perm.ChannelsManage,
		"GET /api/v1/channels/iptv/twins/search":          perm.ChannelsManage,
		"GET /api/v1/channels/iptv/sources":               perm.ChannelsManage,
		"GET /api/v1/channels/iptv/providers":             perm.ChannelsManage,
		"POST /api/v1/channels/iptv/providers":            perm.ChannelsManage,
		"POST /api/v1/channels/iptv/providers/file":       perm.ChannelsManage,
		"POST /api/v1/channels/iptv/streams":              perm.ChannelsManage,
		"PUT /api/v1/channels/iptv/providers/{id}/file":   perm.ChannelsManage,
		"PUT /api/v1/channels/iptv/providers/{id}":        perm.ChannelsManage,
		"DELETE /api/v1/channels/iptv/providers/{id}":     perm.ChannelsManage,
		"POST /api/v1/channels/iptv/providers/{id}/check": perm.ChannelsManage,
		"POST /api/v1/channels/iptv/sources/{id}/compare": perm.ChannelsManage,
		"POST /api/v1/channels/iptv/sources/{id}/plan":    perm.ChannelsManage,
		"DELETE /api/v1/channels/iptv/sources/{id}":       perm.ChannelsManage,
		"GET /api/v1/channels/netcast/sources":            perm.ChannelsManage,
		"POST /api/v1/channels/netcast/plan":              perm.ChannelsManage,
		"POST /api/v1/channels/netcast/read":              perm.ChannelsManage,
		"GET /api/v1/channels/iptv/guide-sources":         perm.ChannelsManage,
		"POST /api/v1/channels/iptv/github":               perm.ChannelsManage,
		"POST /api/v1/channels/iptv/guide-coverage":       perm.ChannelsManage,
		"POST /api/v1/channels/backups/restore/plan":      perm.ChannelsManage,
	}
}

// Init applies the saved picon set; called once at startup.
func (h *Channels) Init(ctx context.Context) {
	SetLogoDir(h.LogoDir)
	if v, err := h.Settings.Values(ctx, h.User); err == nil {
		SetPreferredPiconSet(v.String(KeyPiconSet))
	}
}

// pacedRefresh marks the background refresh in a context: it leaves room for
// other requests between its own; one a person waits for does not.
type pacedRefresh struct{}

// Watch refreshes the channel snapshot once a day, so "new since" also
// knows channels from a scan nobody looked at in ChannelHub.
func (h *Channels) Watch(ctx context.Context, logger *slog.Logger) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			ids := []string{""}
			if h.Boxes != nil {
				ids = h.Boxes()
			}
			for _, id := range ids {
				bctx := ctx
				if id != "" {
					bctx = box.With(ctx, id)
				}
				if err := h.refresh(context.WithValue(bctx, pacedRefresh{}, true)); err != nil && logger != nil {
					logger.Warn("channel snapshot refresh failed", "box", id, "error", err)
				}
			}
			timer.Reset(24 * time.Hour)
		}
	}
}

// --- bouquets ---------------------------------------------------------------

// BouquetSummary is one bouquet in the list.
type BouquetSummary struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Kind  string `json:"kind"` // "tv" or "radio"
	Count int    `json:"count"`
	// Feeds names the feeds that list this bouquet by choice (a feed that
	// carries every bouquet is not named here, see feedsUsing).
	Feeds []string `json:"feeds,omitempty"`
}

// allBouquets lists the TV bouquets, then the radio ones.
func (h *Channels) allBouquets(ctx context.Context) ([]BouquetSummary, error) {
	tv, err := h.WC.Bouquets(ctx)
	if err != nil {
		return nil, err
	}
	radio, _ := h.WC.Services(ctx, webcontrol.RadioRoot) // a box may have no radio bouquets
	var out []BouquetSummary
	for kind, list := range map[string][]webcontrol.Service{"tv": tv, "radio": radio} {
		for _, b := range list {
			if webcontrol.IsMarker(b.ServiceReference) {
				continue
			}
			out = append(out, BouquetSummary{Ref: b.ServiceReference, Name: b.ServiceName, Kind: kind})
		}
	}
	// TV first, each in the box's own order.
	order := map[string]int{}
	for i, b := range append(append([]webcontrol.Service{}, tv...), radio...) {
		order[b.ServiceReference] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == "tv"
		}
		return order[out[i].Ref] < order[out[j].Ref]
	})
	return out, nil
}

func (h *Channels) bouquets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	feeds := h.feedsUsing(ctx)
	for i := range list {
		if services, err := h.WC.Services(ctx, list[i].Ref); err == nil {
			list[i].Count = countChannels(services)
		}
		for _, f := range feeds {
			if !f.all && f.refs[list[i].Ref] {
				list[i].Feeds = append(list[i].Feeds, f.name)
			}
		}
	}
	editor := false
	if p, ok := h.WC.(webcontrol.BouquetEditorProber); ok {
		editor = p.BouquetEditorAvailable(ctx)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"bouquets": list, "editor": editor})
}

func countChannels(services []webcontrol.Service) int {
	n := 0
	for _, s := range services {
		if !webcontrol.IsMarker(s.ServiceReference) {
			n++
		}
	}
	return n
}

// BouquetEntry is one line of a bouquet: a channel or a marker (heading).
type BouquetEntry struct {
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	Marker  bool   `json:"marker,omitempty"`
	Quality string `json:"quality,omitempty"`
	Picon   bool   `json:"picon"`
	// Stream is "iptv" or "netcast" for an internet channel (no tuner: it
	// cannot be recorded, it plays through enigma2's player); Source names the
	// Netcast source of a Netcast entry. See iptv.StreamKind.
	Stream string `json:"stream,omitempty"`
	Source string `json:"source,omitempty"`
	// Vavoo: the entry plays through the Vavoo proxy, which has to be running
	// (channels_vavoo.go).
	Vavoo bool `json:"vavoo,omitempty"`
	// Pay: the channel is encrypted (a conditional access entry in the box's
	// service database). Locked: it is on the box's parental block list.
	// Neither is claimed when the box's files cannot be read.
	Pay    bool `json:"pay,omitempty"`
	Locked bool `json:"locked,omitempty"`
	// Now is the programme on now, when the box has EPG for the channel.
	Now *webcontrol.EPGEvent `json:"now,omitempty"`
}

func (h *Channels) bouquet(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "ref is required")
		return
	}
	ctx := r.Context()
	services, err := h.WC.Services(ctx, ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	now := map[string]*webcontrol.EPGEvent{}
	if hasServices(services) { // see Radio.stations: an empty bouquet breaks epgnownext
		nn, _ := h.WC.EPGNowNext(ctx, ref)
		for _, n := range nn {
			if n.Now != nil {
				now[channelKey(n.ServiceReference)] = n.Now
			}
		}
	}
	dirs := piconSearchDirs(h.piconDirs())
	acc := h.access(ctx, false)
	entries := make([]BouquetEntry, 0, len(services))
	for _, s := range services {
		e := BouquetEntry{Ref: s.ServiceReference, Name: s.ServiceName}
		if webcontrol.IsMarker(s.ServiceReference) {
			e.Marker = true
		} else {
			e.Stream, e.Source = iptv.StreamKind(s.ServiceReference)
			e.Vavoo = iptv.ViaVavoo(s.ServiceReference)
			e.Quality = webcontrol.Quality(s.ServiceReference)
			e.Picon = hasLogo(dirs, s.ServiceReference, s.ServiceName)
			e.Pay = e.Stream == "" && acc.isPay(s.ServiceReference)
			e.Locked = acc.isLocked(s.ServiceReference)
			e.Now = now[channelKey(s.ServiceReference)]
		}
		entries = append(entries, e)
	}
	// Revision names the list as read; a draft sent back with it as "base" is
	// refused when the bouquet changed since (see planDrafts).
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries, "revision": listFingerprint(services)})
}

// channelKey identifies a channel by its reference's first ten fields —
// how the box itself matches a bouquet entry to a channel (a bouquet may
// add a name or URL after them).
func channelKey(ref string) string {
	parts := strings.Split(ref, ":")
	if len(parts) > 10 {
		parts = parts[:10]
	}
	return strings.ToUpper(strings.Join(parts, ":"))
}

// --- every channel ------------------------------------------------------------

// refresh reads every channel the box knows, with its provider, into the
// snapshot.
func (h *Channels) refresh(ctx context.Context) error {
	now := h.now()
	var seen []store.SeenChannel
	for _, kind := range []struct {
		name      string
		all       string
		providers string
	}{{"tv", webcontrol.TVAll, webcontrol.TVProviders}, {"radio", webcontrol.RadioAll, webcontrol.RadioProviders}} {
		all, err := h.WC.Services(ctx, kind.all)
		if err != nil {
			return err
		}
		provider := map[string]string{}
		if providers, err := h.WC.Services(ctx, kind.providers); err == nil {
			failures := 0
			for _, p := range providers {
				list, err := h.WC.Services(ctx, p.ServiceReference)
				if err != nil {
					// A box that stops answering is not asked a hundred more
					// times (a VU+ Solo2 with a full satellite list went away
					// under this, 2026-10-21): the names are kept, the
					// providers of the rest are left out until the next run.
					if failures++; failures >= 3 || ctx.Err() != nil {
						break
					}
					continue
				}
				failures = 0
				for _, s := range list {
					provider[channelKey(s.ServiceReference)] = p.ServiceName
				}
				if h.ProviderPause > 0 && ctx.Value(pacedRefresh{}) != nil {
					select {
					case <-ctx.Done():
					case <-time.After(h.ProviderPause):
					}
				}
			}
		}
		for _, s := range all {
			if webcontrol.IsMarker(s.ServiceReference) || unnamedService(s.ServiceName) {
				continue
			}
			seen = append(seen, store.SeenChannel{ServiceRef: s.ServiceReference, Name: s.ServiceName,
				Provider: provider[channelKey(s.ServiceReference)], Kind: kind.name})
		}
	}
	if err := h.Store.RecordChannels(ctx, seen, now.Unix()); err != nil {
		return err
	}
	h.mu.Lock()
	if h.refreshedAt == nil {
		h.refreshedAt = map[string]time.Time{}
	}
	h.refreshedAt[box.Key(ctx)] = now
	h.mu.Unlock()
	return nil
}

func (h *Channels) refreshIfStale(ctx context.Context, force bool) error {
	h.mu.Lock()
	stale := force || h.now().Sub(h.refreshedAt[box.Key(ctx)]) > channelsRefreshEvery
	h.mu.Unlock()
	if !stale {
		return nil
	}
	return h.refresh(ctx)
}

// ChannelView is one channel the box knows.
type ChannelView struct {
	Ref       string `json:"ref"`
	Name      string `json:"name"`
	Provider  string `json:"provider,omitempty"`
	Kind      string `json:"kind"`
	Quality   string `json:"quality,omitempty"`
	FirstSeen int64  `json:"firstSeen"`
	// New: not in DreamHub's first look at the box — appeared since.
	New bool `json:"new,omitempty"`
	// Gone: the box listed it once and doesn't anymore.
	Gone     bool     `json:"gone,omitempty"`
	Bouquets []string `json:"bouquets"`
	// Stream is "iptv" or "netcast" for an internet channel found in a
	// bouquet (the box's own service lists hold none); Source names the Netcast
	// source of a Netcast entry. See iptv.StreamKind.
	Stream string `json:"stream,omitempty"`
	Source string `json:"source,omitempty"`
	Vavoo  bool   `json:"vavoo,omitempty"`
	// Pay: encrypted, see BouquetEntry. Locked: on the box's block list.
	Pay    bool `json:"pay,omitempty"`
	Locked bool `json:"locked,omitempty"`
	// Satellite: where it comes from, see satelliteKey ("192", "-50", "T", "C").
	Satellite string `json:"satellite,omitempty"`
}

// membership maps a channel key to the names of the bouquets it's in.
// The internet channels the bouquets hold are returned too, each once by its
// full reference (channelKey would join them: it keeps ten fields only).
func (h *Channels) membership(ctx context.Context) (map[string][]string, []ChannelView, error) {
	list, err := h.allBouquets(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]string{}
	var streams []ChannelView
	at := map[string]int{}
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			continue
		}
		for _, s := range services {
			if webcontrol.IsMarker(s.ServiceReference) {
				continue
			}
			k := channelKey(s.ServiceReference)
			if !contains(out[k], b.Name) {
				out[k] = append(out[k], b.Name)
			}
			kind, source := iptv.StreamKind(s.ServiceReference)
			if kind == "" {
				continue
			}
			i, seen := at[s.ServiceReference]
			if !seen {
				i = len(streams)
				at[s.ServiceReference] = i
				streams = append(streams, ChannelView{Ref: s.ServiceReference, Name: s.ServiceName, Kind: b.Kind,
					Quality: webcontrol.Quality(s.ServiceReference), Bouquets: []string{}, Stream: kind, Source: source, Vavoo: iptv.ViaVavoo(s.ServiceReference)})
			}
			if !contains(streams[i].Bouquets, b.Name) {
				streams[i].Bouquets = append(streams[i].Bouquets, b.Name)
			}
		}
	}
	return out, streams, nil
}

func (h *Channels) all(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := h.refreshIfStale(ctx, r.URL.Query().Get("refresh") == "1"); err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not read the box's channel list")
		return
	}
	snapshot, latest, err := h.Store.SeenChannels(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the channel snapshot")
		return
	}
	in, streams, err := h.membership(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	// "Since": when DreamHub first looked — what "new" is measured against.
	var since, refreshed int64
	for _, c := range snapshot {
		if c.FirstLook == 1 && (since == 0 || c.FirstSeen < since) {
			since = c.FirstSeen
		}
		if c.LastSeen > refreshed {
			refreshed = c.LastSeen
		}
	}
	acc := h.access(ctx, false)
	out := make([]ChannelView, 0, len(snapshot))
	for _, c := range snapshot {
		b := in[channelKey(c.ServiceRef)]
		if b == nil {
			b = []string{}
		}
		out = append(out, ChannelView{Ref: c.ServiceRef, Name: c.Name, Provider: c.Provider, Kind: c.Kind,
			Quality: webcontrol.Quality(c.ServiceRef), FirstSeen: c.FirstSeen,
			New: c.FirstLook > 1, Gone: c.LastLook < latest, Bouquets: b, Pay: acc.isPay(c.ServiceRef), Locked: acc.isLocked(c.ServiceRef), Satellite: satelliteKey(c.ServiceRef)})
	}
	sats := satelliteList(out, h.satelliteNames(ctx))
	if r.URL.Query().Get("streams") == "1" {
		out = append(out, streams...)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"channels": out, "refreshedAt": refreshed, "since": since, "satellites": sats})
}

// --- the channel check --------------------------------------------------------

// ChannelIssue is one thing in a bouquet worth a look.
type ChannelIssue struct {
	// Kind: "duplicate" (twice in one bouquet), "gone" (the box no longer
	// knows it), "noEpg" (no programme now — TV only), "noPicon".
	Kind       string `json:"kind"`
	BouquetRef string `json:"bouquetRef"`
	Bouquet    string `json:"bouquet"`
	Ref        string `json:"ref"`
	Name       string `json:"name"`
}

func (h *Channels) check(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	known := map[string]bool{}
	if err := h.refreshIfStale(ctx, false); err == nil {
		if snapshot, latest, err := h.Store.SeenChannels(ctx); err == nil {
			for _, c := range snapshot {
				if c.LastLook == latest {
					known[channelKey(c.ServiceRef)] = true
				}
			}
		}
	}
	dirs := piconSearchDirs(h.piconDirs())
	issues := []ChannelIssue{}
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			continue
		}
		withNow := map[string]bool{}
		if b.Kind == "tv" && hasServices(services) {
			nn, _ := h.WC.EPGNowNext(ctx, b.Ref)
			for _, n := range nn {
				if n.Now != nil {
					withNow[channelKey(n.ServiceReference)] = true
				}
			}
		}
		count := map[string]int{}
		for _, s := range services {
			if webcontrol.IsMarker(s.ServiceReference) {
				continue
			}
			// A stream's reference carries its address after the tenth field; the
			// first ten are the same for every stream of a kind, so keyed by
			// them alone all of a bouquet's streams would be one channel (the
			// second "a duplicate", the rest never checked). The box's own
			// service list and its programme guide do not know a stream.
			stream, _ := iptv.StreamKind(s.ServiceReference)
			k := channelKey(s.ServiceReference)
			if stream != "" {
				k = strings.ToUpper(s.ServiceReference)
			}
			count[k]++
			add := func(kind string) {
				issues = append(issues, ChannelIssue{Kind: kind, BouquetRef: b.Ref, Bouquet: b.Name, Ref: s.ServiceReference, Name: s.ServiceName})
			}
			switch {
			case count[k] == 2:
				add("duplicate")
			case count[k] > 2:
				// Reported once.
			case stream == "" && len(known) > 0 && !known[k]:
				add("gone")
			default:
				if stream == "" && b.Kind == "tv" && !withNow[k] {
					add("noEpg")
				}
				if !hasLogo(dirs, s.ServiceReference, s.ServiceName) {
					add("noPicon")
				}
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"issues": issues})
}

// --- picons ---------------------------------------------------------------------

func (h *Channels) piconDirs() []string {
	if h.PiconDirs != nil {
		return h.PiconDirs
	}
	return DefaultPiconDirs
}

func (h *Channels) picon(w http.ResponseWriter, r *http.Request) { servePicon(w, r, h.PiconDirs) }

// hasLogo: a hand-chosen logo, or one of dirs' picons.
func hasLogo(dirs []string, ref, name string) bool {
	return hasLogoOverride(ref) || hasPiconIn(dirs, ref, name)
}

// hasPiconIn reports whether one of dirs has a picon file for a channel —
// only whether the file is there, for counting many at once.
func hasPiconIn(dirs []string, ref, name string) bool {
	for _, file := range piconNames(ref, name) {
		for _, dir := range dirs {
			if hasPiconFile(dir, filepath.Join(dir, file)) {
				return true
			}
		}
	}
	return false
}

// PiconSet is one installed picon set and how many of the bouquets'
// channels it has a logo for.
type PiconSet struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Covered int    `json:"covered"`
}

// piconSets lists the sets: each pool's subfolders, plus a pool itself
// when logos lie directly in it.
func (h *Channels) piconSets() []PiconSet {
	var out []PiconSet
	for _, d := range h.piconDirs() {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		direct := false
		for _, e := range entries {
			if e.IsDir() {
				out = append(out, PiconSet{Name: e.Name(), Path: filepath.Join(d, e.Name())})
			} else if strings.HasSuffix(strings.ToLower(e.Name()), ".png") {
				direct = true
			}
		}
		if direct {
			out = append(out, PiconSet{Name: filepath.Base(d), Path: d})
		}
	}
	return out
}

func (h *Channels) picons(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	channels := map[string]webcontrol.Service{}
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			continue
		}
		for _, s := range services {
			if !webcontrol.IsMarker(s.ServiceReference) {
				channels[channelKey(s.ServiceReference)] = s
			}
		}
	}
	sets := h.piconSets()
	for i := range sets {
		for _, s := range channels {
			if hasPiconIn([]string{sets[i].Path}, s.ServiceReference, s.ServiceName) {
				sets[i].Covered++
			}
		}
	}
	sort.SliceStable(sets, func(i, j int) bool { return sets[i].Covered > sets[j].Covered })
	if sets == nil {
		sets = []PiconSet{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sets": sets, "total": len(channels), "chosen": preferredPicon()})
}

// choosePicons saves the set DreamHub takes logos from first — DreamHub's
// own setting, saved directly like any other.
func (h *Channels) choosePicons(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Set string `json:"set"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"set": "<name>"} ("" for automatic)`)
		return
	}
	if body.Set != "" {
		found := false
		for _, s := range h.piconSets() {
			found = found || s.Name == body.Set
		}
		if !found {
			httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no picon set with this name")
			return
		}
	}
	user, _ := httpx.User(r.Context())
	raw, _ := json.Marshal(body.Set)
	if err := h.Settings.Update(r.Context(), user, map[string]json.RawMessage{KeyPiconSet: raw}); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the choice")
		return
	}
	SetPreferredPiconSet(body.Set)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"chosen": body.Set})
}

func (h *Channels) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}
