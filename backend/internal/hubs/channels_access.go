package hubs

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// What a channel needs to be watched (the pay mark, docs/PLAN_CHANNEL_LIST.md
// B-package C4) and whether it is locked (B10). Both come from files of the
// box, read through /file, never from the web API:
//
//   - lamedb, the box's service database. The third line of a service holds
//     what enigma2 knows about it; a "C:xxxx" entry is a conditional access
//     system the channel can be descrambled with, so a channel that has one
//     is encrypted. The mock and the tests follow lamedb's format 4; which
//     file the reference box has and what it says is a box check (progress
//     file, notes of C4).
//   - blacklist, the references of the locked channels, and the settings file
//     for whether parental control is set up at all.
//
// Neither read is an error when it fails: the screen then shows no pay mark
// or lock, and says that it does not know.

const (
	lamedbFile    = "/etc/enigma2/lamedb"
	blacklistFile = "/etc/enigma2/blacklist"
	settingsFile  = "/etc/enigma2/settings"
	// maxLamedb bounds what is read: 4600 services come to about 1 MB.
	maxLamedb = 16 << 20
	// accessTTL: how long what was read counts. A lock is read fresh after
	// DreamHub changes one.
	accessTTL = 10 * time.Minute
)

// Codes of the lock plan.
const (
	CodeChannelsLockUnset       = "channels_parental_unset"   // parental control is not set up on the box
	CodeChannelsLockUnknown     = "channels_lock_unknown"     // the box's block list cannot be read
	CodeChannelsLockPin         = "channels_lock_pin_refused" // the box did not take the PIN
	CodeChannelsLockUnconfirmed = "channels_lock_unconfirmed" // a lock failed and the earlier ones are not confirmed back
	CodeChannelsLockUndone      = "channels_lock_undone"      // a lock failed; the ones done before it were put back
)

// boxAccess is what was read from the box's files.
type boxAccess struct {
	at time.Time
	// pay: the services (by identity) that have a conditional access entry;
	// known says lamedb could be read at all.
	pay      map[string]bool
	payKnown bool
	payAt    time.Time
	// locked: the blacklist, by channelKey; lockKnown says it could be read,
	// configured whether parental control is set up.
	locked     map[string]bool
	lockKnown  bool
	configured bool
}

// serviceIdentity is what makes a service one service across the files and the
// references: SID, TSID, original network and namespace, in upper-case hex
// without leading zeros. The service type is left out: a bouquet may carry
// another one than lamedb has (an HD service listed as type 1).
func serviceIdentity(sid, tsid, onid, ns string) string {
	f := func(s string) string {
		v, err := strconv.ParseUint(strings.TrimSpace(s), 16, 64)
		if err != nil {
			return strings.ToUpper(strings.TrimSpace(s))
		}
		return strings.ToUpper(strconv.FormatUint(v, 16))
	}
	return f(sid) + ":" + f(tsid) + ":" + f(onid) + ":" + f(ns)
}

// identityOf is serviceIdentity of a service reference
// ("1:0:19:SID:TSID:ONID:NS:0:0:0:"); "" for anything that is not a DVB one.
func identityOf(ref string) string {
	parts := strings.Split(ref, ":")
	if len(parts) < 7 || parts[3] == "" || parts[3] == "0" && parts[4] == "0" {
		return ""
	}
	return serviceIdentity(parts[3], parts[4], parts[5], parts[6])
}

// parseLamedbPay returns the identities of the services that have a "C:"
// (conditional access) entry. Format 3 and 4 alike: after the line "services"
// every service is three lines (id, name, flags), up to "end".
func parseLamedbPay(data []byte) (map[string]bool, bool) {
	pay := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	in := false
	var lines [3]string
	n := 0
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !in {
			in = line == "services"
			continue
		}
		if line == "end" && n == 0 {
			return pay, true
		}
		lines[n] = line
		if n++; n < 3 {
			continue
		}
		n = 0
		// "SSSS:NNNNNNNN:TTTT:OOOO:type:flags", the namespace before the TSID.
		id := strings.Split(lines[0], ":")
		if len(id) < 4 || !hasCA(lines[2]) {
			continue
		}
		pay[serviceIdentity(id[0], id[2], id[3], id[1])] = true
	}
	return pay, in
}

// hasCA reports a "C:" entry in a service's flag line ("p:Provider,c:00…,C:1702").
// Lower-case "c:" is a cached stream id and means nothing here.
func hasCA(line string) bool {
	for _, f := range strings.Split(line, ",") {
		if strings.HasPrefix(f, "C:") && len(f) > 2 {
			return true
		}
	}
	return false
}

// parseBlacklist returns the channelKeys of the locked channels.
func parseBlacklist(data []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out[channelKey(line)] = true
		}
	}
	return out
}

// parentalConfigured reads one setting of the box's settings file. Nothing
// else of that file is kept or shown (it holds PINs).
func parentalConfigured(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && k == "config.ParentalControl.configured" {
			return strings.EqualFold(strings.TrimSpace(v), "true")
		}
	}
	return false
}

