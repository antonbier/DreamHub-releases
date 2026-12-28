// Package jellyfin is the Jellyfin connector's client: a Jellyfin server's
// libraries, watched state and media files.
//
// The server's address is the user's (Settings → Services → Jellyfin): any
// Jellyfin server (10.9 or newer) reachable by the box. Jellyfin is
// optional and often not always on (CLAUDE.md), so callers
// (internal/hubs/jellyfin*.go) cache what they read and degrade to the
// cache when the server does not answer.
//
// Every call here was checked against Jellyfin's published OpenAPI
// description (api.jellyfin.org, stable) in step J1 and, for the Emby
// dialect, against Emby's (swagger.emby.media, 4.x) and its naming articles
// in step J1b; see docs/archive/PLAN_JELLYFIN.md. The API key travels in a header,
// never in a URL, so it cannot end up in a log line or an error text.
//
// Emby is the same connector with a different dialect (Conn.Kind): its
// paths, header, parameter spelling and a few calls differ, and everything
// that differs stays in this package.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// Conn is one server to talk to: its base URL (no trailing slash), the API
// key that opens it and the Jellyfin user whose watched state is read and
// written (an API key belongs to no user, so every item call names one).
type Conn struct {
	URL    string
	APIKey string
	UserID string
	// Kind is the dialect: ServerJellyfin or ServerEmby ("" is Jellyfin).
	Kind string
}

// The two servers the client speaks to.
const (
	ServerJellyfin = "jellyfin"
	ServerEmby     = "emby"
)

// NormalizeKind returns ServerEmby for "emby" in any case and ServerJellyfin
// for everything else, so a stored setting that is empty or hand-edited
// into nonsense still selects a dialect.
func NormalizeKind(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), ServerEmby) {
		return ServerEmby
	}
	return ServerJellyfin
}

func (c Conn) emby() bool { return NormalizeKind(c.Kind) == ServerEmby }

// DetectKind names the dialect from the product name of GET
// /System/Info/Public. Jellyfin's answer carries ProductName ("Jellyfin
// Server"); Emby's public description has no such field (its OpenAPI
// description lists id, name, version, addresses and operating system
// only), so an empty name means Emby. An unknown non-empty name is taken as
// Jellyfin, the dialect the client was built for.
func DetectKind(productName string) string {
	n := strings.ToLower(productName)
	switch {
	case strings.Contains(n, "emby"):
		return ServerEmby
	case n == "":
		return ServerEmby
	}
	return ServerJellyfin
}

// ServerInfo is GET /System/Info/Public (no key needed).
type ServerInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Product is the server's own product name ("" when it sends none).
	Product string `json:"product,omitempty"`
	// Kind is the detected dialect (see DetectKind).
	Kind string `json:"kind"`
}

// User is one Jellyfin account.
type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Library kinds DreamHub shows; Jellyfin's other collection types (music,
// photos, live TV, books …) are left out.
const (
	KindMovies = "movies"
	KindSeries = "tvshows"
)

// Library is one library (a "view" in Jellyfin's words).
type Library struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is Jellyfin's collection type: "movies", "tvshows", or another
	// one DreamHub does not show ("music", "photos", "mixed" for "").
	Kind string `json:"kind"`
}

// Media is one version of an item (a film can have several files). ID is
// the media source id a stream request names.
type Media struct {
	ID              string `json:"id"`
	Container       string `json:"container,omitempty"`
	Size            int64  `json:"size,omitempty"`
	Bitrate         int    `json:"bitrate,omitempty"` // kbit/s
	VideoCodec      string `json:"videoCodec,omitempty"`
	AudioCodec      string `json:"audioCodec,omitempty"`
	AudioChannels   int    `json:"audioChannels,omitempty"`
	VideoResolution string `json:"videoResolution,omitempty"` // "4k", "1080", "720", "sd"
}

// Item types.
const (
	TypeMovie   = "movie"
	TypeSeries  = "series"
	TypeSeason  = "season"
	TypeEpisode = "episode"
	TypeTrack   = "track" // a song (N12)
)

