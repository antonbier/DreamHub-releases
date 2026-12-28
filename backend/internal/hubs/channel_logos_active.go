package hubs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// Pictures that reach the TV (docs/CHANNEL_PROGRESS.md, R5). The TV shows the
// picon set named in Gemini's gpsettings and finds a picture by the first ten
// fields of a channel's reference, not by name. So a picture chosen for a
// channel is also written into that set, under the name the TV looks for; the
// file that was there stays next to it ("….dhorig") and "back to automatic"
// puts it back. DreamHub's own copy (the logos folder) stays as before, and a
// small list (applied.json, in the logos folder) remembers what was written
// where, so a set that lost the files can be filled again.

// ActiveSet is the picon set the TV shows.
type ActiveSet struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Source string `json:"source"` // "gemini" (read from gpsettings), "standard" or "chosen"
}

// DefaultGPSettings is where the Gemini image keeps the choice.
const DefaultGPSettings = "/etc/enigma2/gpsettings"

// DefaultStandardPicons are enigma2's own picon folders.
var DefaultStandardPicons = []string{"/data/picon", "/usr/share/enigma2/picon", "/media/hdd/picon"}

const (
	geminiPiconKey = "config.gwidgets.picon_channel="
	origSuffix     = ".dhorig"
	ownNamespace   = "D1AB0000" // the namespace DreamHub gives an internet entry of its own
)

func hasPNGs(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".png") {
			return true
		}
	}
	return false
}

// activeSet works out which set the TV shows: Gemini's choice when it names a
// folder that exists, else the first standard folder with pictures, else the
// set chosen in DreamHub.
func (h *Channels) activeSet() (ActiveSet, bool) {
	path := h.GPSettings
	if path == "" {
		path = DefaultGPSettings
	}
	if b, err := os.ReadFile(path); err == nil && len(b) < 4<<20 {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), geminiPiconKey); ok {
				v = strings.TrimRight(strings.TrimSpace(v), "/")
				if fi, err := os.Stat(v); err == nil && fi.IsDir() && filepath.IsAbs(v) {
					return ActiveSet{Name: filepath.Base(v), Path: v, Source: "gemini"}, true
				}
			}
		}
	}
	std := h.StandardPicons
	if std == nil {
		std = DefaultStandardPicons
	}
	for _, d := range std {
		if hasPNGs(d) {
			return ActiveSet{Name: filepath.Base(d), Path: d, Source: "standard"}, true
		}
	}
	if chosen := preferredPicon(); chosen != "" {
		for _, s := range h.piconSets() {
			if s.Name == chosen {
				return ActiveSet{Name: s.Name, Path: s.Path, Source: "chosen"}, true
			}
		}
	}
	return ActiveSet{}, false
}

// onTheBox says whether DreamHub runs on the box whose set it writes into.
func (h *Channels) onTheBox(ctx context.Context) bool {
	return h.VavooHere == nil || h.VavooHere(ctx)
}

// activeFile is the file name the TV looks for: "1_" and fields 2 to 10 of the
// reference with the flags field 0 and upper-case hex; a DVB-T namespace
// (EEEExxxx) is EEEE0000.
func activeFile(ref string) (string, bool) {
	m := piconRef.FindString(ref)
	if m == "" {
		return "", false
	}
	f := strings.Split(strings.TrimSuffix(m, ":"), ":")
	for i := range f {
		f[i] = strings.ToUpper(f[i])
	}
	f[1] = "0"
	if len(f[6]) == 8 && strings.HasPrefix(f[6], "EEEE") {
		f[6] = "EEEE0000"
	}
	return "1_" + strings.Join(f[1:], "_") + ".png", true
}

// --- what was written where ---------------------------------------------------------

type appliedRec struct {
	Set  string `json:"set"`  // the set's folder
	File string `json:"file"` // the file name in it
	Orig bool   `json:"orig"` // the file that was there is kept as File + ".dhorig"
}

var appliedMu sync.Mutex

func appliedPath() string {
	if d := logoDirectory(); d != "" {
		return filepath.Join(d, "applied.json")
	}
	return ""
}

func loadApplied() map[string][]appliedRec {
	out := map[string][]appliedRec{}
	if p := appliedPath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &out)
		}
	}
	return out
}

