package hubs

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The Providers tab (docs/archive/IPTV_PLAN.md, "Menu and tabs", I2.2): the places
// internet channels come from. A Playlist is added by an address after that
// address answered with a list; the Netcast sources of the box appear beside
// it, read-only (the Netcast tab manages their files). The address a person
// gave may hold a login: it is kept in the provider's config and never
// returned, shown or logged — only the form without user info and query is.

const (
	CodeIPTVProviderExists = "iptv_provider_exists"
	CodeIPTVBadKind        = "iptv_provider_kind"
	CodeIPTVBadXtream      = "iptv_xtream_invalid" // host, user name or password missing or not usable
	providerNameMax        = 80
)

type iptvProviderView struct {
	ID        int64  `json:"id,omitempty"` // stored providers
	Ref       string `json:"ref"`          // "p:<id>" or "netcast:<source id>", as favourites name it
	Kind      string `json:"kind"`         // playlist | xtream | file | netcast
	Name      string `json:"name"`
	Address   string `json:"address"` // without login, query and fragment
	WithLogin bool   `json:"withLogin,omitempty"`
	XMLTV     bool   `json:"xmltv,omitempty"`    // xtream: the account's xmltv.php is a guide source
	ReadOnly  bool   `json:"readOnly,omitempty"` // managed elsewhere (the Netcast tab)
	Channels  int    `json:"channels,omitempty"` // set when the list was just read
}

func viewStoredProvider(p store.IPTVProvider, withLogin bool) iptvProviderView {
	return iptvProviderView{ID: p.ID, Ref: "p:" + strconv.FormatInt(p.ID, 10), Kind: p.Kind, Name: p.Name, Address: p.DisplayURL, WithLogin: withLogin}
}

// viewXtream shows an Xtream provider: its host, "with login", and whether
// its xmltv.php is a guide source. The login itself is never in it.
func viewXtream(p store.IPTVProvider, config string) iptvProviderView {
	v := viewStoredProvider(p, true)
	if c, err := iptvprovider.ParseXtreamConfig(config); err == nil {
		v.XMLTV = c.XMLTV
	}
	return v
}

// providerURL reads the address out of a stored playlist config.
func providerURL(config string) string {
	var c struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal([]byte(config), &c)
	return c.URL
}

// sameAddress: two playlist addresses that lead to the same list — the scheme
// and host are case-insensitive and a fragment is never sent.
func sameAddress(a, b string) bool {
	if a == b {
		return true
	}
	key := func(raw string) string {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return raw
		}
		u.Scheme, u.Host, u.Fragment = strings.ToLower(u.Scheme), strings.ToLower(u.Host), ""
		return u.String()
	}
	return key(a) == key(b)
}

func providerName(name, url string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if name == "" {
		name = iptv.Host(url)
	}
	if utf8.RuneCountInString(name) > providerNameMax {
		name = string([]rune(name)[:providerNameMax])
	}
	return name
}

func (h *Channels) iptvProviders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stored, err := h.Store.IPTVProviders(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the providers")
		return
	}
	out := make([]iptvProviderView, 0, len(stored))
	for _, p := range stored {
		full, err := h.Store.IPTVProvider(ctx, p.ID)
		if err != nil {
			continue
		}
		switch p.Kind {
		case iptvprovider.KindPlaylist:
			out = append(out, viewStoredProvider(p, iptv.HasLogin(providerURL(full.Config))))
		case iptvprovider.KindXtream:
			out = append(out, viewXtream(p, full.Config))
		case iptvprovider.KindFile, iptvprovider.KindStreams:
			out = append(out, viewStoredProvider(p, false))
		}
	}
	// The Netcast sources of the box; the box being off or the plugin missing
	// only leaves them out.
	if nc, err := h.netcastProviders(ctx); err == nil {
		for _, n := range nc {
			info := n.Info()
			out = append(out, iptvProviderView{Ref: "netcast:" + n.ID(), Kind: iptvprovider.KindNetcast, Name: n.Name(), Address: info.DisplayURL, WithLogin: info.WithLogin, ReadOnly: true})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"providers": out})
}