// access reads (or takes from the last ten minutes) what the box's files say.
// fresh asks for a new read.
func (h *Channels) access(ctx context.Context, fresh bool) boxAccess {
	key := box.Key(ctx)
	h.mu.Lock()
	if cur, ok := h.accessCache[key]; ok && !fresh && h.now().Sub(cur.at) < accessTTL {
		h.mu.Unlock()
		return cur
	}
	old := h.accessCache[key]
	h.mu.Unlock()

	a := boxAccess{at: h.now()}
	files, ok := h.WC.(webcontrol.BoxFileReader)
	if !ok {
		return a
	}
	// lamedb is big and changes only with a scan: it is read again after an
	// hour, never for a change of a lock alone.
	if old.payKnown && a.at.Sub(old.payAt) < time.Hour {
		a.pay, a.payKnown, a.payAt = old.pay, true, old.payAt
	} else if data, err := files.ReadBoxFileMax(ctx, lamedbFile, maxLamedb); err == nil {
		a.pay, a.payKnown = parseLamedbPay(data)
		a.payAt = a.at
	}
	servesFiles := false
	if data, err := files.ReadBoxFileMax(ctx, settingsFile, 2<<20); err == nil {
		a.configured, servesFiles = parentalConfigured(data), true
	}
	if data, err := files.ReadBoxFile(ctx, blacklistFile); err == nil {
		a.locked, a.lockKnown = parseBlacklist(data), true
	} else if servesFiles && errors.Is(err, webcontrol.ErrNotFound) {
		// A box that never set parental control up has no block list; one
		// that serves no file at all tells nothing.
		a.locked, a.lockKnown = map[string]bool{}, true
	}
	h.mu.Lock()
	if h.accessCache == nil {
		h.accessCache = map[string]boxAccess{}
	}
	h.accessCache[key] = a
	h.mu.Unlock()
	return a
}

// isPay: the channel is encrypted. False when it is not known.
func (a boxAccess) isPay(ref string) bool {
	if !a.payKnown {
		return false
	}
	id := identityOf(ref)
	return id != "" && a.pay[id]
}

func (a boxAccess) isLocked(ref string) bool { return a.lockKnown && a.locked[channelKey(ref)] }

// AccessStatus is GET /api/v1/channels/access: what the lists can show.
type AccessStatus struct {
	// PayKnown: the box's service database could be read, so a missing pay
	// mark means "free", not "not known".
	PayKnown bool `json:"payKnown"`
	// LockKnown: the block list could be read. ParentalConfigured: parental
	// control is set up on the box (it has a PIN); DreamHub never sets one.
	LockKnown          bool `json:"lockKnown"`
	ParentalConfigured bool `json:"parentalConfigured"`
	Locked             int  `json:"locked"`
}

func (h *Channels) accessStatus(w http.ResponseWriter, r *http.Request) {
	a := h.access(r.Context(), false)
	httpx.WriteJSON(w, http.StatusOK, AccessStatus{PayKnown: a.payKnown, LockKnown: a.lockKnown, ParentalConfigured: a.configured, Locked: len(a.locked)})
}

// --- locking and unlocking ------------------------------------------------------

const maxLockRefs = 200

type lockRequest struct {
	Refs []string `json:"refs"`
	Lock bool     `json:"lock"`
	// PIN is the box's own, typed for this one change. It lives in the plan's
	// memory until the plan is applied or expires; it is never stored, logged
	// or put into the change log.
	PIN string `json:"pin"`
}