func saveApplied(m map[string][]appliedRec) error {
	p := appliedPath()
	if p == "" {
		return os.ErrInvalid
	}
	b, _ := json.Marshal(m)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func writeFileAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dh-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeIntoSet puts the logo of key into the set under file. The file that was
// there is kept once as file + ".dhorig".
func writeIntoSet(set ActiveSet, key, file string, png []byte) error {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	target := filepath.Join(set.Path, file)
	if fi, err := os.Lstat(target); err == nil && !fi.Mode().IsRegular() {
		// Picon packs (the Merlin image) make a logo a link into a pool. DreamHub never replaces a link (wherever it points) or
		// anything else that is not a plain file: the atomic write would drop it, and a reset could not give it back safely.
		return fmt.Errorf("the picon %s is not a plain file (a link?): not replaced", file)
	}
	recs := loadApplied()
	idx := -1
	for i, r := range recs[key] {
		if r.Set == set.Path && r.File == file {
			idx = i
		}
	}
	rec := appliedRec{Set: set.Path, File: file}
	madeKept := false // this call made the kept copy (and so may take it away again)
	if idx >= 0 {
		rec = recs[key][idx]
	} else {
		if fi, err := os.Lstat(target + origSuffix); err == nil && fi.Mode().IsRegular() {
			rec.Orig = true // an earlier run kept it
		} else if fi, err := os.Lstat(target); err == nil && fi.Mode().IsRegular() {
			old, err := os.ReadFile(target)
			if err != nil {
				return err
			}
			if err := writeFileAtomic(target+origSuffix, old); err != nil {
				return err
			}
			rec.Orig = true
			madeKept = true
		}
	}
	// The record that says how to put the file back is saved before the file
	// is replaced: when it cannot be saved the TV's file is left as it was
	// (review finding F-032).
	if idx >= 0 {
		recs[key][idx] = rec
	} else {
		recs[key] = append(recs[key], rec)
	}
	if err := saveApplied(recs); err != nil {
		if madeKept {
			_ = os.Remove(target + origSuffix)
		}
		return err
	}
	return writeFileAtomic(target, png)
}

// restoreSets brings back what was in the sets before DreamHub wrote key's
// picture: the kept file, or no file when there was none. A step that fails
// keeps its record (and the kept file), so that a retry still knows what to put
// back; the first error is returned. Without it the record was dropped and the
// original could no longer be found (review finding F-003).
func restoreSets(key string) error {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	recs := loadApplied()
	var firstErr error
	var left []appliedRec
	fail := func(r appliedRec, err error) {
		left = append(left, r)
		if firstErr == nil {
			firstErr = err
		}
	}
	var kept []string // kept copies, taken away only once the record is saved
	for _, r := range recs[key] {
		target := filepath.Join(r.Set, r.File)
		if r.Orig {
			// The original is written back from the kept copy, and the copy
			// stays until the record is saved: a failed save leaves both, so
			// a retry still finds it (review finding F-028).
			orig, err := os.ReadFile(target + origSuffix)
			switch {
			case err == nil:
				if werr := writeFileAtomic(target, orig); werr != nil {
					fail(r, werr)
				} else {
					kept = append(kept, target+origSuffix)
				}
			case errors.Is(err, fs.ErrNotExist):
				// The kept file is gone: there is nothing to bring back, the
				// picture DreamHub wrote goes (the TV falls back to its own).
				if rerr := os.Remove(target); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
					fail(r, rerr)
				}
			default:
				fail(r, err)
			}
			continue
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fail(r, err)
		}
	}
	if _, had := recs[key]; had {
		if len(left) == 0 {
			delete(recs, key)
		} else {
			recs[key] = left
		}
		if err := saveApplied(recs); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return firstErr
		}
	}
	for _, k := range kept {
		_ = os.Remove(k)
	}
	return firstErr
}

// forgetApplied drops what is remembered under key (the files stay where they are).
func forgetApplied(key string) {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	recs := loadApplied()
	if _, had := recs[key]; had {
		delete(recs, key)
		_ = saveApplied(recs)
	}
}

// --- identity ------------------------------------------------------------------------

// identityOf says whose picture a reference's file name is: "tuner" (a channel
// of the box, its own), "own" (an internet entry with an identity nobody else
// has), "twin" (an internet entry that carries a channel's identity, so it
// shows that channel's picture and guide) or "shared" (no identity: every such
// entry has the same ten fields, so one picture would be everybody's).
func (h *Channels) identityOf(ctx context.Context, ref string) string {
	p, ok := splitEntry(ref)
	if !ok || entryKind(ref) == "tuner" {
		return "tuner"
	}
	if strings.EqualFold(p.ident[6], ownNamespace) {
		return "own"
	}
	k, has := identKey(ref)
	if !has {
		return "shared"
	}
	if _, byKey, err := h.twinServices(ctx); err == nil {
		if _, twin := identIndex(byKey)[k]; twin {
			return "twin"
		}
	}
	return "own"
}

// applyLogo writes the logo of ref into the active set and says what
// happened: "written", "remote" (DreamHub is not on the box, or no set is
// active), "shared" or "twin" (see identityOf: nothing written), "failed".
func (h *Channels) applyLogo(ctx context.Context, ref string) (result string, set string) {
	file, ok := activeFile(ref)
	png, have := readLogoOverride(ref)
	if !ok || !have {
		return "failed", ""
	}
	as, active := h.activeSet()
	if !active || !h.onTheBox(ctx) {
		return "remote", ""
	}
	switch h.identityOf(ctx, ref) {
	case "shared":
		return "shared", as.Name
	case "twin":
		return "twin", as.Name
	}
	if err := writeIntoSet(as, logoKey(ref), file, png); err != nil {
		return "failed", as.Name
	}
	return "written", as.Name
}

