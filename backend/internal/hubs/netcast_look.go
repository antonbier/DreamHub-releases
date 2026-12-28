package hubs

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/logosearch"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// "Let the assistant look" (docs/IPTV_REWORK.md, K1): for a selection of
// internet channels it finds the satellite twin whose guide a channel could
// show, a picon the box does not have yet, and whether the channel has a
// programme at all — and puts what it found into ONE plan that a person
// previews and applies. Looking changes nothing; the plan is the only way
// anything is saved, and assistants (tokens of kind mcp / agent) can only
// propose it (internal/proposal), never apply it.
//
// What a plan changes is DreamHub's own: a remembered twin (the next
// "Make a bouquet…" uses it, the box is not touched) and a picon file (the
// box's picon folder is not touched either). Neither writes a bouquet.

const (
	// reviewMax is how many channels one look covers (the guide check reads
	// nothing per channel; the picon search is a lookup in a list kept for a
	// day).
	reviewMax = 60
	// reviewMaxChanges bounds one plan (twins plus picons).
	reviewMaxChanges = 120
	// reviewPiconHits is how many online picons are offered per channel.
	reviewPiconHits = 3

	changeReviewTwin  = "iptv.review.twin"
	changeReviewPicon = "iptv.review.picon"
)

type reviewRef struct {
	Provider string `json:"provider"`
	Channel  string `json:"channel"`
}

type reviewGuide struct {
	// State is "ok" (a loaded guide file has a programme), "box" (the box
	// shows one for the channel), "twin" (a remembered twin supplies it),
	// "none" or "loading" (guide files are still being read).
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
}

type reviewTwin struct {
	Current    *iptvTwinView  `json:"current,omitempty"`   // remembered earlier
	Suggested  *iptvTwinView  `json:"suggested,omitempty"` // the names are the same: safe to offer
	Candidates []iptvTwinView `json:"candidates"`
}

type reviewPicon struct {
	// Has: a picon of DreamHub's own is in place already.
	Has bool `json:"has"`
	// Own: the list brings a logo address (shown on this page, not on the TV).
	Own        bool               `json:"own,omitempty"`
	Candidates []logosearch.Entry `json:"candidates"`
	// Unavailable: the picon collection did not answer.
	Unavailable bool `json:"unavailable,omitempty"`
}

type reviewChannel struct {
	reviewRef
	Name  string      `json:"name"`
	Group string      `json:"group,omitempty"`
	Guide reviewGuide `json:"guide"`
	Twin  reviewTwin  `json:"twin"`
	Picon reviewPicon `json:"picon"`
}

