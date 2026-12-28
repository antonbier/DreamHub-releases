package hubs

import (
	"encoding/base64"
	"errors"
	"hash/fnv"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The Xtream-compatible account of a feed (docs/archive/PLAN_FEEDS.md, X2). One
// feed is one account: the feed's number is the user name and its key the
// password (by design), so deleting the feed revokes
// the M3U addresses and the account together. Players send the login in the
// query (player_api.php?username=…&password=…) or in the path
// (/live/<user>/<pass>/<stream id>.ts); httpx.LoggedPath redacts the path
// and the query is never logged. The calls are the published ones that
// Xtream players use for live TV: player_api.php without an action (the
// login) and with get_live_categories, get_live_streams, get_short_epg and
// get_simple_data_table; xmltv.php (the feed's guide) and get.php (its
// playlist). Films and series are the boxes' recordings for a feed with
// recordings (X3, stream_feedxtreamvod.go), else empty lists.
//
// Everything comes from the feed cache, as the feed's files do: no request
// calls the box.

// The paths of the account. Xtream players append them to the server
// address they were given, so they sit at the root of DreamHub.
const (
	XtreamAPI   = "/player_api.php"
	XtreamXMLTV = "/xmltv.php"
	XtreamM3U   = "/get.php"
	XtreamLive  = "/live/"
	// The recordings (X3): films and episodes.
	XtreamMovie  = "/movie/"
	XtreamSeries = "/series/"
)

// IsXtreamSeriesStream tells a recording's stream address, /series/<user>/<pass>/<id>.<ext>, from
// the web UI's own pages under the same prefix (/series and /series/<id>).
func IsXtreamSeriesStream(path string) bool {
	rest, ok := strings.CutPrefix(path, XtreamSeries)
	return ok && len(strings.Split(rest, "/")) >= 3
}

// XtreamPaths are the patterns the router mounts ServeXtream on.
var XtreamPaths = []string{XtreamAPI, XtreamXMLTV, XtreamM3U, XtreamLive, XtreamMovie, XtreamSeries}

// xtreamNoLimit is the max_connections a feed without a limit of its own
// tells players (0 is not understood the same way by every player).
const xtreamNoLimit = 100

// xtreamIndex is a built feed as an Xtream account: each channel once, with
// a numeric stream id (players keep favourites by it) and the categories
// (the feed's groups) it is in.
type xtreamIndex struct {
	cats    []xtreamCat
	streams []xtreamStream
	byID    map[int]string               // stream id → channel id
	progs   map[string][]feeds.Programme // channel id → programmes by start

	// The recordings (X3), for a feed with recordings: films by their
	// categories (the folders), series by theirs.
	vodCats, seriesCats []xtreamCat
	films               []*xtreamRec
	series              []*xtreamSeries
	recByID             map[int]*xtreamRec
	seriesByID          map[int]*xtreamSeries
}

type xtreamCat struct {
	id   int
	name string
}

type xtreamStream struct {
	id   int
	ch   feeds.Channel
	cats []int
}

// xtreamNumber is a stable positive number for s: Xtream ids are numbers
// and must not move when a bouquet gains a channel. A clash (rare) takes the
// next free number, in the feed's order.
func xtreamNumber(s string, taken map[int]bool) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	n := int(h.Sum32() & 0x7fffffff)
	for n == 0 || taken[n] {
		n = (n + 1) & 0x7fffffff
	}
	taken[n] = true
	return n
}

func newXtreamIndex(entries []feeds.Entry, progs []feeds.Programme) *xtreamIndex {
	x := &xtreamIndex{byID: map[int]string{}, progs: map[string][]feeds.Programme{}, recByID: map[int]*xtreamRec{}, seriesByID: map[int]*xtreamSeries{}}
	catOf := map[string]int{}
	catTaken, streamTaken := map[int]bool{}, map[int]bool{}
	at := map[string]int{} // channel id → index in streams
	for _, e := range entries {
		cid, ok := catOf[e.Group]
		if !ok {
			cid = xtreamNumber("group:"+e.Group, catTaken)
			catOf[e.Group] = cid
			x.cats = append(x.cats, xtreamCat{cid, e.Group})
		}
		if i, ok := at[e.Channel.ID]; ok {
			if !containsInt(x.streams[i].cats, cid) {
				x.streams[i].cats = append(x.streams[i].cats, cid)
			}
			continue
		}
		id := xtreamNumber("channel:"+e.Channel.ID, streamTaken)
		at[e.Channel.ID] = len(x.streams)
		x.byID[id] = e.Channel.ID
		x.streams = append(x.streams, xtreamStream{id: id, ch: e.Channel, cats: []int{cid}})
	}
	for _, p := range progs {
		if _, ok := at[p.Channel]; ok && p.Title != "" && p.Stop.After(p.Start) {
			x.progs[p.Channel] = append(x.progs[p.Channel], p)
		}
	}
	for _, l := range x.progs {
		sort.SliceStable(l, func(i, j int) bool { return l[i].Start.Before(l[j].Start) })
	}
	return x
}

