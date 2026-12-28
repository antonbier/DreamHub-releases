package hubs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/backupcrypt"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/dashboard"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/peer"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// System is SystemHub: the change log, and backup/restore of DreamHub's own
// state (docs/archive/V1_PLAN.md, WP5). Device info and hub diagnostics are core
// endpoints (GET /api/v1/deviceinfo, /api/v1/hubs) the frontend already
// calls directly — nothing hub-specific to add for those.
type System struct {
	Store *store.Store
	// LibraryTable holds the media servers' credentials; their keys travel
	// in a sealed backup. Nil leaves them out.
	LibraryTable *instances.TableSource
	Settings     *settings.Service
	Dashboard    *dashboard.Service
	Plans        *plan.Service
	Now          func() time.Time
	// SelfTest is the box self-test (selftest.go); nil leaves it out.
	SelfTest *SelfTest
	// Sections are the optional, additional parts a backup can carry
	// beyond settings and the dashboard layout (docs/APPSHUB_PLAN.md,
	// App6, "backup is a general mechanism from the start") — AppsHub's
	// installed app configs is the first and so far only one. Nil or
	// empty: backups behave exactly as before App6.
	Sections []BackupSection
	// BackupDir is where "Save on the box" puts backup files (App15); empty
	// leaves that out and keeps the download.
	BackupDir string
	// Container: this installation is the container image (config.Container);
	// a restore then leaves out the settings that only mean something on a
	// box (receiverOnlyKeys).
	Container bool
	// TLS is the HTTPS port's certificate authority; a sealed backup may
	// carry it (docs/archive/PLAN_TAKEOVER.md, T3). Nil or empty: HTTPS is off and
	// the CA is neither offered nor restored.
	TLS *localca.Holder
	// Boxes and Peer reach the DreamHub on a paired box for "Take over
	// from the box" (system_takeover.go, T6); nil leaves the taking end
	// out. Publish raises the giving end's inbox entry (nil: none).
	Boxes   *boxes.Registry
	Peer    peer.Client
	Publish func(ctx context.Context, key string, params any)

	takeover takeoverState
}

// BackupSection is one extra, opt-in part of a backup file — a hub that
// has something worth backing up beyond settings implements this and is
// wired into System.Sections (app.go), rather than System growing
// hub-specific knowledge for each one.
type BackupSection interface {
	// ID is this section's own key in backupFile.Sections, and the
	// ?sections= query value that includes it.
	ID() string
	// Items lists what this section could include right now, each with
	// its own real size, so an admin sees what they're about to
	// download before they do — the plan's own "sensible default,
	// always visible, always changeable" rule, applied here too.
	Items(ctx context.Context) ([]BackupItem, error)
	// Export returns this section's payload for exactly itemIDs, or for
	// every default-included item if itemIDs is nil (the whole-section
	// "?sections=apps" case the UI uses today — see the plan's own
	// "default per app: configuration only" decision, which Items'
	// DefaultIncluded already reflects).
	Export(ctx context.Context, itemIDs []string) (json.RawMessage, error)
	// Restore writes back a previously exported payload. Called from
	// inside the overall restore plan's own Execute, strictly after
	// settings have already been written — a section can assume any
	// setting it might care about is already in its restored state.
	Restore(ctx context.Context, data json.RawMessage) error
}

// BackupItem is one thing a BackupSection could include.
type BackupItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	SizeBytes       int64  `json:"sizeBytes"`
	DefaultIncluded bool   `json:"defaultIncluded"`
}

func (h *System) section(id string) (BackupSection, bool) {
	for _, s := range h.Sections {
		if s.ID() == id {
			return s, true
		}
	}
	return nil, false
}

