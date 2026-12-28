package hubs

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The detail panel of a channel (docs/archive/IPTV_PLAN.md, "The detail panel"): the
// programme of a day and a week from the guide files Netcast knows, which file
// the channel was matched to, and the match by hand. A manual match is a box
// setting, remembered for every profile of the box, and is only for a profile
// that manages channels. Nothing here writes to the box or to epg.db.

const (
	guideSearchMax    = 30
	guideSearchPerSrc = 12
)

func matchKey(s *iptvSession, id int) string {
	if id < 0 || id >= len(s.refs) {
		return ""
	}
	prov := s.provider
	if id < len(s.provs) {
		prov = s.provs[id]
	}
	if prov == "" {
		return ""
	}
	return prov + "\x00" + s.refs[id]
}

// guideMatches are the manual matches of the box of ctx by matchKey.
func (h *Netcast) guideMatches(ctx context.Context) map[string]store.IPTVGuideMatch {
	out := map[string]store.IPTVGuideMatch{}
	if h.Channels.Store == nil {
		return out
	}
	list, err := h.Channels.Store.IPTVGuideMatches(ctx)
	if err != nil {
		return out
	}
	for _, m := range list {
		out[m.Provider+"\x00"+m.Channel] = m
	}
	return out
}

type guideResolved struct {
	list   []iptv.Programme // in time order; nil: no guide
	src    guideSrc
	at     time.Time
	id     string // the channel's id in the guide file
	manual bool
}

// resolveGuide finds a channel's programmes: the manual match if it points at
// a file that is loaded, else the first file that knows the channel by tvg-id
// or name and has something on at at (failing that, the first that knows it).
func resolveGuide(loaded []loadedGuide, m store.IPTVGuideMatch, tvgID, name string, at time.Time) guideResolved {
	if m.GuideURL != "" {
		for _, g := range loaded {
			if g.URL == m.GuideURL {
				if l := g.Sched.ByID[m.GuideID]; len(l) > 0 {
					return guideResolved{list: sortedProgrammes(l), src: g.guideSrc, at: g.At, id: m.GuideID, manual: true}
				}
			}
		}
	}
	var first guideResolved
	for _, g := range loaded {
		l, id := g.Sched.Channel(tvgID, name)
		if len(l) == 0 {
			continue
		}
		r := guideResolved{list: sortedProgrammes(l), src: g.guideSrc, at: g.At, id: id}
		if a, b := iptv.NowNext(r.list, at); a != nil || b != nil {
			return r
		}
		if first.list == nil {
			first = r
		}
	}
	return first
}

func sortedProgrammes(l []iptv.Programme) []iptv.Programme {
	if sort.SliceIsSorted(l, func(i, j int) bool { return l[i].Start.Before(l[j].Start) }) {
		return l
	}
	c := append([]iptv.Programme(nil), l...)
	sort.SliceStable(c, func(i, j int) bool { return c[i].Start.Before(c[j].Start) })
	return c
}

// guideSession reads and checks the body every route of the panel starts with.
func (h *Netcast) guideSession(w http.ResponseWriter, r *http.Request, token string, id int) (*iptvSession, bool) {
	user, _ := httpx.User(r.Context())
	s, ok := h.Channels.iptvSession(token, user)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that list is no longer kept; open the source again")
		return nil, false
	}
	if id < 0 || id >= len(s.pl.Entries) || s.hidden(id) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown channel")
		return nil, false
	}
	return s, true
}

// GuideSourceView is a guide file as the page names it.
type GuideSourceView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	UpdatedAt *int64 `json:"updatedAt,omitempty"` // Unix seconds
}

