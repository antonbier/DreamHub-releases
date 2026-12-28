package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// A feed as a network tuner (docs/archive/PLAN_FEEDS.md, X6): the HTTP API of an
// HDHomeRun, which Plex Live TV & DVR, Jellyfin, Emby and Channels DVR take
// as a tuner, so nobody needs Threadfin or xTeVe in between. Four small
// answers: discover.json (the device), lineup.json (the channels, each with
// the feed's X1 stream address, so "Streams go", the relay, the feed's
// simultaneous streams and X5's wake all apply), lineup_status.json and
// lineup.post (a channel scan, which here does nothing). The guide is the
// feed's epg.xml: GuideNumber is the channel's tvg-chno, which the guide
// carries as a second display-name.
//
// The tuner lives under the feed's door, /feeds/<key>/discover.json, and,
// for the one feed that switches it on, at the root of a port of its own
// (TunerPort) without the key. The native HDHomeRun protocol (UDP/TCP 65001,
// what Tvheadend speaks) is not offered; SSDP discovery is answered by the tuner
// port only (stream_feedssdp.go).

// The tuner's files.
const (
	tunerDiscover     = "discover.json"
	tunerLineup       = "lineup.json"
	tunerLineupStatus = "lineup_status.json"
	tunerLineupPost   = "lineup.post"
)

// tunerDefaultCount is the TunerCount of a feed without a limit of its own:
// most boxes have two tuners, and a server needs a number.
const tunerDefaultCount = 2

// isTunerFile reports whether file is one of the tuner's answers.
func isTunerFile(file string) bool {
	switch file {
	case tunerDiscover, tunerLineup, tunerLineupStatus, tunerLineupPost:
		return true
	}
	return false
}

// tunerDeviceID is a feed's HDHomeRun device id: eight hex digits, stable
// for the feed and different between two DreamHubs, derived one way from
// the key so it tells nothing about it.
func tunerDeviceID(key string) string {
	sum := sha256.Sum256([]byte("dreamhub-tuner:" + key))
	return strings.ToUpper(hex.EncodeToString(sum[:4]))
}

type tunerDiscovery struct {
	FriendlyName    string `json:"FriendlyName"`
	Manufacturer    string `json:"Manufacturer"`
	ModelNumber     string `json:"ModelNumber"`
	FirmwareName    string `json:"FirmwareName"`
	FirmwareVersion string `json:"FirmwareVersion"`
	DeviceID        string `json:"DeviceID"`
	DeviceAuth      string `json:"DeviceAuth"`
	TunerCount      int    `json:"TunerCount"`
	BaseURL         string `json:"BaseURL"`
	LineupURL       string `json:"LineupURL"`
}

type tunerChannel struct {
	GuideNumber string `json:"GuideNumber"`
	GuideName   string `json:"GuideName"`
	URL         string `json:"URL"`
}

// tunerChannelStream maps the address a Plex-style server tunes by, a
// channel number on the tuner ("auto/v9", "tuner0/v9": how an HDHomeRun is
// asked), to the stream name of that channel, the same one the lineup gives.
func tunerChannelStream(built *builtFeed, file string) (string, bool) {
	dir, v, ok := strings.Cut(file, "/")
	if !ok || !strings.HasPrefix(v, "v") || !(dir == "auto" || strings.HasPrefix(dir, "tuner")) {
		return "", false
	}
	n, err := strconv.Atoi(v[1:])
	if err != nil || n <= 0 || built == nil || built.xtream == nil {
		return "", false
	}
	for _, s := range built.xtream.streams {
		if !s.ch.Radio && s.ch.Number == n {
			return s.ch.ID + ".ts", true
		}
	}
	return "", false
}

