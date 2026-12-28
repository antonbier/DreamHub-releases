package hubs

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The recordings in a feed's Xtream account (docs/archive/PLAN_FEEDS.md, X3): a
// recording with a season and episode (S01E02 in its title, descriptions
// or file name) is an episode of the series of its title, every other one
// a film; the folders are the categories. Cover: the poster next to the
// recording on the box DreamHub runs on, else, for a feed that enriches,
// TMDB's from the image cache. The video always passes through DreamHub
// (serveRecording, with Range for seeking): a recording is not on the
// box's stream port, and WebControl's /file may ask for the box's login.

// xtreamVODActions answer empty for a feed without recordings.
var xtreamVODActions = map[string]bool{
	"get_vod_categories": true, "get_vod_streams": true, "get_vod_info": true,
	"get_series_categories": true, "get_series": true, "get_series_info": true,
}

// xtreamNoRecordings answers a film or series action of a feed without
// recordings: empty lists, an empty info. false: not such an action.
func xtreamNoRecordings(w http.ResponseWriter, action string) bool {
	switch action {
	case "get_vod_info":
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"info": []any{}, "movie_data": []any{}})
	case "get_series_info":
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"seasons": []any{}, "info": []any{}, "episodes": []any{}})
	default:
		if !xtreamVODActions[action] {
			return false
		}
		httpx.WriteJSON(w, http.StatusOK, []any{})
	}
	return true
}

// xtreamVOD answers the film and series actions from the built account.
// false: not such an action.
func (h *Stream) xtreamVOD(w http.ResponseWriter, r *http.Request, f store.Feed, x *xtreamIndex, action string) bool {
	if !xtreamVODActions[action] {
		return false
	}
	q := r.URL.Query()
	switch action {
	case "get_vod_categories":
		httpx.WriteJSON(w, http.StatusOK, xtreamCats(x.vodCats))
	case "get_series_categories":
		httpx.WriteJSON(w, http.StatusOK, xtreamCats(x.seriesCats))
	case "get_vod_streams":
		want, ok := xtreamCategory(q.Get("category_id"))
		out := make([]map[string]any, 0, len(x.films))
		for i, m := range x.films {
			if !ok || (want >= 0 && m.cat != want) {
				continue
			}
			l := xtreamFilmData(m)
			l["num"] = i + 1
			l["name"] = m.rec.Title
			l["stream_type"] = "movie"
			l["stream_icon"] = m.cover
			l["rating"] = ""
			l["rating_5based"] = 0
			l["is_adult"] = "0"
			out = append(out, l)
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	case "get_vod_info":
		n, _ := strconv.Atoi(q.Get("vod_id"))
		m, ok := x.recByID[n]
		if !ok || m.series != 0 {
			xtreamNoRecordings(w, action)
			return true
		}
		info := xtreamRecInfo(m)
		info["name"] = m.rec.Title
		info["o_name"] = m.rec.Title
		info["cover_big"] = m.cover
		info["genre"] = strings.Join(m.genres, ", ")
		info["backdrop_path"] = []string{}
		info["rating"] = ""
		info["tmdb_id"] = ""
		info["cast"], info["director"], info["country"] = "", "", ""
		data := xtreamFilmData(m)
		data["name"] = m.rec.Title
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"info": info, "movie_data": data})
	case "get_series":
		want, ok := xtreamCategory(q.Get("category_id"))
		out := make([]map[string]any, 0, len(x.series))
		for i, s := range x.series {
			if !ok || (want >= 0 && s.cat != want) {
				continue
			}
			l := xtreamSeriesInfo(s)
			l["num"] = i + 1
			l["series_id"] = s.id
			out = append(out, l)
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	case "get_series_info":
		n, _ := strconv.Atoi(q.Get("series_id"))
		s, ok := x.seriesByID[n]
		if !ok {
			xtreamNoRecordings(w, action)
			return true
		}
		var seasons []map[string]any
		episodes := map[string][]map[string]any{}
		for _, m := range s.episodes {
			key := strconv.Itoa(m.rec.Season)
			if _, ok := episodes[key]; !ok {
				seasons = append(seasons, map[string]any{"season_number": m.rec.Season, "name": "Season " + key,
					"episode_count": 0, "cover": s.cover, "air_date": ""})
			}
			title := m.rec.Desc
			if title == "" || strings.EqualFold(title, m.rec.Title) {
				title = m.rec.Title
			}
			episodes[key] = append(episodes[key], map[string]any{
				"id":                  strconv.Itoa(m.id),
				"episode_num":         m.rec.Episode,
				"title":               title,
				"container_extension": "ts",
				"info":                xtreamRecInfo(m),
				"custom_sid":          "",
				"added":               strconv.FormatInt(m.rec.Time, 10),
				"season":              m.rec.Season,
				"direct_source":       "",
			})
		}
		for _, se := range seasons {
			se["episode_count"] = len(episodes[strconv.Itoa(se["season_number"].(int))])
		}
		info := xtreamSeriesInfo(s)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"seasons": seasons, "info": info, "episodes": episodes})
	}
	return true
}

