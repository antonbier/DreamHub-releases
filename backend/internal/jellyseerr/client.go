// Package jellyseerr is the Jellyseerr (and Overseerr) connector's client:
// whether a film or a series has been requested, and a request for one. A
// request starts a download somewhere else (Sonarr / Radarr behind the
// request manager); DreamHub only asks and shows the state — it never
// downloads, controls torrents or talks to any other arr app
// (docs/PLAN_LIBRARY.md, decision 14). Titles are named by their TMDB id,
// which is what the request manager keys on.
package jellyseerr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Conn is the server's address and API key (a secret; never logged).
type Conn struct {
	URL    string
	APIKey string
}

// State is where a title is in the request manager.
type State string

const (
	None       State = "none"       // not requested
	Pending    State = "pending"    // waiting for approval
	Processing State = "processing" // approved, being fetched
	Partial    State = "partial"    // some of a series is there
	Available  State = "available"  // the request manager has it
	Declined   State = "declined"   // a request was declined
)

// Kinds, as the library names them; the request manager says movie / tv.
const (
	Film   = "film"
	Series = "series"
)

var (
	ErrNotConfigured = errors.New("jellyseerr: not configured")
	ErrUnauthorized  = errors.New("jellyseerr: API key rejected")
	ErrUnreachable   = errors.New("jellyseerr: not reachable")
	ErrUnknownTitle  = errors.New("jellyseerr: no such title")
	ErrRefused       = errors.New("jellyseerr: request refused")
)

// Client is implemented by HTTPClient and ./mock.
type Client interface {
	// Version proves the address and the key; it returns the server's version.
	Version(ctx context.Context, c Conn) (string, error)
	// Lookup is the state of one title (kind film|series, TMDB id).
	Lookup(ctx context.Context, c Conn, kind string, tmdbID int64) (State, error)
	// Request asks for a title. A series is asked for in the seasons given,
	// or in full ("all seasons") when there are none; a title that already
	// has a request is ErrRefused.
	Request(ctx context.Context, c Conn, kind string, tmdbID int64, seasons []int) error
	// Seasons lists the seasons of a series (specials, season 0, left out).
	Seasons(ctx context.Context, c Conn, tmdbID int64) ([]Season, error)
	// Search finds films and series by name in TMDB (people are left out),
	// with the request state of each. Pages count from 1.
	Search(ctx context.Context, c Conn, query string, page int) (SearchPage, error)
	Discover(ctx context.Context, c Conn, row string, genre, page int) (SearchPage, error)
	Genres(ctx context.Context, c Conn, kind string) ([]Genre, error)
	// Requests lists the newest requests of everyone (by last change), at
	// most take of them (UX4, X1).
	ListRequests(ctx context.Context, c Conn, take int) ([]Request, error)
	// Title names one film or series by its TMDB id (title, year, poster).
	Title(ctx context.Context, c Conn, kind string, tmdbID int64) (TitleInfo, error)
}

// Request is one request as the manager lists it.
type Request struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"` // film | series
	TMDB int64  `json:"tmdb"`
	// Status is the request's own: waiting, approved, declined or failed.
	Status RequestStatus `json:"status"`
	// Media is where the title is: none (unknown), pending, processing,
	// partial or available.
	Media State `json:"media"`
	// Reason is why a request was declined, when the manager says.
	Reason  string `json:"reason,omitempty"`
	Seasons []int  `json:"seasons,omitempty"`
	At      int64  `json:"at"`      // last change, Unix seconds UTC
	Created int64  `json:"created"` // Unix seconds UTC
	By      string `json:"by,omitempty"`
	// Title, Year and Poster are only there when the list carries them.
	Title  string `json:"title,omitempty"`
	Year   int    `json:"year,omitempty"`
	Poster string `json:"poster,omitempty"`
}

// RequestStatus is the request's own state (not the title's).
type RequestStatus string

const (
	ReqWaiting  RequestStatus = "waiting"
	ReqApproved RequestStatus = "approved"
	ReqDeclined RequestStatus = "declined"
	ReqFailed   RequestStatus = "failed"
)

// TitleInfo is the name of a title for the list.
type TitleInfo struct {
	Title  string `json:"title"`
	Year   int    `json:"year,omitempty"`
	Poster string `json:"poster,omitempty"`
}