func containsInt(l []int, n int) bool {
	for _, x := range l {
		if x == n {
			return true
		}
	}
	return false
}

func reqBaseOf(r *http.Request) reqBase {
	return reqBase{Scheme: requestScheme(r), Host: r.Host}
}

// requestScheme is how the player reached DreamHub: https on the own secure
// port, and also when a reverse proxy in front says so (X-Forwarded-Proto).
// Only an upgrade to https is taken from the header; the host stays the one
// of the request, so a feed never names the container's own address.
func requestScheme(r *http.Request) string {
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https") {
		return "https"
	}
	return "http"
}

// xtreamLogin finds the feed of a login. Every miss is the same false.
func (h *Stream) xtreamLogin(r *http.Request, user, pass string) (store.Feed, bool) {
	if h.Feeds == nil || h.FeedCache == nil || !feeds.ValidKey(pass) {
		return store.Feed{}, false
	}
	f, err := h.Feeds.FeedByKey(r.Context(), pass)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && h.Log != nil {
			h.Log.Error("feed lookup failed", "requestId", httpx.RequestID(r.Context()))
		}
		return store.Feed{}, false
	}
	if user != strconv.FormatInt(f.ID, 10) {
		return store.Feed{}, false
	}
	return f, true
}

// ServeXtream answers the account's paths (XtreamPaths). A login that
// fails is told so by player_api.php in the protocol's own words (auth 0),
// the same for every reason; the files and streams answer the feed door's
// one 404.
func (h *Stream) ServeXtream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	q := r.URL.Query()
	switch r.URL.Path {
	case XtreamAPI:
		f, ok := h.xtreamLogin(r, q.Get("username"), q.Get("password"))
		if !ok {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"user_info": map[string]any{"auth": 0}})
			return
		}
		h.xtreamAPI(w, r, f)
	case XtreamXMLTV, XtreamM3U:
		f, ok := h.xtreamLogin(r, q.Get("username"), q.Get("password"))
		if !ok {
			notFound()
			return
		}
		built, ready := h.FeedCache.files(f, reqBaseOf(r))
		name := "epg.xml"
		if r.URL.Path == XtreamM3U {
			name = "playlist.m3u"
		}
		h.serveFeedFile(w, r, f, built, ready, name)
	default:
		if strings.HasPrefix(r.URL.Path, XtreamMovie) || strings.HasPrefix(r.URL.Path, XtreamSeries) {
			h.xtreamRecording(w, r)
			return
		}
		// /live/<user>/<pass>/<stream id>[.ts]
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, XtreamLive), "/")
		if len(parts) != 3 {
			notFound()
			return
		}
		f, ok := h.xtreamLogin(r, parts[0], parts[1])
		if !ok {
			notFound()
			return
		}
		n, err := strconv.Atoi(strings.TrimSuffix(parts[2], ".ts"))
		if err != nil || n <= 0 {
			notFound()
			return
		}
		built, ready := h.FeedCache.files(f, reqBaseOf(r))
		if !ready {
			h.serveFeedStream(w, r, f, nil, false, "x.ts")
			return
		}
		ch, ok := built.xtream.byID[n]
		if !ok {
			notFound()
			return
		}
		h.serveFeedStream(w, r, f, built, true, ch+".ts")
	}
}

// xtreamAPI is player_api.php after a good login.
func (h *Stream) xtreamAPI(w http.ResponseWriter, r *http.Request, f store.Feed) {
	q := r.URL.Query()
	action := q.Get("action")
	switch action {
	case "":
		h.xtreamAccount(w, r, f)
		return
	case "get_live_categories", "get_live_streams", "get_short_epg", "get_simple_data_table",
		"get_vod_categories", "get_vod_streams", "get_vod_info", "get_series_categories", "get_series", "get_series_info":
	default:
		// A real panel answers an action it does not know with an empty
		// list; a player probing a newer one then just shows nothing.
		if strings.HasPrefix(action, "get_") {
			httpx.WriteJSON(w, http.StatusOK, []any{})
			return
		}
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_action", "unknown action")
		return
	}
	if !f.Recordings && xtreamNoRecordings(w, action) {
		return
	}
	built, ready := h.FeedCache.files(f, reqBaseOf(r))
	if !ready {
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "feed_preparing", "the feed is being prepared")
		return
	}
	x := built.xtream
	if h.xtreamVOD(w, r, f, x, action) {
		return
	}
	switch action {
	case "get_live_categories":
		out := make([]map[string]any, 0, len(x.cats))
		for _, c := range x.cats {
			out = append(out, map[string]any{"category_id": strconv.Itoa(c.id), "category_name": c.name, "parent_id": 0})
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	case "get_live_streams":
		if r.Method == http.MethodGet {
			h.touchFeed(r, f, store.FeedFilePlaylist)
		}
		h.xtreamStreams(w, r, f, x, q.Get("category_id"))
	default:
		n, _ := strconv.Atoi(q.Get("stream_id"))
		limit := 0
		if action == "get_short_epg" {
			limit = 4
			if l, err := strconv.Atoi(q.Get("limit")); err == nil && l > 0 {
				limit = min(l, 100)
			}
		}
		h.xtreamGuide(w, x.progs[x.byID[n]], limit)
	}
}

