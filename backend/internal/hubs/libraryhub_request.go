package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Jellyseerr requests (docs/PLAN_LIBRARY.md, decision 14; stage 6). The request
// manager is optional. Asking for a title starts a download somewhere else
// (Sonarr / Radarr behind it), so the preview says so in plain words and the
// request is a plan the person confirms. The state of a title is read live
// (cached for a minute) and never stored.

const (
	CodeLibraryRequestOff     = "library_request_off"     // no request manager set up
	CodeLibraryRequestFailed  = "library_request_failed"  // it did not answer, or the key is wrong
	CodeLibraryRequestRefused = "library_request_refused" // it said no (already requested)
	CodeLibraryRequestUnknown = "library_request_unknown" // it does not know the title
	CodeLibraryRequestNoID    = "library_request_noid"    // the title has no TMDB id
)

const (
	reqTTL     = time.Minute
	reqMaxKeys = 40
)

type reqCached struct {
	state jellyseerr.State
	at    time.Time
}

// seerrConn is the address and key from the settings; ok is false when the
// connector is not set up.
func (h *LibraryHub) seerrConn(ctx context.Context) (jellyseerr.Conn, bool) {
	if h.Seerr == nil || h.Settings == nil {
		return jellyseerr.Conn{}, false
	}
	v, err := h.Settings.Values(ctx, h.SettingsUser)
	if err != nil {
		return jellyseerr.Conn{}, false
	}
	c := jellyseerr.Conn{URL: strings.TrimRight(v.String(connector.KeyJellyseerrURL), "/"), APIKey: v.String(connector.KeyJellyseerrAPIKey)}
	return c, c.URL != "" && c.APIKey != ""
}

// parseReqKey reads "film:603" / "series:1399".
func parseReqKey(k string) (string, int64, bool) {
	kind, id, ok := strings.Cut(k, ":")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || (kind != jellyseerr.Film && kind != jellyseerr.Series) || err != nil || n <= 0 {
		return "", 0, false
	}
	return kind, n, true
}

func (h *LibraryHub) lookup(ctx context.Context, c jellyseerr.Conn, kind string, id int64, fresh bool) (jellyseerr.State, error) {
	k := kind + ":" + strconv.FormatInt(id, 10)
	h.reqMu.Lock()
	if e, ok := h.reqCache[k]; ok && !fresh && h.now().Sub(e.at) < reqTTL {
		h.reqMu.Unlock()
		return e.state, nil
	}
	h.reqMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	s, err := h.Seerr.Lookup(ctx, c, kind, id)
	if err != nil {
		return jellyseerr.None, err
	}
	h.reqMu.Lock()
	if h.reqCache == nil {
		h.reqCache = map[string]reqCached{}
	}
	h.reqCache[k] = reqCached{s, h.now()}
	h.reqMu.Unlock()
	return s, nil
}

