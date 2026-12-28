package hubs

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// A profile's own state in the IPTV hub (docs/archive/IPTV_PLAN.md, "Favourites and
// folders"): favourites with their folders, the channels played last, and
// what the profile hid. It lives on DreamHub, per profile and box; nothing on
// the box changes, so there is no plan to confirm (the bouquet made from a
// folder, later, is one).

const (
	CodeIPTVFolderExists = "iptv_folder_exists"
	CodeIPTVFolderName   = "iptv_folder_name"
	CodeIPTVFolderGone   = "iptv_folder_not_found"
	CodeIPTVLimit        = "iptv_limit"
	libraryKeyMax        = 300
)

// providerRefPattern: "p:<id>" for a stored provider, "netcast:<source>".
var providerRefPattern = regexp.MustCompile(`^(p:[0-9]{1,18}|netcast:[A-Za-z0-9_.-]{1,64})$`)

type libraryFolder struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type libraryFavourite struct {
	Provider string `json:"provider"`
	Channel  string `json:"channel"`
	Name     string `json:"name"`
	FolderID int64  `json:"folderId"`
}

type libraryPlay struct {
	Provider string    `json:"provider"`
	Channel  string    `json:"channel"`
	Name     string    `json:"name"`
	Variant  int       `json:"variant,omitempty"`
	PlayedAt time.Time `json:"playedAt"`
}

type libraryHidden struct {
	Kind     string `json:"kind"` // channel | group
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Name     string `json:"name"`
}

func (h *Netcast) mountLibrary(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/netcast/library", h.library)
	mux.HandleFunc("POST /api/v1/netcast/library/favourite", h.libraryFavourite)
	mux.HandleFunc("POST /api/v1/netcast/library/move", h.libraryMove)
	mux.HandleFunc("POST /api/v1/netcast/library/rekey", h.libraryRekey)
	mux.HandleFunc("POST /api/v1/netcast/library/folders", h.libraryFolderCreate)
	mux.HandleFunc("POST /api/v1/netcast/library/folders/order", h.libraryFolderOrder)
	mux.HandleFunc("PUT /api/v1/netcast/library/folders/{id}", h.libraryFolderRename)
	mux.HandleFunc("DELETE /api/v1/netcast/library/folders/{id}", h.libraryFolderDelete)
	mux.HandleFunc("POST /api/v1/netcast/library/hide", h.libraryHide)
	mux.HandleFunc("POST /api/v1/netcast/library/folders/{id}/list", h.libraryFolderList)
	mux.HandleFunc("POST /api/v1/netcast/library/folders/{id}/order", h.libraryChannelOrder)
	mux.HandleFunc("POST /api/v1/netcast/library/pick/list", h.libraryPickList)
	mux.HandleFunc("GET /api/v1/netcast/library/folders/{id}/bouquet", h.folderLink)
	mux.HandleFunc("POST /api/v1/netcast/library/folders/{id}/bouquet/compare", h.folderLinkCompare)
	mux.HandleFunc("DELETE /api/v1/netcast/library/folders/{id}/bouquet", h.folderLinkForget)
	mux.HandleFunc("GET /api/v1/netcast/library/source-link", h.sourceLink)
	mux.HandleFunc("POST /api/v1/netcast/library/source-link/compare", h.sourceLinkCompare)
	mux.HandleFunc("DELETE /api/v1/netcast/library/source-link", h.sourceLinkForget)
}

// profile returns the user the state belongs to; without a profile (no
// sign-in) there is no state to keep.
func (h *Netcast) profile(w http.ResponseWriter, r *http.Request) (int64, bool) {
	user, _ := httpx.User(r.Context())
	if h.Channels.Store == nil || user.ID == 0 {
		httpx.WriteError(w, r, http.StatusConflict, "no_profile", "favourites need a profile")
		return 0, false
	}
	return user.ID, true
}

