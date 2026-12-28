package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Editing the channel list (docs/archive/CHANNELHUB_PLAN.md, C2/C3). The screen
// sends how a bouquet should look when it's done; ChannelHub works out the
// steps and describes them as one plan. Applying: a backup of the whole
// channel list first, then the steps through the BouquetEditor plugin,
// then the bouquet is read back and compared — anything other than what
// was previewed restores the backup. That check also protects against the
// plugin's parameters meaning something slightly different on a box than
// assumed here.

// Error and problem codes.
const (
	CodeChannelsNoEditor   = "channels_no_editor"   // the BouquetEditor plugin isn't there
	CodeChannelsUnchanged  = "channels_unchanged"   // the draft changes nothing
	CodeChannelsRestored   = "channels_restored"    // a step failed or the result differed; the backup was restored
	CodeChannelsDraftStale = "channels_draft_stale" // a bouquet changed since the draft was started
	CodeChannelsBackupGone = "channels_backup_gone" // the backup file is no longer on the box (restart)
	CodeChannelsBroken     = "channels_restore_failed"
)

func (h *Channels) editor(ctx context.Context) (webcontrol.BouquetEditor, bool) {
	e, ok := h.WC.(webcontrol.BouquetEditor)
	if !ok || !e.BouquetEditorAvailable(ctx) {
		return nil, false
	}
	return e, true
}

func (h *Channels) requireEditor(w http.ResponseWriter, r *http.Request) (webcontrol.BouquetEditor, bool) {
	e, ok := h.editor(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsNoEditor, "editing the channel list needs the BouquetEditor plugin on the box")
	}
	return e, ok
}

// DraftEntry is one line of how a bouquet should look: a channel, or a
// heading (a new heading has no reference yet).
type DraftEntry struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Marker bool   `json:"marker,omitempty"`
}

type bouquetDraft struct {
	Ref     string       `json:"ref"`
	Kind    string       `json:"kind"`
	Entries []DraftEntry `json:"entries"`
	// Base is the revision of the bouquet the draft was made from (the
	// "revision" of GET /channels/bouquet). When it is set and the bouquet is
	// not as it was, the preview is refused: the draft would otherwise undo
	// what changed meanwhile. Empty (older callers): not checked.
	Base string `json:"base,omitempty"`
}

// ChannelChange is one line of the preview.
type ChannelChange struct {
	Name    string `json:"name"`
	NewName string `json:"newName,omitempty"`
	From    int    `json:"from,omitempty"` // channel number before (headings not counted)
	To      int    `json:"to,omitempty"`   // and after
	// Stream, Source and Vavoo say what an internet entry is, so the preview
	// can show the same badge as the list (see iptv.StreamKind, ViaVavoo).
	Stream string `json:"stream,omitempty"`
	Source string `json:"source,omitempty"`
	Vavoo  bool   `json:"vavoo,omitempty"`
	// Lock is "locked" or "unlocked" on a line of a lock plan.
	Lock string `json:"lock,omitempty"`
	// Bouquet names the bouquet a line is about when one plan changes several
	// (move and copy between bouquets); empty for a plan of one bouquet.
	Bouquet string `json:"bouquet,omitempty"`
	// Host, Guide and Type say what an entry edit sets (channel.entry.*): the
	// new address's host (never the address itself), the name of the guide's
	// channel, the service type.
	Host  string `json:"host,omitempty"`
	Guide string `json:"guide,omitempty"`
	Type  int    `json:"type,omitempty"`
}

// badged adds what the entry with this reference is to a change line.
func (c ChannelChange) badged(ref string) ChannelChange {
	c.Stream, c.Source = iptv.StreamKind(ref)
	c.Vavoo = iptv.ViaVavoo(ref)
	return c
}

