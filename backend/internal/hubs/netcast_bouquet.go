package hubs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// "Make a bouquet…" and the link between a folder and its bouquet
// (docs/IPTV_REWORK.md §4). A bouquet made from a folder is remembered: which
// channels were put there and the channels the folder held at that look. The
// folder header asks "in line?" by reading the folder's channels again and
// comparing them with the bouquet as it is on the box; "Bring in line…" is
// the same comparison as for a remembered playlist and ends in a plan.
// Nothing is changed on the box by anything here except a confirmed plan.

const iptvPickMax = 2000

// linkFolder keeps the link of what a list was made from — a folder, or a
// whole source or one of its groups — after the bouquet was written. A
// failure only costs the "in line" note, so it is logged and the plan still
// succeeds.
func (h *Channels) linkFolder(ctx context.Context, sess *iptvSession, bouquetRef, bouquetName, kind string, added []iptv.Entry) {
	if bouquetRef == "" || h.Store == nil || (sess.folder <= 0 && sess.scopeProvider == "") {
		return
	}
	members := make([]store.IPTVMember, 0, len(added))
	for _, e := range added {
		members = append(members, iptvMember(e))
	}
	link := store.IPTVFolderLink{BouquetRef: bouquetRef, BouquetName: bouquetName, Kind: kind}
	var err error
	if sess.folder > 0 {
		err = h.Store.SaveIPTVFolderLink(ctx, sess.userID, sess.folder, sess.name, link, members, iptvSeenKeys(sess.pl))
	} else {
		err = h.Store.SaveIPTVScopeLink(ctx, sess.userID, sess.scopeProvider, sess.scopeGroup, sess.name, link, members, iptvSeenKeys(sess.pl))
	}
	if err != nil {
		slog.Warn("could not link the list to its bouquet", "err", err)
	}
}

type pickItem struct {
	Provider string `json:"provider"`
	Channel  string `json:"channel"`
	Name     string `json:"name"`
}

type pickRequest struct {
	Name  string     `json:"name"`
	Items []pickItem `json:"items"`
	// Provider and Group make the list of a whole source (Group empty) or of
	// one of its groups, from the source's open list.
	Provider string `json:"provider"`
	Group    string `json:"group"`
}

// libraryPickList reads a few channels, or a whole source or group, into a
// list a bouquet can be planned from: the same list and plan as for a folder.
func (h *Netcast) libraryPickList(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	var req pickRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"items": [{"provider", "channel", "name"}]} or {"provider", "group"}`)
		return
	}
	ctx := r.Context()
	picks := make([]store.IPTVFavourite, 0, len(req.Items))
	if req.Provider != "" {
		open := h.Channels.openSessionOf(uid, req.Provider)
		if open == nil {
			httpx.WriteError(w, r, http.StatusGone, CodeIPTVSessionGone, "the source was read too long ago; open it again")
			return
		}
		for i, e := range open.pl.Entries {
			if i < len(open.refs) && (req.Group == "" || e.Group == req.Group) {
				picks = append(picks, store.IPTVFavourite{Provider: req.Provider, Channel: open.refs[i], Name: e.Name})
			}
		}
	} else {
		for _, it := range req.Items {
			if it.Provider != "" && it.Channel != "" {
				picks = append(picks, store.IPTVFavourite{Provider: it.Provider, Channel: it.Channel, Name: it.Name})
			}
		}
	}
	if len(picks) == 0 || len(picks) > iptvPickMax {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing to make a bouquet from", map[string]httpx.FieldError{"items": {Code: "invalid"}})
		return
	}
	name := req.Name
	if name == "" {
		name = req.Group
	}
	s, view := h.pickedList(ctx, uid, name, -1, picks)
	if req.Provider != "" {
		s.scopeProvider, s.scopeGroup = req.Provider, req.Group // the plan that writes the bouquet keeps the link
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// openSessionOf is the newest list a profile has open for a provider, nil
// when it was read too long ago.
func (h *Channels) openSessionOf(uid int64, provider string) *iptvSession {
	h.iptvMu.Lock()
	defer h.iptvMu.Unlock()
	for i := len(h.iptvSess) - 1; i >= 0; i-- {
		s := h.iptvSess[i]
		if s.userID == uid && s.provider == provider && h.now().Sub(s.read) < iptvSessionTTL {
			return s
		}
	}
	return nil
}

// folderLinkState is what the folder header says about its bouquet.
type folderLinkState struct {
	Linked      bool     `json:"linked"`
	State       string   `json:"state,omitempty"` // "in_line", "differs", "unknown" (a source is not open), "bouquet_gone"
	Bouquet     string   `json:"bouquet,omitempty"`
	BouquetRef  string   `json:"bouquetRef,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	New         int      `json:"new"`
	Removed     int      `json:"removed"`
	Changed     int      `json:"changed"`
	Reorder     bool     `json:"reorder"` // the folder's order is not the bouquet's
	Missing     []string `json:"missing,omitempty"`
	MissingProv []string `json:"missingProviders,omitempty"`
}