func (h *System) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Mount registers SystemHub's routes.
func (h *System) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/changes", h.changes)
	mux.HandleFunc("GET /api/v1/changes/calls", h.calls)
	mux.HandleFunc("GET /api/v1/system/backup", h.backup)
	mux.HandleFunc("POST /api/v1/system/backup", h.backupEncrypted)
	mux.HandleFunc("GET /api/v1/system/backup/sections", h.backupSections)
	mux.HandleFunc("POST /api/v1/system/backup/restore", h.planRestore)
	if h.BackupDir != "" {
		mux.HandleFunc("POST /api/v1/system/backup/save", h.saveBackup)
		mux.HandleFunc("GET /api/v1/system/backup/files", h.listBackups)
		mux.HandleFunc("GET /api/v1/system/backup/files/{name}", h.downloadBackup)
		mux.HandleFunc("DELETE /api/v1/system/backup/files/{name}", h.deleteBackup)
		mux.HandleFunc("POST /api/v1/system/backup/files/{name}/restore", h.planRestoreStored)
	}
	h.mountTakeover(mux)
	if h.SelfTest != nil {
		mux.HandleFunc("GET /api/v1/system/selftest", adminOnly(h.SelfTest.handleLast))
		mux.HandleFunc("POST /api/v1/system/selftest", adminOnly(h.SelfTest.handleRun))
		mux.HandleFunc("GET /api/v1/system/selftest/download", adminOnly(h.SelfTest.handleDownload))
	}
}

type changeView struct {
	ID     int64  `json:"id"`
	At     string `json:"at"` // UTC, RFC 3339
	UserID int64  `json:"userId,omitempty"`
	// UserName is the profile's name now; empty for the system's own
	// entries and for deleted profiles.
	UserName string `json:"userName,omitempty"`
	Action   string `json:"action"`
	Summary  string `json:"summary"`
	Detail   any    `json:"detail"`
}

func (h *System) changes(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	// ?user=<profile id>, or 0 for what DreamHub noticed itself.
	user := int64(-1)
	if v := r.URL.Query().Get("user"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "user must be a profile id, or 0 for the system")
			return
		}
		user = n
	}
	entries, err := h.Store.ChangesBy(r.Context(), limit, user)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load the change log")
		return
	}
	names := map[int64]string{}
	if users, err := h.Store.Users(r.Context()); err == nil {
		for _, u := range users {
			names[u.ID] = u.Name
		}
	}
	out := make([]changeView, 0, len(entries))
	for _, e := range entries {
		out = append(out, changeView{
			ID: e.ID, At: e.At.UTC().Format("2006-01-02T15:04:05Z"), UserID: e.UserID, UserName: names[e.UserID],
			Action: e.Action, Summary: e.Summary, Detail: e.Detail,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"changes": out})
}

type callView struct {
	ID         int64  `json:"id"`
	At         string `json:"at"`
	TokenID    int64  `json:"tokenId"`
	TokenName  string `json:"tokenName"`
	Capability string `json:"capability"`
	Kind       string `json:"kind"`
	Result     string `json:"result"`
	Code       string `json:"code,omitempty"`
	DurationMS int64  `json:"durationMs"`
}

// calls lists what assistant tokens called, newest first, without the
// content of any call (docs/assistant/CAPABILITIES_PLAN.md). ?token=<id>
// narrows it to one token.
func (h *System) calls(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	var token int64
	if v := r.URL.Query().Get("token"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "token must be a token id")
			return
		}
		token = n
	}
	calls, err := h.Store.Calls(r.Context(), token, limit)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not load the call log")
		return
	}
	out := make([]callView, 0, len(calls))
	for _, c := range calls {
		out = append(out, callView{ID: c.ID, At: c.At.UTC().Format("2006-01-02T15:04:05Z"), TokenID: c.TokenID, TokenName: c.TokenName,
			Capability: c.Capability, Kind: c.Kind, Result: c.Result, Code: c.Code, DurationMS: c.DurationMS})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"calls": out})
}

// backupVersion is the newest format this DreamHub reads. Version 2 adds
// the password-sealed file (docs/archive/PLAN_TAKEOVER.md, T2); a plain download is
// still written as plainBackupVersion, so an older DreamHub restores it.
const (
	backupVersion      = 2
	plainBackupVersion = 1
)