// review looks at a selection of channels. Nothing is saved.
func (h *Netcast) review(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []reviewRef `json:"items"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Items) == 0 || len(body.Items) > reviewMax {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", fmt.Sprintf(`expected {"items": [{"provider","channel"}]} with 1 to %d channels`, reviewMax))
		return
	}
	for _, it := range body.Items {
		if !validChannelRef(it.Provider, it.Channel) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown channel")
			return
		}
	}
	out, err := h.lookAt(r.Context(), body.Items)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// lookAt is the read side of K1: the findings per channel. A channel that is
// no longer in its source is left out; the box's channel list not answering
// is an error (without it there is no twin to look for).
func (h *Netcast) lookAt(ctx context.Context, items []reviewRef) (map[string]any, error) {
	all, byKey, err := h.Channels.twinServices(ctx)
	if err != nil {
		return nil, err
	}
	remembered, err := h.Channels.Store.IPTVTwins(ctx)
	if err != nil {
		slog.Warn("could not read the remembered guide matches", "err", err)
	}
	probe := h.newGuideProbe(ctx)
	channels := make([]reviewChannel, 0, len(items))
	missing := 0
	var found []probeItem
	for _, it := range items {
		e, ok := h.entryOf(ctx, it.Provider, it.Channel)
		if !ok {
			missing++
			continue
		}
		twin := reviewTwinOf(suggestTwin(0, e, all, byKey, remembered))
		found = append(found, probeItem{provider: it.Provider, channel: it.Channel, e: e, twin: twin.Current != nil})
		channels = append(channels, reviewChannel{reviewRef: it, Name: e.Name, Group: e.Group, Twin: twin})
	}
	// An Xtream account's own programme counts too (K2).
	probe.prefetch(ctx, found)
	for i := range channels {
		rc := &channels[i]
		e := found[i].e
		rc.Guide = probe.state(ctx, found[i])
		rc.Picon = h.piconFor(ctx, e)
	}
	return map[string]any{"channels": channels, "missing": missing, "guideLoading": probe.loading}, nil
}

func reviewTwinOf(s iptvTwinSuggestion) reviewTwin {
	t := reviewTwin{Current: s.Remembered, Candidates: s.Candidates}
	if s.Remembered == nil {
		t.Suggested = s.Sure
	}
	if t.Candidates == nil {
		t.Candidates = []iptvTwinView{}
	}
	return t
}

// piconFor reports whether the channel has a picon of its own and, when it
// has not, what the online collection offers. A channel with a picon asks
// nothing of the network.
func (h *Netcast) piconFor(ctx context.Context, e iptv.Entry) reviewPicon {
	p := reviewPicon{Candidates: []logosearch.Entry{}, Own: e.Logo != ""}
	ref := iptv.EntryRef(e)
	if hasLogoOverride(ref) {
		p.Has = true
		return p
	}
	if h.Channels.Logos == nil {
		return p
	}
	found, err := h.Channels.Logos.Search(ctx, e.Name, reviewPiconHits)
	if err != nil {
		p.Unavailable = true
		return p
	}
	if found != nil {
		p.Candidates = found
	}
	return p
}

type reviewTwinPick struct {
	reviewRef
	Service string `json:"service"` // the box channel's service reference
}

type reviewPiconPick struct {
	reviewRef
	Path string `json:"path"` // a picture of the online collection
}

type reviewPlanRequest struct {
	Twins  []reviewTwinPick  `json:"twins"`
	Picons []reviewPiconPick `json:"picons"`
}

// planReview answers POST /api/v1/netcast/review/plan.
func (h *Netcast) planReview(w http.ResponseWriter, r *http.Request) {
	var req reviewPlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"twins": [{"provider","channel","service"}], "picons": [{"provider","channel","path"}]}`)
		return
	}
	user, _ := httpx.User(r.Context())
	pl, err := h.buildReview(r.Context(), user, req)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// buildReview is shared by the REST route and the plan capability. It checks
