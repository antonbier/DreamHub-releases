package hubs

import (
	"context"
	"net/url"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/boxsettings"
	"github.com/antonbier/DreamHub/backend/internal/hub"
)

// Search finds the box's own settings by label for the global search
// (docs/SEARCH_PLAN.md, step 5). It answers from the catalog DreamHub already
// holds; when there is none yet it starts the read in the background (the box
// is asked for every menu, which takes longer than a search may) and returns
// nothing until it is there, so the next keystroke finds it. A box without
// the settings route has no answer.
func (h *BoxSettings) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	q := strings.TrimSpace(query)
	if len(q) < 2 {
		return nil, nil
	}
	// A read of the whole menu tree is already running (slow box): do not queue
	// another goroutine behind it for every keystroke; the next search finds
	// the cache filled.
	if !h.mu.TryLock() {
		return nil, nil
	}
	h.mu.Unlock()
	done := make(chan *boxsettings.Catalog, 1)
	go func() {
		// The read outlives the search that started it.
		cat, err := h.catalog(context.WithoutCancel(ctx), false)
		if err != nil {
			cat = nil
		}
		done <- cat
	}()
	var cat *boxsettings.Catalog
	select {
	case cat = <-done:
	case <-ctx.Done():
	}
	if cat == nil {
		return nil, nil
	}
	hits := cat.Search(q, maxSettingsHits)
	out := make([]hub.SearchResult, 0, len(hits))
	for _, x := range hits {
		out = append(out, hub.SearchResult{
			Title: x.Item.Label, Subtitle: x.SectionTitle, Kind: "boxsetting",
			Path: "/device?" + url.Values{"tab": {"boxsettings"}, "bq": {x.Item.Label}}.Encode(),
		})
	}
	return out, nil
}