// backupFile is DreamHub's own state as one downloadable file: every
// customized, non-secret setting plus the dashboard layout. A plain file
// never carries secrets or passwords (docs/archive/V1_PLAN.md, WP5); only a
// file sealed with a password may (Encrypted, T2/T3).
type backupFile struct {
	Version    int              `json:"version"`
	ExportedAt string           `json:"exportedAt"`
	Settings   map[string]any   `json:"settings"`
	Dashboard  dashboard.Layout `json:"dashboard"`
	// Sections is App6's own addition — keyed by BackupSection.ID,
	// omitted entirely for a plain settings-only backup (an older file
	// without it restores exactly as it always did).
	Sections map[string]json.RawMessage `json:"sections,omitempty"`
	// Encrypted is set only on an uploaded or stored sealed file; it then
	// carries the whole backup and nothing above but Version and
	// ExportedAt is set.
	Encrypted *backupcrypt.Envelope `json:"encrypted,omitempty"`
	// Secrets is the secrets part (T3, system_secrets.go); only ever in the
	// file inside a seal.
	Secrets *backupSecrets `json:"secrets,omitempty"`

	// sealed records that the file was opened with a password, for the
	// change log.
	sealed bool
}

// sealedFile is a password-sealed backup as written: the envelope and
// nothing readable but when it was made.
type sealedFile struct {
	Version    int                  `json:"version"`
	ExportedAt string               `json:"exportedAt"`
	Encrypted  backupcrypt.Envelope `json:"encrypted"`
}

// backupPassword is the body of POST /api/v1/system/backup, of
// POST /api/v1/system/backup/save and of a stored file's restore. The
// password travels in a body only, never in a query string a log keeps.
type backupPassword struct {
	Password string `json:"password"`
}

// maxBackupUpload caps an uploaded backup. httpx's usual 64 KiB is too
// little once the file is sealed (base64 makes it a third larger).
const maxBackupUpload = 4 << 20

// decodeOptionalBody reads a small JSON body into dst; an empty body leaves
// dst as it is.
func decodeOptionalBody(r *http.Request, dst any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, httpx.MaxBodyBytes+1))
	if err != nil || len(raw) > httpx.MaxBodyBytes {
		return httpx.ErrInvalidBody
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.More() {
		return httpx.ErrInvalidBody
	}
	return nil
}

// seal turns a built backup into its sealed file; on a failure it has
// answered already. The inner file says version 2: T3's secrets only ever
// travel inside.
func (h *System) seal(w http.ResponseWriter, r *http.Request, out backupFile, password string) (sealedFile, bool) {
	out.Version = backupVersion
	plain, err := json.Marshal(out)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not write the backup")
		return sealedFile{}, false
	}
	env, err := backupcrypt.Seal(plain, password)
	if errors.Is(err, backupcrypt.ErrPasswordShort) {
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_short",
			"the backup password needs at least "+strconv.Itoa(backupcrypt.MinPasswordRunes)+" characters")
		return sealedFile{}, false
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not encrypt the backup")
		return sealedFile{}, false
	}
	return sealedFile{Version: backupVersion, ExportedAt: out.ExportedAt, Encrypted: env}, true
}

// openBackup checks a file read for a restore and, when it is sealed, opens
// it with password; on a failure it has answered already. A wrong password
// and a changed file get the same answer: AES-GCM cannot tell them apart,
// and the answer must not help guessing.
func (h *System) openBackup(w http.ResponseWriter, r *http.Request, in backupFile, password string) (backupFile, bool) {
	invalid := func() (backupFile, bool) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_backup", "not a DreamHub backup file, or from an incompatible version")
		return backupFile{}, false
	}
	if in.Version < plainBackupVersion || in.Version > backupVersion {
		return invalid()
	}
	if in.Encrypted == nil {
		if in.Secrets != nil {
			return invalid() // secrets never travel outside a seal
		}
		return in, true
	}
	if in.Version < 2 || in.Settings != nil || in.Sections != nil || in.Secrets != nil {
		return invalid()
	}
	if password == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_required", "this backup is encrypted; its password is needed")
		return backupFile{}, false
	}
	plain, err := backupcrypt.Open(*in.Encrypted, password)
	if errors.Is(err, backupcrypt.ErrWrongPassword) {
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_wrong", "the password does not open this backup")
		return backupFile{}, false
	}
	if err != nil {
		return invalid()
	}
	var inner backupFile
	if json.Unmarshal(plain, &inner) != nil || inner.Encrypted != nil ||
		inner.Version < plainBackupVersion || inner.Version > backupVersion {
		return invalid()
	}
	inner.sealed = true
	return inner, true
}