// Item is a film, series, season or episode. The shape mirrors plex.Item
// where the data is the same (durations and offsets in milliseconds, times
// in Unix seconds), so the hub and the shared screens treat both alike.
type Item struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // movie, series, season, episode
	Title string `json:"title"`
	// Series and season of an episode; series of a season.
	SeriesID    string `json:"seriesId,omitempty"`
	SeasonID    string `json:"seasonId,omitempty"`
	SeriesTitle string `json:"seriesTitle,omitempty"`
	SeasonTitle string `json:"seasonTitle,omitempty"`
	// Index: an episode's number or a season's; ParentIndex: an episode's
	// season.
	Index       int    `json:"index,omitempty"`
	ParentIndex int    `json:"parentIndex,omitempty"`
	Year        int    `json:"year,omitempty"`
	Summary     string `json:"summary,omitempty"`
	// ThumbID, ArtID and LogoID are the ids of the items whose primary
	// picture, backdrop and logo this item shows ("" when it has none): an
	// episode or season without a picture of its own borrows its series'.
	ThumbID       string   `json:"thumbId,omitempty"`
	ArtID         string   `json:"artId,omitempty"`
	LogoID        string   `json:"logoId,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Rating        float64  `json:"rating,omitempty"` // community rating 0-10
	ContentRating string   `json:"contentRating,omitempty"`
	Duration      int64    `json:"duration,omitempty"` // ms
	// Watched state: Played for a film or episode; a series or season
	// counts its episodes (LeafCount of which ViewedLeafCount are seen).
	Played          bool              `json:"played,omitempty"`
	ViewCount       int               `json:"viewCount,omitempty"`
	ViewOffset      int64             `json:"viewOffset,omitempty"` // ms
	LastViewedAt    int64             `json:"lastViewedAt,omitempty"`
	LeafCount       int               `json:"leafCount,omitempty"`
	ViewedLeafCount int               `json:"viewedLeafCount,omitempty"`
	ChildCount      int               `json:"childCount,omitempty"`
	AddedAt         int64             `json:"addedAt,omitempty"` // Unix seconds
	Aired           string            `json:"aired,omitempty"`   // YYYY-MM-DD
	ProviderIDs     map[string]string `json:"providerIds,omitempty"`
	Media           []Media           `json:"media,omitempty"`
}

// Watched reports whether the item counts as seen: a film or episode
// played, a series or season with every episode seen.
func (it Item) Watched() bool {
	switch it.Type {
	case TypeSeries, TypeSeason:
		return it.LeafCount > 0 && it.ViewedLeafCount >= it.LeafCount
	default:
		return it.Played
	}
}

// Picture kinds Image serves.
const (
	ImagePrimary  = "Primary"
	ImageBackdrop = "Backdrop"
	ImageLogo     = "Logo"
)

// Playback states Report takes.
const (
	StateStart    = "start"
	StateProgress = "progress"
	StateStopped  = "stopped"
)

// PlayEvent is one playback report. PlaySessionID is DreamHub's own id for
// one playing, the same in every report of it.
type PlayEvent struct {
	ItemID        string
	MediaSourceID string
	PlaySessionID string
	PositionMs    int64
	Paused        bool
}

// Client is implemented by HTTPClient and ./mock.
type Client interface {
	// PublicInfo is the server's public description: no key is sent, so it
	// tells "something answers" from "the key is wrong".
	PublicInfo(ctx context.Context, baseURL string) (ServerInfo, error)
	// Server proves the key (an authenticated call) and names the server.
	Server(ctx context.Context, c Conn) (ServerInfo, error)
	// Users lists the accounts one of which is chosen for the watched state.
	Users(ctx context.Context, c Conn) ([]User, error)
	// Libraries lists the user's libraries of every kind.
	Libraries(ctx context.Context, c Conn) ([]Library, error)
	// Items lists a library's films or series (not seasons/episodes),
	// reading every page.
	Items(ctx context.Context, c Conn, libraryID string) ([]Item, error)
	// Item is one item with its media versions.
	Item(ctx context.Context, c Conn, id string) (Item, error)
	// Children are a series' seasons or a season's episodes.
	Children(ctx context.Context, c Conn, id string) ([]Item, error)
	// Continue is "continue watching": started films and episodes first,
	// then the next episode of series in progress.
	Continue(ctx context.Context, c Conn) ([]Item, error)
	// SetWatched marks an item (a whole series or season too) as seen or
	// not seen.
	SetWatched(ctx context.Context, c Conn, id string, watched bool) error
	// Scan asks the server to look for new and renamed files in all
	// libraries (Jellyfin has no per-library call that takes no extra
	// permissions); it returns once the request is accepted, the scan
	// itself runs on in the server. Needs an administrator's key.
	Scan(ctx context.Context, c Conn) error
	// Image is a picture scaled by the server; kind is one of the Image*
	// constants.
	Image(ctx context.Context, c Conn, id, kind string, width, height int) ([]byte, string, error)
	// Open requests the original file of an item (direct play, never a
	// transcode), forwarding the Range header; the caller closes the body.
	Open(ctx context.Context, c Conn, id, mediaSourceID, rangeHeader string) (*http.Response, error)
	// Report tells the server where playback is, so its "continue
	// watching" follows; state is one of the State* constants.
	Report(ctx context.Context, c Conn, state string, ev PlayEvent) error
}

// Errors.
var (
	ErrUnauthorized = errors.New("jellyfin: key rejected")
	ErrNotFound     = errors.New("jellyfin: not found")
	ErrUnreachable  = errors.New("jellyfin: server not reachable")
	// ErrNotJellyfinAnswer: something answered, but not as Jellyfin does
	// (another status, or a body that is not Jellyfin's JSON): typically
	// another web app at that address, such as a NAS page when the port is
	// missing.
	ErrNotJellyfinAnswer = errors.New("jellyfin: unexpected answer")
)

// Product is how DreamHub introduces itself to Jellyfin (shown under the
// key's devices).
const Product = "DreamHub"

// Sizes and limits: a broken or hostile server must not fill a small
// appliance's memory.
const (
	maxAnswer  = 64 << 20
	maxImage   = 4 << 20
	maxItems   = 100000
	ticksPerMs = 10000 // Jellyfin counts time in 100-nanosecond ticks
)

// pageSize is how many items one library request asks for.
var pageSize = 500

// HTTPClient talks to a Jellyfin server.
type HTTPClient struct {
	HTTP *http.Client
	// Stream has no overall timeout: a film streams for hours.
	Stream *http.Client
	// DeviceID identifies this DreamHub to the server ("dreamhub" when empty).
	DeviceID string
	Version  string
}

// NewHTTPClient returns a client with sensible timeouts. A server on the
// home network answers well within them; one that is switched off fails
// fast so the cache takes over.
func NewHTTPClient(version string) *HTTPClient {
	return &HTTPClient{
		HTTP:    &http.Client{Timeout: 15 * time.Second, CheckRedirect: sameHostRedirect},
		Stream:  &http.Client{Transport: streamTransport(), CheckRedirect: sameHostRedirect},
		Version: version,
	}
}

// sameHostRedirect follows a redirect only on the server's own address (a
// proxy sending http to https, a path that moved). One to another host would
// carry the API key along — Go drops only the Authorization header across
// hosts, not Emby's X-Emby-Token — and would let a server make DreamHub call
// anything on the network (J7 review).
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("too many redirects")
	}
	if !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) {
		return errors.New("the server redirected to another address")
	}
	return nil
}

// streamHeaderTimeout bounds the wait for a stream's first answer, not the
// stream itself: a server that hangs must not keep the box's player waiting
// for ever. Spinning up a disk fits in it.
var streamHeaderTimeout = 30 * time.Second

func streamTransport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = streamHeaderTimeout
	return t
}

// validID: Jellyfin's ids are GUIDs, with or without dashes; Emby's item
// and library ids are plain decimal numbers (its users' are GUIDs). Anything
// else is refused before it can become part of a path.
var validID = regexp.MustCompile(`^([0-9a-fA-F-]{32,36}|[0-9]{1,18})$`)

// ValidID reports whether s looks like a Jellyfin or Emby item, user or
// library id.
func ValidID(s string) bool { return validID.MatchString(s) }

// headers sets what every request carries. Jellyfin takes the key in the
// Authorization header; Emby documents the key as a static token in the
// X-Emby-Token header.
func (h *HTTPClient) headers(req *http.Request, c Conn) {
	req.Header.Set("Accept", "application/json")
	key := c.APIKey
	if key == "" {
		return
	}
	if c.emby() {
		req.Header.Set("X-Emby-Token", key)
		return
	}
	dev := h.DeviceID
	if dev == "" {
		dev = "dreamhub"
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Client="%s", Device="%s", DeviceId="%s", Version="%s", Token="%s"`,
		Product, Product, dev, h.Version, key))
}

