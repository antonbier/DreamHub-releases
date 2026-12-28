package hubs

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/netcast"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Netcast is the page of its own for the Gemini Netcast plugin's sources
// (docs/archive/NETCAST_PLAN.md, "A page of its own"): browse a source, play a
// channel on the box now, or hand the list to the channel list's IPTV tab to
// put channels into a bouquet. It owns no data: sources, lists and the
// kept sessions are ChannelHub's (channels_netcast*.go), reached through the
// same Channels value, so a list read here has the token the IPTV tab's plan
// needs.
type Netcast struct {
	Channels *Channels
	// VavooProxy makes sure the Vavoo addon's proxy answers before a Vavoo
	// channel is played (internal/vavooproxy); nil does nothing. A failure
	// does not stop the play — the box may have a proxy of its own — but is
	// reported to the page.
	VavooProxy func(ctx context.Context) error

	mu      sync.Mutex
	present map[string]presence // per box

	guide netcastGuideState
	logos netcastLogos

	// What search keeps (netcast_search.go), under mu.
	searchSources map[string]netcastReady
	searchNames   map[string]*netcastNames
	// What the channel sheet keeps (netcast_match.go): every source's entries
	// with their identities, under mu.
	matchLoads map[string]*matchLoad

	// The song a radio station plays now (netcast_radio.go).
	radio radioTitleCache

	// Watch here: relay tickets (netcast_watch.go).
	watch watchTickets
}

type presence struct {
	ok bool
	at time.Time
}

// presenceTTL is how long "this box has Netcast (or not)" is believed.
const presenceTTL = time.Minute

// Present says whether the box of ctx has Netcast: its source files are
// there, or the plugin's settings are (then the page says that no source was
// found rather than vanishing). The page is left out of the navigation on a
// box without (a Solo2).
// A box that cannot be asked counts as having it — nothing is hidden on a
// guess — and that answer is not kept.
func (h *Netcast) Present(ctx context.Context) bool {
	rd, ok := h.Channels.WC.(webcontrol.BoxFileReader)
	if !ok {
		return false
	}
	key := box.Key(ctx)
	h.mu.Lock()
	p, seen := h.present[key]
	h.mu.Unlock()
	if seen && time.Since(p.at) < presenceTTL {
		return p.ok
	}
	view, err := readNetcast(ctx, rd)
	if err != nil {
		return true
	}
	h.mu.Lock()
	if h.present == nil {
		h.present = map[string]presence{}
	}
	h.present[key] = presence{ok: view.Installed, at: time.Now()}
	h.mu.Unlock()
	return view.Installed
}

// Mount registers the routes under /api/v1/netcast.
func (h *Netcast) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/netcast/sources", h.sources)
	mux.HandleFunc("GET /api/v1/netcast/source-settings", h.sourceSettingsGet)
	mux.HandleFunc("PUT /api/v1/netcast/source-settings", h.sourceSettingsPut)
	mux.HandleFunc("POST /api/v1/netcast/read", h.read)
	mux.HandleFunc("POST /api/v1/netcast/play", h.play)
	mux.HandleFunc("POST /api/v1/netcast/guide", h.guideHandler)
	mux.HandleFunc("POST /api/v1/netcast/radio/titles", h.radioTitles)
	mux.HandleFunc("POST /api/v1/netcast/guide/channel", h.guideChannel)
	mux.HandleFunc("POST /api/v1/netcast/guide/search", h.guideSearch)
	mux.HandleFunc("POST /api/v1/netcast/guide/match", h.guideMatch)
	mux.HandleFunc("POST /api/v1/netcast/guide/refresh", h.guideRefresh)
	mux.HandleFunc("GET /api/v1/netcast/channels/same", h.channelsSame)
	mux.HandleFunc("POST /api/v1/netcast/channel/sources", h.channelSources)
	mux.HandleFunc("POST /api/v1/netcast/channel/split", h.channelSplit)
	mux.HandleFunc("POST /api/v1/netcast/channel/test", h.channelTest)
	mux.HandleFunc("POST /api/v1/netcast/channel/watch", h.channelWatch)
	mux.HandleFunc("POST /api/v1/netcast/channel/play", h.channelPlay)
	mux.HandleFunc("POST /api/v1/netcast/channel/bouquets", h.channelBouquets)
	mux.HandleFunc("POST /api/v1/netcast/channel/find", h.channelFind)
	mux.HandleFunc("POST /api/v1/netcast/channel/entry/plan", h.channelEntryPlan)
	mux.HandleFunc("POST /api/v1/netcast/review", h.review)
	mux.HandleFunc("POST /api/v1/netcast/review/plan", h.planReview)
	mux.HandleFunc("POST /api/v1/netcast/guide/state", h.guideState)
	mux.HandleFunc("GET /api/v1/netcast/logo", h.logo)
	mux.HandleFunc("GET /api/v1/netcast/marks", h.marks)
	mux.HandleFunc("POST /api/v1/netcast/marks", h.mark)
	h.mountLibrary(mux)
}