// Season is one season of a series, as the request manager lists it.
type Season struct {
	Number   int `json:"number"`
	Episodes int `json:"episodes"`
	// State is where the season is: none (not requested), pending,
	// processing, partial or available; declined for a declined request.
	State State `json:"state,omitempty"`
}

// Result is one title found by Search.
type Result struct {
	Kind     string `json:"kind"` // film | series
	TMDB     int64  `json:"tmdb"`
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Overview string `json:"overview,omitempty"`
	// Poster is TMDB's picture path ("/abc.jpg"), served through DreamHub.
	Poster string `json:"poster,omitempty"`
	State  State  `json:"state"`
}

// SearchPage is one page of results.
type SearchPage struct {
	Page       int      `json:"page"`
	TotalPages int      `json:"totalPages"`
	Results    []Result `json:"results"`
}

// HTTPClient calls the request manager's API (v1).
type HTTPClient struct{ HTTP *http.Client }

func NewHTTPClient() *HTTPClient { return &HTTPClient{HTTP: &http.Client{Timeout: 10 * time.Second}} }

func mediaType(kind string) (string, bool) {
	switch kind {
	case Film:
		return "movie", true
	case Series:
		return "tv", true
	}
	return "", false
}

func (h *HTTPClient) do(ctx context.Context, c Conn, method, path string, body any, out any) (int, error) {
	if c.URL == "" || c.APIKey == "" {
		return 0, ErrNotConfigured
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+"/api/v1"+path, rd)
	if err != nil {
		return 0, ErrUnreachable
	}
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return 0, ErrUnreachable // never the error text: it may carry the address
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode < 300 {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("jellyseerr: bad answer")
		}
	}
	return resp.StatusCode, nil
}

func (h *HTTPClient) Version(ctx context.Context, c Conn) (string, error) {
	// /auth/me needs the key; /status alone would not prove it.
	if code, err := h.do(ctx, c, http.MethodGet, "/auth/me", nil, nil); err != nil {
		return "", err
	} else if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return "", ErrUnauthorized
	} else if code != http.StatusOK {
		return "", ErrUnreachable
	}
	var s struct {
		Version string `json:"version"`
	}
	if _, err := h.do(ctx, c, http.MethodGet, "/status", nil, &s); err != nil {
		return "", err
	}
	return s.Version, nil
}

// stateOf maps the request manager's media status (1 unknown, 2 pending,
// 3 processing, 4 partially available, 5 available, 6 deleted) and, for an
// unknown title, whether a request of it was declined (request status 3).
func stateOf(mediaStatus int, requestStatuses []int) State {
	switch mediaStatus {
	case 2:
		return Pending
	case 3:
		return Processing
	case 4:
		return Partial
	case 5:
		return Available
	}
	for _, s := range requestStatuses {
		if s == 3 {
			return Declined
		}
	}
	return None
}

func (h *HTTPClient) Lookup(ctx context.Context, c Conn, kind string, tmdbID int64) (State, error) {
	mt, ok := mediaType(kind)
	if !ok || tmdbID <= 0 {
		return None, ErrUnknownTitle
	}
	var d struct {
		MediaInfo *struct {
			Status   int `json:"status"`
			Requests []struct {
				Status int `json:"status"`
			} `json:"requests"`
		} `json:"mediaInfo"`
	}
	code, err := h.do(ctx, c, http.MethodGet, "/"+mt+"/"+strconv.FormatInt(tmdbID, 10), nil, &d)
	switch {
	case err != nil:
		return None, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return None, ErrUnauthorized
	case code == http.StatusNotFound:
		return None, ErrUnknownTitle
	case code != http.StatusOK:
		return None, ErrUnreachable
	}
	if d.MediaInfo == nil {
		return None, nil
	}
	var rs []int
	for _, r := range d.MediaInfo.Requests {
		rs = append(rs, r.Status)
	}
	return stateOf(d.MediaInfo.Status, rs), nil
}

