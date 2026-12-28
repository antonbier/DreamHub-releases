package hubs

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/backupcrypt"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/peer"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// This file is "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6), both
// ends of it:
//
//   - On the box (the giving end), a paired hub's peer token asks for the
//     backup (POST /api/v1/peer/takeover). The request waits, once and for
//     peer.TakeoverLife, for an administrator signed in on the box: the
//     inbox entry leads to Settings → System, where the plan lists what
//     would leave (names only) and applying it builds and seals the file.
//     The hub then fetches it once (GET /api/v1/peer/takeover/{id}). The
//     peer token alone never gets a secret: building the file is the
//     confirming person's request, not the token's.
//   - On the hub (the taking end), Settings → System starts the request
//     with the password, waits for the box's confirmation and shows the
//     normal restore preview of the fetched file.

// TakeoverNotice is the inbox entry a request raises on the box; params id,
// hub (the peer token's name), address (where the request came from).
const TakeoverNotice = "takeover.requested"

// takeoverKeep is how long the hub keeps a fetched file for the preview
// (the "replaces the other one" tick plans again from the same file).
const takeoverKeep = 30 * time.Minute

// takeoverState is both ends' memory. Nothing of it is stored: a restart
// ends every request, and the password lives only here, only until the file
// is sealed.
type takeoverState struct {
	mu sync.Mutex
	// The giving end: the one-time key for the next request's password, and
	// the one request there is.
	key      *ecdh.PrivateKey
	keyToken int64
	keyUntil time.Time
	in       *takeoverIn
	// The taking end: the request this installation made.
	out *takeoverOut
}

type takeoverIn struct {
	id       string
	tokenID  int64
	hub      string
	address  string
	secrets  bool
	ca       bool
	password string // until the file is sealed
	sealed   bool   // asked with a password
	created  time.Time
	expires  time.Time
	state    string // pending, ready, declined
	file     json.RawMessage
}

type takeoverOut struct {
	id      string
	box     string
	expires time.Time
	file    json.RawMessage // once fetched
}

const (
	takeoverStatePending  = "pending"
	takeoverStateReady    = "ready"
	takeoverStateDeclined = "declined"
)

func newTakeoverID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *System) mountTakeover(mux httpx.Mux) {
	// The giving end; a paired hub's peer token.
	mux.HandleFunc("POST /api/v1/peer/takeover/key", h.takeoverKey)
	mux.HandleFunc("POST /api/v1/peer/takeover", h.takeoverRequest)
	mux.HandleFunc("GET /api/v1/peer/takeover/{id}", h.takeoverFetch)
	mux.HandleFunc("DELETE /api/v1/peer/takeover/{id}", h.takeoverWithdraw)
	// The giving end; the administrator on the box.
	mux.HandleFunc("GET /api/v1/system/takeover/incoming", h.takeoverIncoming)
	mux.HandleFunc("POST /api/v1/system/takeover/incoming/{id}/plan", h.takeoverConfirmPlan)
	mux.HandleFunc("DELETE /api/v1/system/takeover/incoming/{id}", h.takeoverDecline)
	// The taking end.
	if h.Boxes != nil && h.Peer != nil {
		mux.HandleFunc("POST /api/v1/system/takeover", h.takeoverStart)
		mux.HandleFunc("POST /api/v1/system/takeover/{id}/restore", h.takeoverRestore)
		mux.HandleFunc("DELETE /api/v1/system/takeover/{id}", h.takeoverCancel)
	}
}

// --- the giving end ------------------------------------------------------

// peerOnly answers for a request that is not a token's: the peer routes are
// for the paired hub, not for a browser.
func peerOnly(w http.ResponseWriter, r *http.Request) bool {
	if httpx.TokenKind(r.Context()) == "" {
		httpx.WriteError(w, r, http.StatusForbidden, "takeover_token_only", "only a paired DreamHub asks for a takeover")
		return false
	}
	return true
}

// expireLocked forgets a request whose time is up.
func (s *takeoverState) expireLocked(now time.Time) {
	if s.in != nil && !now.Before(s.in.expires) {
		s.in = nil
	}
	if s.key != nil && !now.Before(s.keyUntil) {
		s.key = nil
	}
	if s.out != nil && s.out.file == nil && !now.Before(s.out.expires) {
		s.out = nil
	}
	if s.out != nil && s.out.file != nil && !now.Before(s.out.expires.Add(takeoverKeep)) {
		s.out = nil
	}
}

