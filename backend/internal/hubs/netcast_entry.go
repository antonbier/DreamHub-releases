package hubs

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

const CodeIPTVEntryGone = "iptv_entry_gone"

// The channel sheet's bouquet side (docs/IPTV_REWORK.md §3): which bouquets of
// the box hold a channel, and the two edits of one bouquet entry — its name
// and "Use this one" (the entry points to another source's stream). Both end
// in the plan of the bouquet editor (the same diff, the same backup, the same
// check afterwards); nothing is changed before it is confirmed.

// channelStreams lists the stream addresses (the part of a 4097 reference
// that holds the address) of every source that has the channel, with the
// source they belong to.
type channelStream struct {
	provider, providerName, channel string
	variant                         int
}

func (h *Netcast) channelStreams(r *http.Request, provider, channel string) map[string]channelStream {
	out := map[string]channelStream{}
	members, _, _ := h.matchGroup(r.Context(), provider, channel)
	for _, m := range members {
		e := m.src.entries[m.index]
		put := func(ref string, variant int) {
			if p := iptv.URLPart(ref); p != "" {
				if _, dup := out[p]; !dup {
					out[p] = channelStream{provider: m.src.ref, providerName: m.src.name, channel: m.src.ids[m.index], variant: variant}
				}
			}
		}
		put(iptv.EntryRef(e), 0)
		for i, a := range e.Alts {
			if i > 0 {
				put(iptv.Ref(a.URL), i)
			}
		}
	}
	return out
}

type channelBouquet struct {
	Bouquet     string `json:"bouquet"`
	BouquetName string `json:"bouquetName"`
	Kind        string `json:"kind"`
	Ref         string `json:"ref"` // the entry, as the box has it
	Name        string `json:"name"`
	Provider    string `json:"provider"`
	Source      string `json:"source"`
	Channel     string `json:"channel"`
	Variant     int    `json:"variant,omitempty"`
}

// channelBouquets: POST {provider, channel} → the bouquets with an entry that
// plays one of the streams of this channel, whichever source they are from.
func (h *Netcast) channelBouquets(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel"}`)
		return
	}
	ctx := r.Context()
	streams := h.channelStreams(r, body.Provider, body.Channel)
	out := []channelBouquet{}
	if len(streams) == 0 {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"bouquets": out})
		return
	}
	bouquets, err := h.Channels.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	for _, b := range bouquets {
		list, err := h.Channels.WC.Services(ctx, b.Ref)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		for _, s := range list {
			if st, ok := streams[iptv.URLPart(s.ServiceReference)]; ok && iptv.URLPart(s.ServiceReference) != "" {
				out = append(out, channelBouquet{Bouquet: b.Ref, BouquetName: b.Name, Kind: b.Kind, Ref: s.ServiceReference, Name: s.ServiceName,
					Provider: st.provider, Source: st.providerName, Channel: st.channel, Variant: st.variant})
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"bouquets": out})
}

