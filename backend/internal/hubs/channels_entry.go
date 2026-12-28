package hubs

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Editing an entry of a bouquet (docs/PLAN_CHANNEL_LIST.md, B2): change what
// an internet entry points to (its address), its service type (4097 or 1) and
// the guide it shows (the identity of a channel of the box), for one entry or
// many. It is one function for the channel list and the IPTV page: one plan,
// one backup, restore on failure.
//
// Locked on purpose (plan section 4): a tuner channel (timers and recordings
// point to its reference) and a Netcast placeholder (type 8193 or 8739, a
// `None` address or a `netcastserver_` one; Netcast finds the stream by that
// identity). They can be renamed, moved and copied, not re-addressed.
//
// Safe order for each entry: add the new entry before the old one, read the
// bouquet back, remove the old one, read back again and compare. The whole
// plan runs inside one backup (withBackup), so any failure restores it.

const (
	CodeChannelsEntryLocked = "channels_entry_locked" // a tuner channel or a Netcast placeholder
	CodeChannelsEntryExists = "channels_entry_exists" // the bouquet already holds the changed entry
	CodeChannelsEntryTwin   = "channels_entry_twin"   // the entry carries a channel's identity: its picture is that channel's
	maxEntryEdits           = 200
)

// entryParts is a bouquet entry's reference taken apart.
type entryParts struct {
	typ   string   // "4097", "1", "8193", ...
	ident []string // the ten fields, typ first
	addr  string   // the eleventh field: the escaped address (a tuner channel has none)
	name  string   // the twelfth, as the box wrote it
}

func splitEntry(ref string) (entryParts, bool) {
	parts := strings.SplitN(ref, ":", 12)
	if len(parts) < 11 {
		return entryParts{}, false
	}
	p := entryParts{typ: parts[0], ident: parts[:10], addr: parts[10]}
	if len(parts) == 12 {
		p.name = parts[11]
	}
	return p, true
}

// base is the reference without its name.
// bakedName is the name the box wrote into the reference, as text.
func (p entryParts) bakedName() string { return iptv.UnescapeAddress(p.name) }

func (p entryParts) base() string { return strings.Join(p.ident, ":") + ":" + p.addr }

// entryKind says what an entry is and why it may not be re-addressed:
// kind "iptv" (editable), "netcast" or "tuner" (locked).
func entryKind(ref string) (kind string) {
	p, ok := splitEntry(ref)
	if !ok || webcontrol.IsMarker(ref) {
		return "tuner"
	}
	if k, _ := iptv.StreamKind(ref); k == iptv.StreamNetcast || p.typ == "8193" || p.typ == "8739" {
		return "netcast"
	}
	if p.addr != "" && (p.typ == "4097" || p.typ == "1") && iptv.CheckStreamURL(iptv.UnescapeAddress(p.addr)) == "" {
		return "iptv"
	}
	return "tuner"
}

// identKey is "sid:tsid:onid:namespace" of a reference, which is what carries
// the guide; ok is false when all four are zero (no guide).
func identKey(ref string) (string, bool) {
	parts := strings.SplitN(ref, ":", 11)
	if len(parts) < 10 {
		return "", false
	}
	var out []string
	zero := true
	for _, f := range parts[3:7] {
		v, err := strconv.ParseUint(f, 16, 64)
		if err != nil {
			return "", false
		}
		if v != 0 {
			zero = false
		}
		out = append(out, strconv.FormatUint(v, 16))
	}
	return strings.Join(out, ":"), !zero
}

// identIndex maps a guide identity to the channel of the box that has it (the
// HD one when two share it).
func identIndex(byKey map[string]twinService) map[string]twinService {
	byIdent := map[string]twinService{}
	for _, s := range byKey {
		if k, ok := identKey(s.ref); ok {
			if cur, dup := byIdent[k]; !dup || (s.hd && !cur.hd) {
				byIdent[k] = s
			}
		}
	}
	return byIdent
}

type entryRef struct {
	Bouquet string `json:"bouquet"`
	Ref     string `json:"ref"`
}

type entryUse struct {
	Bouquet     string `json:"bouquet"`
	BouquetName string `json:"bouquetName"`
	Name        string `json:"name"`
}

