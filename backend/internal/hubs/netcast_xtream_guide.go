package hubs

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
)

// The guide of an Xtream account (docs/archive/IPTV_PLAN.md, "Guide for internet
// channels"): one channel's programme is asked of the account when the detail
// panel opens, so no whole file is held for it; the account's xmltv.php is an
// optional whole-file source, off until a person turns it on for the provider.

const xtreamGuideTTL = 5 * time.Minute

type xtreamCached struct {
	list []iptv.Programme // nil: the account has none for this channel
	at   time.Time
}

// xtreamProgrammes is a channel's programme from the account of s, in time
// order, or nil. An answer (also "none") is kept for five minutes so a panel
// and a folder grid do not ask again and again.
func (h *Netcast) xtreamProgrammes(ctx context.Context, s *iptvSession, id int, now time.Time) []iptv.Programme {
	if s.xtream == nil || id < 0 || id >= len(s.refs) {
		return nil
	}
	e := s.pl.Entries[id]
	return h.xtreamProgrammesOf(ctx, s.xtream, s.provider, s.refs[id], e.Name, e.TvgID, now)
}

// xtreamProgrammesOf asks the account x (provider ref `provider`) for one
// channel (`ref` is its "x:<stream id>"); the page's channel sheet and the
// guide check (K2) both come through here, so they share the answers kept.
func (h *Netcast) xtreamProgrammesOf(ctx context.Context, x *iptvprovider.Xtream, provider, ref, name, guideID string, now time.Time) []iptv.Programme {
	key := box.Key(ctx) + "\x00" + provider + "\x00" + ref
	st := &h.guide
	st.mu.Lock()
	c, ok := st.xtream[key]
	st.mu.Unlock()
	if ok && now.Sub(c.at) < xtreamGuideTTL {
		return c.list
	}
	got, err := x.Guide(ctx, iptvprovider.Channel{ID: ref, Name: name, GuideID: guideID}, now.Add(-netcastGuideBefore), now.Add(netcastGuideAhead))
	var list []iptv.Programme
	for _, p := range got {
		list = append(list, iptv.Programme{Title: p.Title, Start: p.Start, End: p.End})
	}
	if err != nil && err != iptvprovider.ErrNoGuide {
		// The account did not answer: show what the guide files know, and ask
		// again next time.
		return nil
	}
	st.mu.Lock()
	if st.xtream == nil {
		st.xtream = map[string]xtreamCached{}
	}
	if len(st.xtream) > 2000 {
		st.xtream = map[string]xtreamCached{}
	}
	st.xtream[key] = xtreamCached{list: list, at: now}
	st.mu.Unlock()
	return list
}

// xtreamGuideSources are the xmltv.php files of the Xtream providers that
// have the switch on.
func (h *Netcast) xtreamGuideSources(ctx context.Context) []guideSrc {
	if h.Channels.Store == nil {
		return nil
	}
	list, err := h.Channels.Store.IPTVProviders(ctx)
	if err != nil {
		return nil
	}
	var out []guideSrc
	for _, p := range list {
		if p.Kind != iptvprovider.KindXtream {
			continue
		}
		full, err := h.Channels.Store.IPTVProvider(ctx, p.ID)
		if err != nil {
			continue
		}
		c, err := iptvprovider.ParseXtreamConfig(full.Config)
		if err != nil || !c.XMLTV {
			continue
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "Xtream " + strconv.FormatInt(p.ID, 10)
		}
		out = append(out, guideSrc{URL: iptvprovider.NewXtream(nil, c.Host, c.Username, c.Password).XMLTVURL(), Name: name})
	}
	return out
}
