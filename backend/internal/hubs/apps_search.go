package hubs

import (
	"context"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/appcatalog"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// Search implements hub.SearchProvider over the curated app catalog: name,
// category and description (docs/SEARCH_PLAN.md, step 5). Docker Hub's free
// search is not part of it (an internet request per keystroke). A result opens
// the Docker tab, where the catalog is installed from.
func (h *Apps) Search(_ context.Context, query string) ([]hub.SearchResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	type hit struct {
		hub.SearchResult
		rank int
	}
	var hits []hit
	for _, a := range appcatalog.Apps {
		rank := searchRank(a.Name, q)
		if rank == 0 && foldContains(a.Category+" "+a.Description, q) {
			rank = 1
		}
		if rank == 0 {
			continue
		}
		hits = append(hits, hit{hub.SearchResult{Title: a.Name, Subtitle: a.Category, Kind: "app", Path: "/apps?tab=docker", Perm: perm.System}, rank})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank > hits[j].rank })
	out := make([]hub.SearchResult, 0, len(hits))
	for _, x := range hits {
		out = append(out, x.SearchResult)
	}
	return out, nil
}