// channelFind: POST {ref} → the source and channel whose stream a bouquet
// entry (as the box has it) plays, so the channel list can open the same
// channel sheet as the IPTV page. The first source with that stream answers;
// an entry no readable source holds (a source that is gone, a hand-made
// stream) answers 404 and the list says so. Changes nothing; the address
// stays here.
func (h *Netcast) channelFind(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Ref) > 4096 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"ref"}`)
		return
	}
	want := iptv.URLPart(body.Ref)
	if want == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "not an internet stream")
		return
	}
	h.ensureProvider(r.Context(), providerOfRef(body.Ref))
	user, _ := httpx.User(r.Context())
	adultOK := canSeeAdult(user)
	for _, s := range h.matchSources(r.Context()) {
		for i, e := range s.entries {
			if !adultOK && iptv.IsAdultChannel(e.Group, e.Name) {
				continue
			}
			hit := iptv.URLPart(iptv.EntryRef(e)) == want
			for j := 1; !hit && j < len(e.Alts); j++ {
				hit = iptv.URLPart(iptv.Ref(e.Alts[j].URL)) == want
			}
			if hit {
				httpx.WriteJSON(w, http.StatusOK, map[string]any{"provider": s.ref, "providerName": s.name, "channel": s.ids[i], "name": e.Name})
				return
			}
		}
	}
	httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVEntryGone, "no source of yours has that stream")
}

type entryPlanRequest struct {
	Bouquet string `json:"bouquet"`
	Ref     string `json:"ref"`            // the entry, as channelBouquets gave it
	Name    string `json:"name,omitempty"` // a new name
	// Use makes the entry play this source's stream instead.
	Use *struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Variant  int    `json:"variant"`
	} `json:"use,omitempty"`
}

// channelEntryPlan: POST → the plan that renames a bouquet entry and/or makes
// it play another source's stream. The entry keeps its place in the bouquet.
func (h *Netcast) channelEntryPlan(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.Channels.requireEditor(w, r)
	if !ok {
		return
	}
	var req entryPlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"bouquet", "ref", "name"?, "use"?: {"provider", "channel"}}`)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	errs := map[string]httpx.FieldError{}
	if req.Bouquet == "" {
		errs["bouquet"] = httpx.FieldError{Code: "required"}
	}
	if req.Ref == "" || webcontrol.IsMarker(req.Ref) {
		errs["ref"] = httpx.FieldError{Code: "invalid"}
	}
	if req.Name != "" && (utf8.RuneCountInString(req.Name) > 100 || strings.IndexFunc(req.Name, unicode.IsControl) >= 0) {
		errs["name"] = httpx.FieldError{Code: "invalid"}
	}
	if req.Use != nil && !validChannelRef(req.Use.Provider, req.Use.Channel) {
		errs["use"] = httpx.FieldError{Code: "invalid"}
	}
	if req.Name == "" && req.Use == nil {
		errs["name"] = httpx.FieldError{Code: "required"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", errs)
		return
	}
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	bouquets, err := h.Channels.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	var target *BouquetSummary
	for i := range bouquets {
		if bouquets[i].Ref == req.Bouquet {
			target = &bouquets[i]
		}
	}
	if target == nil {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{"bouquet": {Code: "not_found"}})
		return
	}
	current, err := h.Channels.WC.Services(ctx, target.Ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	at := -1
	for i, s := range current {
		if s.ServiceReference == req.Ref {
			at = i
		}
	}
	if at < 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVEntryGone, "the bouquet changed; open the channel again")
		return
	}
	newRef, newName := current[at].ServiceReference, current[at].ServiceName
	if req.Name != "" {
		newName = req.Name
	}
	if req.Use != nil {
		e, found := h.entryOf(ctx, req.Use.Provider, req.Use.Channel)
		if !found {
			httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVSessionGone, "that channel is no longer in the list")
			return
		}
		ref := iptv.EntryRef(e)
		if v := req.Use.Variant; v > 0 {
			if v >= len(e.Alts) {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown stream")
				return
			}
			ref = iptv.Ref(e.Alts[v].URL)
		}
		newPart := iptv.URLPart(ref)
		if newPart == iptv.URLPart(newRef) {
			httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "the entry plays this stream already")
			return
		}
		for _, s := range current {
			if iptv.URLPart(s.ServiceReference) == newPart {
				httpx.WriteError(w, r, http.StatusConflict, CodeIPTVNothingToAdd, "the bouquet holds that stream already")
				return
			}
		}
		newRef = ref
	}
	if newRef == current[at].ServiceReference && newName == current[at].ServiceName {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "nothing would change")
		return
	}
	draft := make([]DraftEntry, 0, len(current))
	for i, s := range current {
		d := DraftEntry{Ref: s.ServiceReference, Name: s.ServiceName, Marker: webcontrol.IsMarker(s.ServiceReference)}
		if i == at {
			d.Ref, d.Name = newRef, newName
		}
		draft = append(draft, d)
	}
	diff := diffBouquet(current, draft)
	if diff.empty() {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "nothing would change")
		return
	}
	d := bouquetDraft{Ref: target.Ref, Kind: target.Kind, Entries: draft}
	summary := fmt.Sprintf("Changed the entry %q of bouquet %q", current[at].ServiceName, target.Name)
	bref := target.Ref
	pl := h.Channels.Plans.Create(ctx, user, plan.Draft{
		Action:      "channels.iptv.entry",
		Serialize:   channelListLock,
		Changes:     diff.changes,
		Summary:     summary,
		Detail:      map[string]any{"bouquet": target.Name, "entry": current[at].ServiceName, "renamed": req.Name != "", "stream": req.Use != nil},
		Fingerprint: listFingerprint(current),
		Current: func(ctx context.Context) (string, error) {
			now, err := h.Channels.WC.Services(ctx, bref)
			if err != nil {
				return "", err
			}
			return listFingerprint(now), nil
		},
		Execute: func(ctx context.Context) error {
			return h.Channels.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				return h.Channels.applyBouquet(ctx, editor, d, current, diff)
			})
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}
