// Package mock implements jellyfin.Client without network access: a small
// server with a film library and a series library, watched state that
// changes when set, generated pictures and recorded playback reports.
// New is a Jellyfin server (GUID ids); NewEmby the same library as an Emby
// server (numeric item ids, its own address and key, its dialect required
// in Conn.Kind).
package mock

import (
	"bytes"
	"context"
	"errors"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

// The mock server's address, key and the two users; the first is the one
// the mock expects in Conn.UserID.
const (
	URL    = "http://jellyfin.mock:8096"
	APIKey = "mock-jellyfin-key"
	UserID = "11111111111111111111111111111111"
	// OtherUserID is a second account on the server, to test the choice.
	OtherUserID = "22222222222222222222222222222222"

	MoviesLibrary = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1" // 32 hex digits, as Jellyfin's ids
	SeriesLibrary = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa2"
	MusicLibrary  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa3"

	// SeriesID is the one series ("Dark"); SeasonID(n) and EpisodeID(n, e)
	// are its parts.
	SeriesID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
)

// The Emby mock: its own address and key; the users are GUIDs as on a real
// Emby server, item and library ids plain numbers.
const (
	EmbyURL    = "http://emby.mock:8096"
	EmbyAPIKey = "mock-emby-key"

	EmbyMoviesLibrary = "5001"
	EmbySeriesLibrary = "5002"
	EmbyMusicLibrary  = "5003"
	EmbySeriesID      = "2001"
)

// EmbyMovieID is the id of film number n (1-6) on the Emby mock.
func EmbyMovieID(n int) string { return strconv.Itoa(1000 + n) }

// EmbySeasonID is the id of season s (1-2) on the Emby mock.
func EmbySeasonID(s int) string { return strconv.Itoa(3000 + s) }

// EmbyEpisodeID is the id of episode e (1-3) of season s on the Emby mock.
func EmbyEpisodeID(s, e int) string { return strconv.Itoa(4000 + s*10 + e) }

// ids is one server's id scheme and identity.
type ids struct {
	kind, url, key                  string
	movies, series, music, seriesID string
	movie                           func(int) string
	season                          func(int) string
	episode                         func(int, int) string
	product                         string
}

// MovieID is the id of film number n (1-6).
func MovieID(n int) string { return strings.Repeat("c", 31) + strconv.Itoa(n) }

// SeasonID is the id of season s (1-2).
func SeasonID(s int) string { return strings.Repeat("d", 31) + strconv.Itoa(s) }

// EpisodeID is the id of episode e (1-3) of season s.
func EpisodeID(s, e int) string { return strings.Repeat("e", 30) + strconv.Itoa(s) + strconv.Itoa(e) }

// Client is the mock server. Offline makes every server call fail as if the
// machine were switched off.
type Client struct {
	id      ids
	mu      sync.Mutex
	Offline bool
	// Alt are more addresses the same server answers at.
	Alt      []string
	items    map[string]*jellyfin.Item
	children map[string][]string
	// Watched records SetWatched calls ("<id>:watched"), for tests.
	Watched []string
	// Scans counts Scan calls, for tests.
	Scans int
	// Unreadable makes Item answer with something that cannot be read, as
	// a server with a newer answer format would — not offline.
	Unreadable bool
	// Reports records Report calls, for tests (read with ReportSnapshot).
	Reports []ReportCall
	// ItemsGate, when set before the first call, holds every Items call
	// until it is closed, for tests of a sync that is still running.
	ItemsGate chan struct{}
	// Opens records Open calls (item id and Range header), for tests.
	Opens []OpenCall
}

// ReportCall is one recorded Report call.
type ReportCall struct {
	State string
	Event jellyfin.PlayEvent
}

// OpenCall is one recorded Open call.
type OpenCall struct{ ID, MediaSourceID, Range string }

var (
	_ jellyfin.Client = (*Client)(nil)
	_ jellyfin.Pager  = (*Client)(nil)
)

// New returns the mock Jellyfin server with its fixtures.
func New() *Client {
	return build(ids{kind: jellyfin.ServerJellyfin, url: URL, key: APIKey, product: "Jellyfin Server",
		movies: MoviesLibrary, series: SeriesLibrary, music: MusicLibrary, seriesID: SeriesID,
		movie: MovieID, season: SeasonID, episode: EpisodeID})
}

// NewEmby returns the same library as an Emby server: numeric item ids,
// media sources named "mediasource_<id>", no ProductName in its public info.
func NewEmby() *Client {
	return build(ids{kind: jellyfin.ServerEmby, url: EmbyURL, key: EmbyAPIKey,
		movies: EmbyMoviesLibrary, series: EmbySeriesLibrary, music: EmbyMusicLibrary, seriesID: EmbySeriesID,
		movie: EmbyMovieID, season: EmbySeasonID, episode: EmbyEpisodeID})
}

func build(x ids) *Client {
	c := &Client{id: x, items: map[string]*jellyfin.Item{}, children: map[string][]string{}}
	source := func(id string) string {
		if x.kind == jellyfin.ServerEmby {
			return "mediasource_" + id
		}
		return id
	}
	movie := func(n int, title string, year int, minutes int64, played bool, offset int64, genres ...string) {
		id := x.movie(n)
		c.items[id] = &jellyfin.Item{ID: id, Type: jellyfin.TypeMovie, Title: title, Year: year, Duration: minutes * 60000,
			Played: played, ViewOffset: offset, Genres: genres, Rating: 7.4, ThumbID: id, ArtID: id, LogoID: id,
			AddedAt: 1790000000 - int64(n)*86400, Aired: strconv.Itoa(year) + "-01-01", ContentRating: "FSK 12",
			ProviderIDs: map[string]string{"Tmdb": strconv.Itoa(1000 + n), "Imdb": "tt000000" + strconv.Itoa(n)},
			Summary:     "A film from the mock Jellyfin library.",
			Media: []jellyfin.Media{{ID: source(id), Container: "mkv", Size: 4_200_000_000, Bitrate: 8000, VideoCodec: "h264",
				AudioCodec: "ac3", AudioChannels: 6, VideoResolution: "1080"}}}
		if played {
			c.items[id].ViewCount = 1
		}
		c.children["lib:"+x.movies] = append(c.children["lib:"+x.movies], id)
	}
	movie(1, "Das Boot", 1981, 149, true, 0, "Drama", "War")
	movie(2, "Lola rennt", 1998, 81, false, 1_800_000, "Thriller")
	movie(3, "Good Bye, Lenin!", 2003, 121, false, 0, "Comedy", "Drama")
	movie(4, "Der Himmel über Berlin", 1987, 128, true, 0, "Drama", "Fantasy")
	movie(5, "Toni Erdmann", 2016, 162, false, 0, "Comedy")
	movie(6, "Im Westen nichts Neues", 2022, 148, false, 0, "War", "Drama")

	// One series: Dark, two seasons of three episodes; season 1 is seen.
	c.items[x.seriesID] = &jellyfin.Item{ID: x.seriesID, Type: jellyfin.TypeSeries, Title: "Dark", Year: 2017, Genres: []string{"Mystery", "Sci-Fi"},
		Rating: 8.7, ThumbID: x.seriesID, ArtID: x.seriesID, ChildCount: 2, AddedAt: 1789000000, Aired: "2017-12-01",
		ProviderIDs: map[string]string{"Tmdb": "70523"}, Summary: "A series from the mock Jellyfin library."}
	c.children["lib:"+x.series] = []string{x.seriesID}
	for s := 1; s <= 2; s++ {
		sid := x.season(s)
		c.items[sid] = &jellyfin.Item{ID: sid, Type: jellyfin.TypeSeason, Title: "Staffel " + strconv.Itoa(s), SeriesTitle: "Dark",
			SeriesID: x.seriesID, Index: s, ThumbID: x.seriesID}
		c.children[x.seriesID] = append(c.children[x.seriesID], sid)
		for e := 1; e <= 3; e++ {
			eid := x.episode(s, e)
			c.items[eid] = &jellyfin.Item{ID: eid, Type: jellyfin.TypeEpisode, Title: "Folge " + strconv.Itoa(e), SeriesTitle: "Dark", SeriesID: x.seriesID,
				SeasonID: sid, SeasonTitle: "Staffel " + strconv.Itoa(s), Index: e, ParentIndex: s, Duration: 52 * 60000, Played: s == 1,
				ThumbID: x.seriesID, Media: []jellyfin.Media{{ID: source(eid), Container: "mkv", Size: 2_100_000_000, Bitrate: 15000,
					VideoCodec: "hevc", AudioCodec: "eac3", AudioChannels: 6, VideoResolution: "4k"}}}
			if s == 1 {
				c.items[eid].ViewCount = 1
			}
			c.children[sid] = append(c.children[sid], eid)
		}
	}
	c.recount()
	return c
}

// recount derives the series' and seasons' episode counts.
func (c *Client) recount() {
	for _, it := range c.items {
		if it.Type != jellyfin.TypeSeries && it.Type != jellyfin.TypeSeason {
			continue
		}
		it.LeafCount, it.ViewedLeafCount = 0, 0
		for _, ep := range c.leaves(it.ID) {
			it.LeafCount++
			if ep.Played {
				it.ViewedLeafCount++
			}
		}
	}
}

func (c *Client) leaves(id string) []*jellyfin.Item {
	it := c.items[id]
	if it == nil {
		return nil
	}
	if it.Type == jellyfin.TypeMovie || it.Type == jellyfin.TypeEpisode {
		return []*jellyfin.Item{it}
	}
	var out []*jellyfin.Item
	for _, k := range c.children[id] {
		out = append(out, c.leaves(k)...)
	}
	return out
}

// reach: the server answers at all.
func (c *Client) reach(url string) error {
	if c.Offline || (url != c.id.url && !slices.Contains(c.Alt, url)) {
		return jellyfin.ErrUnreachable
	}
	return nil
}

// Kind is the server's own dialect (jellyfin.ServerJellyfin or ServerEmby).
func (c *Client) Kind() string { return c.id.kind }

// check: reachable and the key is the right one; user, when needed, exists.
func (c *Client) check(conn jellyfin.Conn, needUser bool) error {
	if err := c.reach(conn.URL); err != nil {
		return err
	}
	if jellyfin.NormalizeKind(conn.Kind) != c.id.kind {
		// The other dialect's paths do not exist on this server.
		return jellyfin.ErrNotJellyfinAnswer
	}
	if conn.APIKey != c.id.key {
		return jellyfin.ErrUnauthorized
	}
	if needUser && conn.UserID != UserID && conn.UserID != OtherUserID {
		return jellyfin.ErrNotFound
	}
	return nil
}

func (c *Client) PublicInfo(_ context.Context, baseURL string) (jellyfin.ServerInfo, error) {
	if err := c.reach(baseURL); err != nil {
		return jellyfin.ServerInfo{}, err
	}
	return c.info(), nil
}

// info is what the server calls itself: Emby sends no ProductName.
func (c *Client) info() jellyfin.ServerInfo {
	if c.id.kind == jellyfin.ServerEmby {
		return jellyfin.ServerInfo{ID: "mock-server", Name: "Unraid", Version: "4.8.11.0", Kind: jellyfin.ServerEmby}
	}
	return jellyfin.ServerInfo{ID: "mock-server", Name: "Unraid", Version: "10.10.7", Product: c.id.product, Kind: jellyfin.ServerJellyfin}
}

func (c *Client) Server(_ context.Context, conn jellyfin.Conn) (jellyfin.ServerInfo, error) {
	if err := c.check(conn, false); err != nil {
		return jellyfin.ServerInfo{}, err
	}
	return c.info(), nil
}

func (c *Client) Users(_ context.Context, conn jellyfin.Conn) ([]jellyfin.User, error) {
	if err := c.check(conn, false); err != nil {
		return nil, err
	}
	return []jellyfin.User{{ID: UserID, Name: "alice"}, {ID: OtherUserID, Name: "guest"}}, nil
}

func (c *Client) Libraries(_ context.Context, conn jellyfin.Conn) ([]jellyfin.Library, error) {
	if err := c.check(conn, true); err != nil {
		return nil, err
	}
	return []jellyfin.Library{
		{ID: c.id.movies, Title: "Filme", Kind: jellyfin.KindMovies},
		{ID: c.id.series, Title: "Serien", Kind: jellyfin.KindSeries},
		{ID: c.id.music, Title: "Musik", Kind: "music"},
	}, nil
}

func (c *Client) get(ids []string) []jellyfin.Item {
	out := make([]jellyfin.Item, 0, len(ids))
	for _, k := range ids {
		out = append(out, *c.items[k])
	}
	return out
}

func (c *Client) Items(_ context.Context, conn jellyfin.Conn, libraryID string) ([]jellyfin.Item, error) {
	if c.ItemsGate != nil {
		<-c.ItemsGate
	}
	if err := c.check(conn, true); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get(c.children["lib:"+libraryID]), nil
}

// ItemsPage is one page of a library: items [start, start+size) and the
// library's total (size ≤ 0 is the rest).
func (c *Client) ItemsPage(_ context.Context, conn jellyfin.Conn, libraryID string, start, size int) ([]jellyfin.Item, int, error) {
	if err := c.check(conn, true); err != nil {
		return nil, 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := c.children["lib:"+libraryID]
	from := min(max(start, 0), len(ids))
	to := len(ids)
	if size > 0 {
		to = min(from+size, len(ids))
	}
	return c.get(ids[from:to]), len(ids), nil
}

func (c *Client) Item(_ context.Context, conn jellyfin.Conn, id string) (jellyfin.Item, error) {
	if err := c.check(conn, true); err != nil {
		return jellyfin.Item{}, err
	}
	if c.Unreadable {
		return jellyfin.Item{}, errors.New("json: cannot unmarshal array into Go struct field dto.Overview of type string")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[id]
	if !ok {
		return jellyfin.Item{}, jellyfin.ErrNotFound
	}
	return *it, nil
}

func (c *Client) Children(_ context.Context, conn jellyfin.Conn, id string) ([]jellyfin.Item, error) {
	if err := c.check(conn, true); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[id]; !ok {
		return nil, jellyfin.ErrNotFound
	}
	return c.get(c.children[id]), nil
}

func (c *Client) Continue(_ context.Context, conn jellyfin.Conn) ([]jellyfin.Item, error) {
	if err := c.check(conn, true); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []jellyfin.Item
	for _, it := range c.items {
		if it.Type == jellyfin.TypeMovie && it.ViewOffset > 0 && !it.Played {
			out = append(out, *it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	// The next unseen episode of a started series.
	for _, ep := range c.leaves(c.id.seriesID) {
		if !ep.Played {
			out = append(out, *ep)
			break
		}
	}
	return out, nil
}

func (c *Client) SetWatched(_ context.Context, conn jellyfin.Conn, id string, watched bool) error {
	if err := c.check(conn, true); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[id]; !ok {
		return jellyfin.ErrNotFound
	}
	for _, it := range c.leaves(id) {
		it.Played, it.ViewOffset = watched, 0
		if watched {
			it.ViewCount++
		} else {
			it.ViewCount = 0
		}
	}
	c.recount()
	state := "unwatched"
	if watched {
		state = "watched"
	}
	c.Watched = append(c.Watched, id+":"+state)
	return nil
}

func (c *Client) Scan(_ context.Context, conn jellyfin.Conn) error {
	if err := c.check(conn, false); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Scans++
	return nil
}

// Image draws a plain rectangle in a colour derived from the id and kind.
func (c *Client) Image(_ context.Context, conn jellyfin.Conn, id, kind string, width, height int) ([]byte, string, error) {
	if err := c.check(conn, false); err != nil {
		return nil, "", err
	}
	if _, ok := c.items[id]; !ok {
		return nil, "", jellyfin.ErrNotFound
	}
	h := fnv.New32a()
	h.Write([]byte(id + kind))
	v := h.Sum32()
	img := image.NewRGBA(image.Rect(0, 0, max(width/4, 8), max(height/4, 8)))
	col := color.RGBA{uint8(60 + v%120), uint8(60 + (v>>8)%120), uint8(60 + (v>>16)%120), 255}
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			img.Set(x, y, col)
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	return buf.Bytes(), "image/jpeg", nil
}

func (c *Client) Open(_ context.Context, conn jellyfin.Conn, id, mediaSourceID, rangeHeader string) (*http.Response, error) {
	if err := c.check(conn, false); err != nil {
		return nil, err
	}
	c.mu.Lock()
	_, ok := c.items[id]
	c.Opens = append(c.Opens, OpenCall{ID: id, MediaSourceID: mediaSourceID, Range: rangeHeader})
	c.mu.Unlock()
	if !ok {
		return nil, jellyfin.ErrNotFound
	}
	body := "mock media " + id
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"video/x-matroska"}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

func (c *Client) Report(_ context.Context, conn jellyfin.Conn, state string, ev jellyfin.PlayEvent) error {
	if err := c.check(conn, false); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Reports = append(c.Reports, ReportCall{State: state, Event: ev})
	return nil
}

// ReportSnapshot copies Reports under the lock — Report calls run in
// their own goroutine in the hub, so a test reading the field directly
// races with it.
func (c *Client) ReportSnapshot() []ReportCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]ReportCall(nil), c.Reports...)
}