func (h *HTTPClient) Request(ctx context.Context, c Conn, kind string, tmdbID int64, seasons []int) error {
	mt, ok := mediaType(kind)
	if !ok || tmdbID <= 0 {
		return ErrUnknownTitle
	}
	body := map[string]any{"mediaType": mt, "mediaId": tmdbID}
	if kind == Series {
		if len(seasons) > 0 {
			body["seasons"] = seasons
		} else {
			body["seasons"] = "all"
		}
	}
	code, err := h.do(ctx, c, http.MethodPost, "/request", body, nil)
	switch {
	case err != nil:
		return err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return ErrUnauthorized
	case code == http.StatusNotFound:
		return ErrUnknownTitle
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusConflict || code == http.StatusBadRequest:
		return ErrRefused
	}
	return ErrUnreachable
}

func (h *HTTPClient) Seasons(ctx context.Context, c Conn, tmdbID int64) ([]Season, error) {
	if tmdbID <= 0 {
		return nil, ErrUnknownTitle
	}
	var d struct {
		Seasons []struct {
			SeasonNumber int `json:"seasonNumber"`
			EpisodeCount int `json:"episodeCount"`
		} `json:"seasons"`
		MediaInfo *struct {
			Seasons []struct {
				SeasonNumber int `json:"seasonNumber"`
				Status       int `json:"status"`
			} `json:"seasons"`
			Requests []struct {
				Status  int `json:"status"`
				Seasons []struct {
					SeasonNumber int `json:"seasonNumber"`
				} `json:"seasons"`
			} `json:"requests"`
		} `json:"mediaInfo"`
	}
	code, err := h.do(ctx, c, http.MethodGet, "/tv/"+strconv.FormatInt(tmdbID, 10), nil, &d)
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, ErrUnauthorized
	case code == http.StatusNotFound:
		return nil, ErrUnknownTitle
	case code != http.StatusOK:
		return nil, ErrUnreachable
	}
	state := map[int]State{}
	if d.MediaInfo != nil {
		for _, m := range d.MediaInfo.Seasons {
			state[m.SeasonNumber] = mediaStateOf(m.Status)
		}
		// a request not yet in the season list (or declined) still says something
		for _, r := range d.MediaInfo.Requests {
			for _, rs := range r.Seasons {
				switch {
				case r.Status == 3 && state[rs.SeasonNumber] == None:
					state[rs.SeasonNumber] = Declined
				case r.Status != 3 && (state[rs.SeasonNumber] == None || state[rs.SeasonNumber] == Declined):
					state[rs.SeasonNumber] = Pending
				}
			}
		}
	}
	out := []Season{}
	for _, x := range d.Seasons {
		if x.SeasonNumber > 0 {
			st := state[x.SeasonNumber]
			if st == "" {
				st = None
			}
			out = append(out, Season{Number: x.SeasonNumber, Episodes: x.EpisodeCount, State: st})
		}
	}
	return out, nil
}

// ParseTMDB reads the TMDB id out of a title's ids ("tmdb:603").
func ParseTMDB(ids []string) (int64, bool) {
	for _, id := range ids {
		if n, ok := strings.CutPrefix(id, "tmdb:"); ok {
			if v, err := strconv.ParseInt(n, 10, 64); err == nil && v > 0 {
				return v, true
			}
		}
	}
	return 0, false
}

// rawPage is the answer of /search and /discover/*: titles of every kind, in one shape.
type rawPage struct {
	Page       int `json:"page"`
	TotalPages int `json:"totalPages"`
	Results    []struct {
		ID           int64  `json:"id"`
		MediaType    string `json:"mediaType"`
		Title        string `json:"title"`
		Name         string `json:"name"`
		ReleaseDate  string `json:"releaseDate"`
		FirstAirDate string `json:"firstAirDate"`
		Overview     string `json:"overview"`
		PosterPath   string `json:"posterPath"`
		MediaInfo    *struct {
			Status   int `json:"status"`
			Requests []struct {
				Status int `json:"status"`
			} `json:"requests"`
		} `json:"mediaInfo"`
	} `json:"results"`
}

