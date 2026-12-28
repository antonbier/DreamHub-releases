package hubs

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/extension"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/tvpair"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// TVHub serves the contract of the native TV screens (docs/TV_CONTRACT.md):
// the pages a TV may open, its settings, a line of status facts, and the
// sign-in of the TV's own profile. The pages' content comes from the routes
// they name (the library's compact view); nothing here reads the library.
type TVHub struct {
	Settings     *settings.Service
	SettingsUser store.User
	Profiles     *profile.Service
	Store        *store.Store
	// WC and Library give the status facts; both are optional.
	WC      webcontrol.Client
	Library *LibraryHub
	// Boxes (optional) are the registered boxes; the TV's own is left out of
	// the page of the other boxes.
	Boxes *boxes.Registry
	// Wake (optional) sends the Wake-on-LAN packet of a box set up for it
	// (boxes.Manager.Wake).
	Wake func(ctx context.Context, id string) error
	// Discovery gives the optional sentence of the start page: the reason of
	// the day's saved pick, never a new AI call. Optional.
	Discovery *Discovery
	// SR (optional) names the series the household follows, for *Heute Abend*;
	// Zone (optional) is the zone "tonight" is read in (the box's own if nil).
	SR     serienrecorder.Client
	Zone   func(ctx context.Context) *time.Location
	Now    func() time.Time
	Logger *slog.Logger
	// Ext (optional) reads the declarative extensions that add a page.
	Ext *extdecl.Poller
	// ExtRegistry (optional) holds the registered extensions that are apps on
	// the TV (registered with `tv: true`); ExtHub plans their actions and
	// Catalog the declarative ones'.
	ExtRegistry *extension.Registry
	ExtHub      *Extensions
	Catalog     *capability.Registry
	reg         regCache
	// Photos (optional) is what the photo page last read from Immich.
	photos photoCache
	// Plans (optional) carries the wizard's summary; Pair (optional) pairs a phone (internal/tvpair).
	Plans *plan.Service
	Pair  *tvpair.Manager
	// NoWizard switches the first-start wizard and the pairing of a phone off (DREAMHUB_TV_WIZARD=0); the zero value is on.
	NoWizard bool
	// pairMu makes redeeming a confirmed pairing one step: check, sign in, consume (one session per confirmation).
	pairMu sync.Mutex
}

// Perms: the TV's routes only read; the session route is public and checks
// itself. Nothing here changes a setting (the web's settings do, with their
// preview and confirm).
func (h *TVHub) Perms() map[string]perm.Perm {
	return map[string]perm.Perm{"POST /api/v1/tv/progress": perm.Watch, "PATCH /api/v1/tv/settings": perm.Watch, "POST /api/v1/tv/inbox/seen": perm.Watch, "POST /api/v1/tv/boxes/{id}/wake": perm.Watch, "POST /api/v1/tv/ext/{id}/action": perm.Watch,
		"POST /api/v1/tv/onboarding/dismiss": perm.Watch, "POST /api/v1/tv/onboarding/plan": perm.Watch, "POST /api/v1/tv/pair": perm.Watch,
		"POST /api/v1/tv/pair/cancel": perm.Watch, "POST /api/v1/tv/pair/{id}/confirm": perm.Watch, "POST /api/v1/tv/pair/{id}/deny": perm.Watch}
}