// planLock turns the lock of one or many channels on or off. The plugin only
// toggles, so the current state (the box's blacklist) decides which channels
// the plan touches; one that already is as asked is left out.
func (h *Channels) planLock(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.requireEditor(w, r)
	if !ok {
		return
	}
	var req lockRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"refs": [...], "lock": true|false, "pin": "…"}`)
		return
	}
	errs := map[string]httpx.FieldError{}
	if n := len(req.Refs); n == 0 || n > maxLockRefs {
		errs["refs"] = httpx.FieldError{Code: "invalid"}
	}
	for _, ref := range req.Refs {
		if ref == "" || webcontrol.IsMarker(ref) || len(ref) > 2048 {
			errs["refs"] = httpx.FieldError{Code: "invalid"}
		}
	}
	if pin := req.PIN; pin == "" || len(pin) > 32 || strings.IndexFunc(pin, unicode.IsControl) >= 0 {
		errs["pin"] = httpx.FieldError{Code: "required"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "the request is invalid; nothing was planned", errs)
		return
	}
	ctx := r.Context()
	a := h.access(ctx, true)
	if !a.configured {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsLockUnset, "parental control is not set up on the box; set it up in the box's TV menu first")
		return
	}
	if !a.lockKnown {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsLockUnknown, "the box's block list cannot be read, so the lock cannot be checked")
		return
	}
	names := map[string]string{}
	var todo []string
	seen := map[string]bool{}
	for _, ref := range req.Refs {
		k := channelKey(ref)
		if seen[k] {
			continue
		}
		seen[k] = true
		if a.isLocked(ref) == req.Lock {
			continue
		}
		todo = append(todo, ref)
	}
	if len(todo) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeChannelsUnchanged, "every channel is as asked already")
		return
	}
	for _, ref := range todo {
		names[ref] = ref
	}
	h.lockNames(ctx, names)
	var changes []plan.Change
	for _, ref := range todo {
		before, after := "unlocked", "locked"
		if !req.Lock {
			before, after = "locked", "unlocked"
		}
		changes = append(changes, plan.Change{Type: "channel.lock", Before: ChannelChange{Name: names[ref], Lock: before}, After: ChannelChange{Name: names[ref], Lock: after}})
	}
	fingerprint := func(a boxAccess) string {
		var ks []string
		for _, ref := range todo {
			ks = append(ks, fmt.Sprintf("%s=%t", channelKey(ref), a.isLocked(ref)))
		}
		sort.Strings(ks)
		sum := sha256.Sum256([]byte(strings.Join(ks, "|")))
		return hex.EncodeToString(sum[:])
	}
	user, _ := httpx.User(ctx)
	verb := "Locked"
	if !req.Lock {
		verb = "Unlocked"
	}
	summary := fmt.Sprintf("%s %d channels", verb, len(todo))
	pin := req.PIN
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Serialize:   channelListLock,
		Action:      "channels.lock",
		Changes:     changes,
		Summary:     summary,
		Detail:      map[string]any{"lock": req.Lock, "channels": len(todo)},
		Fingerprint: fingerprint(a),
		Current: func(ctx context.Context) (string, error) {
			return fingerprint(h.access(ctx, true)), nil
		},
		Execute: func(ctx context.Context) error {
			return h.applyLock(ctx, editor, todo, req.Lock, pin)
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// lockNames puts the channel's name where names has its reference, from the
// bouquets (best effort).
func (h *Channels) lockNames(ctx context.Context, names map[string]string) {
	list, err := h.allBouquets(ctx)
	if err != nil {
		return
	}
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			continue
		}
		for _, s := range services {
			if _, want := names[s.ServiceReference]; want && names[s.ServiceReference] == s.ServiceReference {
				names[s.ServiceReference] = s.ServiceName
			}
		}
	}
}

// applyLock toggles every channel, and puts back those it did if one fails; a
// last read of the block list confirms the result. The box's refusal of the
// PIN is told apart from other failures.
func (h *Channels) applyLock(ctx context.Context, editor webcontrol.BouquetEditor, refs []string, lock bool, pin string) error {
	var done []string
	// undo puts back what was toggled and reads the block list to confirm it.
	// It returns the failure to report when a channel is not confirmed back as
	// it was (a rollback toggle failed, or the list cannot be read).
	undo := func() *plan.Failure {
		for _, ref := range done {
			_ = editor.ToggleLock(ctx, ref, pin)
		}
		a := h.access(ctx, true)
		var stuck []string
		for _, ref := range done {
			if !a.lockKnown || a.isLocked(ref) == lock {
				stuck = append(stuck, ref)
			}
		}
		if len(stuck) == 0 {
			return nil
		}
		names := map[string]string{}
		for _, ref := range stuck {
			names[ref] = ref
		}
		h.lockNames(ctx, names)
		var list []string
		for _, ref := range stuck {
			list = append(list, names[ref])
		}
		return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsLockUnconfirmed, Message: "a lock failed and DreamHub could not confirm that the channels changed before it were put back; check them on the box", Details: map[string]any{"channels": list}, Err: errors.New("rollback not confirmed")}
	}
	for _, ref := range refs {
		if err := editor.ToggleLock(ctx, ref, pin); err != nil {
			if f := undo(); f != nil {
				return f
			}
			var rej *webcontrol.RejectedError
			if errors.As(err, &rej) && strings.Contains(strings.ToLower(rej.Text), "password") {
				return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsLockPin, Message: "the box did not take the PIN; nothing was changed", Err: err}
			}
			if errors.As(err, &rej) && strings.Contains(strings.ToLower(rej.Text), "not configured") {
				return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsLockUnset, Message: "parental control is not set up on the box", Err: err}
			}
			return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsLockUndone, Message: "a lock did not go through as previewed; the channels changed so far were put back", Err: err}
		}
		done = append(done, ref)
	}
	a := h.access(ctx, true)
	for _, ref := range refs {
		if a.lockKnown && a.isLocked(ref) != lock {
			if f := undo(); f != nil {
				return f
			}
			return &plan.Failure{Status: http.StatusConflict, Code: CodeChannelsLockUndone, Message: "the box's block list differs from what was previewed; the channels changed were put back", Err: errors.New("lock state differs")}
		}
	}
	return nil
}
