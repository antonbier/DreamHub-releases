package hubs

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Feeds are a saved selection of a box's channels and guide for other
// players (docs/archive/PLAN_FEEDS.md). This file is the feed object: the admin API
// that creates, changes and deletes them, and the public door
// /feeds/<key>/… that a player reads. What the door serves comes from the
// cache (stream_feedcache.go); until a feed has been built a known key answers 503.

// FeedStore is what the feed routes need of the store.
type FeedStore interface {
	Boxes(ctx context.Context) ([]store.Box, error)
	Feeds(ctx context.Context) ([]store.Feed, error)
	Feed(ctx context.Context, id int64) (store.Feed, error)
	FeedByKey(ctx context.Context, key string) (store.Feed, error)
	CreateFeed(ctx context.Context, f store.Feed) (store.Feed, error)
	UpdateFeed(ctx context.Context, f store.Feed) error
	DeleteFeed(ctx context.Context, id int64) error
}

// FeedsPrefix is where the public door lives, outside /api/v1 and so
// outside DreamHub's password: a player cannot send one.
const FeedsPrefix = "/feeds/"

// Limits of a feed's input.
const (
	feedNameMax     = 80
	feedBoxesMax    = 8
	feedBouquetsMax = 200
	feedRefMax      = 300
	feedMaxStreams  = 16
)

// feedGuideDays are the lengths of guide a feed may hold.
var feedGuideDays = map[int]bool{1: true, 3: true, 7: true}

// How a feed's playlist reaches the box's streams (X1, stream_feedstream.go).
const (
	feedViaBox      = "box"      // port 8001 of the box, written into the playlist
	feedViaRedirect = "redirect" // DreamHub's stream address, a redirect to port 8001
	feedViaRelay    = "relay"    // DreamHub passes the stream through, with the box's login
)

var feedStreamVias = map[string]bool{feedViaBox: true, feedViaRedirect: true, feedViaRelay: true}

type feedFetch struct {
	At    *time.Time `json:"at,omitempty"`
	Agent string     `json:"agent,omitempty"`
}

type feedView struct {
	ID          int64           `json:"id"`
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	AddressMode string          `json:"addressMode"`
	Address     string          `json:"address"`
	Boxes       []store.FeedBox `json:"boxes"`
	GuideDays   int             `json:"guideDays"`
	MaxStreams  int             `json:"maxStreams"`
	Enrich      bool            `json:"enrich"`
	StreamVia   string          `json:"streamVia"`
	Radio       bool            `json:"radio"`
	Wake        bool            `json:"wake"`
	Recordings  bool            `json:"recordings"`
	TunerPort   bool            `json:"tunerPort"`
	CreatedAt   time.Time       `json:"createdAt"`
	LastFetch   struct {
		Playlist feedFetch `json:"playlist"`
		EPG      feedFetch `json:"epg"`
	} `json:"lastFetch"`
}

func viewFeed(f store.Feed) feedView {
	v := feedView{ID: f.ID, Key: f.Key, Name: f.Name, AddressMode: f.AddressMode, Address: f.Address, Boxes: f.Boxes,
		GuideDays: f.GuideDays, MaxStreams: f.MaxStreams, Enrich: f.Enrich, StreamVia: f.StreamVia, Radio: f.Radio, Wake: f.Wake, Recordings: f.Recordings, TunerPort: f.TunerPort, CreatedAt: f.CreatedAt}
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	v.LastFetch.Playlist = feedFetch{At: at(f.PlaylistAt), Agent: f.PlaylistAgent}
	v.LastFetch.EPG = feedFetch{At: at(f.EPGAt), Agent: f.EPGAgent}
	return v
}

// feedInput is a create or change request; a change leaves out what stays.
type feedInput struct {
	Name        *string          `json:"name"`
	AddressMode *string          `json:"addressMode"`
	Address     *string          `json:"address"`
	Boxes       *[]store.FeedBox `json:"boxes"`
	GuideDays   *int             `json:"guideDays"`
	MaxStreams  *int             `json:"maxStreams"`
	Enrich      *bool            `json:"enrich"`
	StreamVia   *string          `json:"streamVia"`
	Radio       *bool            `json:"radio"`
	Wake        *bool            `json:"wake"`
	Recordings  *bool            `json:"recordings"`
	TunerPort   *bool            `json:"tunerPort"`
}

// errFeed is a refusal of the input, worded for the person.
type errFeed string

func (e errFeed) Error() string { return string(e) }