// folderFresh reads a folder's channels again as a session of their own.
func (h *Netcast) folderFresh(ctx context.Context, uid, id int64) (*iptvSession, map[string]any, bool, error) {
	st := h.Channels.Store
	folders, err1 := st.IPTVFolders(ctx, uid)
	favs, err2 := st.IPTVFavourites(ctx, uid)
	if err := errors.Join(err1, err2); err != nil {
		return nil, nil, false, err
	}
	name, found := "", false
	for _, f := range folders {
		if f.ID == id {
			name, found = f.Name, true
		}
	}
	if !found {
		return nil, nil, false, nil
	}
	var picks []store.IPTVFavourite
	for _, f := range favs {
		if f.FolderID == id {
			picks = append(picks, f)
		}
	}
	s, view := h.pickedList(ctx, uid, name, id, picks)
	return s, view, true, nil
}

func (h *Netcast) folderLink(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	link, err := h.Channels.Store.IPTVFolderLink(ctx, uid, id)
	if errors.Is(err, store.ErrIPTVLinkNotFound) {
		httpx.WriteJSON(w, http.StatusOK, folderLinkState{})
		return
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	h.writeLinkState(w, r, link, true, func() (*iptvSession, map[string]any, bool, error) { return h.folderFresh(ctx, uid, id) })
}

// writeLinkState answers what a header says about a link: the bouquet as it
// is on the box against the list read again (fresh). withOrder: the list has
// an order of its own to compare (a folder's; a source's is the list's).
func (h *Netcast) writeLinkState(w http.ResponseWriter, r *http.Request, link store.IPTVFolderLink, withOrder bool, fresh func() (*iptvSession, map[string]any, bool, error)) {
	ctx := r.Context()
	out := folderLinkState{Linked: true, Bouquet: link.BouquetName, BouquetRef: link.BouquetRef, Kind: link.Kind}
	bouquets, err := h.Channels.allBouquets(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	present := false
	for _, b := range bouquets {
		if b.Ref == link.BouquetRef {
			present, out.Bouquet = true, b.Name
		}
	}
	if !present {
		out.State = "bouquet_gone"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	s, view, found, err := fresh()
	if err != nil || !found {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVFolderGone, "no such folder")
		return
	}
	if miss, _ := view["missing"].([]string); len(miss) > 0 {
		// a channel whose source is not open is not "removed": say so, don't guess
		out.State = "unknown"
		out.Missing = miss
		out.MissingProv, _ = view["missingProviders"].([]string)
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	src, err := h.Channels.Store.IPTVSource(ctx, link.SourceID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	current, err := h.Channels.WC.Services(ctx, link.BouquetRef)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
		return
	}
	members, err := h.Channels.Store.IPTVMembers(ctx, src.ID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	for _, it := range compareIPTVList(s.pl, current, members, src.Seen).items {
		switch it.Action {
		case "new":
			out.New++
		case "gone":
			out.Removed++
		case "update":
			out.Changed++
		}
	}
	out.Reorder = withOrder && orderDiffers(current, s.pl)
	out.State = "in_line"
	if out.New+out.Removed+out.Changed > 0 || out.Reorder {
		out.State = "differs"
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// scopeFresh reads a source (group empty) or one of its groups again from the
// list the profile has open: the same kind of session as a folder's. A source
// that is not open is "missing", as a folder's channel of such a source is.
func (h *Netcast) scopeFresh(ctx context.Context, uid int64, name, provider, group string) (*iptvSession, map[string]any, bool, error) {
	open := h.Channels.openSessionOf(uid, provider)
	if open == nil {
		return nil, map[string]any{"missing": []string{name}, "missingProviders": []string{provider}}, true, nil
	}
	var picks []store.IPTVFavourite
	for i, e := range open.pl.Entries {
		if i < len(open.refs) && (group == "" || e.Group == group) {
			picks = append(picks, store.IPTVFavourite{Provider: provider, Channel: open.refs[i], Name: e.Name})
		}
	}
	s, view := h.pickedList(ctx, uid, name, -1, picks)
	s.scopeProvider, s.scopeGroup = provider, group
	return s, view, true, nil
}

// scopeLinkOf reads the provider and group a source link request names and
// the link, answering the refusal itself when there is none.
func (h *Netcast) scopeLinkOf(w http.ResponseWriter, r *http.Request, provider, group string, notLinked func()) (store.IPTVFolderLink, int64, bool) {
	uid, ok := h.profile(w, r)
	if !ok {
		return store.IPTVFolderLink{}, 0, false
	}
	if provider == "" || len(provider) > 200 || len(group) > 400 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "which source?", map[string]httpx.FieldError{"provider": {Code: "required"}})
		return store.IPTVFolderLink{}, 0, false
	}
	l, err := h.Channels.Store.IPTVScopeLink(r.Context(), uid, provider, group)
	switch {
	case errors.Is(err, store.ErrIPTVLinkNotFound):
		notLinked()
		return store.IPTVFolderLink{}, 0, false
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return store.IPTVFolderLink{}, 0, false
	}
	return store.IPTVFolderLink{ID: l.ID, SourceID: l.SourceID, BouquetRef: l.BouquetRef, BouquetName: l.BouquetName, Kind: l.Kind}, uid, true
}

// sourceName is how the open list of a source is called, the provider's id
// when it is not open.
func (h *Netcast) sourceName(uid int64, provider string) string {
	if o := h.Channels.openSessionOf(uid, provider); o != nil && o.name != "" {
		return o.name
	}
	return provider
}

// sourceLink: GET ?provider=&group= → the same state as a folder's, for a
// bouquet made from a whole source or one of its groups.
func (h *Netcast) sourceLink(w http.ResponseWriter, r *http.Request) {
	provider, group := r.URL.Query().Get("provider"), r.URL.Query().Get("group")
	link, uid, ok := h.scopeLinkOf(w, r, provider, group, func() { httpx.WriteJSON(w, http.StatusOK, folderLinkState{}) })
	if !ok {
		return
	}
	ctx := r.Context()
	name := h.sourceName(uid, provider)
	h.writeLinkState(w, r, link, false, func() (*iptvSession, map[string]any, bool, error) {
		return h.scopeFresh(ctx, uid, name, provider, group)
	})
}

// sourceLinkCompare: POST {provider, group} → "Bring in line…" for a source or
// group, the same comparison as for a folder.
func (h *Netcast) sourceLinkCompare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		Group    string `json:"group"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider", "group"}`)
		return
	}
	link, uid, ok := h.scopeLinkOf(w, r, req.Provider, req.Group, func() {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "this source is not linked to a bouquet")
	})
	if !ok {
		return
	}
	ctx := r.Context()
	src, err := h.Channels.Store.IPTVSource(ctx, link.SourceID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	s, view, _, _ := h.scopeFresh(ctx, uid, h.sourceName(uid, req.Provider), req.Provider, req.Group)
	if miss, _ := view["missing"].([]string); len(miss) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, "iptv_source_not_open", "open the source first", map[string]any{"missing": miss, "missingProviders": view["missingProviders"]})
		return
	}
	h.Channels.runIPTVCompare(w, r, src, s)
}