// checkedPlaylist reads the list at rawURL once and returns how many channels
// it has; the error is a fetch error for writeFetchError.
func (h *Channels) checkedPlaylist(r *http.Request, rawURL string) (int, error) {
	p := iptvprovider.NewPlaylist(h.fetcher(), rawURL)
	chs, err := p.Channels(r.Context())
	if err != nil {
		return 0, err
	}
	if len(chs) == 0 {
		return 0, iptv.ErrNotPlaylist
	}
	return len(chs), nil
}

// providerExists: another provider of this box already has that address.
func (h *Channels) providerExists(r *http.Request, rawURL string, except int64) bool {
	list, err := h.Store.IPTVProviders(r.Context())
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.ID == except || p.Kind != iptvprovider.KindPlaylist {
			continue
		}
		if full, err := h.Store.IPTVProvider(r.Context(), p.ID); err == nil && sameAddress(providerURL(full.Config), rawURL) {
			return true
		}
	}
	return false
}

// xtreamExists: another Xtream provider of this box has that host and user.
func (h *Channels) xtreamExists(r *http.Request, c iptvprovider.XtreamConfig, except int64) bool {
	list, err := h.Store.IPTVProviders(r.Context())
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.ID == except || p.Kind != iptvprovider.KindXtream {
			continue
		}
		if full, err := h.Store.IPTVProvider(r.Context(), p.ID); err == nil {
			if o, err := iptvprovider.ParseXtreamConfig(full.Config); err == nil && o.Host == c.Host && o.Username == c.Username {
				return true
			}
		}
	}
	return false
}

// checkedXtream asks the account once and returns its live channel count; a
// refused login is iptvprovider.ErrLogin.
func (h *Channels) checkedXtream(r *http.Request, c iptvprovider.XtreamConfig) (int, error) {
	chs, err := iptvprovider.NewXtream(h.fetcher(), c.Host, c.Username, c.Password).Channels(r.Context())
	if err != nil {
		return 0, err
	}
	if len(chs) == 0 {
		return 0, iptv.ErrNotPlaylist
	}
	return len(chs), nil
}