// apply puts the input onto f and checks the result as a whole.
func (in feedInput) apply(ctx context.Context, st FeedStore, f store.Feed) (store.Feed, error) {
	if in.Name != nil {
		f.Name = strings.TrimSpace(*in.Name)
	}
	if in.AddressMode != nil {
		f.AddressMode = *in.AddressMode
	}
	if in.Address != nil {
		f.Address = strings.TrimSpace(*in.Address)
	}
	if in.Boxes != nil {
		f.Boxes = *in.Boxes
	}
	if in.GuideDays != nil {
		f.GuideDays = *in.GuideDays
	}
	if in.MaxStreams != nil {
		f.MaxStreams = *in.MaxStreams
	}
	if in.Enrich != nil {
		f.Enrich = *in.Enrich
	}
	if in.StreamVia != nil {
		f.StreamVia = *in.StreamVia
	}
	if in.Radio != nil {
		f.Radio = *in.Radio
	}
	if in.Wake != nil {
		f.Wake = *in.Wake
	}
	if in.Recordings != nil {
		f.Recordings = *in.Recordings
	}
	if in.TunerPort != nil {
		f.TunerPort = *in.TunerPort
	}

	if f.Name == "" || utf8.RuneCountInString(f.Name) > feedNameMax || strings.ContainsAny(f.Name, "\r\n") {
		return f, errFeed("name must be 1 to " + strconv.Itoa(feedNameMax) + " characters on one line")
	}
	addr, err := normalizeFeedAddress(f.AddressMode, f.Address)
	if err != nil {
		return f, err
	}
	f.Address = addr
	if !feedGuideDays[f.GuideDays] {
		return f, errFeed("guideDays must be 1, 3 or 7")
	}
	if f.StreamVia == "" {
		f.StreamVia = feedViaBox // a feed (or a backup) from before X1
	}
	if !feedStreamVias[f.StreamVia] {
		return f, errFeed("streamVia must be box, redirect or relay")
	}
	if f.MaxStreams < 0 || f.MaxStreams > feedMaxStreams {
		return f, errFeed("maxStreams must be 0 to " + strconv.Itoa(feedMaxStreams))
	}
	if len(f.Boxes) == 0 || len(f.Boxes) > feedBoxesMax {
		return f, errFeed("a feed needs 1 to " + strconv.Itoa(feedBoxesMax) + " boxes")
	}
	known := map[string]bool{}
	boxes, err := st.Boxes(ctx)
	if err != nil {
		return f, err
	}
	for _, b := range boxes {
		known[b.ID] = true
	}
	seen := map[string]bool{}
	for i, b := range f.Boxes {
		if !known[b.Box] {
			return f, errFeed("boxes[" + strconv.Itoa(i) + "]: no such box")
		}
		if seen[b.Box] {
			return f, errFeed("boxes[" + strconv.Itoa(i) + "]: the box is listed twice")
		}
		seen[b.Box] = true
		if len(b.Bouquets) > feedBouquetsMax {
			return f, errFeed("boxes[" + strconv.Itoa(i) + "]: too many bouquets")
		}
		for _, ref := range b.Bouquets {
			if ref == "" || len(ref) > feedRefMax || strings.ContainsAny(ref, "\r\n") {
				return f, errFeed("boxes[" + strconv.Itoa(i) + "]: not a bouquet reference")
			}
		}
		if b.StreamAddress != "" {
			sa, err := hostPort(b.StreamAddress, false)
			if err != nil {
				return f, errFeed("boxes[" + strconv.Itoa(i) + "]: streamAddress must be a host name or address, with an optional port")
			}
			f.Boxes[i].StreamAddress = sa
		}
	}
	if f.TunerPort {
		// The dedicated tuner port serves one feed at its root (X6).
		all, err := st.Feeds(ctx)
		if err != nil {
			return f, err
		}
		for _, o := range all {
			if o.TunerPort && o.ID != f.ID && o.Key != f.Key {
				return f, errFeed("another feed already has the tuner on its own port")
			}
		}
	}
	return f, nil
}

// normalizeFeedAddress checks the address choice of a feed and returns the
// form that is stored: empty for "auto", host[:port] for a LAN address or an
// own address, with https:// kept for an own address that has a certificate.
func normalizeFeedAddress(mode, address string) (string, error) {
	switch mode {
	case "auto":
		if address != "" {
			return "", errFeed("address must be empty when addressMode is auto")
		}
		return "", nil
	case "lan":
		hp, err := hostPort(address, false)
		if err != nil {
			return "", errFeed("address must be an IP address of this machine, with an optional port")
		}
		host, _, _ := splitHostPortLoose(hp)
		if _, err := netip.ParseAddr(host); err != nil {
			return "", errFeed("address must be an IP address, not a name")
		}
		return hp, nil
	case "own":
		hp, err := hostPort(address, true)
		if err != nil {
			return "", errFeed("address must be a host name or address, with an optional port (and http:// or https://)")
		}
		return hp, nil
	}
	return "", errFeed("addressMode must be auto, lan or own")
}