// searchPage turns a raw page into results; a row of another media type (a person) is skipped, and `def` ("movie" or "tv")
// stands in where the manager leaves the type out.
func searchPage(d rawPage, def string) SearchPage {
	out := SearchPage{Page: d.Page, TotalPages: d.TotalPages, Results: []Result{}}
	for _, r := range d.Results {
		var kind, title, date string
		mt := r.MediaType
		if mt == "" {
			mt = def
		}
		switch mt {
		case "movie":
			kind, title, date = Film, r.Title, r.ReleaseDate
		case "tv":
			kind, title, date = Series, r.Name, r.FirstAirDate
		default:
			continue
		}
		if r.ID <= 0 || title == "" {
			continue
		}
		res := Result{Kind: kind, TMDB: r.ID, Title: title, Overview: r.Overview, State: None}
		if len(date) >= 4 {
			res.Year, _ = strconv.Atoi(date[:4])
		}
		if len(r.PosterPath) <= 80 {
			res.Poster = r.PosterPath
		}
		if r.MediaInfo != nil {
			var rs []int
			for _, q := range r.MediaInfo.Requests {
				rs = append(rs, q.Status)
			}
			res.State = stateOf(r.MediaInfo.Status, rs)
		}
		out.Results = append(out.Results, res)
	}
	return out
}

// Search calls GET /search; the answer mixes films, series and people.
func (h *HTTPClient) Search(ctx context.Context, c Conn, query string, page int) (SearchPage, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return SearchPage{Page: 1, TotalPages: 1, Results: []Result{}}, nil
	}
	if page < 1 {
		page = 1
	}
	var d rawPage
	// Jellyseerr / Overseerr refuse a "+" for a space (400); only %20 works.
	path := "/search?query=" + strings.ReplaceAll(url.QueryEscape(query), "+", "%20") + "&page=" + strconv.Itoa(page)
	code, err := h.do(ctx, c, http.MethodGet, path, nil, &d)
	switch {
	case err != nil:
		return SearchPage{}, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return SearchPage{}, ErrUnauthorized
	case code != http.StatusOK:
		return SearchPage{}, ErrUnreachable
	}
	return searchPage(d, ""), nil
}

// Discover rows of the request manager's own Discover page.
const (
	RowTrending = "trending"
	RowFilms    = "films"
	RowSeries   = "series"
	RowUpcoming = "upcoming"
)

// Genre is one TMDB genre as the manager names it (in its own language).
type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Discover calls GET /discover/...: the trending mix, popular films, popular series or films still to come; `genre` (a
// manager genre id, 0 = none) narrows films and series.
func (h *HTTPClient) Discover(ctx context.Context, c Conn, row string, genre, page int) (SearchPage, error) {
	if page < 1 {
		page = 1
	}
	path, def := "", ""
	switch row {
	case RowTrending:
		path = "/discover/trending"
	case RowFilms:
		path, def = "/discover/movies", "movie"
	case RowSeries:
		path, def = "/discover/tv", "tv"
	case RowUpcoming:
		path, def = "/discover/movies/upcoming", "movie"
	default:
		return SearchPage{}, ErrUnknownTitle
	}
	path += "?page=" + strconv.Itoa(page)
	if genre > 0 && (row == RowFilms || row == RowSeries) {
		path += "&genre=" + strconv.Itoa(genre)
	}
	var d rawPage
	code, err := h.do(ctx, c, http.MethodGet, path, nil, &d)
	switch {
	case err != nil:
		return SearchPage{}, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return SearchPage{}, ErrUnauthorized
	case code != http.StatusOK:
		return SearchPage{}, ErrUnreachable
	}
	return searchPage(d, def), nil
}

// Genres calls GET /genres/movie or /genres/tv.
func (h *HTTPClient) Genres(ctx context.Context, c Conn, kind string) ([]Genre, error) {
	mt, ok := mediaType(kind)
	if !ok {
		return nil, ErrUnknownTitle
	}
	var d []Genre
	code, err := h.do(ctx, c, http.MethodGet, "/genres/"+mt, nil, &d)
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, ErrUnauthorized
	case code != http.StatusOK:
		return nil, ErrUnreachable
	}
	out := d[:0]
	for _, g := range d {
		if g.ID > 0 && g.Name != "" {
			out = append(out, g)
		}
	}
	return out, nil
}

func requestStatusOf(n int) RequestStatus {
	switch n {
	case 1:
		return ReqWaiting
	case 3:
		return ReqDeclined
	case 4:
		return ReqFailed
	}
	return ReqApproved // 2 approved, 5 completed
}