// Mount registers the routes behind the login and the profile.
func (h *TVHub) Mount(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/tv/pages", h.pages)
	mux.HandleFunc("GET /api/v1/tv/settings", h.tvSettings)
	mux.HandleFunc("PATCH /api/v1/tv/settings", h.patchSettings)
	mux.HandleFunc("GET /api/v1/tv/status", h.status)
	mux.HandleFunc("GET /api/v1/tv/home", h.home)
	mux.HandleFunc("GET /api/v1/tv/tonight", h.tonight)
	mux.HandleFunc("GET /api/v1/tv/hook", h.hook)
	mux.HandleFunc("GET /api/v1/tv/boxes", h.tvBoxes)
	mux.HandleFunc("POST /api/v1/tv/boxes/{id}/wake", h.tvBoxWake)
	mux.HandleFunc("GET /api/v1/tv/boxes/{id}/live", h.tvBoxLive)
	mux.HandleFunc("GET /api/v1/tv/boxes/{id}/recordings", h.tvBoxRecordings)
	mux.HandleFunc("GET /api/v1/tv/boxes/{id}/bouquets", h.tvBoxBouquets)
	mux.HandleFunc("GET /api/v1/tv/boxes/{id}/epg", h.tvBoxEPG)
	mux.HandleFunc("GET /api/v1/tv/boxes/{id}/timers", h.tvBoxTimers)
	mux.HandleFunc("GET /api/v1/tv/ext/{id}", h.tvExt)
	mux.HandleFunc("POST /api/v1/tv/ext/{id}/action", h.tvExtAction)
	mux.HandleFunc("GET /api/v1/tv/start-tiles", h.startTileChoices)
	mux.HandleFunc("GET /api/v1/tv/photos", h.tvPhotos)
	mux.HandleFunc("GET /api/v1/tv/photo-albums", h.photoAlbumsForSettings)
	mux.HandleFunc("GET /api/v1/tv/photos/asset/{id}", h.tvPhotoAsset)
	mux.HandleFunc("GET /api/v1/tv/photos/timeline", h.tvPhotoTimeline)
	mux.HandleFunc("GET /api/v1/tv/photos/{id}", h.tvPhotoAlbum)
	mux.HandleFunc("GET /api/v1/tv/photo-cover/{id}", h.tvPhotoCover)
	h.mountOnboarding(mux)
	mux.HandleFunc("GET /api/v1/tv/inbox", h.inbox)
	mux.HandleFunc("POST /api/v1/tv/inbox/seen", h.inboxSeen)
	if h.Library != nil {
		// The observer's report needs the library hub's tickets and drivers; its
		// own prefix is /api/v1/library, so the route is mounted here.
		mux.HandleFunc("POST /api/v1/tv/progress", h.Library.tvProgress)
	}
}

func (h *TVHub) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Error codes of the TV routes.
const (
	CodeTVHandshakeMissing  = "tv_handshake_missing"
	CodeTVHandshakeInvalid  = "tv_handshake_invalid"
	CodeTVProfileUnset      = "tv_profile_unset"
	CodeTVProfileMissing    = "tv_profile_missing"
	CodeTVLoopbackOnly      = "tv_loopback_only"
	CodeTVSettingNotAllowed = "tv_setting_not_allowed"
)