func (h *Netcast) library(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	st := h.Channels.Store
	// The first time the new screens ask, what the Netcast page kept comes along.
	_ = st.ImportNetcastMarksOnce(ctx)
	folders, err1 := st.IPTVFolders(ctx, uid)
	favs, err2 := st.IPTVFavourites(ctx, uid)
	plays, err3 := st.IPTVHistory(ctx, uid)
	hidden, err4 := st.IPTVHiddenList(ctx, uid)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the favourites")
		return
	}
	out := struct {
		Folders    []libraryFolder    `json:"folders"`
		Favourites []libraryFavourite `json:"favourites"`
		Recent     []libraryPlay      `json:"recent"`
		Hidden     []libraryHidden    `json:"hidden"`
		AdultOK    bool               `json:"adultAllowed"`
	}{Folders: []libraryFolder{}, Favourites: []libraryFavourite{}, Recent: []libraryPlay{}, Hidden: []libraryHidden{}}
	user, _ := httpx.User(ctx)
	out.AdultOK = canSeeAdult(user)
	for _, f := range folders {
		out.Folders = append(out.Folders, libraryFolder{ID: f.ID, Name: f.Name})
	}
	for _, f := range favs {
		out.Favourites = append(out.Favourites, libraryFavourite{Provider: f.Provider, Channel: f.Channel, Name: f.Name, FolderID: f.FolderID})
	}
	for _, p := range plays {
		out.Recent = append(out.Recent, libraryPlay{Provider: p.Provider, Channel: p.Channel, Name: p.Name, Variant: p.Variant, PlayedAt: p.PlayedAt})
	}
	for _, x := range hidden {
		out.Hidden = append(out.Hidden, libraryHidden{Kind: x.Kind, Provider: x.Provider, Key: x.Key, Name: x.Name})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func validChannelRef(provider, channel string) bool {
	return providerRefPattern.MatchString(provider) && strings.TrimSpace(channel) != "" && len(channel) <= libraryKeyMax
}

func (h *Netcast) libraryFavourite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		Name     string `json:"name"`
		On       *bool  `json:"on"`
		FolderID int64  `json:"folderId"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) || body.On == nil ||
		len(body.Name) > libraryKeyMax || body.FolderID < 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel","name","on"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	var err error
	if *body.On {
		err = h.Channels.Store.AddIPTVFavourite(r.Context(), uid, store.IPTVFavourite{Provider: body.Provider, Channel: body.Channel, Name: body.Name, FolderID: body.FolderID})
	} else {
		err = h.Channels.Store.RemoveIPTVFavourite(r.Context(), uid, body.Provider, body.Channel)
	}
	h.libraryDone(w, r, err)
}

func (h *Netcast) libraryMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Channel  string `json:"channel"`
		FolderID int64  `json:"folderId"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) || body.FolderID < 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","channel","folderId"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	h.libraryDone(w, r, h.Channels.Store.MoveIPTVFavourite(r.Context(), uid, body.Provider, body.Channel, body.FolderID))
}

// libraryRekey gives a favourite that was migrated by name its channel's real
// identity, the first time the screen sees the channel.
func (h *Netcast) libraryRekey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Name     string `json:"name"`
		Channel  string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || !validChannelRef(body.Provider, body.Channel) || strings.TrimSpace(body.Name) == "" || len(body.Name) > libraryKeyMax {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"provider","name","channel"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	h.libraryDone(w, r, h.Channels.Store.IPTVRekeyFavourite(r.Context(), uid, body.Provider, "name:"+body.Name, body.Channel))
}

func (h *Netcast) libraryFolderCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	f, err := h.Channels.Store.CreateIPTVFolder(r.Context(), uid, body.Name)
	if err != nil {
		h.libraryDone(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, libraryFolder{ID: f.ID, Name: f.Name})
}

func folderID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "unknown folder")
		return 0, false
	}
	return id, true
}

func (h *Netcast) libraryFolderRename(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	h.libraryDone(w, r, h.Channels.Store.RenameIPTVFolder(r.Context(), uid, id, body.Name))
}

func (h *Netcast) libraryFolderDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	h.libraryDone(w, r, h.Channels.Store.DeleteIPTVFolder(r.Context(), uid, id))
}

func (h *Netcast) libraryFolderOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.IDs) > 500 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"ids"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	h.libraryDone(w, r, h.Channels.Store.ReorderIPTVFolders(r.Context(), uid, body.IDs))
}

