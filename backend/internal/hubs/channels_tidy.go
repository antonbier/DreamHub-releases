package hubs

import (
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Duplicates (docs/PLAN_CHANNEL_LIST.md, B5; the rest of "Tidy up" was cut in
// the rebuild, docs/CHANNEL_PROGRESS.md, R1). A read-only finder: the same
// reference, the same address or the same normalised name twice in one bouquet.
// The bouquet page shows the result as a hint. Nothing is changed here; what
// the person removes goes through the draft plan like every other change.

type tidyEntry struct {
	Ref      string `json:"ref"`
	Name     string `json:"name"`
	Position int    `json:"position"` // channel number in the bouquet, headings not counted
	Host     string `json:"host,omitempty"`
	Keep     bool   `json:"keep"` // the one the others would be removed in favour of
}

type tidyGroup struct {
	Reason      string      `json:"reason"` // "reference", "address", "name"
	Bouquet     string      `json:"bouquet"`
	BouquetName string      `json:"bouquetName"`
	Entries     []tidyEntry `json:"entries"`
}

// findDuplicates looks for entries that are the same channel twice in one
// bouquet. An entry belongs to the first reason that finds it, so a pair that
// shares its reference is not also reported for its name. The first entry of a
// group is the one to keep.
func findDuplicates(b BouquetSummary, list []webcontrol.Service) []tidyGroup {
	type item struct {
		svc webcontrol.Service
		pos int
	}
	var items []item
	n := 0
	for _, s := range list {
		if webcontrol.IsMarker(s.ServiceReference) {
			continue
		}
		n++
		items = append(items, item{s, n})
	}
	claimed := map[int]bool{}
	var out []tidyGroup
	run := func(reason string, key func(item) string) {
		groups := map[string][]item{}
		var order []string
		for _, it := range items {
			if claimed[it.pos] {
				continue
			}
			k := key(it)
			if k == "" {
				continue
			}
			if _, seen := groups[k]; !seen {
				order = append(order, k)
			}
			groups[k] = append(groups[k], it)
		}
		for _, k := range order {
			g := groups[k]
			if len(g) < 2 {
				continue
			}
			tg := tidyGroup{Reason: reason, Bouquet: b.Ref, BouquetName: b.Name}
			for i, it := range g {
				claimed[it.pos] = true
				name := it.svc.ServiceName
				if name == "" {
					name = refName(it.svc.ServiceReference)
				}
				e := tidyEntry{Ref: it.svc.ServiceReference, Name: name, Position: it.pos, Keep: i == 0}
				if u := iptvAddress(it.svc.ServiceReference); u != "" {
					e.Host = iptv.Host(u)
				}
				tg.Entries = append(tg.Entries, e)
			}
			out = append(out, tg)
		}
	}
	run("reference", func(it item) string { return draftKey(it.svc.ServiceReference) })
	run("address", func(it item) string {
		return iptvAddress(it.svc.ServiceReference)
	})
	run("name", func(it item) string {
		name := it.svc.ServiceName
		if name == "" {
			name = refName(it.svc.ServiceReference)
		}
		return iptv.NormalizeName(name)
	})
	return out
}

// iptvAddress is an internet entry's address as text ("" for anything else).
func iptvAddress(ref string) string {
	if entryKind(ref) != "iptv" {
		return ""
	}
	if p, ok := splitEntry(ref); ok {
		return iptv.UnescapeAddress(p.addr)
	}
	return ""
}

// scanDuplicates: POST {bouquets: [ref…]} (empty: every bouquet) → the
// duplicates found. Nothing changes.
func (h *Channels) scanDuplicates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bouquets []string `json:"bouquets"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"bouquets": [...]}`)
		return
	}
	ctx := r.Context()
	all, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	want := map[string]bool{}
	for _, ref := range req.Bouquets {
		want[ref] = true
	}
	groups := []tidyGroup{}
	scanned := 0
	for _, b := range all {
		if len(want) > 0 && !want[b.Ref] {
			continue
		}
		list, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		scanned++
		groups = append(groups, findDuplicates(b, list)...)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"groups": groups, "scanned": scanned})
}