// check maps a status to an error; nil for success.
func check(req *http.Request, resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case gatewayDown(resp.StatusCode):
		return fmt.Errorf("%w: %s answered %d (the proxy in front of the server)", ErrUnreachable, req.URL.Path, resp.StatusCode)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%w: %s answered %d", ErrNotJellyfinAnswer, req.URL.Path, resp.StatusCode)
	}
	return nil
}

// do sends one request and decodes a JSON answer into out (nil: ignore the
// body). body, when set, is sent as JSON.
func (h *HTTPClient) do(ctx context.Context, method, rawURL string, c Conn, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rd)
	if err != nil {
		return err
	}
	h.headers(req, c)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, unwrapURL(err))
	}
	defer resp.Body.Close()
	if err := check(req, resp); err != nil {
		return err
	}
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	if err := json.NewDecoder(httpx.CapReader(resp.Body, maxAnswer)).Decode(out); err != nil {
		return fmt.Errorf("%w: %w", ErrNotJellyfinAnswer, err)
	}
	return nil
}

// unwrapURL drops the *url.Error wrapper so an error text names the cause,
// not the request URL (which carries query values such as the user id).
func unwrapURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (h *HTTPClient) call(ctx context.Context, c Conn, method, path string, q url.Values, body, out any) error {
	return h.do(ctx, method, h.url(c, path, q), c, body, out)
}