// libraryChannelOrder puts the channels of a folder in the order the page
// shows them; it is the order of a bouquet made from the folder.
func (h *Netcast) libraryChannelOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	var body struct {
		Channels []struct {
			Provider string `json:"provider"`
			Channel  string `json:"channel"`
		} `json:"channels"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || len(body.Channels) > 5000 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"channels": [{"provider", "channel"}]}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	keys := make([]store.IPTVChannelKey, 0, len(body.Channels))
	for _, c := range body.Channels {
		keys = append(keys, store.IPTVChannelKey{Provider: c.Provider, Channel: c.Channel})
	}
	h.libraryDone(w, r, h.Channels.Store.ReorderIPTVFavourites(r.Context(), uid, id, keys))
}

// libraryHide hides a channel or a group for the profile, or shows it again.
func (h *Netcast) libraryHide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind     string `json:"kind"`
		Provider string `json:"provider"`
		Key      string `json:"key"`
		Name     string `json:"name"`
		Hidden   *bool  `json:"hidden"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || (body.Kind != store.IPTVHideChannel && body.Kind != store.IPTVHideGroup) ||
		!providerRefPattern.MatchString(body.Provider) || len(body.Key) > libraryKeyMax || len(body.Name) > libraryKeyMax ||
		(body.Kind == store.IPTVHideChannel && strings.TrimSpace(body.Key) == "") || body.Hidden == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"kind","provider","key","name","hidden"}`)
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	var err error
	if *body.Hidden {
		err = h.Channels.Store.IPTVHide(r.Context(), uid, store.IPTVHidden{Kind: body.Kind, Provider: body.Provider, Key: body.Key, Name: body.Name})
	} else {
		err = h.Channels.Store.IPTVUnhide(r.Context(), uid, body.Kind, body.Provider, body.Key)
	}
	h.libraryDone(w, r, err)
}

// libraryDone answers a change: no content, or the store's refusal in words.
func (h *Netcast) libraryDone(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrIPTVFolderExists):
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVFolderExists, "a folder with that name exists")
	case errors.Is(err, store.ErrIPTVFolderName):
		httpx.WriteError(w, r, http.StatusBadRequest, CodeIPTVFolderName, "a folder needs a name of up to "+strconv.Itoa(store.IPTVFolderNameMax)+" characters")
	case errors.Is(err, store.ErrIPTVLimit):
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVLimit, "that is more than one profile can keep; remove some first")
	case errors.Is(err, store.ErrIPTVFolderNotFound), errors.Is(err, sql.ErrNoRows):
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVFolderGone, "no such folder or favourite")
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not keep that")
	}
}

// libraryFolderList reads a folder's channels into a list of their own, which
// the Bouquets tab plans a bouquet from (and the folder's guide grid asks
// for programmes by). The channels are taken from the lists the profile has
// open; a favourite whose list is not open or no longer holds the channel is
// named in "missing" rather than guessed. Adult channels stay out for a profile
// that may not see them, as in every list. Nothing changes on the box here.
func (h *Netcast) libraryFolderList(w http.ResponseWriter, r *http.Request) {
	id, ok := folderID(w, r)
	if !ok {
		return
	}
	uid, ok := h.profile(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	st := h.Channels.Store
	folders, err1 := st.IPTVFolders(ctx, uid)
	favs, err2 := st.IPTVFavourites(ctx, uid)
	if err := errors.Join(err1, err2); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the folder")
		return
	}
	name := ""
	for _, f := range folders {
		if f.ID == id {
			name = f.Name
		}
	}
	if name == "" {
		httpx.WriteError(w, r, http.StatusNotFound, CodeIPTVFolderGone, "no such folder")
		return
	}
	var picks []store.IPTVFavourite
	for _, f := range favs {
		if f.FolderID == id {
			picks = append(picks, f)
		}
	}
	_, view := h.pickedList(ctx, uid, name, id, picks)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// pickedList reads the named channels into a list of their own, from the
// lists the profile has open (see libraryFolderList). folder is the folder
// the list stands for, -1 for a selection (kept in the pool of the folders'
// lists, and told to the page as 0).
func (h *Netcast) pickedList(ctx context.Context, uid int64, name string, folder int64, picks []store.IPTVFavourite) (*iptvSession, map[string]any) {
	user, _ := httpx.User(ctx)
	// the profile's open lists by provider, newest first
	h.Channels.iptvMu.Lock()
	var open []*iptvSession
	for i := len(h.Channels.iptvSess) - 1; i >= 0; i-- {
		s := h.Channels.iptvSess[i]
		if s.userID == uid && s.provider != "" && h.Channels.now().Sub(s.read) < iptvSessionTTL {
			open = append(open, s)
		}
	}
	h.Channels.iptvMu.Unlock()
	pl := &iptv.Playlist{}
	var refs, provs, missing, missingProv []string
	leftOut := []map[string]string{}
	held := 0 // found, but not given to this profile (an adult group it may not see)
	for _, f := range picks {
		found := false
		for _, s := range open {
			if s.provider != f.Provider {
				continue
			}
			for i, ref := range s.refs {
				if ref != f.Channel || i >= len(s.pl.Entries) {
					continue
				}
				found = true
				if s.hidden(i) {
					held++
					leftOut = append(leftOut, map[string]string{"name": f.Name, "reason": "adult"})
				} else {
					pl.Entries = append(pl.Entries, s.pl.Entries[i])
					refs = append(refs, ref)
					provs = append(provs, f.Provider)
				}
				break
			}
			if found {
				break
			}
		}
		if !found {
			missing = append(missing, f.Name)
			leftOut = append(leftOut, map[string]string{"name": f.Name, "reason": "not_open"})
			missingProv = appendUnique(missingProv, f.Provider)
		}
	}
	s := &iptvSession{token: randomHex(16), userID: uid, name: name, folder: folder, read: h.Channels.now(), pl: pl, refs: refs, provs: provs, hideAdult: !canSeeAdult(user)}
	h.Channels.keepIPTV(s)
	view := iptvListView(s)
	view["missing"] = append([]string{}, missing...)
	view["missingProviders"] = append([]string{}, missingProv...) // which lists were not open, so the page can open them and ask again
	view["held"] = held
	view["leftOut"] = leftOut // channels not in the list, and why: "not_open" (its source is not open) or "adult"
	if folder < 0 {
		view["folderId"] = 0
	}
	view["duplicates"] = duplicateNames(pl.Entries) // the same channel taken from two providers
	return s, view
}

// duplicateNames lists the channel names that occur more than once among
// the entries (ignoring case), each once, in the order of first sight: a
// folder can hold "Das Erste" from two providers, and a bouquet made from it
// would hold it twice.
func duplicateNames(entries []iptv.Entry) []string {
	seen := map[string]int{}
	var order []string
	for _, e := range entries {
		k := strings.ToLower(strings.TrimSpace(e.Name))
		if k == "" {
			continue
		}
		seen[k]++
		if seen[k] == 2 {
			order = append(order, strings.TrimSpace(e.Name))
		}
	}
	if order == nil {
		return []string{}
	}
	return order
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
