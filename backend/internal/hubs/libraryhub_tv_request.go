package hubs

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
)

// Ask for a missing season from the TV (RC100 step 6). The series detail asks
// `GET tv/request/{key}` once: whether the request manager is set up and
// reachable, and the state of each season. The plan is the web's request plan
// for that one season (preview first; applied with POST plans/{token}/apply).
// Single new episodes are out.

type tvRequestSeason struct {
	N int    `json:"n"`
	S string `json:"s"` // none | pending | processing | partial | available | declined
}

// tvRequestOf finds the TMDB id of a series card; ok is false for a title the
// index does not know or one without a TMDB id.
func (h *LibraryHub) tvRequestTMDB(r *http.Request, key string) (int64, bool) {
	instance, ref, ok := splitKey(key)
	if !ok || h.Index == nil {
		return 0, false
	}
	row, found, err := h.Index.Get(r.Context(), instance, ref)
	if err != nil || !found || row.Kind != "series" {
		return 0, false
	}
	return jellyseerr.ParseTMDB(row.IDs)
}

// tvRequestState answers GET /library/tv/request/{key}: `can` is true when a
// season may be asked for (set up, reachable, the series has a TMDB id).
func (h *LibraryHub) tvRequestState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"v": tvVersion, "can": false, "se": []tvRequestSeason{}}
	key := r.PathValue("key")
	c, conf := h.seerrConn(r.Context())
	if kind, tmdb, isReq := parseReqKey(key); isReq && conf { // a title outside the library (the Discover tab): "film:603", "series:1399"
		h.tvRequestStateOf(w, r, c, kind, tmdb, out)
		return
	}
	id, ok := h.tvRequestTMDB(r, key)
	if !ok || !conf {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	ss, err := h.Seerr.Seasons(ctx, c, id)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	se := make([]tvRequestSeason, 0, len(ss))
	for _, s := range ss {
		st := string(s.State)
		if st == "" {
			st = string(jellyseerr.None)
		}
		se = append(se, tvRequestSeason{N: s.Number, S: st})
	}
	out["can"] = len(se) > 0
	out["se"] = se
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvRequestStateOf answers for a title outside the library: `can` when it may be asked for (a film that nobody asked for, a
// series with a free season), its state `st`, and for a series the seasons (`se`) with theirs.
func (h *LibraryHub) tvRequestStateOf(w http.ResponseWriter, r *http.Request, c jellyseerr.Conn, kind string, tmdb int64, out map[string]any) {
	st, err := h.lookup(r.Context(), c, kind, tmdb, true)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out["st"] = string(st)
	if kind == jellyseerr.Film {
		out["can"] = st == jellyseerr.None || st == jellyseerr.Declined
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	ss, err := h.Seerr.Seasons(r.Context(), c, tmdb)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	se := make([]tvRequestSeason, 0, len(ss))
	free := false
	for _, s := range ss {
		state := string(s.State)
		if state == "" {
			state = string(jellyseerr.None)
		}
		free = free || state == string(jellyseerr.None) || state == string(jellyseerr.Declined)
		se = append(se, tvRequestSeason{N: s.Number, S: state})
	}
	out["se"], out["can"] = se, free
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvRequestPlan answers POST /library/tv/request/plan {key, season}. For a title outside the library (`key` is
// "film:603" or "series:1399") it also takes `title` and, for a series, `seasons` (none: every season).
func (h *LibraryHub) tvRequestPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key     string `json:"key"`
		Season  int    `json:"season"`
		Title   string `json:"title"`
		Seasons []int  `json:"seasons"`
	}
	err := httpx.DecodeJSON(r, &body)
	if err == nil {
		if kind, tmdb, ok := parseReqKey(body.Key); ok {
			h.tvRequestPlanOutside(w, r, kind, tmdb, body.Title, body.Seasons)
			return
		}
	}
	if err != nil || body.Season < 1 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"key": "<series key>", "season": <number from 1>}`)
		return
	}
	id, ok := h.tvRequestTMDB(r, body.Key)
	if !ok {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryRequestNoID, "the series has no TMDB id, so it cannot be requested")
		return
	}
	title := ""
	if instance, ref, ok := splitKey(body.Key); ok {
		if row, found, err := h.Index.Get(r.Context(), instance, ref); err == nil && found {
			title = row.Title
		}
	}
	user, _ := httpx.User(r.Context())
	p, err := h.buildRequest(r.Context(), user, libRequestBody{Kind: jellyseerr.Series, TMDB: id, Title: title, Seasons: []int{body.Season}})
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	lines := []string{strings.TrimSpace(title), strconv.Itoa(body.Season)}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "token": p.ID, "lines": lines, "n": 1, "season": body.Season})
}

func (h *LibraryHub) tvRequestPlanOutside(w http.ResponseWriter, r *http.Request, kind string, tmdb int64, title string, seasons []int) {
	user, _ := httpx.User(r.Context())
	title = strings.TrimSpace(title)
	p, err := h.buildRequest(r.Context(), user, libRequestBody{Kind: kind, TMDB: tmdb, Title: title, Seasons: seasons})
	if err != nil {
		writePlanError(w, r, err)
		return
	}
	lines := []string{title}
	for _, s := range seasons {
		lines = append(lines, strconv.Itoa(s))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "token": p.ID, "lines": lines, "n": max(1, len(seasons)), "kind": kind})
}