// Perms: reading a list is for everyone who may see the hub (it only keeps
// the list for the session), and so is a profile's own favourite; playing
// switches the TV, which is ControlHub's `control`.
func (h *Netcast) Perms() map[string]perm.Perm {
	return map[string]perm.Perm{
		"POST /api/v1/netcast/read":  perm.Watch,
		"POST /api/v1/netcast/guide": perm.Watch,
		// Which song a radio station plays now: asked for the tiles in view.
		"POST /api/v1/netcast/radio/titles": perm.Watch,
		// Which sources show, in which order, for whom: set by those who
		// manage the channel list.
		"GET /api/v1/netcast/source-settings": perm.ChannelsManage,
		"PUT /api/v1/netcast/source-settings": perm.ChannelsManage,
		// The detail panel's programme and the guide files' cache are for
		// everyone who sees the hub; a match by hand is a box setting.
		"POST /api/v1/netcast/guide/channel": perm.Watch,
		"POST /api/v1/netcast/guide/search":  perm.Watch,
		"POST /api/v1/netcast/guide/refresh": perm.Watch,
		"POST /api/v1/netcast/guide/match":   perm.ChannelsManage,
		// "Let the assistant look": the findings and the plan that saves
		// them are for those who manage channels.
		"POST /api/v1/netcast/review":      perm.ChannelsManage,
		"POST /api/v1/netcast/review/plan": perm.ChannelsManage,
		"POST /api/v1/netcast/guide/state": perm.Watch,
		"POST /api/v1/netcast/play":        perm.Control,
		// The channel sheet: which sources have the channel (everyone who
		// sees the hub), telling two apart and testing a stream (a box
		// setting and a stream test, both for those who manage channels),
		// playing one on the TV.
		"POST /api/v1/netcast/channel/sources": perm.Watch,
		"POST /api/v1/netcast/channel/split":   perm.ChannelsManage,
		"POST /api/v1/netcast/channel/test":    perm.ChannelsManage,
		"POST /api/v1/netcast/channel/play":    perm.Control,
		// Watch here: asking what a stream serves opens it for a moment, like the
		// radio titles do; everyone who may watch can ask.
		"POST /api/v1/netcast/channel/watch": perm.Watch,
		// The bouquets a channel is in, and the plan of one entry's name or stream.
		"POST /api/v1/netcast/channel/bouquets": perm.ChannelsManage,
		// Which source and channel a bouquet entry plays: the channel list opens the sheet with it.
		"POST /api/v1/netcast/channel/find":       perm.Watch,
		"POST /api/v1/netcast/channel/entry/plan": perm.ChannelsManage,
		"POST /api/v1/netcast/marks":              perm.Watch,
		// A profile's own favourites, folders and hidden channels.
		"POST /api/v1/netcast/library/favourite":                    perm.Watch,
		"POST /api/v1/netcast/library/move":                         perm.Watch,
		"POST /api/v1/netcast/library/rekey":                        perm.Watch,
		"POST /api/v1/netcast/library/folders":                      perm.Watch,
		"POST /api/v1/netcast/library/folders/order":                perm.Watch,
		"PUT /api/v1/netcast/library/folders/{id}":                  perm.Watch,
		"DELETE /api/v1/netcast/library/folders/{id}":               perm.Watch,
		"POST /api/v1/netcast/library/hide":                         perm.Watch,
		"POST /api/v1/netcast/library/folders/{id}/list":            perm.ChannelsManage,
		"POST /api/v1/netcast/library/folders/{id}/order":           perm.ChannelsManage,
		"POST /api/v1/netcast/library/pick/list":                    perm.ChannelsManage,
		"GET /api/v1/netcast/library/folders/{id}/bouquet":          perm.ChannelsManage,
		"POST /api/v1/netcast/library/folders/{id}/bouquet/compare": perm.ChannelsManage,
		"DELETE /api/v1/netcast/library/folders/{id}/bouquet":       perm.ChannelsManage,
		"GET /api/v1/netcast/library/source-link":                   perm.ChannelsManage,
		"POST /api/v1/netcast/library/source-link/compare":          perm.ChannelsManage,
		"DELETE /api/v1/netcast/library/source-link":                perm.ChannelsManage,
	}
}

