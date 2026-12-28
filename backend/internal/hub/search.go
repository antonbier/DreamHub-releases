package hub

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/status"
)

// SearchResult is one match from a hub's search provider (CONCEPT.md,
// "Global search": "every hub can contribute a search provider; results
// are grouped by hub").
type SearchResult struct {
	HubID    string `json:"hubId"`
	HubLabel string `json:"hubLabel"` // i18n key, same as the hub's nav label
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Path     string `json:"path"`
	// Kind says what the result is (channel, …); Actions are what can be
	// done with it besides opening its page (SEARCH_PLAN.md, step 3).
	Kind string `json:"kind,omitempty"`
	// Area is the tab of the search popup the result belongs to: tv, library
	// or dreamhub (docs/archive/PLAN_SEARCH_UX.md, D2). Set from the hub id.
	Area    string         `json:"area,omitempty"`
	Actions []SearchAction `json:"actions,omitempty"`
	// Perm is the permission the result's page needs beyond what the hub
	// itself needs ("" for none): a profile without it does not get the
	// result — its click would lead to a page it cannot use.
	Perm perm.Perm `json:"-"`
}

// SearchAction is one thing a result can do. ID is an action the web UI
// knows (its label is an i18n key there); Ref is what it acts on (a service
// reference for "play"). Perm is the permission of the route the action
// calls: a result is returned without the actions the role may not use.
// Actions that change something on the box only open a plan, never apply.
type SearchAction struct {
	ID  string `json:"id"`
	Ref string `json:"ref,omitempty"`
	// Path is a page the action goes to ("watch" a recording in the browser).
	Path string `json:"path,omitempty"`
	// Params is what the action sends to its route ("record" a programme:
	// the timer plan's request).
	Params map[string]any `json:"params,omitempty"`
	Perm   perm.Perm      `json:"-"`
}

// SearchProvider is implemented by a hub that can answer a search query
// over its own content (e.g. TimerHub searching timer names).
type SearchProvider interface {
	Search(ctx context.Context, query string) ([]SearchResult, error)
}

// AddSearchProvider registers p for hubID. Call after Add for that hub.
func (r *Registry) AddSearchProvider(hubID string, p SearchProvider) {
	r.search[hubID] = p
}

// searchPerHub caps what one hub contributes, so a hub with many matches
// (recordings) does not push the others out of the palette. searchTimeout is
// how long one provider may take: a slow one (the guide on the box) is left
// out rather than holding the answer back.
const (
	searchPerHub  = 5
	searchMaxHub  = 100 // the most a page may ask of one hub
	searchTimeout = 2 * time.Second
	// SearchFastBudget is the time limit of a quick search: the palette asks
	// for it, shows what came in time and asks the late hubs again on their
	// own.
	SearchFastBudget = 450 * time.Millisecond
)

// SearchOptions narrow a search.
type SearchOptions struct {
	// PerHub is how many results one hub may contribute (0: searchPerHub).
	PerHub int
	// Budget is how long one provider may take (0: searchTimeout).
	Budget time.Duration
	// Only asks just these hubs (by id) when it is not empty.
	Only []string
}

// Search queries every registered provider whose hub is enabled, visible to
// role and currently at least degraded (not unavailable) — matching what
// the sidebar itself would show. The providers are asked at the same time,
// each with its own time limit; one that errors or is too slow is skipped
// rather than failing the whole search (CONCEPT.md: hubs degrade
// gracefully). Each hub contributes at most perHub results (searchPerHub when
// perHub is 0, never more than searchMaxHub: the palette asks for few, the
// search page for more). Results are grouped by hub, in the hub's own
// navigation order.
func (r *Registry) Search(ctx context.Context, v settings.Values, reports map[string]connector.Report, perms perm.Set, query string, perHub int) []SearchResult {
	out, _ := r.SearchWith(ctx, v, reports, perms, query, SearchOptions{PerHub: perHub})
	return out
}