func splitHostPortLoose(hp string) (host, port string, err error) {
	u, err := url.Parse("http://" + hp)
	if err != nil {
		return "", "", err
	}
	return u.Hostname(), u.Port(), nil
}

// hostPort checks a host name or IP with an optional port (and, when
// scheme is true, an http:// or https:// in front) and returns it without
// a default scheme. Anything that could smuggle in a path, a login or a
// second host is refused.
func hostPort(s string, scheme bool) (string, error) {
	s = strings.TrimSpace(s)
	https := false
	if scheme {
		lower := strings.ToLower(s)
		switch {
		case strings.HasPrefix(lower, "https://"):
			https, s = true, s[len("https://"):]
		case strings.HasPrefix(lower, "http://"):
			s = s[len("http://"):]
		}
	}
	if s == "" || len(s) > 253 || strings.ContainsAny(s, "/?#@\\ \t\r\n%") {
		return "", errors.New("bad address")
	}
	u, err := url.Parse("http://" + s)
	if err != nil || u.Host != s || u.Hostname() == "" {
		return "", errors.New("bad address")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("bad port")
		}
	}
	host := u.Hostname()
	if _, err := netip.ParseAddr(host); err != nil {
		for _, c := range host {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
				return "", errors.New("bad host")
			}
		}
	}
	if https {
		return "https://" + s, nil
	}
	return s, nil
}

func (h *Stream) feedsEnabled() bool { return h.Feeds != nil }

func (h *Stream) listFeeds(w http.ResponseWriter, r *http.Request) {
	list, err := h.Feeds.Feeds(r.Context())
	if err != nil {
		h.feedFailed(w, r, "listing feeds failed", err)
		return
	}
	out := make([]feedView, 0, len(list))
	for _, f := range list {
		out = append(out, viewFeed(f))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"feeds": out})
}

func (h *Stream) createFeed(w http.ResponseWriter, r *http.Request) {
	var in feedInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "the body is not a valid feed")
		return
	}
	base := store.Feed{AddressMode: "auto", GuideDays: 3, StreamVia: feedViaBox}
	f, err := in.apply(r.Context(), h.Feeds, base)
	if err != nil {
		h.feedRefused(w, r, err)
		return
	}
	if f.Key, err = feeds.NewKey(); err != nil {
		h.feedFailed(w, r, "making a feed key failed", err)
		return
	}
	created, err := h.Feeds.CreateFeed(r.Context(), f)
	if err != nil {
		h.feedFailed(w, r, "creating a feed failed", err)
		return
	}
	h.FeedCache.Kick()
	h.Tuner.Kick()
	httpx.WriteJSON(w, http.StatusCreated, viewFeed(created))
}

func (h *Stream) changeFeed(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
		return
	}
	var in feedInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "the body is not a valid feed")
		return
	}
	cur, err := h.Feeds.Feed(r.Context(), id)
	if err != nil {
		h.feedMissingOr500(w, r, err)
		return
	}
	f, err := in.apply(r.Context(), h.Feeds, cur)
	if err != nil {
		h.feedRefused(w, r, err)
		return
	}
	if err := h.Feeds.UpdateFeed(r.Context(), f); err != nil {
		h.feedMissingOr500(w, r, err)
		return
	}
	updated, err := h.Feeds.Feed(r.Context(), id)
	if err != nil {
		h.feedMissingOr500(w, r, err)
		return
	}
	h.FeedCache.Kick()
	h.Tuner.Kick()
	httpx.WriteJSON(w, http.StatusOK, viewFeed(updated))
}

// feedStatus is GET /api/v1/stream/feeds/{id}/status: the preview, from the cache.
func (h *Stream) feedStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
		return
	}
	f, err := h.Feeds.Feed(r.Context(), id)
	if err != nil {
		h.feedMissingOr500(w, r, err)
		return
	}
	if h.FeedCache == nil {
		httpx.WriteJSON(w, http.StatusOK, FeedStatus{Boxes: []FeedBoxStatus{}})
		return
	}
	scheme := requestScheme(r)
	st := h.FeedCache.Status(f, reqBase{Scheme: scheme, Host: r.Host})
	st.Tuner = h.Tuner.Status()
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *Stream) deleteFeed(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
		return
	}
	if err := h.Feeds.DeleteFeed(r.Context(), id); err != nil {
		h.feedMissingOr500(w, r, err)
		return
	}
	h.FeedCache.Forget(id)
	h.Tuner.Kick()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Stream) feedRefused(w http.ResponseWriter, r *http.Request, err error) {
	var bad errFeed
	if errors.As(err, &bad) {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_feed", bad.Error())
		return
	}
	h.feedFailed(w, r, "checking a feed failed", err)
}