// every pick against the box and the lists as they are now and returns the
// pending plan; the person confirms it, nothing is saved before.
func (h *Netcast) buildReview(ctx context.Context, user store.User, req reviewPlanRequest) (plan.Plan, error) {
	if n := len(req.Twins) + len(req.Picons); n == 0 || n > reviewMaxChanges {
		return plan.Plan{}, newPlanErrorDetails(http.StatusBadRequest, "validation_failed", "nothing was planned",
			map[string]httpx.FieldError{"twins": {Code: "invalid"}, "picons": {Code: "invalid"}})
	}
	invalid := func(field string) error {
		return newPlanErrorDetails(http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{field: {Code: "invalid"}})
	}
	type twinStep struct {
		ident string
		twin  store.IPTVTwin
	}
	type piconStep struct {
		ref, path string
	}
	var twins []twinStep
	var picons []piconStep
	var changes []plan.Change
	seen := map[string]bool{}

	if len(req.Twins) > 0 {
		_, byKey, err := h.Channels.twinServices(ctx)
		if err != nil {
			return plan.Plan{}, newPlanError(http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		}
		remembered, _ := h.Channels.Store.IPTVTwins(ctx)
		for _, t := range req.Twins {
			if !validChannelRef(t.Provider, t.Channel) {
				return plan.Plan{}, invalid("twins")
			}
			svc, ok := byKey[channelKey(t.Service)]
			if !ok {
				return plan.Plan{}, newPlanErrorDetails(http.StatusConflict, "iptv_twin_gone", "that box channel is not in the box's list any more",
					map[string]httpx.FieldError{"twins": {Code: "not_found"}})
			}
			e, ok := h.entryOf(ctx, t.Provider, t.Channel)
			if !ok {
				return plan.Plan{}, newPlanError(http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
			}
			ident := iptvIdentHex(iptvKey(e))
			if seen["t"+ident] {
				continue // the same channel in two sources: one remembered match covers both
			}
			seen["t"+ident] = true
			if cur, has := remembered[ident]; has && channelKey(cur.ServiceRef) == channelKey(svc.ref) {
				continue
			}
			twins = append(twins, twinStep{ident: ident, twin: store.IPTVTwin{ServiceRef: svc.ref, ServiceName: svc.name}})
			change := map[string]any{"name": e.Name, "service": svc.name}
			var before any
			if cur, has := remembered[ident]; has {
				before = map[string]any{"name": e.Name, "service": cur.ServiceName}
			}
			changes = append(changes, plan.Change{Type: changeReviewTwin, Before: before, After: change})
		}
	}
	for _, p := range req.Picons {
		if !validChannelRef(p.Provider, p.Channel) || !logosearch.ValidPath(p.Path) {
			return plan.Plan{}, invalid("picons")
		}
		if h.Channels.Logos == nil || logoDirectory() == "" {
			return plan.Plan{}, newPlanError(http.StatusServiceUnavailable, "logos_unavailable", "searching for logos isn't available")
		}
		e, ok := h.entryOf(ctx, p.Provider, p.Channel)
		if !ok {
			return plan.Plan{}, newPlanError(http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
		}
		ref := iptv.EntryRef(e)
		if seen["p"+ref] || logoKey(ref) == "" {
			continue
		}
		seen["p"+ref] = true
		var before any
		if hasLogoOverride(ref) {
			before = map[string]any{"name": e.Name, "picon": true}
		}
		picons = append(picons, piconStep{ref: ref, path: p.Path})
		changes = append(changes, plan.Change{Type: changeReviewPicon, Before: before, After: map[string]any{"name": e.Name, "picture": p.Path}})
	}
	if len(changes) == 0 {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeChannelsUnchanged, "nothing would change")
	}
	summary := fmt.Sprintf("Guide twins and picons for %d channels: %d twins, %d picons", len(changes), len(twins), len(picons))
	return h.Channels.Plans.Create(ctx, user, plan.Draft{
		Action:  "channels.iptv.review",
		Changes: changes,
		Summary: summary,
		Detail:  map[string]any{"twins": len(twins), "picons": len(picons)},
		Execute: func(ctx context.Context) error {
			// Pictures first: a picture that cannot be fetched fails the plan
			// before a twin is saved, so a plan is applied whole or not at all
			// (up to the pictures already stored, which are harmless).
			for _, p := range picons {
				data, err := h.Channels.Logos.Fetch(ctx, p.path)
				if err != nil {
					return fmt.Errorf("fetching a picon: %w", err)
				}
				b, err := normalizeLogo(data)
				if err != nil {
					return fmt.Errorf("a picon is not a usable picture: %w", err)
				}
				if err := storeLogo(p.ref, b); err != nil {
					return err
				}
			}
			if len(twins) > 0 {
				m := make(map[string]store.IPTVTwin, len(twins))
				for _, t := range twins {
					m[t.ident] = t.twin
				}
				return h.Channels.Store.SaveIPTVTwins(ctx, m)
			}
			return nil
		},
	}), nil
}

// reviewPlanCapability is the plan capability an assistant proposes with: it
// carries the picks, a person previews them in DiscoveryHub → Proposals and
// applies them there. The assistant gets the channels' identities from the
// IPTV page's own "look" (a person's step) or from a source it was shown.
func (h *Netcast) reviewPlanCapability() capability.Entry {
	pick := func(extra string, desc string) *capability.Schema {
		return &capability.Schema{Type: capability.Array, Description: desc, MaxItems: reviewMaxChanges,
			Items: required(obj(map[string]*capability.Schema{
				"provider": str("the source, as the IPTV page names it (netcast:<id> or a stored provider)", 120),
				"channel":  str("the channel's key in that source", libraryKeyMax),
				extra:      str(map[string]string{"service": "service reference of the box channel whose guide the internet channel should show", "path": "path of the picture in the online picon collection, as the picon search gives it"}[extra], 1024),
			}), "provider", "channel", extra)}
	}
	return capability.Entry{
		ID: "iptv.channels.review", Kind: capability.Plan, Hub: hub.IDNetcast, Perm: perm.ChannelsManage,
		Title:       "Plan guide twins and picons for internet channels",
		Description: "Prepares remembering which satellite channel's guide an internet channel shows (twins) and taking a picon from the online collection (picons), for several channels at once, and returns a preview of every change. It changes nothing: a person has to review and apply the plan in DreamHub. Remembering a twin does not touch the box; the next \"Make a bouquet…\" uses it.",
		Input: obj(map[string]*capability.Schema{
			"twins":  pick("service", "guide twins to remember"),
			"picons": pick("path", "picons to take"),
		}),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req reviewPlanRequest
			if err := bindArgs(args, &req); err != nil {
				return plan.Plan{}, err
			}
			pl, err := h.buildReview(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}