// url builds a request URL in the connection's dialect. Emby serves its API
// under /emby (the base of its OpenAPI description; an address that already
// ends with it is taken as is) and documents its parameters in PascalCase
// (UserId, Fields …), so the camelCase names the code uses are capitalised.
func (h *HTTPClient) url(c Conn, path string, q url.Values) string {
	u := strings.TrimRight(c.URL, "/")
	if c.emby() {
		if !strings.HasSuffix(strings.ToLower(u), "/emby") {
			u += "/emby"
		}
		pq := make(url.Values, len(q))
		for k, v := range q {
			pq[strings.ToUpper(k[:1])+k[1:]] = v
		}
		q = pq
	}
	u += path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (h *HTTPClient) get(ctx context.Context, c Conn, path string, q url.Values, out any) error {
	return h.call(ctx, c, http.MethodGet, path, q, nil, out)
}

// PublicInfo asks at the address as given (Jellyfin's place for it), then,
// when nothing of Jellyfin's answers there, under /emby, the base Emby's API
// is documented under.
func (h *HTTPClient) PublicInfo(ctx context.Context, baseURL string) (ServerInfo, error) {
	info, err := h.info(ctx, Conn{URL: baseURL}, "/System/Info/Public")
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotJellyfinAnswer) {
		if info2, err2 := h.info(ctx, Conn{URL: baseURL, Kind: ServerEmby}, "/System/Info/Public"); err2 == nil {
			return info2, nil
		}
	}
	return info, err
}

func (h *HTTPClient) Server(ctx context.Context, c Conn) (ServerInfo, error) {
	return h.info(ctx, c, "/System/Info")
}

func (h *HTTPClient) info(ctx context.Context, c Conn, path string) (ServerInfo, error) {
	var res struct {
		ID          string `json:"Id"`
		ServerName  string `json:"ServerName"`
		Version     string `json:"Version"`
		ProductName string `json:"ProductName"`
	}
	if err := h.get(ctx, c, path, nil, &res); err != nil {
		return ServerInfo{}, err
	}
	if res.ID == "" && res.Version == "" {
		// JSON, but not Jellyfin's: another service's API answered here.
		return ServerInfo{}, fmt.Errorf("%w: %s has no server id", ErrNotJellyfinAnswer, path)
	}
	return ServerInfo{ID: res.ID, Name: res.ServerName, Version: res.Version, Product: res.ProductName, Kind: DetectKind(res.ProductName)}, nil
}

func (h *HTTPClient) Users(ctx context.Context, c Conn) ([]User, error) {
	var res []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := h.get(ctx, c, "/Users", nil, &res); err != nil {
		return nil, err
	}
	out := make([]User, 0, len(res))
	for _, u := range res {
		out = append(out, User{ID: u.ID, Name: u.Name})
	}
	return out, nil
}

func (h *HTTPClient) userQuery(c Conn) (url.Values, error) {
	if !ValidID(c.UserID) {
		return nil, fmt.Errorf("%w: no valid user chosen", ErrNotFound)
	}
	return url.Values{"userId": {c.UserID}}, nil
}

func (h *HTTPClient) Libraries(ctx context.Context, c Conn) ([]Library, error) {
	q, err := h.userQuery(c)
	if err != nil {
		return nil, err
	}
	var res struct {
		Items []struct {
			ID             string `json:"Id"`
			Name           string `json:"Name"`
			CollectionType string `json:"CollectionType"`
		} `json:"Items"`
	}
	path := "/UserViews"
	if c.emby() {
		path, q = "/Users/"+c.UserID+"/Views", nil // the user is in the path
	}
	if err := h.get(ctx, c, path, q, &res); err != nil {
		return nil, err
	}
	out := make([]Library, 0, len(res.Items))
	for _, v := range res.Items {
		out = append(out, Library{ID: v.ID, Title: v.Name, Kind: v.CollectionType})
	}
	return out, nil
}