func listFingerprint(list []webcontrol.Service) string {
	sum := sha256.New()
	for _, s := range list {
		fmt.Fprintf(sum, "%s\x00%s\x01", s.ServiceReference, s.ServiceName)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// validate checks the draft; a channel may appear only once.
func (d *bouquetDraft) validate() map[string]httpx.FieldError {
	errs := map[string]httpx.FieldError{}
	if d.Ref == "" {
		errs["ref"] = httpx.FieldError{Code: "required"}
	}
	if d.Kind != "tv" && d.Kind != "radio" {
		errs["kind"] = httpx.FieldError{Code: "invalid"}
	}
	seen := map[string]bool{}
	for i, e := range d.Entries {
		name := strings.TrimSpace(e.Name)
		switch {
		case name == "" || utf8.RuneCountInString(name) > 100:
			errs[fmt.Sprintf("entries.%d.name", i)] = httpx.FieldError{Code: "invalid"}
		case e.Marker:
			if e.Ref != "" && !webcontrol.IsMarker(e.Ref) {
				errs[fmt.Sprintf("entries.%d.ref", i)] = httpx.FieldError{Code: "invalid"}
			}
		case webcontrol.IsMarker(e.Ref) || piconRef.FindString(e.Ref) == "":
			errs[fmt.Sprintf("entries.%d.ref", i)] = httpx.FieldError{Code: "invalid"}
		case seen[draftKey(e.Ref)]:
			errs[fmt.Sprintf("entries.%d.ref", i)] = httpx.FieldError{Code: "duplicate"}
		}
		if !e.Marker {
			seen[draftKey(e.Ref)] = true
		}
		d.Entries[i].Name = name
	}
	return errs
}

// draftKey says whether two draft entries are the same channel. A tuner
// channel is known by the first ten fields of its reference (a bouquet may
// add a name after them); an internet stream has the same ten fields as every
// other stream of its type, so its address, the eleventh field, counts too.
func draftKey(ref string) string {
	if kind, _ := iptv.StreamKind(ref); kind != "" {
		parts := strings.SplitN(ref, ":", 12)
		if len(parts) > 11 {
			parts = parts[:11]
		}
		return strings.ToUpper(strings.Join(parts, ":"))
	}
	return channelKey(ref)
}

// bakedName reports whether a reference already carries its name (the
// twelfth field), as an entry read from a bouquet does once it was added with
// one.
func bakedName(ref string) bool {
	parts := strings.SplitN(ref, ":", 12)
	return len(parts) == 12 && parts[11] != ""
}

// inBouquet says on each line of the preview which bouquet it is about.
func (d *bouquetDiff) inBouquet(name string) {
	for i := range d.changes {
		if c, ok := d.changes[i].Before.(ChannelChange); ok {
			c.Bouquet = name
			d.changes[i].Before = c
		}
		if c, ok := d.changes[i].After.(ChannelChange); ok {
			c.Bouquet = name
			d.changes[i].After = c
		}
	}
}

// bouquetDiff is what turns the current bouquet into the draft.
type bouquetDiff struct {
	remove     []webcontrol.Service // in the order they are in now
	add        []DraftEntry         // channels
	addMarkers []DraftEntry
	rename     []DraftEntry // with the new name
	moved      map[string]bool
	changes    []plan.Change
}

func (d bouquetDiff) empty() bool {
	return len(d.remove) == 0 && len(d.add) == 0 && len(d.addMarkers) == 0 && len(d.rename) == 0 && len(d.moved) == 0
}

// channelNumbers numbers the channels of a list, headings not counted.
func channelNumbers[T any](list []T, marker func(T) bool) []int {
	out := make([]int, len(list))
	n := 0
	for i, e := range list {
		if !marker(e) {
			n++
			out[i] = n
		}
	}
	return out
}

func diffBouquet(current []webcontrol.Service, draft []DraftEntry) bouquetDiff {
	var d bouquetDiff
	wanted := map[string]bool{}
	for _, e := range draft {
		if e.Ref != "" {
			wanted[e.Ref] = true
		}
	}
	// What goes: anything not in the draft, and a channel's second copy.
	kept := map[string]int{} // ref → index in current
	for i, s := range current {
		_, dup := kept[s.ServiceReference]
		if !wanted[s.ServiceReference] || dup {
			d.remove = append(d.remove, s)
			typ := "channel.remove"
			if webcontrol.IsMarker(s.ServiceReference) {
				typ = "marker.remove"
			}
			d.changes = append(d.changes, plan.Change{Type: typ, Before: ChannelChange{Name: s.ServiceName}.badged(s.ServiceReference)})
			continue
		}
		kept[s.ServiceReference] = i
	}
	curNum := channelNumbers(current, func(s webcontrol.Service) bool { return webcontrol.IsMarker(s.ServiceReference) })
	newNum := channelNumbers(draft, func(e DraftEntry) bool { return e.Marker })

	// Kept entries in their new order; the longest run already in order
	// stays, the rest counts as moved.
	var order []int // current indexes, in draft order
	var orderDraft []int
	for j, e := range draft {
		if i, ok := kept[e.Ref]; ok && e.Ref != "" {
			order = append(order, i)
			orderDraft = append(orderDraft, j)
		}
	}
	stay := longestIncreasing(order)
	d.moved = map[string]bool{}
	for k, i := range order {
		if stay[k] {
			continue
		}
		s := current[i]
		d.moved[s.ServiceReference] = true
		if !webcontrol.IsMarker(s.ServiceReference) {
			d.changes = append(d.changes, plan.Change{Type: "channel.move",
				Before: ChannelChange{Name: s.ServiceName, From: curNum[i]}.badged(s.ServiceReference), After: ChannelChange{To: newNum[orderDraft[k]]}})
		} else {
			d.changes = append(d.changes, plan.Change{Type: "marker.move", Before: ChannelChange{Name: s.ServiceName}})
		}
	}
	for j, e := range draft {
		i, ok := kept[e.Ref]
		switch {
		case e.Marker && e.Ref == "":
			d.addMarkers = append(d.addMarkers, e)
			d.changes = append(d.changes, plan.Change{Type: "marker.add", After: ChannelChange{Name: e.Name}})
		case !ok:
			d.add = append(d.add, e)
			d.changes = append(d.changes, plan.Change{Type: "channel.add", After: ChannelChange{Name: e.Name, To: newNum[j]}.badged(e.Ref)})
		case current[i].ServiceName != e.Name:
			d.rename = append(d.rename, e)
			d.changes = append(d.changes, plan.Change{Type: "channel.rename", Before: ChannelChange{Name: current[i].ServiceName}.badged(current[i].ServiceReference), After: ChannelChange{NewName: e.Name}})
		}
	}
	return d
}

// longestIncreasing marks the elements of a longest strictly increasing
// subsequence of xs.
func longestIncreasing(xs []int) []bool {
	n := len(xs)
	length := make([]int, n)
	prev := make([]int, n)
	best := -1
	for i := range xs {
		length[i], prev[i] = 1, -1
		for j := 0; j < i; j++ {
			if xs[j] < xs[i] && length[j]+1 > length[i] {
				length[i], prev[i] = length[j]+1, j
			}
		}
		if best < 0 || length[i] > length[best] {
			best = i
		}
	}
	out := make([]bool, n)
	for i := best; i >= 0; i = prev[i] {
		out[i] = true
	}
	return out
}

func (h *Channels) planBouquet(w http.ResponseWriter, r *http.Request) {
	var d bouquetDraft
	if err := httpx.DecodeJSON(r, &d); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"ref", "kind", "entries": [{"ref", "name", "marker"}]}`)
		return
	}
	h.planDrafts(w, r, []bouquetDraft{d}, false, draftOpts{})
}

// maxDraftBouquets bounds how many bouquets one plan may change.
const maxDraftBouquets = 12

// planBouquetDrafts is the draft over several bouquets: moving or copying
// entries between bouquets changes two or more of them, and that is one plan,
// one backup and one restore.
func (h *Channels) planBouquetDrafts(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bouquets []bouquetDraft `json:"bouquets"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"bouquets": [{"ref", "kind", "entries": [{"ref", "name", "marker"}]}]}`)
		return
	}
	if n := len(body.Bouquets); n == 0 || n > maxDraftBouquets {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "the bouquet drafts are invalid; nothing was planned",
			map[string]httpx.FieldError{"bouquets": {Code: "invalid"}})
		return
	}
	h.planDrafts(w, r, body.Bouquets, true, draftOpts{})
}

// draftOpts changes how planDrafts words a plan; the zero value is a plain
// draft from the editor.
type draftOpts struct {
	// restoreOf is set when the drafts bring a snapshot back (R4): the plan is
	// a restore of the change made at that time.
	restoreOf time.Time
}

// planDrafts turns drafts of one or more bouquets into one plan. The changes
// of a plan over several bouquets say which bouquet each line is about.
func (h *Channels) planDrafts(w http.ResponseWriter, r *http.Request, drafts []bouquetDraft, many bool, opts draftOpts) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	errs := map[string]httpx.FieldError{}
	seenRef := map[string]bool{}
	for i := range drafts {
		for k, v := range drafts[i].validate() {
			if many {
				k = fmt.Sprintf("bouquets.%d.%s", i, k)
			}
			errs[k] = v
		}
		if seenRef[drafts[i].Ref] {
			errs[fmt.Sprintf("bouquets.%d.ref", i)] = httpx.FieldError{Code: "duplicate"}
		}
		seenRef[drafts[i].Ref] = true
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "the bouquet draft is invalid; nothing was planned", errs)
		return
	}
	ctx := r.Context()
	names := map[string]string{}
	if list, err := h.allBouquets(ctx); err == nil {
		for _, b := range list {
			names[b.Ref] = b.Name
		}
	}
	type part struct {
		d       bouquetDraft
		name    string
		current []webcontrol.Service
		diff    bouquetDiff
	}
	var parts []part // only the bouquets that change
	var changes []plan.Change
	var fingerprints []string
	var labels []string
	for _, d := range drafts {
		current, err := h.WC.Services(ctx, d.Ref)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		if d.Base != "" && d.Base != listFingerprint(current) {
			httpx.WriteError(w, r, http.StatusConflict, CodeChannelsDraftStale, "the bouquet changed since the draft was started; reload it and try again")
			return
		}
		name := names[d.Ref]
		if name == "" {
			name = d.Ref
		}
		// Every bouquet is part of the check that nothing changed meanwhile,
		// also one whose draft changes nothing.
		fingerprints = append(fingerprints, listFingerprint(current))
		diff := diffBouquet(current, d.Entries)
		if diff.empty() {
			continue
		}
		if many {
			diff.inBouquet(name)
		}
		parts = append(parts, part{d, name, current, diff})
		changes = append(changes, diff.changes...)
		labels = append(labels, fmt.Sprintf("%q", name))
	}
	if len(parts) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "the draft is the bouquet as it is")
		return
	}
	user, _ := httpx.User(ctx)
	words := changeWords(changes)
	summary := fmt.Sprintf("%s: %s", strings.Join(labels, ", "), words)
	action := "channels.bouquet"
	if !opts.restoreOf.IsZero() {
		summary = fmt.Sprintf("Restored the bouquets as of %s: %s", opts.restoreOf.UTC().Format("2006-01-02 15:04"), words)
		action = "channels.restore"
	}
	refs := make([]string, len(drafts))
	for i, d := range drafts {
		refs[i] = d.Ref
	}
	read := func(ctx context.Context) ([]string, error) {
		var out []string
		for _, ref := range refs {
			now, err := h.WC.Services(ctx, ref)
			if err != nil {
				return nil, err
			}
			out = append(out, listFingerprint(now))
		}
		return out, nil
	}
	detail := map[string]any{"bouquet": labels[0], "changes": changes}
	if many {
		detail = map[string]any{"bouquets": labels, "changes": changes}
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Serialize:   channelListLock,
		Action:      action,
		Changes:     changes,
		Summary:     summary,
		Detail:      detail,
		Fingerprint: strings.Join(fingerprints, "\x02"),
		Current: func(ctx context.Context) (string, error) {
			now, err := read(ctx)
			if err != nil {
				return "", err
			}
			return strings.Join(now, "\x02"), nil
		},
		Execute: func(ctx context.Context) error {
			return h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				for _, p := range parts {
					if err := h.applyBouquet(ctx, editor, p.d, p.current, p.diff); err != nil {
						return err
					}
				}
				return nil
			})
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// applyBouquet carries out the steps and checks the result.
func (h *Channels) applyBouquet(ctx context.Context, editor webcontrol.BouquetEditor, d bouquetDraft, current []webcontrol.Service, diff bouquetDiff) error {
	radio := d.Kind == "radio"
	for _, s := range diff.remove {
		if err := editor.RemoveFromBouquet(ctx, d.Ref, s.ServiceReference); err != nil {
			return err
		}
	}
	for _, e := range diff.add {
		name := e.Name
		if bakedName(e.Ref) {
			name = "" // an entry copied from another bouquet already has its name in its reference
		}
		if err := editor.AddToBouquet(ctx, d.Ref, e.Ref, "", name); err != nil {
			return err
		}
	}
	before := map[string]bool{}
	for _, s := range current {
		before[s.ServiceReference] = true
	}
	for _, e := range diff.addMarkers {
		if err := editor.AddMarker(ctx, d.Ref, e.Name, ""); err != nil {
			return err
		}
	}
	for _, e := range diff.rename {
		if err := editor.RenameInBouquet(ctx, d.Ref, e.Ref, "", e.Name, radio); err != nil {
			return err
		}
	}
	// The new headings' references, as the box made them: in order of
	// appearance, the headings that weren't there before.
	list, err := h.WC.Services(ctx, d.Ref)
	if err != nil {
		return err
	}
	var newMarkers []string
	for _, s := range list {
		if webcontrol.IsMarker(s.ServiceReference) && !before[s.ServiceReference] {
			newMarkers = append(newMarkers, s.ServiceReference)
		}
	}
	if len(newMarkers) != len(diff.addMarkers) {
		return errors.New("channels: the new headings didn't all appear")
	}
	// A fresh add with a name doesn't keep the clean reference it was
	// asked for: BouquetEditor.py's addServiceToBouquet calls the native
	// ref.setName(sName), which bakes the name into the reference itself
	// as "<ref>:<name>" (confirmed live 2026-10-09; a ref always ends in
	// ":" already, so this reads as the usual "...::name" bouquet entries
	// show). Entries already in the bouquet keep whatever reference the
	// box already gave them, including one from an earlier such add.
	addedName := map[string]string{}
	for _, e := range diff.add {
		if e.Name != "" && !bakedName(e.Ref) {
			addedName[e.Ref] = e.Name
		}
	}
	// A renamed entry whose name is in its reference has a new reference.
	renamedTo := map[string]string{}
	for _, e := range diff.rename {
		if nr, ok := webcontrol.RenamedRef(e.Ref, e.Name); ok {
			renamedTo[e.Ref] = nr
		}
	}
	target := make([]string, 0, len(d.Entries))
	m := 0
	for _, e := range d.Entries {
		switch {
		case renamedTo[e.Ref] != "":
			target = append(target, renamedTo[e.Ref])
		case e.Marker && e.Ref == "":
			target = append(target, newMarkers[m])
			m++
		case addedName[e.Ref] != "":
			target = append(target, namedRef(e.Ref, addedName[e.Ref]))
		default:
			target = append(target, e.Ref)
		}
	}
	// Bring the order in line, one move per entry out of place.
	refs := make([]string, len(list))
	for i, s := range list {
		refs[i] = s.ServiceReference
	}
	for i, want := range target {
		if i < len(refs) && refs[i] == want {
			continue
		}
		at := -1
		for k := i; k < len(refs); k++ {
			if refs[k] == want {
				at = k
				break
			}
		}
		if at < 0 {
			return fmt.Errorf("channels: %q missing after adding", iptv.RedactRef(want))
		}
		if err := editor.MoveInBouquet(ctx, d.Ref, want, i, radio); err != nil {
			return err
		}
		refs = append(refs[:at], refs[at+1:]...)
		refs = append(refs[:i], append([]string{want}, refs[i:]...)...)
	}
	// Verify, don't trust.
	after, err := h.WC.Services(ctx, d.Ref)
	if err != nil {
		return err
	}
	if len(after) != len(target) {
		return fmt.Errorf("channels: the bouquet has %d entries, %d expected", len(after), len(target))
	}
	for i, s := range after {
		if s.ServiceReference != target[i] {
			return fmt.Errorf("channels: entry %d is %q, %q expected", i, iptv.RedactRef(s.ServiceReference), iptv.RedactRef(target[i]))
		}
	}
	for _, e := range diff.rename {
		ref := e.Ref
		if nr, ok := renamedTo[e.Ref]; ok {
			ref = nr
		}
		for _, s := range after {
			if s.ServiceReference == ref && s.ServiceName != e.Name {
				return fmt.Errorf("channels: %q wasn't renamed", iptv.RedactRef(e.Ref))
			}
		}
	}
	return nil
}

// channelListLock orders the plans that change the receiver's channel list as a
// whole (plan.Draft.Serialize): a failed change restores the whole list from its
// backup, which must not undo a change that succeeded in between.
const channelListLock = "channels.list"

// withBackup saves the whole channel list, runs change, and restores the
// backup when change fails — so the list is never left half-changed.
func (h *Channels) withBackup(ctx context.Context, editor webcontrol.BouquetEditor, user store.User, summary string, change func(context.Context) error) error {
	// The time for people, a random part so two changes in one second
	// can't overwrite each other's backup.
	name := "dreamhub-" + h.now().UTC().Format("20060102-150405") + "-" + randomHex(3)
	if err := editor.EditorBackup(ctx, name); err != nil {
		if errors.Is(err, webcontrol.ErrWritesDisabled) {
			return err
		}
		return &plan.Failure{Status: http.StatusBadGateway, Code: CodeChannelsBroken, Message: "the backup before the change failed; nothing was changed", Err: err}
	}
	_ = h.Store.AddChannelBackup(ctx, name, summary, user.ID)
	// DreamHub's own copy of the bouquet list, so a restore works after the
	// box restarted and lost the file above (R4). Best effort: without it the
	// box's file is still there to restore from.
	if snap, err := h.snapshotBouquets(ctx); err == nil {
		_ = h.Store.SetChannelSnapshot(ctx, name, snap)
	}
	if err := change(ctx); err != nil {
		if rerr := editor.EditorRestore(ctx, name); rerr != nil {
			return &plan.Failure{Status: http.StatusBadGateway, Code: CodeChannelsBroken,
				Message: "the change failed and restoring the backup failed too", Details: map[string]any{"backup": name}, Err: err}
		}
		return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsRestored,
			Message: "the change didn't go through as previewed; the channel list was restored from the backup", Details: map[string]any{"backup": name}, Err: err}
	}
	return nil
}

// --- bouquets themselves --------------------------------------------------------

type bouquetAction struct {
	Action string `json:"action"` // "create", "rename", "delete"
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Name   string `json:"name"`
}

func (h *Channels) planBouquets(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	var a bouquetAction
	if err := httpx.DecodeJSON(r, &a); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"action": "create"|"rename"|"delete", "kind", "ref", "name"}`)
		return
	}
	a.Name = strings.TrimSpace(a.Name)
	ctx := r.Context()
	list, err := h.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	var existing *BouquetSummary
	for i := range list {
		if list[i].Ref == a.Ref {
			existing = &list[i]
		}
	}
	errs := map[string]httpx.FieldError{}
	if a.Kind != "tv" && a.Kind != "radio" {
		errs["kind"] = httpx.FieldError{Code: "invalid"}
	}
	if a.Action != "delete" && (a.Name == "" || utf8.RuneCountInString(a.Name) > 60 || strings.IndexFunc(a.Name, unicode.IsControl) >= 0) {
		errs["name"] = httpx.FieldError{Code: "invalid"}
	}
	if a.Action != "create" && existing == nil {
		errs["ref"] = httpx.FieldError{Code: "not_found"}
	}
	// The kind decides which of the box's two lists the editor works on: a TV
	// bouquet renamed or deleted "as radio" would go to the wrong list.
	if a.Action != "create" && existing != nil && existing.Kind != a.Kind {
		errs["kind"] = httpx.FieldError{Code: "invalid"}
	}
	if a.Action != "create" && a.Action != "rename" && a.Action != "delete" {
		errs["action"] = httpx.FieldError{Code: "invalid"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", errs)
		return
	}
	if a.Action == "rename" && existing.Name == a.Name {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "the bouquet already has that name")
		return
	}
	radio := a.Kind == "radio"
	var change plan.Change
	var summary string
	var do func(context.Context) error
	var check func([]BouquetSummary) bool
	switch a.Action {
	case "create":
		// BouquetEditor appends " (TV)"/" (Radio)" to whatever name it's
		// given (confirmed live 2026-10-09, webcontrol.BouquetDisplayName).
		displayName := webcontrol.BouquetDisplayName(a.Name, radio)
		change = plan.Change{Type: "bouquet.create", After: ChannelChange{Name: displayName}}
		summary = fmt.Sprintf("Created bouquet %q", displayName)
		do = func(ctx context.Context) error { return editor.AddBouquet(ctx, a.Name, radio) }
		check = func(after []BouquetSummary) bool {
			return len(after) == len(list)+1 && hasBouquetNamed(after, displayName)
		}
	case "rename":
		change = plan.Change{Type: "bouquet.rename", Before: ChannelChange{Name: existing.Name}, After: ChannelChange{NewName: a.Name}}
		summary = fmt.Sprintf("Renamed bouquet %q to %q", existing.Name, a.Name)
		do = func(ctx context.Context) error { return editor.RenameBouquet(ctx, a.Ref, a.Name, radio) }
		check = func(after []BouquetSummary) bool {
			for _, b := range after {
				if b.Ref == a.Ref {
					return b.Name == a.Name
				}
			}
			return false
		}
	case "delete":
		change = plan.Change{Type: "bouquet.delete", Before: ChannelChange{Name: existing.Name}}
		summary = fmt.Sprintf("Deleted bouquet %q", existing.Name)
		do = func(ctx context.Context) error { return editor.RemoveBouquet(ctx, a.Ref, radio) }
		check = func(after []BouquetSummary) bool {
			for _, b := range after {
				if b.Ref == a.Ref {
					return false
				}
			}
			return len(after) == len(list)-1
		}
	}
	var warnings []status.Problem
	if a.Action != "create" {
		warnings = h.bouquetFeedWarning(ctx, a.Ref)
	}
	// A second bouquet with a name the box already has is allowed, but two of
	// the same name are hard to tell apart on the TV: say so in the preview.
	if name := bouquetNameTaken(list, a, radio); name != "" {
		warnings = append(warnings, status.Problem{Code: CodeBouquetExists, Params: map[string]any{"name": name}})
	}
	user, _ := httpx.User(ctx)
	fp := func(l []BouquetSummary) string {
		var s []webcontrol.Service
		for _, b := range l {
			s = append(s, webcontrol.Service{ServiceReference: b.Ref, ServiceName: b.Name})
		}
		return listFingerprint(s)
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Serialize: channelListLock,
		Action:    "channels." + change.Type, Changes: []plan.Change{change}, Warnings: warnings, Summary: summary, Detail: a,
		Fingerprint: fp(list),
		Current: func(ctx context.Context) (string, error) {
			now, err := h.allBouquets(ctx)
			if err != nil {
				return "", err
			}
			return fp(now), nil
		},
		Execute: func(ctx context.Context) error {
			return h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				if err := do(ctx); err != nil {
					return err
				}
				after, err := h.allBouquets(ctx)
				if err != nil {
					return err
				}
				if !check(after) {
					return errors.New("channels: the bouquet list isn't as previewed")
				}
				return nil
			})
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// bouquetNameTaken returns the name a create or rename would give when another
// bouquet of the same kind already has it, else "".
func bouquetNameTaken(list []BouquetSummary, a bouquetAction, radio bool) string {
	var name string
	switch a.Action {
	case "create":
		name = webcontrol.BouquetDisplayName(a.Name, radio)
	case "rename":
		name = a.Name
	default:
		return ""
	}
	for _, b := range list {
		if b.Ref != a.Ref && b.Kind == a.Kind && b.Name == name {
			return name
		}
	}
	return ""
}