// play switches the box to a channel of a list read with /netcast/read: the
// reference is built the way an entry of a bouquet would be (the plugin's own
// kind for a Netcast entry, so it keeps resolving the address), without
// touching any bouquet. The address and any login stay on the server.
func (h *Netcast) play(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token   string `json:"token"`
		ID      *int   `json:"id"`
		Variant *int   `json:"variant"` // another stream of the channel (Vavoo)
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Token == "" || body.ID == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"token","id"}`)
		return
	}
	user, _ := httpx.User(r.Context())
	s, ok := h.Channels.iptvSession(body.Token, user)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that list is no longer kept; open the source again")
		return
	}
	if *body.ID < 0 || *body.ID >= len(s.pl.Entries) || s.hidden(*body.ID) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown channel")
		return
	}
	e := s.pl.Entries[*body.ID]
	ref := iptv.EntryRef(e)
	if body.Variant != nil {
		if *body.Variant < 0 || *body.Variant >= len(e.Alts) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown variant")
			return
		}
		ref = iptv.Ref(e.Alts[*body.Variant].URL)
	}
	out := map[string]any{"played": e.Name}
	if h.VavooProxy != nil && strings.HasPrefix(iptv.URLPart(ref), iptv.URLPart(iptv.Ref(netcastVavooProxy))) {
		if err := h.VavooProxy(r.Context()); err != nil {
			out["warning"] = "vavoo_proxy"
		}
	}
	if err := h.Channels.WC.Zap(r.Context(), ref); err != nil {
		writeControlError(w, r, "zap", err)
		return
	}
	// The profile's "last played" and its pick of a stream; a failure here
	// does not undo what plays.
	if h.Channels.Store != nil && s.provider != "" && user.ID != 0 && *body.ID < len(s.refs) {
		p := store.IPTVPlay{Provider: s.provider, Channel: s.refs[*body.ID], Name: e.Name}
		if len(e.Alts) > 1 && body.Variant != nil {
			p.Variant = *body.Variant
		}
		_ = h.Channels.Store.RecordIPTVPlay(r.Context(), user.ID, p)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// NetcastMarkView is what a profile keeps of a channel on this box: a
// favourite, the stream it picked of several, when it last played it from the
// page. A channel is its source's id and its name.
type NetcastMarkView struct {
	Source    string     `json:"source"`
	Channel   string     `json:"channel"`
	Favourite bool       `json:"favourite,omitempty"`
	Variant   int        `json:"variant,omitempty"`
	PlayedAt  *time.Time `json:"playedAt,omitempty"`
}

func (h *Netcast) marks(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Marks []NetcastMarkView `json:"marks"`
	}{Marks: []NetcastMarkView{}}
	user, _ := httpx.User(r.Context())
	if h.Channels.Store == nil || user.ID == 0 {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	list, err := h.Channels.Store.NetcastMarks(r.Context(), user.ID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the favourites")
		return
	}
	for _, m := range list {
		v := NetcastMarkView{Source: m.Source, Channel: m.Channel, Favourite: m.Favourite, Variant: m.Variant}
		if !m.PlayedAt.IsZero() {
			at := m.PlayedAt
			v.PlayedAt = &at
		}
		out.Marks = append(out.Marks, v)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// mark makes a channel a favourite of the profile, or no longer one. It is
// the profile's own list on DreamHub — nothing on the box changes, so there
// is no plan.
func (h *Netcast) mark(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source    string `json:"source"`
		Channel   string `json:"channel"`
		Favourite *bool  `json:"favourite"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !netcastIDPattern.MatchString(body.Source) ||
		strings.TrimSpace(body.Channel) == "" || len(body.Channel) > 300 || body.Favourite == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"source","channel","favourite"}`)
		return
	}
	user, _ := httpx.User(r.Context())
	if h.Channels.Store == nil || user.ID == 0 {
		httpx.WriteError(w, r, http.StatusConflict, "no_profile", "favourites need a profile")
		return
	}
	if err := h.Channels.Store.ChangeNetcastMark(r.Context(), user.ID, store.NetcastMarkChange{Source: body.Source, Channel: body.Channel, Favourite: body.Favourite}); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not keep the favourite")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// NetcastSourceView is a source as the page lists it, with what can be done
// with it: State is "ready" (channels can be listed now), "fetch" (Netcast has
// not downloaded the list yet; DreamHub loads it from the address the source
// has) or "waiting" (no list yet and none DreamHub may fetch: a login, or a
// service Netcast loads itself), "unsupported" (no channel list DreamHub can
// use: Vavoo, films and series).
type NetcastSourceView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Desc      string `json:"desc,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Host      string `json:"host,omitempty"`
	HasLogin  bool   `json:"hasLogin,omitempty"`
	State     string `json:"state"`
	// NoBouquet: the channels play from this page only (Vavoo's go through a
	// proxy of the plugin), so there is no "put into a bouquet".
	NoBouquet bool `json:"noBouquet,omitempty"`
	// Ref is how favourites name the provider: "netcast:<id>" for a Netcast
	// source, "p:<id>" for a playlist a person added (then ID is the same).
	Ref  string `json:"ref"`
	Kind string `json:"kind"` // netcast | playlist
}