// dto is Jellyfin's JSON for one item (BaseItemDto), the fields read.
type dto struct {
	ID                    string            `json:"Id"`
	Name                  string            `json:"Name"`
	Type                  string            `json:"Type"`
	Overview              string            `json:"Overview"`
	ProductionYear        int               `json:"ProductionYear"`
	RunTimeTicks          int64             `json:"RunTimeTicks"`
	ProviderIDs           map[string]string `json:"ProviderIds"`
	Genres                []string          `json:"Genres"`
	CommunityRating       float64           `json:"CommunityRating"`
	OfficialRating        string            `json:"OfficialRating"`
	IndexNumber           int               `json:"IndexNumber"`
	ParentIndexNumber     int               `json:"ParentIndexNumber"`
	SeriesID              string            `json:"SeriesId"`
	SeasonID              string            `json:"SeasonId"`
	SeriesName            string            `json:"SeriesName"`
	SeasonName            string            `json:"SeasonName"`
	AlbumArtist           string            `json:"AlbumArtist"`
	Album                 string            `json:"Album"`
	ChildCount            int               `json:"ChildCount"`
	RecursiveItemCount    int               `json:"RecursiveItemCount"`
	ImageTags             map[string]string `json:"ImageTags"`
	BackdropImageTags     []string          `json:"BackdropImageTags"`
	SeriesPrimaryImageTag string            `json:"SeriesPrimaryImageTag"`
	ParentBackdropItemID  string            `json:"ParentBackdropItemId"`
	ParentLogoItemID      string            `json:"ParentLogoItemId"`
	PremiereDate          string            `json:"PremiereDate"`
	DateCreated           string            `json:"DateCreated"`
	UserData              *struct {
		PlayCount             int    `json:"PlayCount"`
		Played                bool   `json:"Played"`
		PlaybackPositionTicks int64  `json:"PlaybackPositionTicks"`
		UnplayedItemCount     *int   `json:"UnplayedItemCount"`
		LastPlayedDate        string `json:"LastPlayedDate"`
	} `json:"UserData"`
	MediaSources []struct {
		ID           string `json:"Id"`
		Container    string `json:"Container"`
		Size         int64  `json:"Size"`
		Bitrate      int    `json:"Bitrate"`
		MediaStreams []struct {
			Type      string `json:"Type"`
			Codec     string `json:"Codec"`
			Channels  int    `json:"Channels"`
			Height    int    `json:"Height"`
			IsDefault bool   `json:"IsDefault"`
		} `json:"MediaStreams"`
	} `json:"MediaSources"`
}

// itemTypes maps Jellyfin's item kinds to ours; others are dropped.
var itemTypes = map[string]string{"Movie": TypeMovie, "Series": TypeSeries, "Season": TypeSeason, "Episode": TypeEpisode, "Audio": TypeTrack}