type entryInfo struct {
	Bouquet string `json:"bouquet"`
	Ref     string `json:"ref"`
	Name    string `json:"name,omitempty"`
	Gone    bool   `json:"gone,omitempty"` // the bouquet no longer holds it
	// Kind is "iptv" (can be changed), "netcast" or "tuner" (locked).
	Kind   string `json:"kind,omitempty"`
	Locked string `json:"locked,omitempty"` // "netcast" or "tuner": why it can't be re-addressed
	Type   int    `json:"type,omitempty"`
	// Address is the stream address without login, query and fragment; the
	// full one is never sent.
	Address  string        `json:"address,omitempty"`
	HasLogin bool          `json:"hasLogin,omitempty"`
	Vavoo    bool          `json:"vavoo,omitempty"`
	Guide    *iptvTwinView `json:"guide,omitempty"`
	Unknown  bool          `json:"guideUnknown,omitempty"` // it carries an identity no channel of the box has
	// Identity says whose picture the TV shows for it: "own", "twin" (a
	// channel's), "shared" (the same as every entry without an identity).
	Identity string     `json:"identity,omitempty"`
	UsedIn   []entryUse `json:"usedIn"` // the other bouquets with this very entry
	Timers   int        `json:"timers"`
}

// bouquetLists reads every bouquet once.
type bouquetLists struct {
	names map[string]BouquetSummary
	order []string
	list  map[string][]webcontrol.Service
}

func (h *Channels) readBouquets(ctx context.Context) (*bouquetLists, error) {
	all, err := h.allBouquets(ctx)
	if err != nil {
		return nil, err
	}
	b := &bouquetLists{names: map[string]BouquetSummary{}, list: map[string][]webcontrol.Service{}}
	for _, s := range all {
		l, err := h.WC.Services(ctx, s.Ref)
		if err != nil {
			return nil, err
		}
		b.names[s.Ref] = s
		b.order = append(b.order, s.Ref)
		b.list[s.Ref] = l
	}
	return b, nil
}

func (b *bouquetLists) find(bouquet, ref string) (webcontrol.Service, bool) {
	for _, s := range b.list[bouquet] {
		if s.ServiceReference == ref {
			return s, true
		}
	}
	return webcontrol.Service{}, false
}

func decodeEntryRefs(w http.ResponseWriter, r *http.Request) ([]entryRef, bool) {
	var body struct {
		Entries []entryRef `json:"entries"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"entries": [{"bouquet", "ref"}]}`)
		return nil, false
	}
	if n := len(body.Entries); n == 0 || n > maxEntryEdits {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was read", map[string]httpx.FieldError{"entries": {Code: "invalid"}})
		return nil, false
	}
	for i, e := range body.Entries {
		if e.Bouquet == "" || e.Ref == "" || webcontrol.IsMarker(e.Ref) {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was read", map[string]httpx.FieldError{fmt.Sprintf("entries.%d", i): {Code: "invalid"}})
			return nil, false
		}
	}
	return body.Entries, true
}