// netcastApis are the sources whose channel lists the plugin caches in a form
// DreamHub reads (channels_netcast_lists.go).
var netcastApis = []string{netcastSamsungID, netcastPlutoID}

func (h *Netcast) sources(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Available bool                `json:"available"`
		Installed bool                `json:"installed"`
		Problem   string              `json:"problem,omitempty"`
		Sources   []NetcastSourceView `json:"sources"`
	}{Sources: []NetcastSourceView{}}
	st, list, err := h.sourceViews(r.Context())
	switch {
	case errors.Is(err, errNoBoxFiles):
		err = nil
	case err != nil:
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	default:
		out.Installed, out.Problem, out.Sources = st.Installed, st.Problem, list
		out.Available = st.Available
	}
	// The playlists a person added are providers too, whatever the box has.
	if stored := h.storedProviderViews(r); len(stored) > 0 {
		out.Sources = append(out.Sources, stored...)
		out.Available = true
		if out.Problem == "no_sources" {
			out.Problem = ""
		}
	}
	// What the person who manages sources decided: what is hidden or not for
	// this profile is not listed, the rest comes in the order chosen.
	user, _ := httpx.User(r.Context())
	out.Sources = applySourceSettings(out.Sources, h.Channels.sourceSettings(r.Context()), user)
	httpx.WriteJSON(w, http.StatusOK, out)
}

// errNoBoxFiles: the box cannot be asked for files at all (a mock, a box
// without the plugin's file route).
var errNoBoxFiles = errors.New("box files cannot be read")