func parseTime(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

func resolution(h int) string {
	switch {
	case h >= 2000:
		return "4k"
	case h >= 1000:
		return "1080"
	case h >= 700:
		return "720"
	case h > 0:
		return "sd"
	}
	return ""
}

func (d dto) item() (Item, bool) {
	typ, ok := itemTypes[d.Type]
	if !ok || d.ID == "" {
		return Item{}, false
	}
	it := Item{
		ID: d.ID, Type: typ, Title: d.Name, Index: d.IndexNumber, ParentIndex: d.ParentIndexNumber,
		Year: d.ProductionYear, Summary: d.Overview, Genres: d.Genres, Rating: d.CommunityRating,
		ContentRating: d.OfficialRating, Duration: d.RunTimeTicks / ticksPerMs, ChildCount: d.ChildCount,
		AddedAt: parseTime(d.DateCreated), ProviderIDs: d.ProviderIDs,
	}
	if len(d.PremiereDate) >= 10 {
		it.Aired = d.PremiereDate[:10]
	}
	switch typ {
	case TypeEpisode:
		it.SeriesID, it.SeasonID, it.SeriesTitle, it.SeasonTitle = d.SeriesID, d.SeasonID, d.SeriesName, d.SeasonName
	case TypeSeason:
		it.SeriesID, it.SeriesTitle = d.SeriesID, d.SeriesName
	}
	// Pictures: its own, else the series'. An episode's own primary image
	// is a still; the series poster is what a list shows next to it.
	switch {
	case typ == TypeEpisode && d.SeriesID != "" && d.SeriesPrimaryImageTag != "":
		it.ThumbID = d.SeriesID
	case d.ImageTags["Primary"] != "":
		it.ThumbID = d.ID
	case d.SeriesID != "" && d.SeriesPrimaryImageTag != "":
		it.ThumbID = d.SeriesID
	}
	switch {
	case len(d.BackdropImageTags) > 0:
		it.ArtID = d.ID
	case d.ParentBackdropItemID != "":
		it.ArtID = d.ParentBackdropItemID
	}
	switch {
	case d.ImageTags["Logo"] != "":
		it.LogoID = d.ID
	case d.ParentLogoItemID != "":
		it.LogoID = d.ParentLogoItemID
	}
	if ud := d.UserData; ud != nil {
		it.Played, it.ViewCount = ud.Played, ud.PlayCount
		it.ViewOffset = ud.PlaybackPositionTicks / ticksPerMs
		it.LastViewedAt = parseTime(ud.LastPlayedDate)
		if (typ == TypeSeries || typ == TypeSeason) && ud.UnplayedItemCount != nil {
			it.LeafCount = d.RecursiveItemCount
			it.ViewedLeafCount = max(it.LeafCount-*ud.UnplayedItemCount, 0)
		}
	}
	for _, ms := range d.MediaSources {
		m := Media{ID: ms.ID, Container: ms.Container, Size: ms.Size, Bitrate: ms.Bitrate / 1000}
		for _, st := range ms.MediaStreams {
			switch st.Type {
			case "Video":
				if m.VideoCodec == "" {
					m.VideoCodec, m.VideoResolution = st.Codec, resolution(st.Height)
				}
			case "Audio":
				if m.AudioCodec == "" || st.IsDefault && m.AudioCodec != st.Codec {
					m.AudioCodec, m.AudioChannels = st.Codec, st.Channels
				}
			}
		}
		it.Media = append(it.Media, m)
	}
	return it, true
}

// listFields is what a list needs; MediaSources only for one item.
const listFields = "Overview,Genres,DateCreated,ProviderIds,ChildCount,RecursiveItemCount,PrimaryImageAspectRatio"

func toItems(res []dto) []Item {
	out := make([]Item, 0, len(res))
	for _, d := range res {
		if it, ok := d.item(); ok {
			out = append(out, it)
		}
	}
	return out
}

// query reads one /Items-shaped answer.
func (h *HTTPClient) query(ctx context.Context, c Conn, path string, q url.Values) ([]dto, int, error) {
	var res struct {
		Items            []dto `json:"Items"`
		TotalRecordCount int   `json:"TotalRecordCount"`
	}
	if err := h.get(ctx, c, path, q, &res); err != nil {
		return nil, 0, err
	}
	return res.Items, res.TotalRecordCount, nil
}

// libraryPage reads one page of a library's films and series: the raw
// entries and the library's total.
func (h *HTTPClient) libraryPage(ctx context.Context, c Conn, libraryID string, start, size int) ([]dto, int, error) {
	if !ValidID(libraryID) {
		return nil, 0, ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return nil, 0, err
	}
	q.Set("parentId", libraryID)
	q.Set("recursive", "true")
	q.Set("includeItemTypes", "Movie,Series")
	q.Set("fields", listFields)
	q.Set("sortBy", "SortName")
	q.Set("limit", strconv.Itoa(size))
	q.Set("startIndex", strconv.Itoa(max(start, 0)))
	return h.query(ctx, c, "/Items", q)
}

func (h *HTTPClient) Items(ctx context.Context, c Conn, libraryID string) ([]Item, error) {
	var out []Item
	for start := 0; ; {
		page, total, err := h.libraryPage(ctx, c, libraryID, start, pageSize)
		if err != nil {
			return nil, err
		}
		out = append(out, toItems(page)...)
		start += len(page)
		if len(page) == 0 || start >= total || start >= maxItems {
			return out, nil
		}
	}
}

// Pager is the paged read of a library: size items from start, and the
// library's total. HTTPClient and the mocks implement it; the library
// driver falls back to Items (and slices) for a client that does not.
type Pager interface {
	ItemsPage(ctx context.Context, c Conn, libraryID string, start, size int) ([]Item, int, error)
}

var _ Pager = (*HTTPClient)(nil)

// ItemsPage reads one page of a library with Jellyfin's own paging
// (startIndex / limit; Emby spells them the same). size ≤ 0 asks for the
// default page.
func (h *HTTPClient) ItemsPage(ctx context.Context, c Conn, libraryID string, start, size int) ([]Item, int, error) {
	if size <= 0 {
		size = pageSize
	}
	page, total, err := h.libraryPage(ctx, c, libraryID, start, size)
	if err != nil {
		return nil, 0, err
	}
	return toItems(page), total, nil
}

func (h *HTTPClient) Item(ctx context.Context, c Conn, id string) (Item, error) {
	if !ValidID(id) {
		return Item{}, ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return Item{}, err
	}
	q.Set("ids", id)
	q.Set("fields", listFields+",MediaSources")
	page, _, err := h.query(ctx, c, "/Items", q)
	if err != nil {
		return Item{}, err
	}
	for _, d := range page {
		if it, ok := d.item(); ok {
			if c.emby() && len(it.Media) == 0 && (it.Type == TypeMovie || it.Type == TypeEpisode) {
				// Emby's documented Fields list does not name MediaSources:
				// the single-item call returns the whole item.
				return h.embyItem(ctx, c, id)
			}
			return it, nil
		}
	}
	return Item{}, ErrNotFound
}

// embyItem is GET /Users/{UserId}/Items/{Id}, Emby's documented call for one
// item of a user's library.
func (h *HTTPClient) embyItem(ctx context.Context, c Conn, id string) (Item, error) {
	var d dto
	if err := h.get(ctx, c, "/Users/"+c.UserID+"/Items/"+id, nil, &d); err != nil {
		return Item{}, err
	}
	if it, ok := d.item(); ok {
		return it, nil
	}
	return Item{}, ErrNotFound
}

func (h *HTTPClient) Children(ctx context.Context, c Conn, id string) ([]Item, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return nil, err
	}
	q.Set("parentId", id)
	q.Set("includeItemTypes", "Season,Episode")
	q.Set("fields", listFields+",MediaSources")
	q.Set("limit", "2000")
	page, _, err := h.query(ctx, c, "/Items", q)
	if err != nil {
		return nil, err
	}
	out := toItems(page)
	// Seasons and episodes in the order a person reads them, whatever the
	// server's sort name says.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out, nil
}