func hasBouquetNamed(list []BouquetSummary, name string) bool {
	for _, b := range list {
		if b.Name == name {
			return true
		}
	}
	return false
}

// --- backups (C3) -----------------------------------------------------------------

// backupFilesOnBox says which of DreamHub's backups still have their file on
// the box. They sit in /tmp, a RAM file system on a Dreambox, so a restart
// takes them all (ARCHITECTURE.md). known is false when the box cannot list
// the folder; nothing is then claimed either way.
func (h *Channels) backupFilesOnBox(ctx context.Context) (present map[string]bool, known bool) {
	rd, ok := h.WC.(webcontrol.BoxFileReader)
	if !ok {
		return nil, false
	}
	names, err := rd.ListBoxFiles(ctx, webcontrol.BackupDir, "dreamhub_*.tar")
	if err != nil {
		return nil, false
	}
	present = make(map[string]bool, len(names))
	for _, n := range names {
		present[n] = true
	}
	return present, true
}

func (h *Channels) backups(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ChannelBackups(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not list the backups")
		return
	}
	type view struct {
		Filename  string    `json:"filename"`
		CreatedAt time.Time `json:"createdAt"`
		Summary   string    `json:"summary"`
		// Available: the file is still on the box; absent when that is not known.
		Available *bool `json:"available,omitempty"`
		// HasCopy: DreamHub keeps the bouquet list of that moment itself, so
		// the restore works whether or not the box's file is still there.
		HasCopy bool `json:"hasCopy"`
	}
	present, known := h.backupFilesOnBox(r.Context())
	out := make([]view, 0, len(list))
	for _, b := range list {
		v := view{Filename: b.Filename, CreatedAt: b.CreatedAt, Summary: b.Summary, HasCopy: b.HasSnapshot}
		if known {
			ok := present[webcontrol.BackupFileName(b.Filename)]
			v.Available = &ok
		}
		out = append(out, v)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"backups": out, "dir": webcontrol.BackupDir})
}