// SearchWith is Search with options. It also returns the ids of the hubs that
// did not answer within the budget, so a caller that asked for a short one can
// ask just those again.
func (r *Registry) SearchWith(ctx context.Context, v settings.Values, reports map[string]connector.Report, perms perm.Set, query string, opt SearchOptions) ([]SearchResult, []string) {
	perHub := opt.PerHub
	if perHub <= 0 {
		perHub = searchPerHub
	}
	perHub = min(perHub, searchMaxHub)
	budget := opt.Budget
	if budget <= 0 {
		budget = searchTimeout
	}
	only := map[string]bool{}
	for _, id := range opt.Only {
		only[id] = true
	}
	statuses := r.StatusesFor(ctx, v, reports)
	order := map[string]int{}
	for _, d := range r.hubs {
		order[d.ID] = d.Order
	}
	sort.SliceStable(statuses, func(i, j int) bool { return order[statuses[i].ID] < order[statuses[j].ID] })

	type ask struct {
		status Status
		p      SearchProvider
	}
	var asks []ask
	for _, s := range statuses {
		if !s.Enabled || !Visible(s.Perm, perms) || s.Level == status.Unavailable {
			continue
		}
		if len(only) > 0 && !only[s.ID] {
			continue
		}
		if p, ok := r.search[s.ID]; ok {
			asks = append(asks, ask{s, p})
		}
	}
	answers := make([][]SearchResult, len(asks))
	timedOut := make([]bool, len(asks))
	var wg sync.WaitGroup
	for i, a := range asks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, budget)
			defer cancel()
			// A provider that ignores the time limit is not waited for.
			done := make(chan []SearchResult, 1)
			go func() {
				res, err := a.p.Search(pctx, query)
				if err != nil {
					res = nil
				}
				done <- res
			}()
			select {
			case res := <-done:
				answers[i] = res
			case <-pctx.Done():
				timedOut[i] = ctx.Err() == nil // the budget ran out, the caller did not leave
			}
		}()
	}
	wg.Wait()

	out := []SearchResult{}
	for i, a := range asks {
		results := visibleTo(answers[i], perms)
		if len(results) > perHub {
			results = results[:perHub]
		}
		for j := range results {
			results[j].HubID = a.status.ID
			results[j].Area = AreaOf(a.status.ID)
			// A provider may name its results itself (the library's server
			// slots answer as *Library*, not as the old Plex / Jellyfin hubs).
			if results[j].HubLabel == "" {
				results[j].HubLabel = a.status.Label
			}
			if len(results[j].Actions) > 0 {
				allowed := make([]SearchAction, 0, len(results[j].Actions))
				for _, act := range results[j].Actions {
					if act.Perm == "" || perms.Has(act.Perm) {
						allowed = append(allowed, act)
					}
				}
				results[j].Actions = allowed
			}
		}
		out = append(out, results...)
	}
	var late []string
	for i, a := range asks {
		if timedOut[i] {
			late = append(late, a.status.ID)
		}
	}
	return out, late
}

// visibleTo drops the results whose page the permissions do not allow.
func visibleTo(results []SearchResult, perms perm.Set) []SearchResult {
	out := results[:0:0]
	for _, r := range results {
		if r.Perm == "" || perms.Has(r.Perm) {
			out = append(out, r)
		}
	}
	return out
}

// The areas of the search popup (docs/archive/PLAN_SEARCH_UX.md, D2).
const (
	AreaTV       = "tv"
	AreaLibrary  = "library"
	AreaDreamHub = "dreamhub"
)

// AreaOf names the area a hub's results belong to: the library servers are
// *Library*, DeviceHub (settings) and AppsHub are *DreamHub*, the rest is TV.
func AreaOf(hubID string) string {
	switch hubID {
	case IDLibrary, IDPlex, IDJellyfin:
		return AreaLibrary
	case IDDevice, IDApps, IDAutomation, IDControl:
		return AreaDreamHub
	}
	return AreaTV
}

// AreaCounts counts the results per area; every area is present.
func AreaCounts(results []SearchResult) map[string]int {
	c := map[string]int{AreaTV: 0, AreaLibrary: 0, AreaDreamHub: 0}
	for _, r := range results {
		c[AreaOf(r.HubID)]++
	}
	return c
}

// InArea keeps the results of one area; "" or "all" keeps everything.
func InArea(results []SearchResult, area string) []SearchResult {
	if area == "" || area == "all" {
		return results
	}
	out := []SearchResult{}
	for _, r := range results {
		if AreaOf(r.HubID) == area {
			out = append(out, r)
		}
	}
	return out
}