func (h *HTTPClient) Continue(ctx context.Context, c Conn) ([]Item, error) {
	q, err := h.userQuery(c)
	if err != nil {
		return nil, err
	}
	q.Set("limit", "50")
	q.Set("fields", listFields)
	rq := url.Values{"mediaTypes": {"Video"}}
	for k, v := range q {
		rq[k] = v
	}
	resume := "/UserItems/Resume"
	if c.emby() {
		// Emby has no /UserItems/…: the user is in the path.
		resume = "/Users/" + c.UserID + "/Items/Resume"
	}
	started, _, err := h.query(ctx, c, resume, rq)
	if err != nil {
		return nil, err
	}
	next, _, err := h.query(ctx, c, "/Shows/NextUp", q)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []Item
	for _, it := range append(toItems(started), toItems(next)...) {
		if !seen[it.ID] {
			seen[it.ID] = true
			out = append(out, it)
		}
	}
	return out, nil
}

func (h *HTTPClient) SetWatched(ctx context.Context, c Conn, id string, watched bool) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return err
	}
	method := http.MethodDelete
	if watched {
		method = http.MethodPost
	}
	if c.emby() {
		return h.call(ctx, c, method, "/Users/"+c.UserID+"/PlayedItems/"+id, nil, nil, nil)
	}
	return h.call(ctx, c, method, "/UserPlayedItems/"+id, q, nil, nil)
}

func (h *HTTPClient) Scan(ctx context.Context, c Conn) error {
	return h.call(ctx, c, http.MethodPost, "/Library/Refresh", nil, nil, nil)
}

func (h *HTTPClient) Image(ctx context.Context, c Conn, id, kind string, width, height int) ([]byte, string, error) {
	if !ValidID(id) {
		return nil, "", ErrNotFound
	}
	switch kind {
	case ImagePrimary, ImageBackdrop, ImageLogo:
	default:
		return nil, "", ErrNotFound
	}
	q := url.Values{"maxWidth": {strconv.Itoa(width)}, "maxHeight": {strconv.Itoa(height)}, "quality": {"90"}}
	if kind == ImageLogo {
		q.Set("format", "Png") // keeps the transparency
		if c.emby() {
			q.Set("format", "png") // Emby lists its formats in lower case
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url(c, "/Items/"+id+"/Images/"+kind, q), nil)
	if err != nil {
		return nil, "", err
	}
	h.headers(req, c)
	req.Header.Set("Accept", "image/*")
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrUnreachable, unwrapURL(err))
	}
	defer resp.Body.Close()
	if err := check(req, resp); err != nil {
		return nil, "", err
	}
	b, err := io.ReadAll(httpx.CapReader(resp.Body, maxImage))
	if err != nil {
		return nil, "", err
	}
	return b, resp.Header.Get("Content-Type"), nil
}