// migrateLogo moves the logo of an entry whose reference changed (it got an
// identity of its own) and writes it into the active set.
func (h *Channels) migrateLogo(ctx context.Context, oldRef, newRef string) {
	oldKey, newKey := logoKey(oldRef), logoKey(newRef)
	if dir := logoDirectory(); dir != "" && oldKey != "" && newKey != "" && oldKey != newKey {
		if err := os.Rename(filepath.Join(dir, oldKey+".png"), filepath.Join(dir, newKey+".png")); err != nil {
			return
		}
		forgetApplied(oldKey)
	}
	h.applyLogo(ctx, newRef)
}

// --- handlers ---------------------------------------------------------------------------

// activeView answers GET /api/v1/channels/logo/active: the set the TV shows,
// whether DreamHub can write into it, and how many of its pictures the set
// lost.
func (h *Channels) activeView(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"set": nil, "local": false, "applied": 0, "missing": 0}
	as, ok := h.activeSet()
	if ok {
		out["set"] = as
		out["local"] = h.onTheBox(r.Context())
	}
	applied, missing := 0, 0
	appliedMu.Lock()
	recs := loadApplied()
	appliedMu.Unlock()
	keys := make([]string, 0, len(recs))
	for k := range recs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !hasLogoKey(k) {
			continue
		}
		applied++
		if !ok {
			continue
		}
		if !recHasFile(recs[k], as) {
			missing++
		}
	}
	out["applied"], out["missing"] = applied, missing
	httpx.WriteJSON(w, http.StatusOK, out)
}

func hasLogoKey(key string) bool {
	dir := logoDirectory()
	if dir == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, key+".png"))
	return err == nil && fi.Mode().IsRegular()
}

// recHasFile: one of the records is a file in the active set that exists.
func recHasFile(recs []appliedRec, as ActiveSet) bool {
	for _, r := range recs {
		if r.Set != as.Path {
			continue
		}
		if fi, err := os.Stat(filepath.Join(r.Set, r.File)); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
			return true
		}
	}
	return false
}

// reapplyLogos answers POST /api/v1/channels/logo/reapply: write the pictures
// the active set lost (or has another file for) into it again.
func (h *Channels) reapplyLogos(w http.ResponseWriter, r *http.Request) {
	as, ok := h.activeSet()
	if !ok || !h.onTheBox(r.Context()) {
		httpx.WriteError(w, r, http.StatusConflict, "logos_no_set", "there is no picon set DreamHub can write into")
		return
	}
	appliedMu.Lock()
	recs := loadApplied()
	appliedMu.Unlock()
	written := 0
	for key, rs := range recs {
		if len(rs) == 0 || !hasLogoKey(key) {
			continue
		}
		png, err := os.ReadFile(filepath.Join(logoDirectory(), key+".png"))
		if err != nil {
			continue
		}
		file := rs[0].File
		if fi, err := os.Lstat(filepath.Join(as.Path, file)); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxPiconBytes {
			// a link or something odd is not read here (a recording behind a link, a pipe); writeIntoSet refuses a link
		} else if cur, err := os.ReadFile(filepath.Join(as.Path, file)); err == nil && bytes.Equal(cur, png) {
			continue
		}
		if writeIntoSet(as, key, file, png) == nil {
			written++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"written": written, "set": as.Name})
}

// newIdentity is the identity DreamHub gives an internet entry of its own:
// "<type>:0:1:<SID>:<TSID>:<ONID>:D1AB0000:0:0:0", SID and TSID from a hash of
// the stream address (with a counter when the pair is taken), never one
// that is in use in any bouquet or in lamedb. It is made once; a later change
// of the address leaves it alone.
func newIdentity(typ, addr string, used map[string]bool) []string {
	for salt := 0; ; salt++ {
		sum := stripUserinfo(addr) + "\x00" + strconv.Itoa(salt)
		h := sha256.Sum256([]byte(sum))
		sid := uint16(h[0])<<8 | uint16(h[1])
		tsid := uint16(h[2])<<8 | uint16(h[3])
		if sid == 0 || tsid == 0 {
			continue
		}
		ident := []string{typ, "0", "1", strconv.FormatUint(uint64(sid), 16), strconv.FormatUint(uint64(tsid), 16), "1", ownNamespace, "0", "0", "0"}
		k := strings.ToLower(strings.Join(ident[3:7], ":"))
		if !used[k] {
			used[k] = true
			for i := 3; i < 6; i++ {
				ident[i] = strings.ToUpper(ident[i])
			}
			return ident
		}
	}
}

// usedIdentities lists the "sid:tsid:onid:ns" keys (lower case hex, as identKey
// writes them) of every entry of every bouquet and every service of the box.
func usedIdentities(bq *bouquetLists, byKey map[string]twinService) map[string]bool {
	used := map[string]bool{}
	for _, list := range bq.list {
		for _, s := range list {
			if k, ok := identKey(s.ServiceReference); ok {
				used[k] = true
			}
		}
	}
	for _, s := range byKey {
		if k, ok := identKey(s.ref); ok {
			used[k] = true
		}
	}
	return used
}