// requestStates answers GET /api/v1/library/requests?k=film:603&k=series:1399:
// whether the request manager is set up, and each title's state. A title it
// cannot read is left out (the screen shows nothing for it); a manager that
// does not answer is `available: false`.
func (h *LibraryHub) requestStates(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"configured": false, "available": false, "states": map[string]jellyseerr.State{}}
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	res["configured"] = true
	states := map[string]jellyseerr.State{}
	available, tried := true, 0
	for _, k := range r.URL.Query()["k"] {
		kind, id, ok := parseReqKey(k)
		if !ok || tried >= reqMaxKeys {
			continue
		}
		tried++
		s, err := h.lookup(r.Context(), c, kind, id, false)
		switch {
		case err == nil:
			states[k] = s
		case errors.Is(err, jellyseerr.ErrUnknownTitle):
		default:
			available = false
		}
		if !available {
			break
		}
	}
	res["available"] = available
	if available {
		res["states"] = states
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

type libRequestBody struct {
	Kind  string   `json:"kind"`
	TMDB  int64    `json:"tmdb"`
	IDs   []string `json:"ids"`
	Title string   `json:"title"`
	// Seasons is the seasons of a series to ask for; none means all of them.
	Seasons []int `json:"seasons"`
}

// planRequest previews a request (REST). See buildRequest.
func (h *LibraryHub) planRequest(w http.ResponseWriter, r *http.Request) {
	var body libRequestBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"kind","tmdb","title"}`)
		return
	}
	user, _ := httpx.User(r.Context())
	p, err := h.buildRequest(r.Context(), user, body)
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// requestSeasons answers GET /api/v1/library/requests/seasons?tmdb=1399: the
// seasons of a series the request manager lists, for the preview's choice.
func (h *LibraryHub) requestSeasons(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("tmdb"), 10, 64)
	c, ok := h.seerrConn(r.Context())
	switch {
	case id <= 0:
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "tmdb must be a number")
		return
	case !ok:
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryRequestOff, "no request manager is set up")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	ss, err := h.Seerr.Seasons(ctx, c, id)
	if err != nil {
		h.requestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"seasons": ss})
}

// buildRequest previews a request. The change line says a download starts
// elsewhere; applying asks the manager again first (a plan for a title that
// was requested meanwhile is stale), requests, then reads the state back.
func (h *LibraryHub) buildRequest(ctx context.Context, user store.User, body libRequestBody) (plan.Plan, error) {
	title := strings.TrimSpace(body.Title)
	if body.TMDB <= 0 {
		body.TMDB, _ = jellyseerr.ParseTMDB(body.IDs)
	}
	if (body.Kind != jellyseerr.Film && body.Kind != jellyseerr.Series) || title == "" || len(title) > 200 {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_body", "a request needs a kind (film or series) and a title")
	}
	if body.TMDB <= 0 {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeLibraryRequestNoID, "the title has no TMDB id, so it cannot be requested")
	}
	seasons, ok := cleanSeasons(body.Seasons)
	if !ok || (body.Kind == jellyseerr.Film && len(seasons) > 0) {
		return plan.Plan{}, newPlanError(http.StatusBadRequest, "invalid_body", "seasons are numbers from 1, and only a series has them")
	}
	c, ok := h.seerrConn(ctx)
	if !ok {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeLibraryRequestOff, "no request manager is set up")
	}
	state, err := h.lookup(ctx, c, body.Kind, body.TMDB, true)
	if err != nil {
		var f *plan.Failure
		if errors.As(requestFailure(err), &f) {
			return plan.Plan{}, newPlanError(f.Status, f.Code, f.Message)
		}
		return plan.Plan{}, err
	}
	fingerprint := string(state)
	if body.Kind == jellyseerr.Series && len(seasons) > 0 {
		// single seasons of a series that is partly there or requested: each
		// season asked for must be free itself (RC100 step 6)
		fp, err := h.seasonsFree(ctx, c, body.TMDB, seasons)
		if err != nil {
			return plan.Plan{}, err
		}
		fingerprint = fp
	} else if state != jellyseerr.None && state != jellyseerr.Declined {
		return plan.Plan{}, newPlanError(http.StatusConflict, CodeLibraryNothingToChange, "this title was requested already")
	}
	kind, id := body.Kind, body.TMDB
	after := map[string]any{"title": title, "kind": kind, "state": "requested", "downloadStartsElsewhere": true}
	detail := map[string]any{"kind": kind, "tmdb": id}
	if len(seasons) > 0 {
		after["seasons"] = seasons
		detail["seasons"] = seasons
	}
	return h.Plans.Create(ctx, user, plan.Draft{
		Action: "library.request",
		Changes: []plan.Change{{Type: "library.request",
			Before: map[string]any{"title": title, "state": string(state)},
			After:  after}},
		Summary:     fmt.Sprintf("Jellyseerr request: %s", title),
		Detail:      detail,
		Fingerprint: fingerprint,
		Current: func(ctx context.Context) (string, error) {
			if kind == jellyseerr.Series && len(seasons) > 0 {
				return h.seasonsState(ctx, c, id, seasons)
			}
			s, err := h.lookup(ctx, c, kind, id, true)
			return string(s), err
		},
		Execute: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := h.Seerr.Request(ctx, c, kind, id, seasons); err != nil {
				return requestFailure(err)
			}
			if s, err := h.lookup(ctx, c, kind, id, true); err == nil && (s == jellyseerr.None || s == jellyseerr.Declined) {
				return &plan.Failure{Status: http.StatusBadGateway, Code: CodeLibraryRequestFailed, Message: "the request manager said done, but the title is not requested", Err: errors.New("not verified")}
			}
			// DreamHub's own note of who asked (X-D6); the list reads it again.
			if h.Store != nil {
				_ = h.Store.RequestLogAdd(ctx, kind, id, user.ID, h.now().Unix())
			}
			h.reqMu.Lock()
			h.reqListCache = reqListCached{}
			h.reqMu.Unlock()
			return nil
		},
	}), nil
}

// seasonsState is the state of the seasons asked for, one word each.
func (h *LibraryHub) seasonsState(ctx context.Context, c jellyseerr.Conn, id int64, want []int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	ss, err := h.Seerr.Seasons(ctx, c, id)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, n := range want {
		st := "unknown"
		for _, s := range ss {
			if s.Number == n {
				st = string(s.State)
			}
		}
		parts = append(parts, strconv.Itoa(n)+"="+st)
	}
	return strings.Join(parts, ","), nil
}

// seasonsFree is the fingerprint when every season asked for exists and is
// not requested or there yet; else a plan error saying so.
func (h *LibraryHub) seasonsFree(ctx context.Context, c jellyseerr.Conn, id int64, want []int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	ss, err := h.Seerr.Seasons(ctx, c, id)
	if err != nil {
		var f *plan.Failure
		if errors.As(requestFailure(err), &f) {
			return "", newPlanError(f.Status, f.Code, f.Message)
		}
		return "", err
	}
	var parts []string
	for _, n := range want {
		found := false
		for _, s := range ss {
			if s.Number != n {
				continue
			}
			found = true
			if s.State != jellyseerr.None && s.State != jellyseerr.Declined && s.State != "" {
				return "", newPlanError(http.StatusConflict, CodeLibraryNothingToChange, "this season was requested already")
			}
			parts = append(parts, strconv.Itoa(n)+"="+string(s.State))
		}
		if !found {
			return "", newPlanError(http.StatusBadRequest, "invalid_body", "the request manager lists no such season")
		}
	}
	return strings.Join(parts, ","), nil
}

// cleanSeasons sorts and de-duplicates the seasons asked for; false when one
// is not a plausible season number.
func cleanSeasons(in []int) ([]int, bool) {
	if len(in) > 100 {
		return nil, false
	}
	seen := map[int]bool{}
	var out []int
	for _, n := range in {
		if n < 1 || n > 500 {
			return nil, false
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, true
}

func requestFailure(err error) error {
	switch {
	case errors.Is(err, jellyseerr.ErrRefused):
		return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryRequestRefused, Message: "the request manager did not accept the request", Err: err}
	case errors.Is(err, jellyseerr.ErrUnknownTitle):
		return &plan.Failure{Status: http.StatusConflict, Code: CodeLibraryRequestUnknown, Message: "the request manager does not know this title", Err: err}
	}
	return &plan.Failure{Status: http.StatusBadGateway, Code: CodeLibraryRequestFailed, Message: "the request manager does not answer or rejected the key", Err: err}
}

func (h *LibraryHub) requestError(w http.ResponseWriter, r *http.Request, err error) {
	var f *plan.Failure
	if errors.As(requestFailure(err), &f) {
		httpx.WriteError(w, r, f.Status, f.Code, f.Message)
	}
}

// requestCapability is the plan capability an assistant proposes a request
// with. It only prepares the plan: a person previews and confirms it in
// DreamHub (propose only, never applied by a token).
func (h *LibraryHub) requestCapability() capability.Entry {
	seasons := &capability.Schema{Type: capability.Array, Description: "seasons of a series to ask for (numbers from 1); leave out for all seasons", MaxItems: 100,
		Items: prop(capability.Integer, "season number")}
	return capability.Entry{
		ID: "library.request", Kind: capability.Plan, Hub: hub.IDLibrary, Perm: perm.LibraryRequest,
		Title:       "Plan a request for a title that is not in the library",
		Description: "Prepares asking the request manager (Jellyseerr) for a film or series that no media server has, and returns a preview. It changes nothing: a person has to review and apply the plan in DreamHub, and a confirmed request starts a download somewhere else. Take the TMDB number from the library search, never invent it.",
		Input: required(obj(map[string]*capability.Schema{
			"kind":    str("film or series", 10),
			"tmdb":    prop(capability.Integer, "the title's TMDB number"),
			"title":   {Type: capability.String, Description: "the title's name, for the preview", MaxLength: 200, Untrusted: true},
			"seasons": seasons,
		}), "kind", "tmdb", "title"),
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			var req libRequestBody
			if err := bindArgs(args, &req); err != nil {
				return plan.Plan{}, err
			}
			pl, err := h.buildRequest(ctx, c.User, req)
			return pl, capabilityPlanError(err)
		},
	}
}

// requestTest answers POST /api/v1/library/requests/test: whether the saved
// address and key reach the request manager (Settings → Library, "Test
// connection"). It changes nothing; the answer is a code the screen words
// (never the manager's own text, which may carry the address).
func (h *LibraryHub) requestTest(w http.ResponseWriter, r *http.Request) {
	c, ok := h.seerrConn(r.Context())
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "code": "not_configured"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	v, err := h.Seerr.Version(ctx, c)
	switch {
	case errors.Is(err, jellyseerr.ErrUnauthorized):
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "code": "unauthorized"})
	case err != nil:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "code": "unreachable"})
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "code": "ok", "version": v})
	}
}
