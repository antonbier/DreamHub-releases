package hubs

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// Search implements hub.SearchProvider: television channels by name from the
// snapshot DreamHub keeps of the box's channel list (no call to the box), the
// best matches first. A channel on several transponders is one result. A
// result opens the channel list's "All channels" tab filtered to the name.
func (h *Channels) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || h.Store == nil {
		return nil, nil
	}
	snapshot, latest, err := h.Store.SeenChannels(ctx)
	if err != nil {
		return nil, err
	}
	type hit struct {
		hub.SearchResult
		rank int
	}
	seen := map[string]bool{}
	var hits []hit
	for _, c := range snapshot {
		if c.Kind != "tv" || c.LastLook < latest {
			continue
		}
		rank := searchRank(c.Name, q)
		key := strings.ToLower(c.Name)
		if rank == 0 || seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, hit{hub.SearchResult{Title: c.Name, Subtitle: c.Provider, Kind: "channel",
			Actions: []hub.SearchAction{{ID: "play", Ref: c.ServiceRef, Perm: perm.Control}, {ID: "watch", Path: "/stream?" + url.Values{"ref": {c.ServiceRef}}.Encode(), Perm: perm.Watch}},
			Path:    "/channels?" + url.Values{"tab": {"find"}, "q": {c.Name}}.Encode()}, rank})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank > hits[j].rank })
	out := make([]hub.SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.SearchResult)
	}
	return out, nil
}