// sourceViews lists the sources of the box's Netcast files with what can be
// done with each (the page's list, and what search looks into).
func (h *Netcast) sourceViews(ctx context.Context) (netcastStatus, []NetcastSourceView, error) {
	rd, ok := h.Channels.WC.(webcontrol.BoxFileReader)
	if !ok {
		return netcastStatus{}, nil, errNoBoxFiles
	}
	view, err := readNetcast(ctx, rd)
	if err != nil {
		return netcastStatus{}, nil, err
	}
	// What the plugin has cached: asked file by file (a listing of the
	// folder shows media files only on a Dreambox). Reading one byte more
	// than allowed tells "there" from "not there" without downloading it; a
	// box that cannot be asked counts as having it, and the read says otherwise.
	has := func(name string) bool {
		_, err := rd.ReadBoxFileMax(ctx, path.Join(netcastCacheDir, name), 1)
		if errors.Is(err, webcontrol.ErrNotFound) && name == netcastVavooFile && h.Channels.Store != nil {
			// The plugin's copy has expired; the one DreamHub kept still counts.
			return h.Channels.Store.HasKeptList(ctx, box.Key(ctx), netcastVavooID)
		}
		return err == nil || !errors.Is(err, webcontrol.ErrNotFound)
	}
	list := []NetcastSourceView{}
	for _, f := range view.Files {
		if f.Kind != "server" {
			continue
		}
		for _, s := range f.Sources {
			if s.ID == "" || !netcastOffered(s.Name) {
				continue
			}
			list = append(list, NetcastSourceView{ID: s.ID, Ref: "netcast:" + s.ID, Kind: iptvprovider.KindNetcast, Name: s.Name, Desc: s.Desc, MediaType: s.MediaType,
				Host: iptv.Host(s.Address), HasLogin: s.HasLogin, State: netcastSourceState(s, has), NoBouquet: s.ID == netcastVavooID})
		}
	}
	return netcastStatus{Available: view.Available, Installed: view.Installed, Problem: view.Problem}, list, nil
}

// netcastNotOffered are Netcast's film and series portals and YouTube: the
// owner decided (2026-10-28) that DreamHub does not bring them in, so they are
// not even listed as "not available here"; they stay in the plugin on the TV.
var netcastNotOffered = map[string]bool{"filmpalast": true, "hdfilme": true, "serienstream": true, "streamcloud": true, "streamkiste": true, "youtube": true}

// netcastOffered reports whether a source may show up in DreamHub at all. The
// name is compared without case, spaces and hyphens ("HD-Filme" = "hdfilme").
func netcastOffered(name string) bool {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
	return !netcastNotOffered[key]
}

// netcastStatus is what the page needs to say about the plugin itself.
type netcastStatus struct {
	Available bool
	Installed bool
	Problem   string
}

func netcastSourceState(s netcast.Source, has func(name string) bool) string {
	if s.ID == netcastVavooID {
		if has(netcastVavooFile) {
			return "ready"
		}
		return "waiting"
	}
	for _, id := range netcastApis {
		if s.ID == id {
			if id == netcastPlutoID {
				if has("epgChannelList_netcastserver_" + id + ".json") {
					return "ready"
				}
			} else if has("netcastserver_" + id) {
				return "ready"
			} else if id == netcastSamsungID && s.Fetch != "" {
				// The addon downloads the list when its screen is opened at the
				// TV; DreamHub may load it from the same public address.
				return "fetch"
			}
			return "waiting"
		}
	}
	if strings.HasSuffix(s.ID, "api") || strings.HasPrefix(s.ID, "vavoo") || !strings.HasPrefix(s.MediaType, "playlist") {
		return "unsupported"
	}
	switch {
	case has("playlist_netcastserver_" + s.ID):
		return "ready"
	case s.Fetch != "":
		return "fetch"
	}
	return "waiting"
}

func (h *Netcast) read(w http.ResponseWriter, r *http.Request) {
	h.Channels.openNetcastList(w, r, true)
}