// planRestore previews bringing a backup back — itself a change, so the
// list as it is now is backed up first.
func (h *Channels) planRestore(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	var body struct {
		Filename string `json:"filename"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"filename"}`)
		return
	}
	ctx := r.Context()
	list, err := h.Store.ChannelBackups(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not list the backups")
		return
	}
	var b *store.ChannelBackup
	for i := range list {
		if list[i].Filename == body.Filename {
			b = &list[i]
		}
	}
	if b == nil {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such backup")
		return
	}
	if b.HasSnapshot {
		// DreamHub's own copy: planned as a draft of every bouquet, so the
		// preview names what moves, and it needs no file on the box.
		snap, err := h.Store.ChannelSnapshot(ctx, b.Filename)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the saved list")
			return
		}
		drafts, ok := h.snapshotDrafts(ctx, snap)
		if !ok {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		// A change that made or deleted a bouquet leaves nothing for the
		// copy to put back; the box's whole-list file (if still there) can.
		if !h.draftsChange(ctx, drafts) {
			if present, known := h.backupFilesOnBox(ctx); !known || present[webcontrol.BackupFileName(b.Filename)] {
				h.planTarRestore(w, r, editor, b)
				return
			}
		}
		h.planDrafts(w, r, drafts, true, draftOpts{restoreOf: b.CreatedAt})
		return
	}
	if present, known := h.backupFilesOnBox(ctx); known && !present[webcontrol.BackupFileName(b.Filename)] {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsBackupGone,
			"the backup's file is no longer on the box (backups are kept in its temporary memory and are lost when it restarts)")
		return
	}
	h.planTarRestore(w, r, editor, b)
}