// backupSectionsView answers GET /api/v1/system/backup/sections: every
// registered section's own items, so the UI can show what's available
// and its size before the admin decides to include it.
func (h *System) backupSections(w http.ResponseWriter, r *http.Request) {
	type sectionView struct {
		ID    string       `json:"id"`
		Items []BackupItem `json:"items"`
	}
	out := make([]sectionView, 0, len(h.Sections))
	for _, s := range h.Sections {
		items, err := s.Items(r.Context())
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not list "+s.ID()+"'s backup items")
			return
		}
		out = append(out, sectionView{ID: s.ID(), Items: items})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sections": out})
}

func (h *System) backup(w http.ResponseWriter, r *http.Request) {
	out, ok := h.build(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="dreamhub-backup.json"`)
	httpx.WriteJSON(w, http.StatusOK, out)
}

// backupEncrypted answers POST /api/v1/system/backup: the same backup as the
// GET (the same ?sections=), sealed with the body's password.
//
// The body's "secrets" and "ca" put the secrets part and the CA into the
// sealed file (T3).
func (h *System) backupEncrypted(w http.ResponseWriter, r *http.Request) {
	var in backupSealOptions
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "expected {\"password\": …, \"secrets\": …, \"ca\": …}")
		return
	}
	out, ok := h.build(w, r)
	if !ok || !h.addSecrets(w, r, &out, in) {
		return
	}
	sealed, ok := h.seal(w, r, out, in.Password)
	if !ok {
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="dreamhub-backup.json"`)
	httpx.WriteJSON(w, http.StatusOK, sealed)
}

// build assembles the backup the request describes (settings, dashboard and
// the ?sections= asked for); on a failure it has answered already.
func (h *System) build(w http.ResponseWriter, r *http.Request) (backupFile, bool) {
	ctx := r.Context()
	u, _ := httpx.User(ctx)
	sections, err := h.Settings.View(ctx, u)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return backupFile{}, false
	}
	out := backupFile{Version: plainBackupVersion, ExportedAt: h.now().UTC().Format(time.RFC3339), Settings: map[string]any{}}
	for _, sec := range sections {
		for _, f := range sec.Fields {
			if f.Type == settings.TypeSecret || f.Type == settings.TypePassword || !f.HasValue {
				continue
			}
			out.Settings[f.Key] = f.Value
		}
	}
	layout, err := h.Dashboard.Get(ctx, u)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the dashboard")
		return backupFile{}, false
	}
	out.Dashboard = layout

	// ?sections=apps,otherSection — each named, registered section's own
	// default-included items (App6), or exactly the items listed in
	// ?items.<section>=id1,id2. An unknown name is ignored rather than
	// refused: a backup download must never fail outright over one bad
	// query value.
	if q := r.URL.Query().Get("sections"); q != "" {
		out.Sections = map[string]json.RawMessage{}
		for _, id := range strings.Split(q, ",") {
			sec, ok := h.section(strings.TrimSpace(id))
			if !ok {
				continue
			}
			var itemIDs []string
			if v, ok := r.URL.Query()["items."+sec.ID()]; ok {
				itemIDs = []string{}
				for _, part := range strings.Split(strings.Join(v, ","), ",") {
					if part = strings.TrimSpace(part); part != "" {
						itemIDs = append(itemIDs, part)
					}
				}
			}
			data, err := sec.Export(ctx, itemIDs)
			if err != nil {
				httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not export "+sec.ID())
				return backupFile{}, false
			}
			out.Sections[sec.ID()] = data
		}
	}

	return out, true
}