// gatewayDown: a reverse proxy in front of the server answers that the
// server behind it is down — 502/503/504, or Cloudflare's 520–527 and 530
// when the machine Jellyfin runs on is off. The server is as unreachable
// as when the connection fails; anything else came from Jellyfin itself.
func gatewayDown(code int) bool {
	switch {
	case code == http.StatusBadGateway, code == http.StatusServiceUnavailable, code == http.StatusGatewayTimeout:
		return true
	case code >= 520 && code <= 527, code == 530:
		return true
	}
	return false
}

func (h *HTTPClient) Open(ctx context.Context, c Conn, id, mediaSourceID, rangeHeader string) (*http.Response, error) {
	return h.openStream(ctx, c, "/Videos/", id, mediaSourceID, rangeHeader)
}

// OpenAudio streams a song (N12): the same call as Open on Jellyfin's audio path.
func (h *HTTPClient) OpenAudio(ctx context.Context, c Conn, id, mediaSourceID, rangeHeader string) (*http.Response, error) {
	return h.openStream(ctx, c, "/Audio/", id, mediaSourceID, rangeHeader)
}

func (h *HTTPClient) openStream(ctx context.Context, c Conn, kind, id, mediaSourceID, rangeHeader string) (*http.Response, error) {
	if !ValidID(id) || !c.emby() && mediaSourceID != "" && !ValidID(mediaSourceID) {
		return nil, ErrNotFound
	}
	// static=true is the original file, untouched: direct play only.
	q := url.Values{"static": {"true"}}
	// Emby's description of the stream call has no media source parameter
	// (only Static, codecs and sizes), so it is not sent: Emby plays the
	// item's default version.
	if mediaSourceID != "" && !c.emby() {
		q.Set("mediaSourceId", mediaSourceID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url(c, kind+id+"/stream", q), nil)
	if err != nil {
		return nil, err
	}
	h.headers(req, c)
	req.Header.Del("Accept")
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := h.Stream.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, unwrapURL(err))
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		resp.Body.Close()
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		resp.Body.Close()
		return nil, ErrNotFound
	case gatewayDown(resp.StatusCode):
		resp.Body.Close()
		return nil, fmt.Errorf("%w: the stream answered %d (the proxy in front of the server)", ErrUnreachable, resp.StatusCode)
	}
	return resp, nil
}

// Report is best effort: the box's player is not a Jellyfin client and
// never says playback ended, so DreamHub reports from the bytes the box
// fetches through the stream proxy (internal/hubs). A failed call only
// means Jellyfin's "continue watching" position is a sync behind.
func (h *HTTPClient) Report(ctx context.Context, c Conn, state string, ev PlayEvent) error {
	if !ValidID(ev.ItemID) {
		return ErrNotFound
	}
	path := map[string]string{StateStart: "/Sessions/Playing", StateProgress: "/Sessions/Playing/Progress", StateStopped: "/Sessions/Playing/Stopped"}[state]
	if path == "" {
		return fmt.Errorf("jellyfin: unknown playback state %q", state)
	}
	body := map[string]any{"ItemId": ev.ItemID, "PlaySessionId": ev.PlaySessionID, "PositionTicks": ev.PositionMs * ticksPerMs}
	if ev.MediaSourceID != "" {
		body["MediaSourceId"] = ev.MediaSourceID
	}
	if state != StateStopped {
		body["CanSeek"], body["IsPaused"], body["PlayMethod"] = true, ev.Paused, "DirectPlay"
	}
	return h.call(ctx, c, http.MethodPost, path, nil, body, nil)
}

// IDTag is the metadata id the way each server reads it from a folder or
// file name: Jellyfin's documented form is "[tmdbid-123]", Emby's first
// documented form "[tmdbid=123]" (Emby reads the dash form too). provider
// is "tmdb", "imdb" or "tvdb"; any other gives "".
func IDTag(kind, provider, id string) string {
	switch provider {
	case "tmdb", "imdb", "tvdb":
	default:
		return ""
	}
	sep := "-"
	if NormalizeKind(kind) == ServerEmby {
		sep = "="
	}
	return "[" + provider + "id" + sep + id + "]"
}