// draftsChange says whether any of the drafts differs from its bouquet now.
func (h *Channels) draftsChange(ctx context.Context, drafts []bouquetDraft) bool {
	for _, d := range drafts {
		current, err := h.WC.Services(ctx, d.Ref)
		if err != nil {
			return true
		}
		if !diffBouquet(current, d.Entries).empty() {
			return true
		}
	}
	return false
}

// planTarRestore is the whole-list restore of the box's own backup file.
func (h *Channels) planTarRestore(w http.ResponseWriter, r *http.Request, editor webcontrol.BouquetEditor, b *store.ChannelBackup) {
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	summary := fmt.Sprintf("Restored the channel list from %s", b.Filename)
	// The restore replaces every bouquet, so the whole list is what the
	// preview was computed from: a change made since needs a fresh preview.
	listState := func(ctx context.Context) (string, error) {
		snap, err := h.snapshotBouquets(ctx)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256([]byte(snap))
		return hex.EncodeToString(sum[:]), nil
	}
	fp, err := listState(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Serialize:   channelListLock,
		Fingerprint: fp,
		Current:     listState,
		Action:      "channels.restore",
		Changes:     []plan.Change{{Type: "channels.restore", After: map[string]any{"filename": b.Filename, "createdAt": b.CreatedAt, "summary": b.Summary}}},
		Summary:     summary, Detail: map[string]any{"filename": b.Filename},
		Execute: func(ctx context.Context) error {
			return h.withBackup(ctx, editor, user, summary, func(ctx context.Context) error {
				return editor.EditorRestore(ctx, b.Filename)
			})
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// savedBouquet is one bouquet in a stored snapshot.
type savedBouquet struct {
	Ref     string       `json:"ref"`
	Name    string       `json:"name"`
	Kind    string       `json:"kind"`
	Entries []DraftEntry `json:"entries"`
}

// snapshotBouquets reads every bouquet with its entries (references, names,
// headings) as JSON.
func (h *Channels) snapshotBouquets(ctx context.Context) (string, error) {
	list, err := h.allBouquets(ctx)
	if err != nil {
		return "", err
	}
	out := make([]savedBouquet, 0, len(list))
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			return "", err
		}
		sb := savedBouquet{Ref: b.Ref, Name: b.Name, Kind: b.Kind, Entries: make([]DraftEntry, 0, len(services))}
		for _, s := range services {
			sb.Entries = append(sb.Entries, DraftEntry{Ref: s.ServiceReference, Name: s.ServiceName, Marker: webcontrol.IsMarker(s.ServiceReference)})
		}
		out = append(out, sb)
	}
	raw, err := json.Marshal(out)
	return string(raw), err
}

// snapshotDrafts turns a snapshot into drafts for the bouquets that still
// exist (a bouquet deleted since is not made again; one made since is left
// alone). A heading that no longer exists comes back as a new one, since the
// box gives it a new reference. A channel the snapshot lists twice is taken
// once. ok is false when the box cannot be read.
func (h *Channels) snapshotDrafts(ctx context.Context, snap string) (drafts []bouquetDraft, ok bool) {
	var list []savedBouquet
	if json.Unmarshal([]byte(snap), &list) != nil {
		return nil, true
	}
	now, err := h.allBouquets(ctx)
	if err != nil {
		return nil, false
	}
	exists := map[string]bool{}
	for _, b := range now {
		exists[b.Ref] = true
	}
	for _, sb := range list {
		if !exists[sb.Ref] {
			continue
		}
		current, err := h.WC.Services(ctx, sb.Ref)
		if err != nil {
			return nil, false
		}
		have := map[string]bool{}
		for _, s := range current {
			have[s.ServiceReference] = true
		}
		d := bouquetDraft{Ref: sb.Ref, Kind: sb.Kind}
		seen := map[string]bool{}
		for _, e := range sb.Entries {
			if e.Marker {
				if !have[e.Ref] {
					e.Ref = ""
				}
				d.Entries = append(d.Entries, e)
				continue
			}
			if seen[draftKey(e.Ref)] {
				continue
			}
			seen[draftKey(e.Ref)] = true
			d.Entries = append(d.Entries, e)
		}
		drafts = append(drafts, d)
	}
	return drafts, true
}

// changeWords says in plain words what a list of changes does, for the
// history: "3 moved, 1 removed".
func changeWords(changes []plan.Change) string {
	counts := map[string]int{}
	for _, c := range changes {
		switch c.Type {
		case "channel.move", "marker.move":
			counts["moved"]++
		case "channel.add", "marker.add":
			counts["added"]++
		case "channel.remove", "marker.remove":
			counts["removed"]++
		default:
			counts["changed"]++
		}
	}
	var parts []string
	for _, k := range []string{"moved", "added", "removed", "changed"} {
		if counts[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[k], k))
		}
	}
	if len(parts) == 0 {
		return "no changes"
	}
	return strings.Join(parts, ", ")
}

// refNameEscaper is how the box writes a name into a service reference: the
// BouquetEditor's add calls ref.setName(), which escapes '%' and ':' (checked
// on the Dreambox One 2026-10-24: "50% off" is "50%25 off", "A: B" is
// "A%3a B"; spaces, umlauts, '|' and quotes stay).
var refNameEscaper = strings.NewReplacer("%", "%25", ":", "%3a")

// namedRef is the reference the box lists for ref added with a name.
func namedRef(ref, name string) string {
	return ref + ":" + refNameEscaper.Replace(name)
}