// xtreamAccount is the login answer: user_info and server_info.
func (h *Stream) xtreamAccount(w http.ResponseWriter, r *http.Request, f store.Feed) {
	now := h.FeedCache.now().UTC()
	maxConns := f.MaxStreams
	if maxConns <= 0 {
		maxConns = xtreamNoLimit
	}
	h.feedRelaysMu.Lock()
	active := h.feedRelays[f.ID]
	h.feedRelaysMu.Unlock()
	u, _ := url.Parse(baseURL(f, reqBaseOf(r)))
	port, httpsPort := u.Port(), ""
	if u.Scheme == "https" {
		if port == "" {
			port = "443"
		}
		httpsPort = port
	} else if port == "" {
		port = "80"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user_info": map[string]any{
			"username":               strconv.FormatInt(f.ID, 10),
			"password":               f.Key,
			"message":                "",
			"auth":                   1,
			"status":                 "Active",
			"exp_date":               nil,
			"is_trial":               "0",
			"active_cons":            strconv.Itoa(active),
			"created_at":             strconv.FormatInt(f.CreatedAt.Unix(), 10),
			"max_connections":        strconv.Itoa(maxConns),
			"allowed_output_formats": []string{"ts"},
		},
		"server_info": map[string]any{
			"url":             u.Hostname(),
			"port":            port,
			"https_port":      httpsPort,
			"server_protocol": u.Scheme,
			"rtmp_port":       "",
			"timezone":        "UTC",
			"timestamp_now":   now.Unix(),
			"time_now":        now.Format(xtreamTime),
		},
	})
}

const xtreamTime = "2006-01-02 15:04:05"

// xtreamStreams is get_live_streams, optionally of one category.
func (h *Stream) xtreamStreams(w http.ResponseWriter, _ *http.Request, f store.Feed, x *xtreamIndex, category string) {
	want := -1
	if category != "" {
		n, err := strconv.Atoi(category)
		if err != nil {
			httpx.WriteJSON(w, http.StatusOK, []any{})
			return
		}
		want = n
	}
	added := strconv.FormatInt(f.CreatedAt.Unix(), 10)
	out := make([]map[string]any, 0, len(x.streams))
	for i, s := range x.streams {
		if want >= 0 && !containsInt(s.cats, want) {
			continue
		}
		kind := "live"
		if s.ch.Radio {
			kind = "radio_streams"
		}
		out = append(out, map[string]any{
			"num":                 i + 1,
			"name":                s.ch.Name,
			"stream_type":         kind,
			"stream_id":           s.id,
			"stream_icon":         s.ch.Logo,
			"epg_channel_id":      s.ch.ID,
			"added":               added,
			"is_adult":            "0",
			"category_id":         strconv.Itoa(s.cats[0]),
			"category_ids":        s.cats,
			"custom_sid":          "",
			"tv_archive":          0,
			"direct_source":       "",
			"tv_archive_duration": 0,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// xtreamGuide is get_short_epg (limit > 0: the next programmes from now) and
// get_simple_data_table (limit 0: all, with now_playing). Titles and
// descriptions are Base64, times UTC (server_info says so) and Unix seconds.
func (h *Stream) xtreamGuide(w http.ResponseWriter, progs []feeds.Programme, limit int) {
	now := h.FeedCache.now()
	out := make([]map[string]any, 0, len(progs))
	for i, p := range progs {
		if limit > 0 && !p.Stop.After(now) {
			continue
		}
		l := map[string]any{
			"id":              strconv.Itoa(i + 1),
			"epg_id":          p.Channel,
			"title":           base64.StdEncoding.EncodeToString([]byte(p.Title)),
			"lang":            p.Lang,
			"start":           p.Start.UTC().Format(xtreamTime),
			"end":             p.Stop.UTC().Format(xtreamTime),
			"description":     base64.StdEncoding.EncodeToString([]byte(p.Desc)),
			"channel_id":      p.Channel,
			"start_timestamp": strconv.FormatInt(p.Start.Unix(), 10),
			"stop_timestamp":  strconv.FormatInt(p.Stop.Unix(), 10),
		}
		if limit == 0 {
			playing := 0
			if !now.Before(p.Start) && now.Before(p.Stop) {
				playing = 1
			}
			l["now_playing"] = playing
			l["has_archive"] = 0
		}
		out = append(out, l)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"epg_listings": out})
}