func xtreamCats(l []xtreamCat) []map[string]any {
	out := make([]map[string]any, 0, len(l))
	for _, c := range l {
		out = append(out, map[string]any{"category_id": strconv.Itoa(c.id), "category_name": c.name, "parent_id": 0})
	}
	return out
}

// xtreamCategory reads a category_id filter: -1 for none; ok false for
// one that cannot match.
func xtreamCategory(s string) (int, bool) {
	if s == "" {
		return -1, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// xtreamFilmData is what a film's list entry and its movie_data share.
func xtreamFilmData(m *xtreamRec) map[string]any {
	return map[string]any{
		"stream_id":           m.id,
		"added":               strconv.FormatInt(m.rec.Time, 10),
		"category_id":         strconv.Itoa(m.cat),
		"category_ids":        []int{m.cat},
		"container_extension": "ts",
		"custom_sid":          "",
		"direct_source":       "",
	}
}

// xtreamRecInfo is the info block of a film or an episode.
func xtreamRecInfo(m *xtreamRec) map[string]any {
	plot := m.rec.Plot
	if plot == "" {
		plot = m.overview
	}
	return map[string]any{
		"movie_image":   m.cover,
		"plot":          plot,
		"description":   plot,
		"releasedate":   xtreamDate(m.rec.Time),
		"duration_secs": m.rec.Secs,
		"duration":      xtreamDuration(m.rec.Secs),
		"bitrate":       0,
	}
}

// xtreamSeriesInfo is a series' list entry and the info of its details.
func xtreamSeriesInfo(s *xtreamSeries) map[string]any {
	first := s.episodes[0]
	plot := s.overview
	if plot == "" {
		plot = first.rec.Plot
	}
	run := ""
	if first.rec.Secs > 0 {
		run = strconv.Itoa((first.rec.Secs + 30) / 60)
	}
	return map[string]any{
		"name":             s.name,
		"cover":            s.cover,
		"plot":             plot,
		"cast":             "",
		"director":         "",
		"genre":            strings.Join(s.genres, ", "),
		"releaseDate":      xtreamDate(first.rec.Time),
		"last_modified":    strconv.FormatInt(s.latest, 10),
		"rating":           "",
		"rating_5based":    0,
		"backdrop_path":    []string{},
		"youtube_trailer":  "",
		"episode_run_time": run,
		"category_id":      strconv.Itoa(s.cat),
		"category_ids":     []int{s.cat},
	}
}

// xtreamDate is a recording's day in UTC, as server_info's timezone says.
func xtreamDate(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02")
}

func xtreamDuration(secs int) string {
	if secs <= 0 {
		return ""
	}
	return time.Time{}.Add(time.Duration(secs) * time.Second).Format("15:04:05")
}

// xtreamRecording is /movie/<user>/<pass>/<id>.<ext> and
// /series/<user>/<pass>/<id>.<ext>: a recording of the feed, with Range.
// A film's id under /series/ (or the other way round) is the door's 404.
func (h *Stream) xtreamRecording(w http.ResponseWriter, r *http.Request) {
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	prefix, film := XtreamMovie, true
	if strings.HasPrefix(r.URL.Path, XtreamSeries) {
		prefix, film = XtreamSeries, false
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if len(parts) != 3 {
		notFound()
		return
	}
	f, ok := h.xtreamLogin(r, parts[0], parts[1])
	if !ok || !f.Recordings {
		notFound()
		return
	}
	name := parts[2]
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[:i]
	}
	n, err := strconv.Atoi(name)
	if err != nil || n <= 0 {
		notFound()
		return
	}
	built, ready := h.FeedCache.files(f, reqBaseOf(r))
	if !ready {
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "feed_preparing", "the feed is being prepared")
		return
	}
	m, ok := built.xtream.recByID[n]
	if !ok || film != (m.series == 0) {
		notFound()
		return
	}
	e, ok := h.FeedCache.Boxes.Get(m.box)
	if !ok {
		notFound()
		return
	}
	ctx := box.With(r.Context(), m.box)
	if !e.Local {
		ctx = box.WithRemote(ctx)
	}
	h.serveRecording(w, r, ctx, m.rec.Path)
}

// serveFeedCover is /feeds/<key>/cover/<recording id>.jpg: the poster next
// to a recording of the feed's account, from the box DreamHub runs on.
func (h *Stream) serveFeedCover(w http.ResponseWriter, r *http.Request, built *builtFeed, ready bool, file string) {
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	n, err := strconv.Atoi(strings.TrimSuffix(file, ".jpg"))
	if !ready || err != nil || h.FeedCache.FS == nil {
		notFound()
		return
	}
	p, ok := built.covers[n]
	if !ok {
		notFound()
		return
	}
	fsys := h.FeedCache.FS
	if fi, err := fsys.Lstat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxCoverBytes {
		notFound()
		return
	}
	b, err := fsys.ReadFile(p)
	if err != nil {
		notFound()
		return
	}
	ct := http.DetectContentType(b)
	if ct != "image/jpeg" && ct != "image/png" {
		notFound()
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}
