package hubs

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The playlists a person added in the Providers tab are browsable on the
// Channels screen like a Netcast source: the screen names one "p:<id>", the
// backend reads the list from the address kept in the provider's record (which
// may hold a login, and stays here) and keeps it under a token as it does for
// any list (docs/archive/IPTV_PLAN.md, "The model").

var storedProviderPattern = regexp.MustCompile(`^p:[0-9]{1,18}$`)

// canSeeAdult says whether a profile may be given adult groups.
func canSeeAdult(u store.User) bool { return perm.For(u).Has(perm.IPTVAdult) }

// storedProviderViews lists the playlist providers of the box as sources the
// Channels screen can open. Their lists are read on demand, so they are
// "ready" for as long as the provider exists.
func (h *Netcast) storedProviderViews(r *http.Request) []NetcastSourceView {
	if h.Channels.Store == nil {
		return nil
	}
	ctx := r.Context()
	list, err := h.Channels.Store.IPTVProviders(ctx)
	if err != nil {
		return nil
	}
	var out []NetcastSourceView
	for _, p := range list {
		if !iptvprovider.IsStored(p.Kind) {
			continue
		}
		full, err := h.Channels.Store.IPTVProvider(ctx, p.ID)
		if err != nil {
			continue
		}
		login := p.Kind == iptvprovider.KindXtream || (p.Kind == iptvprovider.KindPlaylist && iptv.HasLogin(providerURL(full.Config)))
		out = append(out, NetcastSourceView{ID: "p:" + strconv.FormatInt(p.ID, 10), Ref: "p:" + strconv.FormatInt(p.ID, 10), Kind: p.Kind,
			Name: p.Name, Host: iptv.Host(p.DisplayURL), HasLogin: login, State: "ready", NoBouquet: false})
	}
	return out
}

// openStoredProvider reads a stored playlist provider's list into a session.
func (h *Channels) openStoredProvider(w http.ResponseWriter, r *http.Request, ref string) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(strings.TrimPrefix(ref, "p:"), 10, 64)
	if h.Store == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeNetcastNoList, "no such provider")
		return
	}
	rec, err := h.Store.IPTVProvider(ctx, id)
	if err != nil || (!iptvprovider.IsStored(rec.Kind)) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeNetcastNoList, "no such provider")
		return
	}
	p, err := iptvprovider.FromRecord(h.fetcher(), rec.Kind, rec.Config)
	if err != nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeNetcastNoList, "no such provider")
		return
	}
	user, _ := httpx.User(ctx)
	s := &iptvSession{token: randomHex(16), userID: user.ID, name: rec.Name, display: rec.DisplayURL, read: h.now(),
		provider: ref, hideAdult: !canSeeAdult(user)}
	switch pp := p.(type) {
	case *iptvprovider.Playlist:
		pl, err := pp.Read(ctx)
		if err != nil {
			writeFetchError(w, r, err)
			return
		}
		s.pl = pl
	case *iptvprovider.File:
		pl, err := pp.Read(ctx)
		if err != nil {
			writeFetchError(w, r, err)
			return
		}
		s.pl = pl
	case *iptvprovider.Xtream:
		chs, err := pp.Channels(ctx)
		if err != nil {
			writeFetchError(w, r, err)
			return
		}
		s.pl, s.refs = xtreamPlaylist(chs)
		s.xtream = pp // the login stays here; the guide of a channel is asked on demand
	default:
		httpx.WriteError(w, r, http.StatusNotFound, CodeNetcastNoList, "no such provider")
		return
	}
	h.keepIPTV(s)
	httpx.WriteJSON(w, http.StatusOK, iptvListView(s))
}

// xtreamPlaylist turns an account's live channels into the entries a session
// holds, and returns the channels' identities by position.
func xtreamPlaylist(chs []iptvprovider.Channel) (*iptv.Playlist, []string) {
	pl := &iptv.Playlist{Entries: make([]iptv.Entry, 0, len(chs))}
	refs := make([]string, 0, len(chs))
	for _, c := range chs {
		e := iptv.Entry{Name: c.Name, TvgID: c.GuideID, Logo: c.Logo, Group: c.Group, Radio: c.Radio}
		if len(c.Streams) > 0 {
			e.URL = c.Streams[0].URL
		}
		pl.Entries = append(pl.Entries, e)
		refs = append(refs, c.ID)
	}
	return pl, refs
}