// takeoverKey hands out a fresh one-time key for the next request's
// password; a second key replaces the first.
func (h *System) takeoverKey(w http.ResponseWriter, r *http.Request) {
	if !peerOnly(w, r) {
		return
	}
	k, err := peer.NewTakeoverKey()
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not make a key")
		return
	}
	s := &h.takeover
	s.mu.Lock()
	s.key, s.keyToken, s.keyUntil = k, httpx.TokenID(r.Context()), h.now().Add(peer.TakeoverLife)
	s.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, peer.TakeoverKey{PublicKey: k.PublicKey().Bytes()})
}

// clientAddress is the address a request came from, without the port.
func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// takeoverRequest stores the request (replacing an older one) and raises
// the inbox entry for the box's administrators.
func (h *System) takeoverRequest(w http.ResponseWriter, r *http.Request) {
	if !peerOnly(w, r) {
		return
	}
	var in peer.TakeoverRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"secrets", "ca", "password"}`)
		return
	}
	ctx := r.Context()
	tokenID := httpx.TokenID(ctx)
	s := &h.takeover
	var password string
	if in.Password != nil {
		s.mu.Lock()
		s.expireLocked(h.now())
		key := s.key
		if s.keyToken != tokenID {
			key = nil
		}
		s.key = nil // good once
		s.mu.Unlock()
		if key == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "takeover_key_missing", "ask for a key first")
			return
		}
		pw, err := peer.OpenPassword(key, *in.Password)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "takeover_password_unreadable", "the sealed password does not open")
			return
		}
		password = pw
	}
	switch {
	case (in.Secrets || in.CA) && password == "":
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_required", "secrets only leave in a file sealed with a password")
		return
	case password != "" && utf8.RuneCountInString(password) < backupcrypt.MinPasswordRunes:
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_short", "the backup password is too short")
		return
	case in.CA && h.TLS.Get() == nil:
		httpx.WriteError(w, r, http.StatusConflict, "backup_ca_unavailable", "this installation has no certificate authority (HTTPS is off)")
		return
	}

	hubName := "DreamHub"
	if u, ok := httpx.User(ctx); ok && h.Store != nil {
		if tokens, err := h.Store.APITokens(ctx, u.ID); err == nil {
			for _, t := range tokens {
				if t.ID == tokenID {
					hubName = t.Name
				}
			}
		}
	}
	now := h.now()
	req := &takeoverIn{
		id: newTakeoverID(), tokenID: tokenID, hub: hubName, address: clientAddress(r),
		secrets: in.Secrets, ca: in.CA, password: password, sealed: password != "",
		created: now, expires: now.Add(peer.TakeoverLife), state: takeoverStatePending,
	}
	s.mu.Lock()
	s.in = req
	s.mu.Unlock()

	if u, ok := httpx.User(ctx); ok {
		h.logChange(ctx, u.ID, "takeover.request", "A paired DreamHub asked to take over this installation", map[string]any{
			"hub": req.hub, "address": req.address, "secrets": req.secrets, "ca": req.ca, "encrypted": password != "",
		})
	}
	if h.Publish != nil {
		h.Publish(ctx, TakeoverNotice, map[string]any{"id": req.id, "hub": req.hub, "address": req.address})
	}
	httpx.WriteJSON(w, http.StatusOK, peer.TakeoverTicket{ID: req.id, ExpiresAt: req.expires.UTC()})
}

func (h *System) logChange(ctx context.Context, userID int64, action, summary string, detail any) {
	if h.Store == nil {
		return
	}
	b, _ := json.Marshal(detail)
	_ = h.Store.AppendChange(ctx, store.ChangeEntry{UserID: userID, Action: action, Summary: summary, Detail: b})
}

// ownRequestLocked is the request id if it belongs to the asking token.
func (s *takeoverState) ownRequestLocked(id string, tokenID int64) *takeoverIn {
	if s.in == nil || s.in.id != id || s.in.tokenID != tokenID {
		return nil
	}
	return s.in
}

func takeoverNotFound(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, http.StatusNotFound, "takeover_not_found", "no such takeover request (expired, fetched or cancelled)")
}

// takeoverFetch answers the paired hub: still pending (202), declined, or
// the file — once; then the request is forgotten.
func (h *System) takeoverFetch(w http.ResponseWriter, r *http.Request) {
	if !peerOnly(w, r) {
		return
	}
	s := &h.takeover
	s.mu.Lock()
	s.expireLocked(h.now())
	req := s.ownRequestLocked(r.PathValue("id"), httpx.TokenID(r.Context()))
	if req == nil {
		s.mu.Unlock()
		takeoverNotFound(w, r)
		return
	}
	switch req.state {
	case takeoverStatePending:
		exp := req.expires
		s.mu.Unlock()
		httpx.WriteJSON(w, http.StatusAccepted, peer.TakeoverState{State: peer.TakeoverPending, ExpiresAt: exp.UTC()})
	case takeoverStateDeclined:
		s.in = nil
		s.mu.Unlock()
		httpx.WriteError(w, r, http.StatusForbidden, "takeover_declined", "the box's administrator declined the takeover")
	default:
		file := req.file
		s.in = nil
		s.mu.Unlock()
		if u, ok := httpx.User(r.Context()); ok {
			h.logChange(r.Context(), u.ID, "takeover.fetch", "The paired DreamHub fetched the confirmed backup", map[string]any{"hub": req.hub, "address": clientAddress(r)})
		}
		httpx.WriteJSON(w, http.StatusOK, peer.TakeoverState{State: peer.TakeoverReady, File: file})
	}
}

// takeoverWithdraw: the hub takes its request back.
func (h *System) takeoverWithdraw(w http.ResponseWriter, r *http.Request) {
	if !peerOnly(w, r) {
		return
	}
	s := &h.takeover
	s.mu.Lock()
	if s.ownRequestLocked(r.PathValue("id"), httpx.TokenID(r.Context())) != nil {
		s.in = nil
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// takeoverIncomingView is the request as the box's administrator sees it.
type takeoverIncomingView struct {
	ID        string    `json:"id"`
	Hub       string    `json:"hub"`
	Address   string    `json:"address"`
	Secrets   bool      `json:"secrets"`
	CA        bool      `json:"ca"`
	Encrypted bool      `json:"encrypted"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (h *System) takeoverIncoming(w http.ResponseWriter, r *http.Request) {
	s := &h.takeover
	s.mu.Lock()
	s.expireLocked(h.now())
	var out *takeoverIncomingView
	if req := s.in; req != nil && req.state != takeoverStateDeclined {
		out = &takeoverIncomingView{ID: req.id, Hub: req.hub, Address: req.address, Secrets: req.secrets, CA: req.ca,
			Encrypted: req.sealed, State: req.state,
			CreatedAt: req.created.UTC(), ExpiresAt: req.expires.UTC()}
	}
	s.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"request": out})
}