// pages answers the menu the TV's profile may open, for what the plugin says
// it can draw.
func (h *TVHub) pages(w http.ResponseWriter, r *http.Request) {
	hs, err := tv.ParseHandshake(r.Header.Get(tv.HandshakeHeader))
	switch {
	case errors.Is(err, tv.ErrHandshakeMissing):
		httpx.WriteError(w, r, http.StatusBadRequest, CodeTVHandshakeMissing, "send the header "+tv.HandshakeHeader+": v=1; blocks=…")
		return
	case err != nil:
		httpx.WriteError(w, r, http.StatusBadRequest, CodeTVHandshakeInvalid, "the header "+tv.HandshakeHeader+" must look like v=1; blocks=a,b")
		return
	}
	u, _ := httpx.User(r.Context())
	a := tv.Pages(perm.For(u), hs, h.appPages(r.Context())...)
	// Nothing to show: no entry in the menu.
	noBoxes := len(h.otherBoxes()) == 0
	noPhotos := !h.immichConn(r.Context()).Configured()
	noMusic := !h.hasMusicServer(r.Context())
	// The folder tab: only for a plugin that says it can draw it, and only where the recording locations can be
	// read (DreamHub on the box); otherwise everything stays as it was.
	folders := hs.CanFolders() && h.fileOps(r.Context())
	kept := a.Pages[:0]
	for _, p := range a.Pages {
		if (p.ID == "boxes" && noBoxes) || (p.ID == "photos" && noPhotos) || (p.ID == "music" && noMusic) {
			continue
		}
		if p.ID == "mediathek" && !folders && h.discoverTab(r.Context(), u) { // the request manager is set up and the profile may ask: the Discover tab
			p.Tabs = append(append([]string{}, p.Tabs...), "discover")
		}
		kept = append(kept, p)
	}
	a.Pages = kept
	var hidden []string
	if h.Settings != nil {
		if v, err := h.Settings.Values(r.Context(), h.SettingsUser); err == nil {
			if hs.CanShortcuts() { // a plugin that does not know hidden tabs gets all five (K-01)
				hidden = tv.HiddenTabs(v.String(tv.KeyMediathekHidden))
			}
		}
	}
	if folders && a.UseFolders(hidden...) {
		a.Discover = h.discoverTab(r.Context(), u)
	}
	if h.Settings != nil {
		if v, err := h.Settings.Values(r.Context(), h.SettingsUser); err == nil {
			a.ConfirmExit = v.Bool(tv.KeyConfirmExit)
			a.LargeText = v.Bool(tv.KeyLargeText)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

// tvSettings answers the schema of the TV's settings and their values.
func (h *TVHub) tvSettings(w http.ResponseWriter, r *http.Request) {
	vals, err := h.Settings.Values(r.Context(), h.SettingsUser)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	var choices []tv.ProfileChoice
	if list, err := h.Profiles.List(r.Context()); err == nil {
		for _, p := range list {
			choices = append(choices, tv.ProfileChoice{ID: p.ID, Name: p.Name})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, tv.BuildSettings(vals, choices))
}

// --- status ------------------------------------------------------------

type tvTimer struct {
	Begin   int64  `json:"begin"`
	End     int64  `json:"end"`
	Name    string `json:"name"`
	Service string `json:"service"`
	// Running: it records right now.
	Running bool `json:"running"`
}

type tvDisk struct {
	FreeBytes  int64 `json:"freeBytes"`
	TotalBytes int64 `json:"totalBytes"`
}

type tvSourceState struct {
	// S is the source letter of the compact view (P Plex, J Jellyfin).
	S      string `json:"s"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

// status answers a line of facts: the next timer, the free room for
// recordings, the media servers and whether they answer. Codes and numbers
// only; the plugin writes the sentence. What cannot be read is null (box)
// or missing (servers) — the status never fails because one part does.
func (h *TVHub) status(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.statusFacts(r.Context()))
}

// statusFacts is the status answer; the start page carries the same facts.
func (h *TVHub) statusFacts(ctx context.Context) map[string]any {
	out := map[string]any{"v": tv.Version, "nextTimer": nil, "disk": nil, "sources": []tvSourceState{}, "box": false}
	if h.WC != nil {
		cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if timers, err := h.WC.TimerList(cctx); err == nil {
			out["box"] = true
			out["nextTimer"] = h.nextTimer(timers)
		}
		if info, err := h.WC.DeviceInfo(cctx); err == nil {
			out["box"] = true
			for _, hd := range info.HDDs {
				c, okc := webcontrol.ParseSize(hd.Capacity)
				f, okf := webcontrol.ParseSize(hd.Free)
				if okc && okf {
					out["disk"] = tvDisk{FreeBytes: f, TotalBytes: c}
					break
				}
			}
		}
	}
	if h.Library != nil && h.Library.Instances != nil {
		if list, err := h.Library.Instances.List(ctx); err == nil {
			srcs := make([]tvSourceState, 0, len(list))
			for _, i := range list {
				if i.Pending {
					continue
				}
				srcs = append(srcs, tvSourceState{S: sourceLetter(i.ID), Name: i.Name, Online: i.Online})
			}
			out["sources"] = srcs
		}
	}
	return out
}

// nextTimer is the timer that records now, else the one that starts next;
// zap timers, switched-off and ended timers do not count.
func (h *TVHub) nextTimer(timers []webcontrol.Timer) *tvTimer {
	now := h.now().Unix()
	var best *webcontrol.Timer
	for i := range timers {
		t := &timers[i]
		if t.Disabled || t.JustPlay || t.State == webcontrol.TimerEnded || t.End <= now {
			continue
		}
		if best == nil || t.Begin < best.Begin {
			best = t
		}
	}
	if best == nil {
		return nil
	}
	return &tvTimer{Begin: best.Begin, End: best.End, Name: best.Name, Service: best.ServiceName, Running: best.Begin <= now}
}

// --- session -----------------------------------------------------------

// cameThroughAProxy: a reverse proxy on the same machine reaches DreamHub over
// loopback too, so a request that carries forwarding headers is not the
// box's own plugin.
func cameThroughAProxy(r *http.Request) bool {
	for _, k := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if r.Header.Get(k) != "" {
			return true
		}
	}
	return false
}

func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && !cameThroughAProxy(r)
}

// Session signs the TV in as its own profile. Public route (the plugin has no
// DreamHub login), but only for the machine itself and never through a proxy.
// It answers a token for the profile chosen in tv.profile, or {"pin": true}
// when that profile has a PIN and the TV may not sign in on its own; the
// plugin then asks for the PIN on screen and posts it as {"pin": "…"}.
// Nothing here logs the token.
func (h *TVHub) Session(w http.ResponseWriter, r *http.Request) {
	if !fromLoopback(r) {
		httpx.WriteError(w, r, http.StatusForbidden, CodeTVLoopbackOnly, "only the box itself signs the TV in")
		return
	}
	var body struct {
		Pin string `json:"pin"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"pin": "..."} or nothing`)
			return
		}
	}
	ctx := r.Context()
	u, vals, ok := h.tvProfile(w, r)
	if !ok {
		return
	}
	var err error
	var token string
	switch {
	case !u.HasPin() || vals.Bool(tv.KeyAutoSignIn):
		token, _, err = h.Profiles.StartTrustedSession(ctx, u.ID)
	case body.Pin == "":
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "pin": true})
		return
	default:
		token, _, err = h.Profiles.StartSession(ctx, u.ID, body.Pin)
	}
	var locked *profile.LockedError
	switch {
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
		httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
	case errors.Is(err, profile.ErrWrongPin):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not sign the TV in")
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"v": tv.Version, "pin": false, "token": token,
			"profile":          map[string]any{"id": u.ID, "name": u.Name, "role": u.Role},
			"rights":           perm.For(u).List(),
			"expiresIn":        int64(profile.SessionIdle / time.Second),
			"pinRememberHours": vals.Int(tv.KeyPinRemember),
		})
	}
}

// tvProfile resolves the profile the TV signs in as (tv.profile, else the only profile) and the settings read on
// the way. It answers the error itself and says false when it did.
func (h *TVHub) tvProfile(w http.ResponseWriter, r *http.Request) (store.User, settings.Values, bool) {
	ctx := r.Context()
	vals, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return store.User{}, nil, false
	}
	var u store.User
	if id := vals.Int(tv.KeyProfile); id != 0 {
		u, err = h.Store.User(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			httpx.WriteError(w, r, http.StatusConflict, CodeTVProfileMissing, "the profile chosen for the TV no longer exists")
			return store.User{}, nil, false
		}
	} else {
		var ok bool
		u, ok, err = h.Profiles.Single(ctx)
		if err == nil && !ok {
			httpx.WriteError(w, r, http.StatusConflict, CodeTVProfileUnset, "choose the TV's profile in the settings")
			return store.User{}, nil, false
		}
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the profile")
		return store.User{}, nil, false
	}
	return u, vals, true
}

// hasMusicServer: a media server whose driver can list music is set up. Whether
// it has a music library is only known when the page is opened.
func (h *TVHub) hasMusicServer(ctx context.Context) bool {
	if h.Library == nil || h.Library.Instances == nil {
		return false
	}
	servers, err := h.Library.musicServers(ctx)
	return err == nil && len(servers) > 0
}

// discoverTab says whether the Mediathek gets the Discover tab: the request manager is set up (address and key) and the
// profile has the right to request. Nothing is asked of the manager here.
func (h *TVHub) discoverTab(ctx context.Context, u store.User) bool {
	if h.Library == nil || !perm.For(u).Has(perm.LibraryRequest) {
		return false
	}
	_, ok := h.Library.seerrConn(ctx)
	return ok
}

// fileOps says whether the recording locations can be read here: DreamHub runs on the box and has locations.
func (h *TVHub) fileOps(ctx context.Context) bool {
	if h.Library == nil {
		return false
	}
	src := h.Library.folderSource()
	if src == nil {
		return false
	}
	_, ok := src.FolderRoots(ctx)
	return ok
}