// serveTuner answers one of the tuner's files for feed f; base is the
// tuner's address without a trailing slash (".../feeds/<key>" or the root
// of the tuner port), under which stream/<id>.ts is the X1 stream address.
func (h *Stream) serveTuner(w http.ResponseWriter, r *http.Request, f store.Feed, built *builtFeed, ready bool, base, file string) {
	switch file {
	case tunerDiscover:
		n := f.MaxStreams
		if n <= 0 {
			n = tunerDefaultCount
		}
		httpx.WriteJSON(w, http.StatusOK, tunerDiscovery{
			FriendlyName: f.Name, Manufacturer: "DreamHub", ModelNumber: "HDTC-2US",
			FirmwareName: "hdhomeruntc_atsc", FirmwareVersion: "20200101",
			DeviceID: tunerDeviceID(f.Key), DeviceAuth: "dreamhub", TunerCount: n,
			BaseURL: base, LineupURL: base + "/" + tunerLineup,
		})
	case tunerLineupStatus:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"ScanInProgress": 0, "ScanPossible": 1, "Source": "Cable", "SourceList": []string{"Cable"},
		})
	case tunerLineupPost:
		// A server asks for a channel scan; the lineup is the feed's bouquets.
		w.WriteHeader(http.StatusOK)
	case tunerLineup:
		if !ready {
			w.Header().Set("Retry-After", "30")
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "feed_preparing", "the feed is being prepared")
			return
		}
		out := []tunerChannel{}
		for _, s := range built.xtream.streams {
			// TV only: a server records and shows pictures. Radio stays in the M3U.
			if s.ch.Radio || s.ch.Number <= 0 {
				continue
			}
			out = append(out, tunerChannel{
				GuideNumber: strconv.Itoa(s.ch.Number), GuideName: s.ch.Name,
				URL: base + "/stream/" + s.ch.ID + ".ts",
			})
		}
		if r.Method == http.MethodGet {
			h.touchFeed(r, f, store.FeedFilePlaylist)
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	default:
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
	}
}

// TunerPortStatus is what the sheet shows about the dedicated tuner port.
type TunerPortStatus struct {
	Port      int  `json:"port"`
	Listening bool `json:"listening"`
	// Failed: a feed switched it on, but the port could not be opened
	// (another program holds it).
	Failed bool `json:"failed"`
}

// TunerPort is the dedicated tuner port (X6): it listens only while a
// feed has "Tuner on its own port" switched on, and serves that one feed's
// tuner at its root, without the key. Anyone in the home network can then
// read the feed's channel list and play its streams; the sheet says so.
// Every request passes the same Host-header check as DreamHub's own port.
type TunerPort struct {
	// Addr is where it listens (":8767"); "" switches it off.
	Addr   string
	Stream *Stream
	// AllowedHosts are the names allowed in a Host header (network.allowedHosts).
	AllowedHosts func(*http.Request) []string
	// Enabled reports whether the Stream hub is switched on; nil: always.
	Enabled func(*http.Request) bool
	Logger  *slog.Logger
	Now     func() time.Time
	// SSDP makes the open port answer a media server's search for network
	// tuners (stream_feedssdp.go). Off: the address is typed by hand.
	SSDP bool

	mu       sync.Mutex
	ssdpStop func()
	srv      *http.Server
	ln       net.Listener
	failed   bool
	kick     chan struct{}
}

// tunerPortEvery is how often Run looks again without a kick (a restored
// backup can switch the port on).
const tunerPortEvery = time.Minute

// Kick makes Run look at the feeds now. Nil-safe.
func (t *TunerPort) Kick() {
	if t == nil || t.Addr == "" {
		return
	}
	t.mu.Lock()
	if t.kick == nil {
		t.kick = make(chan struct{}, 1)
	}
	k := t.kick
	t.mu.Unlock()
	select {
	case k <- struct{}{}:
	default:
	}
}

// Status is nil when the port is switched off.
func (t *TunerPort) Status() *TunerPortStatus {
	if t == nil || t.Addr == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := &TunerPortStatus{Listening: t.ln != nil, Failed: t.failed}
	addr := t.Addr
	if t.ln != nil {
		addr = t.ln.Addr().String()
	}
	if _, p, err := net.SplitHostPort(addr); err == nil {
		st.Port, _ = strconv.Atoi(p)
	}
	return st
}

// Run opens and closes the port as the feeds ask, until ctx ends.
func (t *TunerPort) Run(ctx context.Context) {
	if t == nil || t.Addr == "" {
		return
	}
	t.Kick()
	t.mu.Lock()
	k := t.kick
	t.mu.Unlock()
	tick := time.NewTicker(tunerPortEvery)
	defer tick.Stop()
	for {
		t.Sync(ctx)
		select {
		case <-ctx.Done():
			t.close()
			return
		case <-k:
		case <-tick.C:
		}
	}
}