func (h *Channels) addXtreamProvider(w http.ResponseWriter, r *http.Request, name, host, user, pass string, xmltv bool) {
	cfg, err := iptvprovider.ParseXtreamConfig(iptvprovider.XtreamConfig{Host: host, Username: strings.TrimSpace(user), Password: pass, XMLTV: xmltv}.JSON())
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeIPTVBadXtream, "an Xtream provider needs a http(s) address, a user name and a password")
		return
	}
	if h.xtreamExists(r, cfg, 0) {
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVProviderExists, "this account is already a provider")
		return
	}
	n, err := h.checkedXtream(r, cfg)
	if err != nil {
		writeFetchError(w, r, err)
		return
	}
	p := store.IPTVProvider{Kind: iptvprovider.KindXtream, Name: providerName(name, cfg.Host), DisplayURL: cfg.Host, Config: cfg.JSON()}
	id, err := h.Store.SaveIPTVProvider(r.Context(), p)
	if err != nil {
		slog.Warn("could not save the provider")
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	p.ID = id
	v := viewXtream(p, p.Config)
	v.Channels = n
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (h *Channels) addIPTVProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		URL      string `json:"url"`
		Host     string `json:"host"`
		Username string `json:"username"`
		Password string `json:"password"`
		XMLTV    bool   `json:"xmltv"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"kind","name","url"} or {"kind":"xtream","name","host","username","password"}`)
		return
	}
	if body.Kind == iptvprovider.KindXtream {
		h.addXtreamProvider(w, r, body.Name, body.Host, body.Username, body.Password, body.XMLTV)
		return
	}
	if body.Kind != iptvprovider.KindPlaylist {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeIPTVBadKind, "only a playlist or an Xtream account can be added here")
		return
	}
	rawURL := strings.TrimSpace(body.URL)
	if rawURL == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"url"}`)
		return
	}
	if h.providerExists(r, rawURL, 0) {
		httpx.WriteError(w, r, http.StatusConflict, CodeIPTVProviderExists, "this list is already a provider")
		return
	}
	n, err := h.checkedPlaylist(r, rawURL)
	if err != nil {
		writeFetchError(w, r, err)
		return
	}
	cfg, _ := json.Marshal(map[string]string{"url": rawURL})
	p := store.IPTVProvider{Kind: iptvprovider.KindPlaylist, Name: providerName(body.Name, rawURL), DisplayURL: iptv.Display(rawURL), Config: string(cfg)}
	id, err := h.Store.SaveIPTVProvider(r.Context(), p)
	if err != nil {
		slog.Warn("could not save the provider", "err", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	p.ID = id
	v := viewStoredProvider(p, iptv.HasLogin(rawURL))
	v.Channels = n
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (h *Channels) providerFromPath(w http.ResponseWriter, r *http.Request) (store.IPTVProvider, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		var p store.IPTVProvider
		p, err = h.Store.IPTVProvider(r.Context(), id)
		if err == nil {
			return p, true
		}
	}
	if err == nil || errors.Is(err, store.ErrIPTVProviderNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such provider")
	} else {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the provider")
	}
	return store.IPTVProvider{}, false
}

// editIPTVProvider renames a provider and/or gives it another address. A new
// address is read first; a failed edit changes nothing. An empty or missing
// url keeps the address (and its login).
func (h *Channels) editIPTVProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providerFromPath(w, r)
	if !ok {
		return
	}
	if p.Kind == iptvprovider.KindXtream {
		h.editXtreamProvider(w, r, p)
		return
	}
	if p.Kind == iptvprovider.KindFile || p.Kind == iptvprovider.KindStreams {
		h.editFileProvider(w, r, p)
		return
	}
	var body struct {
		Name *string `json:"name"`
		URL  string  `json:"url"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name"?, "url"?}`)
		return
	}
	cur := providerURL(p.Config)
	newURL := strings.TrimSpace(body.URL)
	n := 0
	if newURL != "" && newURL != cur {
		if h.providerExists(r, newURL, p.ID) {
			httpx.WriteError(w, r, http.StatusConflict, CodeIPTVProviderExists, "this list is already a provider")
			return
		}
		var err error
		if n, err = h.checkedPlaylist(r, newURL); err != nil {
			writeFetchError(w, r, err)
			return
		}
		cfg, _ := json.Marshal(map[string]string{"url": newURL})
		p.Config, p.DisplayURL, cur = string(cfg), iptv.Display(newURL), newURL
	} else {
		newURL = ""
	}
	if body.Name != nil {
		if name := strings.TrimSpace(*body.Name); name != "" {
			p.Name = providerName(name, cur)
		}
	}
	if err := h.Store.UpdateIPTVProvider(r.Context(), p, newURL); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	v := viewStoredProvider(p, iptv.HasLogin(cur))
	v.Channels = n
	httpx.WriteJSON(w, http.StatusOK, v)
}

// editXtreamProvider renames an Xtream provider and/or changes its host, user
// name, password or the xmltv switch. An empty field keeps what is stored (so
// the password never has to be sent back); a changed login is tried first and
// a failed edit changes nothing.
func (h *Channels) editXtreamProvider(w http.ResponseWriter, r *http.Request, p store.IPTVProvider) {
	var body struct {
		Name     *string `json:"name"`
		Host     string  `json:"host"`
		Username string  `json:"username"`
		Password string  `json:"password"`
		XMLTV    *bool   `json:"xmltv"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name"?, "host"?, "username"?, "password"?, "xmltv"?}`)
		return
	}
	cur, err := iptvprovider.ParseXtreamConfig(p.Config)
	if err != nil {
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, CodeIPTVBadKind, "this provider cannot be edited")
		return
	}
	next := cur
	if v := strings.TrimSpace(body.Host); v != "" {
		next.Host = v
	}
	if v := strings.TrimSpace(body.Username); v != "" {
		next.Username = v
	}
	if body.Password != "" {
		next.Password = body.Password
	}
	if body.XMLTV != nil {
		next.XMLTV = *body.XMLTV
	}
	if next, err = iptvprovider.ParseXtreamConfig(next.JSON()); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeIPTVBadXtream, "an Xtream provider needs a http(s) address, a user name and a password")
		return
	}
	n := 0
	if next.Host != cur.Host || next.Username != cur.Username || next.Password != cur.Password {
		if h.xtreamExists(r, next, p.ID) {
			httpx.WriteError(w, r, http.StatusConflict, CodeIPTVProviderExists, "this account is already a provider")
			return
		}
		if n, err = h.checkedXtream(r, next); err != nil {
			writeFetchError(w, r, err)
			return
		}
	}
	if body.Name != nil {
		if name := strings.TrimSpace(*body.Name); name != "" {
			p.Name = providerName(name, next.Host)
		}
	}
	p.Config, p.DisplayURL = next.JSON(), next.Host
	if err := h.Store.UpdateIPTVProvider(r.Context(), p, ""); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	v := viewXtream(p, p.Config)
	v.Channels = n
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *Channels) removeIPTVProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providerFromPath(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteIPTVProvider(r.Context(), p.ID); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not remove the provider")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkIPTVProvider answers "does this still answer": the channel count, or
// the fetch error.
func (h *Channels) checkIPTVProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providerFromPath(w, r)
	if !ok {
		return
	}
	prov, err := iptvprovider.FromRecord(h.fetcher(), p.Kind, p.Config)
	if err != nil {
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, CodeIPTVBadKind, "this provider cannot be checked")
		return
	}
	chs, err := prov.Channels(r.Context())
	if err == nil && len(chs) == 0 {
		err = iptv.ErrNotPlaylist
	}
	if err != nil {
		writeFetchError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "channels": len(chs)})
}