func (h *Stream) feedMissingOr500(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		httpx.WriteError(w, r, http.StatusNotFound, "feed_not_found", "no such feed")
		return
	}
	h.feedFailed(w, r, "feed request failed", err)
}

func (h *Stream) feedFailed(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if h.Log != nil {
		h.Log.Error(msg, "requestId", httpx.RequestID(r.Context()), "error", err)
	}
	httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "the feed could not be handled")
}

// ServeFeed is the public door GET /feeds/<key>/<file> (and POST for the
// tuner's lineup.post, X6). The key is the
// credential, so everything that is not a key of a feed and a file it has
// answers the same 404, in the same words: nothing says whether a key
// exists, was deleted or never was. Neither the key nor the path is logged
// here, and the request logger redacts it (httpx.LoggedPath).
func (h *Stream) ServeFeed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	if h.Feeds == nil {
		notFound()
		return
	}
	key, file, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, FeedsPrefix), "/")
	// The only POST is the tuner's scan request (X6), which changes nothing.
	if r.Method == http.MethodPost && file != tunerLineupPost {
		notFound()
		return
	}
	if !feeds.ValidKey(key) {
		notFound()
		return
	}
	f, err := h.Feeds.FeedByKey(r.Context(), key)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && h.Log != nil {
			h.Log.Error("feed lookup failed", "requestId", httpx.RequestID(r.Context()))
		}
		notFound()
		return
	}
	if h.FeedCache == nil {
		notFound()
		return
	}
	scheme := requestScheme(r)
	built, ready := h.FeedCache.files(f, reqBase{Scheme: scheme, Host: r.Host})
	if strings.HasPrefix(file, "picon/") {
		h.serveFeedPicon(w, r, built, ready, strings.TrimPrefix(file, "picon/"))
		return
	}
	if strings.HasPrefix(file, "art/") {
		h.serveFeedArt(w, r, built, ready, strings.TrimPrefix(file, "art/"))
		return
	}
	if strings.HasPrefix(file, "stream/") {
		h.serveFeedStream(w, r, f, built, ready, strings.TrimPrefix(file, "stream/"))
		return
	}
	if strings.HasPrefix(file, "cover/") {
		h.serveFeedCover(w, r, built, ready, strings.TrimPrefix(file, "cover/"))
		return
	}
	if name, ok := tunerChannelStream(built, file); ok {
		h.serveFeedStream(w, r, f, built, ready, name)
		return
	}
	if isTunerFile(file) {
		h.serveTuner(w, r, f, built, ready, baseURL(f, reqBase{Scheme: scheme, Host: r.Host})+FeedsPrefix+key, file)
		return
	}
	var name string
	switch file {
	case "playlist.m3u", "epg.xml", "epg.xml.gz":
		name = file
	default:
		notFound()
		return
	}
	h.serveFeedFile(w, r, f, built, ready, name)
}

// serveFeedFile answers one of a feed's three files (also as xmltv.php and
// get.php of its Xtream account, X2).
func (h *Stream) serveFeedFile(w http.ResponseWriter, r *http.Request, f store.Feed, built *builtFeed, ready bool, name string) {
	if !ready {
		// Nothing has been read from the box yet (docs/archive/PLAN_FEEDS.md, "Slow links").
		w.Header().Set("Retry-After", "30")
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "feed_preparing", "the feed is being prepared")
		return
	}
	out, _ := built.File(name)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", out.etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodGet {
		kind := store.FeedFilePlaylist
		if name != "playlist.m3u" {
			kind = store.FeedFileEPG
		}
		h.touchFeed(r, f, kind)
	}
	if etagMatches(r.Header.Get("If-None-Match"), out.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", out.contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(out.body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(out.body)
	}
}

// touchFeed records that a player read one of the feed's files.
func (h *Stream) touchFeed(r *http.Request, f store.Feed, kind string) {
	if h.FeedCache.Touch == nil {
		return
	}
	if err := h.FeedCache.Touch(r.Context(), f.ID, kind, r.UserAgent()); err != nil && h.Log != nil {
		h.Log.Error("recording a feed read failed", "requestId", httpx.RequestID(r.Context()), "error", err)
	}
}

// etagMatches reports whether an If-None-Match header names etag (or *).
func etagMatches(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimSpace(t)
		t = strings.TrimPrefix(t, "W/")
		if t == "*" || t == etag {
			return true
		}
	}
	return false
}

// serveFeedPicon is /feeds/<key>/picon/<channel id>.png: a logo that loads
// without a login, only for a channel the feed holds.
func (h *Stream) serveFeedPicon(w http.ResponseWriter, r *http.Request, built *builtFeed, ready bool, name string) {
	id, ok := strings.CutSuffix(name, ".png")
	if !ready || !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	p, ok := built.picons[id]
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	data, ok := readPicon(h.FeedCache.PiconDirs, p.ref, p.name)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