// Sync opens the port when a feed holds it and closes it when none does.
func (t *TunerPort) Sync(ctx context.Context) {
	if t == nil || t.Addr == "" || t.Stream == nil || t.Stream.Feeds == nil {
		return
	}
	_, want, err := t.holder(ctx)
	if err != nil {
		return // the store failed: leave the port as it is
	}
	if !want {
		t.close()
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ln != nil {
		return
	}
	ln, err := net.Listen("tcp", t.Addr)
	if err != nil {
		if !t.failed && t.Logger != nil {
			t.Logger.Error("the tuner port cannot listen", "addr", t.Addr, "error", err)
		}
		t.failed = true
		return
	}
	t.failed = false
	t.ln = ln
	t.srv = &http.Server{Handler: t.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if t.Logger != nil {
		t.Logger.Info("tuner port listening", "addr", ln.Addr().String())
	}
	if t.SSDP {
		if ta, ok := ln.Addr().(*net.TCPAddr); ok {
			t.ssdpStop = startSSDP(ta.Port, t.deviceUDN, t.Logger)
		}
	}
	go func(srv *http.Server, ln net.Listener) {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && t.Logger != nil {
			t.Logger.Error("tuner port stopped", "error", err)
		}
	}(t.srv, ln)
}

func (t *TunerPort) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failed = false
	if t.ssdpStop != nil {
		t.ssdpStop()
		t.ssdpStop = nil
	}
	if t.srv == nil {
		return
	}
	_ = t.srv.Close()
	t.srv, t.ln = nil, nil
	if t.Logger != nil {
		t.Logger.Info("tuner port closed")
	}
}

// deviceUDN is the UPnP name of the tuner of the feed that holds the port, ""
// when none does (a search is then not answered).
func (t *TunerPort) deviceUDN() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f, ok, err := t.holder(ctx)
	if err != nil || !ok {
		return ""
	}
	return tunerUDN(f.Key)
}

// holder is the feed that has the tuner on its own port.
func (t *TunerPort) holder(ctx context.Context) (store.Feed, bool, error) {
	list, err := t.Stream.Feeds.Feeds(ctx)
	if err != nil {
		return store.Feed{}, false, err
	}
	for _, f := range list {
		if f.TunerPort {
			return f, true, nil
		}
	}
	return store.Feed{}, false, nil
}

// Handler is the port's whole web server: the request log, the Host-header
// check, and the tuner of the feed that holds the port.
func (t *TunerPort) Handler() http.Handler {
	now := t.Now
	if now == nil {
		now = time.Now
	}
	logger := t.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	allowed := t.AllowedHosts
	if allowed == nil {
		allowed = func(*http.Request) []string { return nil }
	}
	return httpx.RequestIDAndLogging(logger, now, httpx.HostCheck(allowed, http.HandlerFunc(t.serve)))
}

func (t *TunerPort) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() { httpx.WriteError(w, r, http.StatusNotFound, "not_found", "not found") }
	file := strings.TrimPrefix(r.URL.Path, "/")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		// Only the scan request, which changes nothing.
		if file != tunerLineupPost {
			notFound()
			return
		}
	default:
		notFound()
		return
	}
	if t.Enabled != nil && !t.Enabled(r) {
		notFound()
		return
	}
	h := t.Stream
	f, ok, err := t.holder(r.Context())
	if err != nil || !ok || h.FeedCache == nil {
		notFound()
		return
	}
	rb := reqBaseOf(r)
	built, ready := h.FeedCache.files(f, rb)
	if name, ok := strings.CutPrefix(file, "stream/"); ok {
		h.serveFeedStream(w, r, f, built, ready, name)
		return
	}
	if name, ok := tunerChannelStream(built, file); ok {
		h.serveFeedStream(w, r, f, built, ready, name)
		return
	}
	if file == tunerDeviceXML {
		writeDeviceXML(w, f.Name, f.Key, rb.Scheme+"://"+rb.Host)
		return
	}
	if !isTunerFile(file) {
		notFound()
		return
	}
	h.serveTuner(w, r, f, built, ready, rb.Scheme+"://"+rb.Host, file)
}