// guideChannel answers with the whole window of one channel.
func (h *Netcast) guideChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
		ID    *int   `json:"id"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Token == "" || body.ID == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"token","id"}`)
		return
	}
	s, ok := h.guideSession(w, r, body.Token, *body.ID)
	if !ok {
		return
	}
	ctx := r.Context()
	e := s.pl.Entries[*body.ID]
	srcs := h.guideSources(ctx)
	loaded, loading := h.ensureGuide(srcs)
	now := h.Channels.now()
	key := matchKey(s, *body.ID)
	match := h.guideMatches(ctx)[key]
	res := guideResolved{}
	if s.xtream != nil && match.GuideURL == "" {
		// The account's own programme for this channel, asked when needed.
		if list := h.xtreamProgrammes(ctx, s, *body.ID, now); list != nil {
			res = guideResolved{list: list, src: guideSrc{URL: "xtream:" + s.provider, Name: s.name}, at: now}
		}
	}
	if res.list == nil {
		res = resolveGuide(loaded, match, e.TvgID, e.Name, now)
	}

	progs := make([]GuideProgramme, 0, len(res.list))
	for i := range res.list {
		progs = append(progs, *gp(&res.list[i]))
	}
	out := map[string]any{
		"programmes": progs,
		"loading":    loading,
		"sources":    len(srcs),
		"canMatch":   key != "",
		"now":        now.Unix(),
	}
	switch {
	case res.list != nil:
		at := res.at.Unix()
		out["source"] = GuideSourceView{ID: res.src.ID(), Name: res.src.Name, UpdatedAt: &at}
		out["manual"] = res.manual
		out["guideChannel"] = res.id
	default:
		// Not in a loaded file: the box's own guide, if the channel is in a
		// bouquet, still tells what is on and next.
		if n, ok := h.boxGuideIndex(ctx)[iptv.URLPart(iptv.EntryRef(e))]; ok {
			var box []GuideProgramme
			for _, p := range []*GuideProgramme{gpEvent(n.Now), gpEvent(n.Next)} {
				if p != nil {
					box = append(box, *p)
				}
			}
			out["programmes"] = box
			out["fromBox"] = true
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GuideCandidate is a channel of a guide file that could be the one.
type GuideCandidate struct {
	Source     string `json:"source"`
	SourceName string `json:"sourceName"`
	Channel    string `json:"channel"`
	Name       string `json:"name"`
	// Now is the programme running on it, so a wrong channel shows at once.
	Now *GuideProgramme `json:"now,omitempty"`
}

// guideSearch looks for a channel in the loaded guide files by name.
func (h *Netcast) guideSearch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
		ID    *int   `json:"id"`
		Query string `json:"query"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Token == "" || body.ID == nil || len(body.Query) > 100 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"token","id","query"}`)
		return
	}
	if _, ok := h.guideSession(w, r, body.Token, *body.ID); !ok {
		return
	}
	loaded, loading := h.ensureGuide(h.guideSources(r.Context()))
	now := h.Channels.now()
	out := []GuideCandidate{}
	for _, g := range loaded {
		for _, c := range g.Sched.Search(body.Query, guideSearchPerSrc) {
			cand := GuideCandidate{Source: g.ID(), SourceName: g.Name, Channel: c.ID, Name: c.Name}
			a, _ := iptv.NowNext(sortedProgrammes(g.Sched.ByID[c.ID]), now)
			cand.Now = gp(a)
			out = append(out, cand)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	if len(out) > guideSearchMax {
		out = out[:guideSearchMax]
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"candidates": out, "loading": loading})
}

// guideMatch remembers a channel's guide by hand, or forgets it (an empty
// "channel"). The guide file must be one Netcast has and the channel one it
// knows, so nothing arbitrary is stored.
func (h *Netcast) guideMatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token   string `json:"token"`
		ID      *int   `json:"id"`
		Source  string `json:"source"`
		Channel string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.Token == "" || body.ID == nil || len(body.Channel) > 300 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"token","id","source","channel"}`)
		return
	}
	s, ok := h.guideSession(w, r, body.Token, *body.ID)
	if !ok {
		return
	}
	key := matchKey(s, *body.ID)
	if key == "" || h.Channels.Store == nil {
		httpx.WriteError(w, r, http.StatusConflict, "no_match_target", "this list's channels cannot be matched by hand")
		return
	}
	ctx := r.Context()
	parts := strings.SplitN(key, "\x00", 2)
	if body.Channel == "" {
		if err := h.Channels.Store.ClearIPTVGuideMatch(ctx, parts[0], parts[1]); err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not forget the match")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	loaded, _ := h.ensureGuide(h.guideSources(ctx))
	for _, g := range loaded {
		if g.ID() != body.Source {
			continue
		}
		if len(g.Sched.ByID[body.Channel]) == 0 {
			break
		}
		name := g.Sched.Names[body.Channel]
		if name == "" {
			name = body.Channel
		}
		err := h.Channels.Store.SetIPTVGuideMatch(ctx, store.IPTVGuideMatch{
			Provider: parts[0], Channel: parts[1], GuideURL: g.URL, GuideID: body.Channel, GuideName: name})
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not keep the match")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteError(w, r, http.StatusBadRequest, "unknown_guide_channel", "that guide or channel is not known (it may still be loading)")
}

// guideRefresh loads the guide files again. It only fills the cache.
func (h *Netcast) guideRefresh(w http.ResponseWriter, r *http.Request) {
	srcs := h.guideSources(r.Context())
	h.refreshGuide(srcs)
	_, loading := h.ensureGuide(srcs)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"loading": loading, "sources": len(srcs)})
}