// signedInOnly: confirming or declining is a person's, never a token's — the
// paired hub's peer token has an administrator's rights.
func signedInOnly(w http.ResponseWriter, r *http.Request) bool {
	if httpx.TokenKind(r.Context()) != "" {
		httpx.WriteError(w, r, http.StatusForbidden, "takeover_confirm_profile", "a takeover is confirmed by a person signed in on this box")
		return false
	}
	return true
}

// pendingLocked is request id if it still waits for an answer.
func (s *takeoverState) pendingLocked(id string) *takeoverIn {
	if s.in == nil || s.in.id != id || s.in.state != takeoverStatePending {
		return nil
	}
	return s.in
}

// takeoverConfirmPlan builds the file the request asks for — every backup
// section, and the secrets part and the CA as asked — and previews what
// would leave, by name. Applying it hands the file to the request.
func (h *System) takeoverConfirmPlan(w http.ResponseWriter, r *http.Request) {
	if !signedInOnly(w, r) {
		return
	}
	id := r.PathValue("id")
	s := &h.takeover
	s.mu.Lock()
	s.expireLocked(h.now())
	req := s.pendingLocked(id)
	var snap takeoverIn
	if req != nil {
		snap = *req
	}
	s.mu.Unlock()
	if req == nil {
		takeoverNotFound(w, r)
		return
	}

	var ids []string
	for _, sec := range h.Sections {
		ids = append(ids, sec.ID())
	}
	file, out, leftOut, ok := h.buildTakeover(w, r, snap, ids)
	if !ok {
		return
	}

	changes := []plan.Change{{Type: "takeover.to", After: map[string]string{"hub": snap.hub, "address": snap.address}}}
	if n := len(out.Settings); n > 0 {
		changes = append(changes, plan.Change{Type: "takeover.settings", After: n})
	}
	changes = append(changes, plan.Change{Type: "takeover.dashboard"})
	secIDs := make([]string, 0, len(out.Sections))
	for sid := range out.Sections {
		secIDs = append(secIDs, sid)
	}
	sort.Strings(secIDs)
	for _, sid := range secIDs {
		changes = append(changes, plan.Change{Type: "takeover.section." + sid})
	}
	names := secretNames(out.Secrets)
	for _, k := range names.settings {
		changes = append(changes, plan.Change{Type: "takeover.secret." + k})
	}
	for _, p := range names.profiles {
		changes = append(changes, plan.Change{Type: "takeover.profile", After: p})
	}
	for _, l := range names.iptv {
		changes = append(changes, plan.Change{Type: "takeover.iptv", After: l})
	}
	for _, n := range names.library {
		changes = append(changes, plan.Change{Type: "takeover.library", After: n})
	}
	if names.ca {
		changes = append(changes, plan.Change{Type: "takeover.ca"})
	}
	var warnings []status.Problem
	if leftOut {
		warnings = append(warnings, status.Problem{Code: "takeover.appsLeftOut"})
	}
	if names.ca {
		warnings = append(warnings, status.Problem{Code: "takeover.caLeaves"})
	}

	detail := map[string]any{"hub": snap.hub, "address": snap.address, "encrypted": snap.sealed, "sections": secIDs}
	if len(names.settings) > 0 {
		detail["secrets"] = names.settings
	}
	if len(names.profiles) > 0 {
		detail["profiles"] = names.profiles
	}
	if len(names.iptv) > 0 {
		iptv := make([]string, len(names.iptv))
		for i, l := range names.iptv {
			iptv[i] = l["name"]
		}
		detail["iptv"] = iptv
	}
	if len(names.library) > 0 {
		detail["library"] = names.library
	}
	if names.ca {
		detail["ca"] = true
	}
	u, _ := httpx.User(r.Context())
	pl := h.Plans.Create(r.Context(), u, plan.Draft{
		Action:   "system.takeover",
		Changes:  changes,
		Warnings: warnings,
		Summary:  "Handed this installation's backup to " + snap.hub + " for a takeover",
		Detail:   detail,
		Execute: func(ctx context.Context) error {
			if httpx.TokenKind(ctx) != "" {
				return &plan.Failure{Status: http.StatusForbidden, Code: "takeover_confirm_profile", Message: "a takeover is confirmed by a person signed in on this box"}
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.expireLocked(h.now())
			req := s.pendingLocked(id)
			if req == nil {
				return &plan.Failure{Status: http.StatusConflict, Code: "takeover_not_found", Message: "the takeover request is gone (expired or replaced)"}
			}
			req.state, req.file, req.password = takeoverStateReady, file, ""
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

// buildTakeover builds the file for req: sealed with its password, or plain
// (no secret in it) without one. A file too big to carry leaves the apps'
// folders out (leftOut); the list of apps still comes along.
func (h *System) buildTakeover(w http.ResponseWriter, r *http.Request, req takeoverIn, ids []string) (json.RawMessage, backupFile, bool, bool) {
	leftOut := false
	for {
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.RawQuery = url.Values{"sections": {strings.Join(ids, ",")}}.Encode()
		r2.URL = &u
		out, ok := h.build(w, r2)
		if !ok {
			return nil, backupFile{}, false, false
		}
		if !h.addSecrets(w, r2, &out, backupSealOptions{Password: req.password, Secrets: req.secrets, CA: req.ca}) {
			return nil, backupFile{}, false, false
		}
		var file []byte
		var err error
		if req.password != "" {
			sealed, ok := h.seal(w, r2, out, req.password)
			if !ok {
				return nil, backupFile{}, false, false
			}
			file, err = json.Marshal(sealed)
		} else {
			file, err = json.Marshal(out)
		}
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not write the backup")
			return nil, backupFile{}, false, false
		}
		if len(file) <= maxBackupUpload {
			return file, out, leftOut, true
		}
		if leftOut || !containsString(ids, "apps") {
			httpx.WriteError(w, r, http.StatusConflict, "takeover_too_big", "the backup is too big to hand over this way; save it on the box and carry the file")
			return nil, backupFile{}, false, false
		}
		ids = removeString(ids, "apps")
		leftOut = true
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func removeString(list []string, s string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}

type takeoverNames struct {
	settings []string
	profiles []string
	iptv     []map[string]string
	library  []string
	ca       bool
}

// secretNames lists what the secrets part carries, by name — never a value.
func secretNames(sec *backupSecrets) takeoverNames {
	var out takeoverNames
	if sec == nil {
		return out
	}
	for k := range sec.Settings {
		out.settings = append(out.settings, k)
	}
	for k := range sec.Passwords {
		out.settings = append(out.settings, k)
	}
	sort.Strings(out.settings)
	for _, p := range sec.Profiles {
		out.profiles = append(out.profiles, p.Name)
	}
	for _, l := range sec.IPTV {
		out.iptv = append(out.iptv, map[string]string{"name": l.Name, "address": l.DisplayURL})
	}
	for _, l := range sec.Library {
		out.library = append(out.library, l.Name)
	}
	out.ca = sec.CA != nil
	return out
}

// takeoverDecline: the box's administrator says no; the hub learns it on
// its next fetch.
func (h *System) takeoverDecline(w http.ResponseWriter, r *http.Request) {
	if !signedInOnly(w, r) {
		return
	}
	s := &h.takeover
	s.mu.Lock()
	s.expireLocked(h.now())
	req := s.pendingLocked(r.PathValue("id"))
	var hub, address string
	if req != nil {
		req.state, req.password = takeoverStateDeclined, ""
		hub, address = req.hub, req.address
	}
	s.mu.Unlock()
	if req == nil {
		takeoverNotFound(w, r)
		return
	}
	if u, ok := httpx.User(r.Context()); ok {
		h.logChange(r.Context(), u.ID, "takeover.decline", "Declined a takeover by "+hub, map[string]any{"hub": hub, "address": address})
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- the taking end ------------------------------------------------------

// takeoverStartInput is the body of POST /api/v1/system/takeover.
type takeoverStartInput struct {
	Box      string `json:"box"`
	Password string `json:"password"`
	Secrets  bool   `json:"secrets"`
	CA       bool   `json:"ca"`
}

// takeoverBox is the paired box id names; on a failure it has answered.
func (h *System) takeoverBox(w http.ResponseWriter, r *http.Request, id string) (boxes.Entry, bool) {
	e, ok := h.Boxes.Get(id)
	if !ok || !e.Paired() || e.PeerURL == "" {
		httpx.WriteError(w, r, http.StatusConflict, "takeover_not_paired", "that box is not paired with this DreamHub")
		return boxes.Entry{}, false
	}
	return e, true
}

// writePeerError answers for a failed call to the box.
func writePeerError(w http.ResponseWriter, r *http.Request, err error) {
	var re *peer.RemoteError
	switch {
	case errors.As(err, &re):
		httpx.WriteError(w, r, re.Status, re.Code, "the box refused the takeover")
	case errors.Is(err, peer.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusBadGateway, "takeover_unreachable", "the box's DreamHub does not answer")
	case errors.Is(err, peer.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusConflict, "takeover_revoked", "the box no longer accepts this DreamHub's pairing")
	case errors.Is(err, peer.ErrTakeoverDeclined):
		httpx.WriteError(w, r, http.StatusConflict, "takeover_declined", "the box's administrator declined the takeover")
	case errors.Is(err, peer.ErrTakeoverGone):
		httpx.WriteError(w, r, http.StatusGone, "takeover_expired", "the takeover request expired or was answered already")
	default:
		httpx.WriteError(w, r, http.StatusConflict, "takeover_box_too_old", "the DreamHub on the box is too old for a takeover")
	}
}

// takeoverStart asks the paired box for its backup. The password is sealed
// to a key of the box's for this one request (peer.SealPassword).
func (h *System) takeoverStart(w http.ResponseWriter, r *http.Request) {
	var in takeoverStartInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"box", "password", "secrets", "ca"}`)
		return
	}
	switch {
	case (in.Secrets || in.CA) && in.Password == "":
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_required", "secrets only leave in a file sealed with a password")
		return
	case in.Password != "" && utf8.RuneCountInString(in.Password) < backupcrypt.MinPasswordRunes:
		httpx.WriteError(w, r, http.StatusBadRequest, "backup_password_short", "the backup password is too short")
		return
	}
	e, ok := h.takeoverBox(w, r, in.Box)
	if !ok {
		return
	}
	ctx := r.Context()
	info, err := h.Peer.Info(ctx, e.PeerURL)
	if err != nil {
		writePeerError(w, r, err)
		return
	}
	if info.API < peer.TakeoverAPILevel {
		writePeerError(w, r, peer.ErrNoPeer)
		return
	}
	req := peer.TakeoverRequest{Secrets: in.Secrets, CA: in.CA}
	if in.Password != "" {
		key, err := h.Peer.TakeoverKey(ctx, e.PeerURL, e.PeerToken)
		if err != nil {
			writePeerError(w, r, err)
			return
		}
		sp, err := peer.SealPassword(key.PublicKey, in.Password)
		if err != nil {
			writePeerError(w, r, peer.ErrNoPeer)
			return
		}
		req.Password = &sp
	}
	ticket, err := h.Peer.RequestTakeover(ctx, e.PeerURL, e.PeerToken, req)
	if err != nil {
		writePeerError(w, r, err)
		return
	}
	s := &h.takeover
	s.mu.Lock()
	s.out = &takeoverOut{id: ticket.ID, box: e.ID, expires: h.now().Add(peer.TakeoverLife)}
	s.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": ticket.ID, "box": e.ID, "expiresAt": ticket.ExpiresAt})
}

// takeoverRestore fetches the file once the box has confirmed (202 while it
// has not) and previews restoring it, exactly as an uploaded file: the body
// carries the password, the query ?replaceInstallation=true.
func (h *System) takeoverRestore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := decodeOptionalBody(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"password"}`)
		return
	}
	id := r.PathValue("id")
	s := &h.takeover
	s.mu.Lock()
	s.expireLocked(h.now())
	out := s.out
	var snap takeoverOut
	if out != nil && out.id == id {
		snap = *out
	}
	s.mu.Unlock()
	if snap.id == "" {
		httpx.WriteError(w, r, http.StatusGone, "takeover_expired", "the takeover request expired or was answered already")
		return
	}
	file := snap.file
	if file == nil {
		e, ok := h.takeoverBox(w, r, snap.box)
		if !ok {
			return
		}
		st, err := h.Peer.FetchTakeover(r.Context(), e.PeerURL, e.PeerToken, id)
		if errors.Is(err, peer.ErrTakeoverPending) {
			httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"state": peer.TakeoverPending, "expiresAt": snap.expires.UTC()})
			return
		}
		if err != nil {
			if !errors.Is(err, peer.ErrUnreachable) {
				h.forgetTakeoverOut(id)
			}
			writePeerError(w, r, err)
			return
		}
		file = st.File
		s.mu.Lock()
		if s.out != nil && s.out.id == id {
			s.out.file = file
		}
		s.mu.Unlock()
	}
	var bf backupFile
	if json.Unmarshal(file, &bf) != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_backup", "not a DreamHub backup file, or from an incompatible version")
		return
	}
	opened, ok := h.openBackup(w, r, bf, in.Password)
	if !ok {
		return
	}
	h.restorePlan(w, r, opened)
}

func (h *System) forgetTakeoverOut(id string) {
	s := &h.takeover
	s.mu.Lock()
	if s.out != nil && s.out.id == id {
		s.out = nil
	}
	s.mu.Unlock()
}

// takeoverCancel ends this installation's request, on the box too when the
// file has not been fetched yet.
func (h *System) takeoverCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s := &h.takeover
	s.mu.Lock()
	out := s.out
	if out != nil && out.id == id {
		s.out = nil
	} else {
		out = nil
	}
	s.mu.Unlock()
	if out != nil && out.file == nil {
		if e, ok := h.Boxes.Get(out.box); ok && e.Paired() {
			_ = h.Peer.CancelTakeover(r.Context(), e.PeerURL, e.PeerToken, id)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