// sourceLinkForget: DELETE ?provider=&group= → DreamHub forgets the link; the
// bouquet stays as it is.
func (h *Netcast) sourceLinkForget(w http.ResponseWriter, r *http.Request) {
	provider, group := r.URL.Query().Get("provider"), r.URL.Query().Get("group")
	_, uid, ok := h.scopeLinkOf(w, r, provider, group, func() {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "this source is not linked to a bouquet")
	})
	if !ok {
		return
	}
	if err := h.Channels.Store.ForgetIPTVScopeLink(r.Context(), uid, provider, group); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not forget the link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// folderLinkCompare is "Bring in line…": the same comparison as for a
// remembered playlist, with the folder's channels as the list.
func (h *Netcast) folderLinkCompare(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	link, err := h.Channels.Store.IPTVFolderLink(ctx, uid, id)
	if errors.Is(err, store.ErrIPTVLinkNotFound) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "this folder is not linked to a bouquet")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	src, err := h.Channels.Store.IPTVSource(ctx, link.SourceID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the link")
		return
	}
	s, view, found, err := h.folderFresh(ctx, uid, id)
	if err != nil || !found {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVFolderGone, "no such folder")
		return
	}
	if miss, _ := view["missing"].([]string); len(miss) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, "iptv_source_not_open", "open the sources of the folder first", map[string]any{"missing": miss, "missingProviders": view["missingProviders"]})
		return
	}
	h.Channels.runIPTVCompare(w, r, src, s)
}

func (h *Netcast) folderLinkForget(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	switch err := h.Channels.Store.ForgetIPTVFolderLink(r.Context(), uid, id); {
	case errors.Is(err, store.ErrIPTVLinkNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "this folder is not linked to a bouquet")
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not forget the link")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
