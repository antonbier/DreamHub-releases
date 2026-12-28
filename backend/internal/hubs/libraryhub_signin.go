package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Finding a server to add (L3c): Plex's code sign-in, Jellyfin's account
// list, and "sync now". Nothing here writes a server: the sign-in ends in the
// add preview of libraryhub_instances.go, so the person confirms what is
// added. The Plex account token stays in memory for the few minutes the
// sign-in takes; the answers never carry a token.

type libPin struct {
	pin       plex.Pin
	token     string
	resources []plex.Resource
}

func (h *LibraryHub) plexClientID(ctx context.Context) (string, error) {
	h.signMu.Lock()
	id := h.clientID
	h.signMu.Unlock()
	if id != "" {
		return id, nil
	}
	if h.Settings == nil {
		return "", errors.New("no settings")
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		return "", err
	}
	id = v.String(connector.KeyPlexClientID)
	if id == "" {
		id = "dreamhub-" + randomHex(12)
		raw, _ := json.Marshal(id)
		if err := h.Settings.Update(ctx, h.SettingsUser, map[string]json.RawMessage{connector.KeyPlexClientID: raw}); err != nil {
			return "", err
		}
	}
	if c, ok := h.Plex.(*plex.HTTPClient); ok {
		c.ClientID = id
	}
	h.signMu.Lock()
	h.clientID = id
	h.signMu.Unlock()
	return id, nil
}

func (h *LibraryHub) plexStart(w http.ResponseWriter, r *http.Request) {
	if h.Plex == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNotEditable, "Plex is not available")
		return
	}
	clientID, err := h.plexClientID(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the Plex client identifier")
		return
	}
	pin, err := h.Plex.CreatePin(r.Context(), clientID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "plex_tv_unavailable", "plex.tv doesn't answer")
		return
	}
	h.signMu.Lock()
	if h.pins == nil {
		h.pins = map[int64]*libPin{}
	}
	for id, p := range h.pins {
		if h.now().After(p.pin.ExpiresAt) {
			delete(h.pins, id)
		}
	}
	h.pins[pin.ID] = &libPin{pin: pin}
	h.signMu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": pin.ID, "code": pin.Code, "expiresAt": pin.ExpiresAt, "linkUrl": "https://plex.tv/link"})
}

func (h *LibraryHub) pinFor(r *http.Request) (*libPin, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, false
	}
	h.signMu.Lock()
	defer h.signMu.Unlock()
	p, ok := h.pins[id]
	return p, ok
}

func (h *LibraryHub) plexCheck(w http.ResponseWriter, r *http.Request) {
	p, ok := h.pinFor(r)
	if !ok || h.Plex == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "expired"})
		return
	}
	clientID, _ := h.plexClientID(r.Context())
	if p.token == "" {
		token, err := h.Plex.CheckPin(r.Context(), clientID, p.pin.ID)
		switch {
		case errors.Is(err, plex.ErrPinExpired):
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "expired"})
			return
		case err != nil:
			httpx.WriteError(w, r, http.StatusBadGateway, "plex_tv_unavailable", "plex.tv doesn't answer")
			return
		case token == "":
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "waiting"})
			return
		}
		res, err := h.Plex.Resources(r.Context(), clientID, token)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "plex_tv_unavailable", "plex.tv doesn't answer")
			return
		}
		h.signMu.Lock()
		p.token, p.resources = token, res
		h.signMu.Unlock()
	}
	servers := []serverView{}
	for _, res := range p.resources {
		conns := []plex.Connection{}
		for _, c := range res.Connections {
			if !c.Relay {
				conns = append(conns, c)
			}
		}
		servers = append(servers, serverView{Name: res.Name, ID: res.ClientIdentifier, Owned: res.Owned, Connections: conns})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "linked", "servers": servers})
}