// mediaStateOf is the title's state from the manager's media status.
func mediaStateOf(n int) State {
	switch n {
	case 2:
		return Pending
	case 3:
		return Processing
	case 4:
		return Partial
	case 5:
		return Available
	}
	return None
}

func parseTime(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// ListRequests calls GET /request, newest change first. The answer is bounded
// (take at most 100, 4 MiB); a row of an unknown media type is skipped.
func (h *HTTPClient) ListRequests(ctx context.Context, c Conn, take int) ([]Request, error) {
	take = min(max(take, 1), 100)
	var d struct {
		Results []struct {
			ID        int64  `json:"id"`
			Status    int    `json:"status"`
			Type      string `json:"type"`
			CreatedAt string `json:"createdAt"`
			UpdatedAt string `json:"updatedAt"`
			Reason    string `json:"declineReason"`
			Media     struct {
				MediaType string `json:"mediaType"`
				TMDB      int64  `json:"tmdbId"`
				Status    int    `json:"status"`
			} `json:"media"`
			Seasons []struct {
				SeasonNumber int `json:"seasonNumber"`
			} `json:"seasons"`
			RequestedBy struct {
				DisplayName string `json:"displayName"`
			} `json:"requestedBy"`
		} `json:"results"`
	}
	code, err := h.do(ctx, c, http.MethodGet, "/request?take="+strconv.Itoa(take)+"&skip=0&filter=all&sort=modified", nil, &d)
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, ErrUnauthorized
	case code != http.StatusOK:
		return nil, ErrUnreachable
	}
	out := make([]Request, 0, len(d.Results))
	for _, r := range d.Results {
		mt := r.Type
		if mt == "" {
			mt = r.Media.MediaType
		}
		var kind string
		switch mt {
		case "movie":
			kind = Film
		case "tv":
			kind = Series
		default:
			continue
		}
		if r.ID <= 0 || r.Media.TMDB <= 0 {
			continue
		}
		q := Request{ID: r.ID, Kind: kind, TMDB: r.Media.TMDB, Status: requestStatusOf(r.Status), Media: mediaStateOf(r.Media.Status),
			At: parseTime(r.UpdatedAt), Created: parseTime(r.CreatedAt), By: r.RequestedBy.DisplayName}
		if q.At == 0 {
			q.At = q.Created
		}
		if len(r.Reason) <= 300 {
			q.Reason = strings.TrimSpace(r.Reason)
		}
		for _, s := range r.Seasons {
			if s.SeasonNumber > 0 && len(q.Seasons) < 100 {
				q.Seasons = append(q.Seasons, s.SeasonNumber)
			}
		}
		out = append(out, q)
	}
	return out, nil
}

// Title calls GET /movie/{id} or /tv/{id}.
func (h *HTTPClient) Title(ctx context.Context, c Conn, kind string, tmdbID int64) (TitleInfo, error) {
	mt, ok := mediaType(kind)
	if !ok || tmdbID <= 0 {
		return TitleInfo{}, ErrUnknownTitle
	}
	var d struct {
		Title        string `json:"title"`
		Name         string `json:"name"`
		ReleaseDate  string `json:"releaseDate"`
		FirstAirDate string `json:"firstAirDate"`
		PosterPath   string `json:"posterPath"`
	}
	code, err := h.do(ctx, c, http.MethodGet, "/"+mt+"/"+strconv.FormatInt(tmdbID, 10), nil, &d)
	switch {
	case err != nil:
		return TitleInfo{}, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return TitleInfo{}, ErrUnauthorized
	case code == http.StatusNotFound:
		return TitleInfo{}, ErrUnknownTitle
	case code != http.StatusOK:
		return TitleInfo{}, ErrUnreachable
	}
	info := TitleInfo{Title: d.Title}
	date := d.ReleaseDate
	if kind == Series {
		info.Title, date = d.Name, d.FirstAirDate
	}
	if len(date) >= 4 {
		info.Year, _ = strconv.Atoi(date[:4])
	}
	if len(d.PosterPath) <= 80 {
		info.Poster = d.PosterPath
	}
	return info, nil
}