// readUploadedList reads the body of an upload as a list and says how many
// channels it holds; the list itself is returned as text for the config.
func (h *Channels) readUploadedList(w http.ResponseWriter, r *http.Request) ([]byte, int, bool) {
	raw, err := h.fetcher().ReadUpload(http.MaxBytesReader(w, r.Body, iptvMaxUploadSize+1))
	if err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			err = &iptv.FetchError{Kind: iptv.KindTooLarge}
		}
		writeFetchError(w, r, err)
		return nil, 0, false
	}
	n, err := iptvprovider.NewFile(raw).Channels(r.Context())
	if err == nil && len(n) == 0 {
		err = iptv.ErrNotPlaylist
	}
	if err != nil {
		writeFetchError(w, r, err)
		return nil, 0, false
	}
	return raw, len(n), true
}

// addIPTVFileProvider keeps an uploaded list as a source of its own
// (`POST /channels/iptv/providers/file?name=`); the body is the list.
func (h *Channels) addIPTVFileProvider(w http.ResponseWriter, r *http.Request) {
	raw, n, ok := h.readUploadedList(w, r)
	if !ok {
		return
	}
	name := providerName(r.URL.Query().Get("name"), "")
	if name == "" {
		name = "File"
	}
	p := store.IPTVProvider{Kind: iptvprovider.KindFile, Name: name, Config: iptvprovider.FileConfig(raw)}
	id, err := h.Store.SaveIPTVProvider(r.Context(), p)
	if err != nil {
		slog.Warn("could not save the provider", "err", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	p.ID = id
	v := viewStoredProvider(p, false)
	v.Channels = n
	httpx.WriteJSON(w, http.StatusCreated, v)
}

// replaceIPTVFile puts a new list in the place of a file source's list
// (`PUT /channels/iptv/providers/{id}/file`); favourites and links keep
// their source and find their channels by identity.
func (h *Channels) replaceIPTVFile(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providerFromPath(w, r)
	if !ok {
		return
	}
	if p.Kind != iptvprovider.KindFile {
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, CodeIPTVBadKind, "only a source from a file has a file to replace")
		return
	}
	raw, n, ok := h.readUploadedList(w, r)
	if !ok {
		return
	}
	p.Config = iptvprovider.FileConfig(raw)
	if err := h.Store.UpdateIPTVProvider(r.Context(), p, ""); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	v := viewStoredProvider(p, false)
	v.Channels = n
	httpx.WriteJSON(w, http.StatusOK, v)
}

// editFileProvider renames a source from a file; it has no address to change.
func (h *Channels) editFileProvider(w http.ResponseWriter, r *http.Request, p store.IPTVProvider) {
	var body struct {
		Name *string `json:"name"`
		URL  string  `json:"url"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || strings.TrimSpace(body.URL) != "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name"?}; a file has no address (replace the file instead)`)
		return
	}
	if body.Name != nil {
		if name := providerName(*body.Name, ""); name != "" {
			p.Name = name
		}
	}
	if err := h.Store.UpdateIPTVProvider(r.Context(), p, ""); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the provider")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, viewStoredProvider(p, false))
}