// entryInfos: POST {entries} → what each entry is, where else it is used and
// whether it may be changed. Changes nothing; the full address stays here.
func (h *Channels) entryInfos(w http.ResponseWriter, r *http.Request) {
	refs, ok := decodeEntryRefs(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	bq, err := h.readBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	_, byKey, err := h.twinServices(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	byIdent := identIndex(byKey)
	timers, _ := h.WC.TimerList(ctx)
	out := make([]entryInfo, 0, len(refs))
	for _, e := range refs {
		info := entryInfo{Bouquet: e.Bouquet, Ref: e.Ref, UsedIn: []entryUse{}}
		s, found := bq.find(e.Bouquet, e.Ref)
		if !found {
			info.Gone = true
			out = append(out, info)
			continue
		}
		info.Name = s.ServiceName
		if p, ok := splitEntry(e.Ref); ok && info.Name == "" {
			info.Name = p.bakedName()
		}
		info.Kind = entryKind(e.Ref)
		if info.Kind != "iptv" {
			info.Locked = info.Kind
		}
		p, _ := splitEntry(e.Ref)
		info.Type, _ = strconv.Atoi(p.typ)
		if info.Kind == "iptv" {
			raw := iptv.UnescapeAddress(p.addr)
			info.Address = iptv.Display(raw)
			info.HasLogin = iptv.HasLogin(raw)
			info.Vavoo = iptv.ViaVavoo(e.Ref)
		}
		if info.Kind == "iptv" {
			info.Identity = h.identityOf(ctx, e.Ref)
		}
		if k, has := identKey(e.Ref); has && info.Kind != "tuner" {
			if g, known := byIdent[k]; known {
				v := g.view()
				info.Guide = &v
			} else {
				info.Unknown = true
			}
		}
		for _, other := range bq.order {
			if other == e.Bouquet {
				continue
			}
			if o, ok := bq.find(other, e.Ref); ok {
				info.UsedIn = append(info.UsedIn, entryUse{Bouquet: other, BouquetName: bq.names[other].Name, Name: o.ServiceName})
			}
		}
		for _, t := range timers {
			if channelKey(t.ServiceReference) == channelKey(e.Ref) && draftKey(t.ServiceReference) == draftKey(e.Ref) {
				info.Timers++
			}
		}
		out = append(out, info)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": out})
}

type entryGuideProposal struct {
	Bouquet    string         `json:"bouquet"`
	Ref        string         `json:"ref"`
	Name       string         `json:"name"`
	Current    *iptvTwinView  `json:"current,omitempty"`
	Sure       *iptvTwinView  `json:"sure,omitempty"`
	Candidates []iptvTwinView `json:"candidates"`
}

// entryGuideProposals: POST {entries} → for each internet entry the channel of
// the box that has the same station name (sure: one clear match; candidates:
// look and decide). Nothing is chosen here.
func (h *Channels) entryGuideProposals(w http.ResponseWriter, r *http.Request) {
	refs, ok := decodeEntryRefs(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	bq, err := h.readBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	all, byKey, err := h.twinServices(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	out := make([]entryGuideProposal, 0, len(refs))
	for _, e := range refs {
		s, found := bq.find(e.Bouquet, e.Ref)
		if !found || entryKind(e.Ref) != "iptv" {
			continue
		}
		sug := suggestTwin(0, iptv.Entry{Name: s.ServiceName}, all, byKey, nil)
		item := entryGuideProposal{Bouquet: e.Bouquet, Ref: e.Ref, Name: s.ServiceName, Sure: sug.Sure, Candidates: sug.Candidates}
		if k, has := identKey(e.Ref); has {
			for _, t := range all {
				if tk, _ := identKey(t.ref); tk == k {
					v := t.view()
					item.Current = &v
					break
				}
			}
		}
		out = append(out, item)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"proposals": out})
}

type entryEdit struct {
	Bouquet string  `json:"bouquet"`
	Ref     string  `json:"ref"`
	URL     string  `json:"url,omitempty"`   // a new address; empty keeps it
	Type    int     `json:"type,omitempty"`  // 4097 or 1; 0 keeps it
	Guide   *string `json:"guide,omitempty"` // nil keeps it, "" removes it, else the reference of a channel of the box
	// Own gives the entry an identity of its own (a picture of its own on the
	// TV, R5); it cannot be combined with a guide. An entry that has one keeps it.
	Own bool `json:"own,omitempty"`
}

type entryTarget struct {
	bouquet string
	kind    string
	name    string
	old     string // the reference as the box has it
	newBase string // without the name
	stored  string // what the box will list after the add
	changes []plan.Change
	own     bool // it gets an identity of its own: its picture moves with it
}

// entryPlan: POST {edits, everywhere?} → the plan that changes the address,
// service type and guide of internet entries. "everywhere" does the same to
// the identical entry of every other bouquet. Entries keep their place.
func (h *Channels) entryPlan(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	var req struct {
		Edits      []entryEdit `json:"edits"`
		Everywhere bool        `json:"everywhere"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"edits": [{"bouquet", "ref", "url"?, "type"?, "guide"?}], "everywhere"?}`)
		return
	}
	errs := map[string]httpx.FieldError{}
	if n := len(req.Edits); n == 0 || n > maxEntryEdits {
		errs["edits"] = httpx.FieldError{Code: "invalid"}
	}
	for i, e := range req.Edits {
		field := func(f, code string) { errs[fmt.Sprintf("edits.%d.%s", i, f)] = httpx.FieldError{Code: code} }
		req.Edits[i].URL = strings.TrimSpace(e.URL)
		switch {
		case e.Bouquet == "":
			field("bouquet", "required")
		case e.Ref == "" || webcontrol.IsMarker(e.Ref):
			field("ref", "invalid")
		case req.Edits[i].URL == "" && e.Type == 0 && e.Guide == nil && !e.Own:
			field("url", "required")
		case e.Own && e.Guide != nil:
			field("guide", "invalid")
		}
		if e.Type != 0 && e.Type != iptv.TypeStream && e.Type != iptv.TypePlain {
			field("type", "invalid")
		}
		if u := req.Edits[i].URL; u != "" {
			switch iptv.CheckStreamURL(u) {
			case "":
			case "scheme":
				field("url", "scheme")
			default:
				field("url", "invalid")
			}
		}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", errs)
		return
	}
	ctx := r.Context()
	bq, err := h.readBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	_, byKey, err := h.twinServices(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}

	// Every (bouquet, entry) this plan touches, with "everywhere" expanded.
	type slot struct {
		edit    entryEdit
		bouquet string
	}
	var slots []slot
	seen := map[string]bool{}
	add := func(e entryEdit, bouquet string) {
		if k := bouquet + "\x00" + e.Ref; !seen[k] {
			seen[k] = true
			slots = append(slots, slot{e, bouquet})
		}
	}
	for _, e := range req.Edits {
		if _, found := bq.find(e.Bouquet, e.Ref); !found {
			httpx.WriteError(w, r, http.StatusConflict, CodeIPTVEntryGone, "the bouquet changed; open the entry again")
			return
		}
		add(e, e.Bouquet)
		if req.Everywhere {
			for _, other := range bq.order {
				if _, has := bq.find(other, e.Ref); has && other != e.Bouquet {
					add(e, other)
				}
			}
		}
	}

	used := usedIdentities(bq, byKey)
	byIdent := identIndex(byKey)
	ownIdent := map[string][]string{} // old reference → the identity made for it (one per entry, whatever the bouquet)
	var targets []entryTarget
	newKeys := map[string]map[string]bool{} // bouquet → draftKeys the changes will produce
	bouquetsHit := map[string]bool{}
	for _, sl := range slots {
		bouquetsHit[sl.bouquet] = true
	}
	for _, sl := range slots {
		s, _ := bq.find(sl.bouquet, sl.edit.Ref)
		if kind := entryKind(sl.edit.Ref); kind != "iptv" {
			httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeChannelsEntryLocked,
				"this entry can be renamed, moved and copied, but not re-addressed",
				map[string]any{"name": s.ServiceName, "reason": kind})
			return
		}
		p, _ := splitEntry(sl.edit.Ref)
		typ := p.typ
		if sl.edit.Type != 0 {
			typ = strconv.Itoa(sl.edit.Type)
		}
		ident := append([]string{typ}, p.ident[1:]...)
		guideName := ""
		guideChanged := false
		if g := sl.edit.Guide; g != nil {
			typNum, _ := strconv.Atoi(typ)
			guideRef := ""
			if *g != "" {
				svc, known := byKey[channelKey(*g)]
				if !known {
					httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{"guide": {Code: "not_found"}})
					return
				}
				guideRef, guideName = svc.ref, svc.name
			}
			id, ok := iptv.StreamIdent(typNum, guideRef)
			if !ok {
				httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{"guide": {Code: "invalid"}})
				return
			}
			oldKey, oldHas := identKey(sl.edit.Ref)
			newKey, newHas := identKey(id)
			// Only a different guide rewrites the identity; the same one keeps
			// the entry's own spelling of it.
			if oldHas != newHas || oldKey != newKey {
				guideChanged = true
				ident = strings.Split(id, ":")
			}
		}
		ownChanged := false
		if sl.edit.Own {
			switch {
			case strings.EqualFold(p.ident[6], ownNamespace):
				// has one already: nothing to do
			default:
				if k, has := identKey(sl.edit.Ref); has {
					if _, twin := byIdent[k]; twin {
						httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeChannelsEntryTwin,
							"this entry has a channel's identity, so its picture is that channel's", map[string]any{"name": s.ServiceName})
						return
					}
				}
				id, made := ownIdent[sl.edit.Ref]
				if !made {
					id = newIdentity(typ, iptv.UnescapeAddress(p.addr), used)
					ownIdent[sl.edit.Ref] = id
				}
				ident = id
				ownChanged = true
			}
		}
		addr := p.addr
		newHost := ""
		if sl.edit.URL != "" {
			addr = iptv.EscapeAddress(sl.edit.URL)
			newHost = iptv.Host(sl.edit.URL)
		}
		name := s.ServiceName
		if name == "" {
			name = p.bakedName() // an entry copied from another bouquet carries its name in its reference
		}
		t := entryTarget{bouquet: sl.bouquet, kind: bq.names[sl.bouquet].Kind, name: name, old: s.ServiceReference}
		t.newBase = strings.Join(ident, ":") + ":" + addr
		t.stored = namedRef(t.newBase, name)
		line := ChannelChange{Name: name}.badged(s.ServiceReference)
		if len(bouquetsHit) > 1 {
			line.Bouquet = bq.names[sl.bouquet].Name
		}
		if addr != p.addr {
			after := ChannelChange{Host: newHost, Bouquet: line.Bouquet}
			t.changes = append(t.changes, plan.Change{Type: "channel.entry.address", Before: line, After: after})
		}
		if typ != p.typ {
			n, _ := strconv.Atoi(typ)
			t.changes = append(t.changes, plan.Change{Type: "channel.entry.type", Before: line, After: ChannelChange{Type: n, Bouquet: line.Bouquet}})
		}
		if ownChanged {
			t.changes = append(t.changes, plan.Change{Type: "channel.entry.identity", Before: line, After: ChannelChange{Bouquet: line.Bouquet}})
			t.own = true
		}
		if guideChanged {
			kind := "channel.entry.guide"
			if guideName == "" {
				kind = "channel.entry.guideOff"
			}
			t.changes = append(t.changes, plan.Change{Type: kind, Before: line, After: ChannelChange{Guide: guideName, Bouquet: line.Bouquet}})
		}
		if len(t.changes) == 0 {
			continue
		}
		// The bouquet must not hold the changed entry already.
		key := draftKey(t.newBase)
		if newKeys[sl.bouquet] == nil {
			newKeys[sl.bouquet] = map[string]bool{}
		}
		clash := newKeys[sl.bouquet][key]
		for _, other := range bq.list[sl.bouquet] {
			if other.ServiceReference != s.ServiceReference && !webcontrol.IsMarker(other.ServiceReference) && draftKey(other.ServiceReference) == key {
				clash = true
			}
		}
		if clash {
			httpx.WriteErrorDetails(w, r, http.StatusConflict, CodeChannelsEntryExists, "the bouquet holds that entry already", map[string]any{"name": s.ServiceName})
			return
		}
		newKeys[sl.bouquet][key] = true
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "nothing would change")
		return
	}

	// The fingerprint covers every bouquet the plan touches.
	var hit []string
	for _, ref := range bq.order {
		for _, t := range targets {
			if t.bouquet == ref {
				hit = append(hit, ref)
				break
			}
		}
	}
	fp := func(lists func(string) ([]webcontrol.Service, error)) (string, error) {
		var parts []string
		for _, ref := range hit {
			l, err := lists(ref)
			if err != nil {
				return "", err
			}
			parts = append(parts, listFingerprint(l))
		}
		return strings.Join(parts, "\x02"), nil
	}
	before, _ := fp(func(ref string) ([]webcontrol.Service, error) { return bq.list[ref], nil })
	// The own identities this plan made were free in every bouquet and in the
	// channel database when it was previewed. Another plan may take one before
	// this one is applied, and two entries must never share an identity (the TV
	// resolves their pictures by it), so whether each is taken now is part of
	// the state the preview stands on (review finding F-033).
	var planned []string
	for _, id := range ownIdent {
		planned = append(planned, strings.ToLower(strings.Join(id[3:7], ":")))
	}
	sort.Strings(planned)
	identityState := func(ctx context.Context) (string, error) {
		if len(planned) == 0 {
			return "", nil
		}
		now, err := h.readBouquets(ctx)
		if err != nil {
			return "", err
		}
		_, keys, err := h.twinServices(ctx)
		if err != nil {
			return "", err
		}
		taken := usedIdentities(now, keys)
		var out []string
		for _, k := range planned {
			out = append(out, fmt.Sprintf("%s=%t", k, taken[k]))
		}
		return "\x03" + strings.Join(out, "|"), nil
	}
	before += func() string { s, _ := identityState(ctx); return s }()
	var changes []plan.Change
	for _, t := range targets {
		changes = append(changes, t.changes...)
	}
	user, _ := httpx.User(ctx)
	summary := fmt.Sprintf("Changed %d internet entries", len(targets))
	if len(targets) == 1 {
		summary = fmt.Sprintf("Changed the internet entry %q of bouquet %q", targets[0].name, bq.names[targets[0].bouquet].Name)
	}
	names := make([]string, 0, len(hit))
	for _, ref := range hit {
		names = append(names, bq.names[ref].Name)
	}
	sort.Strings(names)
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Serialize:   channelListLock,
		Action:      "channels.entry",
		Changes:     changes,
		Summary:     summary,
		Detail:      map[string]any{"entries": len(targets), "bouquets": names},
		Fingerprint: before,
		Current: func(ctx context.Context) (string, error) {
			now, err := fp(func(ref string) ([]webcontrol.Service, error) { return h.WC.Services(ctx, ref) })
			if err != nil {
				return "", err
			}
			ids, err := identityState(ctx)
			return now + ids, err
		},
		Execute: func(ctx context.Context) error {
			err := h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				for _, ref := range hit {
					exp := make([]string, len(bq.list[ref]))
					for i, s := range bq.list[ref] {
						exp[i] = s.ServiceReference
					}
					for _, t := range targets {
						if t.bouquet != ref {
							continue
						}
						var err error
						if exp, err = h.replaceEntry(ctx, editor, ref, t, exp); err != nil {
							return err
						}
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
			for _, t := range targets {
				if t.own { // its picture moves to the new reference and goes into the TV's set
					h.migrateLogo(ctx, t.old, t.stored)
				}
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// replaceEntry puts the new entry in before it takes the old one out: add
// before the old one, read back, remove the old one, bring the new one to its
// place if the box put it elsewhere, read back and compare. exp is the
// bouquet's references as they should be before; the result is what they are
// after.
func (h *Channels) replaceEntry(ctx context.Context, editor webcontrol.BouquetEditor, bouquet string, t entryTarget, exp []string) ([]string, error) {
	at := -1
	for i, r := range exp {
		if r == t.old {
			at = i
		}
	}
	if at < 0 {
		return nil, fmt.Errorf("channels: %q is not in the bouquet", iptv.RedactRef(t.old))
	}
	if err := editor.AddToBouquet(ctx, bouquet, t.newBase, t.old, t.name); err != nil {
		return nil, err
	}
	list, err := h.WC.Services(ctx, bouquet)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, s := range list {
		if s.ServiceReference == t.stored {
			n++
		}
	}
	if n != 1 || len(list) != len(exp)+1 {
		return nil, fmt.Errorf("channels: the new entry %q did not appear once", iptv.RedactRef(t.newBase))
	}
	if err := editor.RemoveFromBouquet(ctx, bouquet, t.old); err != nil {
		return nil, err
	}
	want := append([]string{}, exp...)
	want[at] = t.stored
	list, err = h.WC.Services(ctx, bouquet)
	if err != nil {
		return nil, err
	}
	if len(list) != len(want) {
		return nil, fmt.Errorf("channels: the bouquet has %d entries, %d expected", len(list), len(want))
	}
	if list[at].ServiceReference != t.stored {
		if err := editor.MoveInBouquet(ctx, bouquet, t.stored, at, t.kind == "radio"); err != nil {
			return nil, err
		}
		if list, err = h.WC.Services(ctx, bouquet); err != nil {
			return nil, err
		}
	}
	for i, s := range list {
		if i >= len(want) || s.ServiceReference != want[i] {
			return nil, fmt.Errorf("channels: entry %d is not as expected after the change", i)
		}
	}
	return want, nil
}