// sameJSON compares two decoded values by their JSON encoding, so a stored
// int64 and a float64 decoded from the uploaded file's JSON numbers compare
// equal when they represent the same value.
func sameJSON(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

// planRestore previews restoring a backup file: every setting and the
// dashboard layout it would actually change, following PRINCIPLES.md's
// preview-and-confirm — applying is the normal POST /api/v1/plans/{id}/apply.
//
// A sealed file brings its password in the same body, beside the file's own
// fields: {"version":2,"encrypted":{…},"password":"…"}.
func (h *System) planRestore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		backupFile
		Password string `json:"password"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBackupUpload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_backup", "not a DreamHub backup file, or from an incompatible version")
		return
	}
	file, ok := h.openBackup(w, r, in.backupFile, in.Password)
	if !ok {
		return
	}
	h.restorePlan(w, r, file)
}

// installationKeys are the settings that identify this one installation
// rather than describe the household's wishes: a second installation that
// took them over would share the push topic and Plex's client id with the
// first (docs/archive/PLAN_TAKEOVER.md, "The receiver keeps its own identity"). A
// restore keeps the receiver's own unless the request says
// ?replaceInstallation=true — "This installation replaces the other one".
var installationKeys = []string{connector.KeyPushTopic, connector.KeyPlexClientID}

// machineKeys are never taken from a backup: they record the state of the
// machine that wrote them (the boot the app autostart last ran for).
var machineKeys = []string{KeyAppsBootID}

// containerKeys mean nothing in the container image: which apps start with
// the box, and where on the box's disk new apps keep their data.
var containerKeys = []string{KeyAppsAutostart, KeyAppsStorageRoot}

// receiverOnlyKeys are the keys a restore onto this installation leaves out
// regardless of the request.
func (h *System) receiverOnlyKeys() map[string]bool {
	out := map[string]bool{}
	for _, k := range machineKeys {
		out[k] = true
	}
	if h.Container {
		for _, k := range containerKeys {
			out[k] = true
		}
	}
	return out
}

// restorePlan previews restoring in (uploaded, or read from BackupDir).
// Settings that identify this installation are kept unless the request asks
// ?replaceInstallation=true, and settings that mean nothing here are left
// out; the preview names both in its warnings, so nothing is skipped
// silently.
func (h *System) restorePlan(w http.ResponseWriter, r *http.Request, in backupFile) {
	ctx := r.Context()
	u, _ := httpx.User(ctx)
	replace := r.URL.Query().Get("replaceInstallation") == "true"
	identity := map[string]bool{}
	if !replace {
		for _, k := range installationKeys {
			identity[k] = true
		}
	}
	receiverOnly := h.receiverOnlyKeys()

	sections, err := h.Settings.View(ctx, u)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	fieldType := map[string]settings.Type{}
	currentValue := map[string]any{}
	for _, sec := range sections {
		for _, f := range sec.Fields {
			fieldType[f.Key] = f.Type
			currentValue[f.Key] = f.Value
		}
	}

	raw := map[string]json.RawMessage{}
	var changes []plan.Change
	var kept, dropped, unknown []string
	for key, val := range in.Settings {
		t, known := fieldType[key]
		if !known {
			unknown = append(unknown, key) // an older or newer DreamHub's setting
			continue
		}
		if t == settings.TypeSecret || t == settings.TypePassword {
			continue // a secret the backup never carried
		}
		if identity[key] || receiverOnly[key] {
			// Named only when it would have changed something: the same
			// value is no news either way.
			if !sameJSON(currentValue[key], val) {
				if identity[key] {
					kept = append(kept, key)
				} else {
					dropped = append(dropped, key)
				}
			}
			continue
		}
		if enc, err := json.Marshal(val); err == nil {
			raw[key] = enc
		}
		if !sameJSON(currentValue[key], val) {
			changes = append(changes, plan.Change{Type: "settings." + key, Before: currentValue[key], After: val})
		}
	}

	// A value the settings refuse is told now, not first when the whole
	// restore is applied (and then refused as a whole).
	var invalid []string
	if len(raw) > 0 {
		if err := h.Settings.Check(ctx, u, raw); err != nil {
			if ve, ok := settings.IsValidation(err); ok {
				for k := range ve.Fields {
					invalid = append(invalid, k)
				}
			}
		}
	}

	currentLayout, err := h.Dashboard.Get(ctx, u)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the dashboard")
		return
	}
	// A file with no dashboard part (an older one) leaves the start page as
	// it is; it does not clear it.
	dashboardChanged := in.Dashboard.Tiles != nil && !sameJSON(currentLayout, in.Dashboard)
	if dashboardChanged {
		changes = append(changes, plan.Change{Type: "dashboard", Before: currentLayout, After: in.Dashboard})
	}

	// App6: a section present in the uploaded file but not registered
	// here (an older DreamHub, or the owning feature removed) is simply
	// skipped — restoring settings must never fail over it.
	type pendingSection struct {
		sec  BackupSection
		data json.RawMessage
	}
	var pendingSections []pendingSection
	for id, data := range in.Sections {
		sec, ok := h.section(id)
		if !ok {
			continue
		}
		pendingSections = append(pendingSections, pendingSection{sec: sec, data: data})
		changes = append(changes, plan.Change{Type: "backup.section." + id, After: id})
	}

	// T3: the secrets part of a sealed file — names only in the preview.
	secretsPart, err := h.planSecrets(w, r, in.Secrets)
	if err != nil {
		return
	}
	changes = append(changes, secretsPart.changes...)

	var warnings []status.Problem
	if len(kept) > 0 {
		sort.Strings(kept)
		warnings = append(warnings, status.Problem{Code: "backup.kept", Params: map[string]any{"settings": kept}})
	}
	if len(dropped) > 0 {
		sort.Strings(dropped)
		warnings = append(warnings, status.Problem{Code: "backup.dropped", Params: map[string]any{"settings": dropped}})
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		warnings = append(warnings, status.Problem{Code: "backup.unknown", Params: map[string]any{"settings": unknown}})
	}
	if len(invalid) > 0 {
		sort.Strings(invalid)
		warnings = append(warnings, status.Problem{Code: "backup.invalid", Params: map[string]any{"settings": invalid}})
	}
	detail := map[string]any{"exportedAt": in.ExportedAt}
	if in.sealed {
		detail["encrypted"] = true
	}
	if replace {
		detail["replaceInstallation"] = true
	}
	if len(kept) > 0 {
		detail["kept"] = kept
	}
	if len(dropped) > 0 {
		detail["dropped"] = dropped
	}
	if secretsPart.detail != nil {
		detail["secrets"] = secretsPart.detail
	}
	warnings = append(warnings, secretsPart.warnings...)

	pl := h.Plans.Create(ctx, u, plan.Draft{
		Action:   "system.restore",
		Changes:  changes,
		Warnings: warnings,
		Summary:  "Restored DreamHub state from a backup file",
		Detail:   detail,
		Execute: func(ctx context.Context) error {
			secretsFailed := func(err error) error {
				var f *plan.Failure
				if errors.As(err, &f) {
					return f
				}
				return &plan.Failure{Status: http.StatusInternalServerError, Code: "secrets_restore_failed",
					Message: "restoring the secrets failed", Err: err}
			}
			// Secret settings and password hashes first: a login the
			// backup switches on validates only with its password.
			if secretsPart.settingsFirst != nil {
				if err := secretsPart.settingsFirst(ctx); err != nil {
					return secretsFailed(err)
				}
			}
			if len(raw) > 0 {
				if err := h.Settings.Update(ctx, u, raw); err != nil {
					if ve, ok := settings.IsValidation(err); ok {
						return &plan.Failure{Status: http.StatusBadRequest, Code: "restore_invalid",
							Message: "the backup contains settings that no longer validate", Details: ve.Fields}
					}
					return err
				}
			}
			if dashboardChanged {
				if _, err := h.Dashboard.Save(ctx, u, in.Dashboard); err != nil {
					return err
				}
			}
			// Profiles and IPTV logins before the sections: the
			// IPTV section finds profiles and providers by name and
			// address. The CA is the last of them.
			if secretsPart.execute != nil {
				if err := secretsPart.execute(ctx); err != nil {
					return secretsFailed(err)
				}
			}
			// Sections restore last, after settings are already in
			// effect (BackupSection's own doc comment: a section can
			// assume any setting it cares about is already restored).
			for _, p := range pendingSections {
				if err := p.sec.Restore(ctx, p.data); err != nil {
					return &plan.Failure{Status: http.StatusBadGateway, Code: "section_restore_failed",
						Message: "restoring " + p.sec.ID() + " failed", Err: err}
				}
			}
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}