// plexPlan turns the chosen server and address into the add (or re-sign-in)
// preview. The address must answer as that server.
func (h *LibraryHub) plexPlan(w http.ResponseWriter, r *http.Request) {
	p, ok := h.pinFor(r)
	if !ok || p.token == "" {
		httpx.WriteError(w, r, http.StatusConflict, "plex_login_expired", "sign in again")
		return
	}
	var in struct {
		ServerID string `json:"serverId"`
		URL      string `json:"url"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"serverId", "url"}`)
		return
	}
	var res *plex.Resource
	for i := range p.resources {
		if p.resources[i].ClientIdentifier == in.ServerID {
			res = &p.resources[i]
		}
	}
	if res == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "plex_unknown_server", "not one of the account's servers")
		return
	}
	u, valid := cleanAddress(in.URL)
	if !valid {
		h.instanceBad(w, r, "url", "invalid")
		return
	}
	token := res.AccessToken
	if token == "" {
		token = p.token
	}
	// The address must answer as the chosen server (the add preview asks
	// again, but a wrong server is a different message).
	pctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	conn := plex.Conn{URL: u, Token: token}
	id, err := h.Plex.Identity(pctx, conn)
	if err == nil && id.MachineIdentifier != res.ClientIdentifier {
		httpx.WriteError(w, r, http.StatusConflict, "plex_wrong_server", "another Plex server answers at this address")
		return
	}
	if err == nil {
		_, err = h.Plex.Server(pctx, conn)
	}
	if err != nil {
		httpx.WriteErrorDetails(w, r, http.StatusConflict, "plex_unreachable_at", "the server doesn't answer at this address", map[string]any{"reason": plex.ReachReason(err)})
		return
	}
	fb := fallbackAddresses(res.Connections, u)
	if len(fb) > maxInstanceFallbackCount {
		fb = fb[:maxInstanceFallbackCount]
	}
	name := res.Name
	h.planAddBody(w, r, libInstanceBody{Kind: "plex", Name: &name, URL: &u, FallbackURLs: &fb, Secret: &token})
}

// jellyfinAccounts lists the accounts of a server for the key given in the
// request, or — on the instance route — for the key stored with it. The
// answer names the dialect the server itself reports.
func (h *LibraryHub) accountsFor(w http.ResponseWriter, r *http.Request, row libConnLike) {
	d, ok := h.Instances.Drivers[row.kind].(library.Accounter)
	if !ok {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNotEditable, "this kind of server has no account to choose")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	c := library.Conn{URL: row.url, Secret: row.secret, Dialect: row.dialect}
	id, err := h.Instances.Drivers[row.kind].Identify(ctx, c)
	if err != nil {
		h.instanceProbeError(w, r, err)
		return
	}
	c.Dialect = id.Dialect
	list, err := d.Accounts(ctx, c)
	if err != nil {
		h.instanceProbeError(w, r, err)
		return
	}
	if list == nil {
		list = []library.Account{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"accounts": list, "dialect": id.Dialect})
}

type libConnLike struct{ kind, url, secret, dialect string }

func (h *LibraryHub) accountsNew(w http.ResponseWriter, r *http.Request) {
	var body libInstanceBody
	if err := httpx.DecodeJSON(r, &body); err != nil || body.URL == nil || body.Secret == nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"kind", "url", "secret"}`)
		return
	}
	var row store.LibraryInstance
	row.Kind = body.Kind
	if f, ok := (libInstanceBody{URL: body.URL, Secret: body.Secret}).apply(&row); !ok {
		h.instanceBad(w, r, f, "invalid")
		return
	}
	h.accountsFor(w, r, libConnLike{kind: body.Kind, url: row.URL, secret: row.Secret})
}

func (h *LibraryHub) accountsOf(w http.ResponseWriter, r *http.Request) {
	row, _, ok := h.rowTarget(w, r)
	if !ok {
		return
	}
	h.accountsFor(w, r, libConnLike{kind: row.Kind, url: row.URL, secret: row.Secret, dialect: row.Dialect})
}

// syncNow asks for a full read of one server's libraries now.
func (h *LibraryHub) syncNow(w http.ResponseWriter, r *http.Request) {
	i, d, c, ok := h.writeTarget(w, r)
	if !ok {
		return
	}
	if _, running := h.syncing.LoadOrStore(i.ID, true); running {
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"started": false, "running": true})
		return
	}
	go func() {
		defer h.syncing.Delete(i.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
		defer cancel()
		_, err := h.Index.Refresh(ctx, index.Instance{ID: i.ID, Driver: d, Conn: c, Selection: i.Libraries}, true)
		h.Instances.Note(i.Slot, err)
	}()
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// serverLink is where a server's own web page lives, for "Open in Plex": the
// address in use and the machine id. Only for a kind with Caps.ServerLink;
// it is the one place an address leaves, to people who may watch.
func (h *LibraryHub) serverLink(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	if !i.Caps.ServerLink || i.Pending {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "this server has no page of its own")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"url": i.Active, "machineId": strings.TrimPrefix(i.ID, i.Kind+"-")})
}
