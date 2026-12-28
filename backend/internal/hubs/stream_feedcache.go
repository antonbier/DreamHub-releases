package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The cache behind the feed files (docs/archive/PLAN_FEEDS.md, F3). A feed never
// calls the box on a request: one background job reads each box's bouquets,
// channels and guide, and the three files are built from that copy. A box
// that is slow or off keeps serving its last good copy.

// FeedBoxSource is what the cache needs of the box registry.
type FeedBoxSource interface {
	Get(id string) (boxes.Entry, bool)
	Online(id string) bool
}

// Timings of the background refresh.
const (
	feedRefreshEvery = 30 * time.Minute
	// feedGuideLead: events that began before "now" but still run.
	feedGuideLead = 2 * time.Hour
	// feedStreamPort is the box's plain stream port.
	feedStreamPort = "8001"
)

// FeedCache holds the last good copy of what the feeds are built from.
type FeedCache struct {
	Feeds FeedStore
	Boxes FeedBoxSource
	// Touch records a read (store.Store.TouchFeed); nil: not recorded.
	Touch func(ctx context.Context, id int64, file, agent string) error
	// PiconDirs: as Guide's; nil means DefaultPiconDirs.
	PiconDirs []string
	Now       func() time.Time
	// Pause is waited between two calls to one box, so a slow receiver is
	// not asked in parallel or in a burst; 0 means 500 ms.
	Pause time.Duration
	// Lookup resolves a box's host name; nil means boxes.LookupHost.
	Lookup func(string) ([]string, error)
	Log    *slog.Logger
	// Container: DreamHub runs in the container, not on a box. Its first box
	// is "local" (its administration is the container's own), but its streams
	// are on the box's address, not on this machine's.
	Container bool
	// Enrich and EnrichConfig serve the feeds that switched enrichment on
	// (F5, stream_feedenrich.go). EnrichConfig returns TMDB's key, the
	// language for genres and whether enrichment is switched on; nil
	// Enrich turns it off.
	Enrich       *enrich.Service
	EnrichConfig func(ctx context.Context) (apiKey, language string, on bool)
	// PicturesOn says whether a poster that is not stored may be fetched from
	// TMDB's image server (the picture switch); nil allows it.
	PicturesOn func(ctx context.Context) bool
	// Wake sends a box's Wake-on-LAN packet (boxes.Manager.Wake) for a
	// feed that wakes (X5, stream_feedwake.go); nil: nothing is woken.
	// WakeWait is how long a stream waits for the box; 0 means 2 min.
	Wake     func(ctx context.Context, box string) error
	WakeWait time.Duration
	// FS is the recordings' file system on the box DreamHub runs on, for
	// the covers next to them (X3, stream_feedrecs.go); nil: none.
	FS recfs.FS

	kick     chan struct{}
	refresh  sync.Mutex // one refresh at a time
	mu       sync.Mutex
	snaps    map[string]*boxSnap
	built    map[int64]*builtFeed
	nextSnap int64
	extras   map[string]feedExtra // by normalised title; replaced as a whole
	extraGen int64
	budget   enrichBudget         // used under refresh only
	woken    map[string]time.Time // the last packet per box (X5)
}

// boxSnap is the copy of one box. It is replaced as a whole, never changed.
type boxSnap struct {
	gen  int64
	at   time.Time
	days int // days of guide held
	// all: every bouquet of the box is held; else the ones in bouquets.
	all       bool
	bouquets  []snapBouquet // in the box's order
	streamIP  string        // the box's address for players ("" = the address the request came to)
	skipped   int           // services left out because port 8001 cannot serve them
	piconRefs map[string]bool
	// recs are the box's recordings (X3), read at recAt; only for a box a
	// feed with recordings uses.
	recs  []feedRec
	recAt time.Time
}

type snapBouquet struct {
	Ref, Name string
	Radio     bool // a radio bouquet (X4), or "All radio stations"
	Channels  []webcontrol.Service
	Events    []webcontrol.EPGEvent
}

// radioGroup is the group of "All radio stations", which has no name on the
// box. The files are for players, not for DreamHub's screens, so no locale.
const radioGroup = "Radio"

// radioRefPrefix starts the reference of a radio bouquet (and of RadioAll):
// service type 2 in a list's reference, as webcontrol.RadioRoot.
const radioRefPrefix = "1:7:2:"

func (c *FeedCache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *FeedCache) pause(ctx context.Context) {
	d := c.Pause
	if d == 0 {
		d = 500 * time.Millisecond
	}
	if d < 0 {
		return
	}
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// Kick asks for a refresh soon (a feed was created or changed). It never blocks.
func (c *FeedCache) Kick() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.kick == nil {
		c.kick = make(chan struct{}, 1)
	}
	k := c.kick
	c.mu.Unlock()
	select {
	case k <- struct{}{}:
	default:
	}
}

// Run warms the cache at start, refreshes every half hour and on Kick.
func (c *FeedCache) Run(ctx context.Context) {
	c.mu.Lock()
	if c.kick == nil {
		c.kick = make(chan struct{}, 1)
	}
	k := c.kick
	c.mu.Unlock()
	t := time.NewTicker(feedRefreshEvery)
	defer t.Stop()
	for {
		c.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-k:
		}
	}
}

// need is what the feeds ask of one box.
type feedNeed struct {
	all      bool
	bouquets map[string]bool
	days     int
	// radio: a feed with radio uses the box (X4); allRadio: one of them
	// with every bouquet.
	radio, allRadio bool
	// recordings: a feed with recordings uses the box (X3).
	recordings bool
}

// Refresh reads every box a feed uses, one after another.
func (c *FeedCache) Refresh(ctx context.Context) {
	c.refresh.Lock()
	defer c.refresh.Unlock()
	list, err := c.Feeds.Feeds(ctx)
	if err != nil {
		c.logf("reading the feeds failed", "error", err)
		return
	}
	needs := map[string]*feedNeed{}
	var order []string
	for _, f := range list {
		for _, fb := range f.Boxes {
			n := needs[fb.Box]
			if n == nil {
				n = &feedNeed{bouquets: map[string]bool{}}
				needs[fb.Box] = n
				order = append(order, fb.Box)
			}
			if f.GuideDays > n.days {
				n.days = f.GuideDays
			}
			if len(fb.Bouquets) == 0 {
				n.all = true
			}
			if f.Radio {
				n.radio = true
				n.allRadio = n.allRadio || len(fb.Bouquets) == 0
			}
			for _, b := range fb.Bouquets {
				n.bouquets[b] = true
			}
			n.recordings = n.recordings || f.Recordings
		}
	}
	for _, id := range order {
		if ctx.Err() != nil {
			return
		}
		c.refreshBox(ctx, id, needs[id])
	}
	c.enrichStep(ctx, list)
}

func (c *FeedCache) logf(msg string, args ...any) {
	if c.Log != nil {
		c.Log.Warn(msg, args...)
	}
}

// refreshBox reads one box; a failure leaves the earlier copy in place.
func (c *FeedCache) refreshBox(ctx context.Context, id string, n *feedNeed) {
	e, ok := c.Boxes.Get(id)
	if !ok || !c.Boxes.Online(id) {
		return
	}
	c.mu.Lock()
	old := c.snaps[id]
	c.mu.Unlock()

	all, err := e.WC.Bouquets(ctx)
	if err != nil {
		c.logf("feed refresh: the box's bouquets could not be read", "box", id, "error", err)
		return
	}
	var tv []webcontrol.Service
	for _, b := range all {
		if !webcontrol.IsMarker(b.ServiceReference) {
			tv = append(tv, b)
		}
	}
	snap := &boxSnap{at: c.now(), days: n.days, all: n.all, piconRefs: map[string]bool{}}
	start := c.now().Add(-feedGuideLead).Truncate(time.Minute)
	seen := map[string]bool{}
	first := true
	for _, b := range tv {
		if !n.all && !n.bouquets[b.ServiceReference] {
			continue
		}
		seen[b.ServiceReference] = true
		if !first {
			c.pause(ctx)
		}
		first = false
		sb, err := c.readBouquet(ctx, e, id, b, false, n.days, start, snap)
		if err != nil {
			return
		}
		snap.bouquets = append(snap.bouquets, sb)
	}
	if n.radio && !c.refreshRadio(ctx, e, id, n, start, snap, seen) {
		return
	}
	// A bouquet that has gone from the box keeps its last good copy.
	if old != nil {
		for _, ob := range old.bouquets {
			if !seen[ob.Ref] && !hasBouquet(snap.bouquets, ob.Ref) && n.bouquets[ob.Ref] {
				snap.bouquets = append(snap.bouquets, ob)
				for _, s := range ob.Channels {
					if old.piconRefs[s.ServiceReference] {
						snap.piconRefs[s.ServiceReference] = true
					}
				}
			}
		}
	}
	snap.streamIP = c.streamHost(e)
	// The channels and the guide are served at once. The recordings (X3) can
	// take minutes on a box that is another machine (every folder is a
	// request), so the copy already held stands in until the walk is done and
	// a second snapshot adds them — a feed must not wait on its films to
	// answer for its live channels (found on an Unraid host).
	fresh := n.recordings && old != nil && !old.recAt.IsZero() && c.now().Sub(old.recAt) < feedRecordingsEvery
	if n.recordings && old != nil {
		snap.recs, snap.recAt = old.recs, old.recAt
	}
	c.publish(id, snap)
	if !n.recordings || fresh {
		return
	}
	walked := &boxSnap{}
	c.recordingsFor(ctx, e, id, old, walked)
	if walked.recAt.IsZero() {
		return // the walk failed and there was no earlier copy: nothing to add
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snaps[id] != snap { // a newer refresh published meanwhile
		return
	}
	next := *snap
	next.recs, next.recAt = walked.recs, walked.recAt
	c.nextSnap++
	next.gen = c.nextSnap
	c.snaps[id] = &next
}

// publish makes snap the box's current copy.
func (c *FeedCache) publish(id string, snap *boxSnap) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snaps == nil {
		c.snaps = map[string]*boxSnap{}
	}
	c.nextSnap++
	snap.gen = c.nextSnap
	c.snaps[id] = snap
}

// readBouquet reads one bouquet's channels and, day by day, its guide.
func (c *FeedCache) readBouquet(ctx context.Context, e boxes.Entry, id string, b webcontrol.Service, radio bool, days int, start time.Time, snap *boxSnap) (snapBouquet, error) {
	sb := snapBouquet{Ref: b.ServiceReference, Name: b.ServiceName, Radio: radio}
	services, err := e.WC.Services(ctx, b.ServiceReference)
	if err != nil {
		c.logf("feed refresh: a bouquet could not be read", "box", id, "error", err)
		return sb, err
	}
	for _, s := range services {
		if webcontrol.IsMarker(s.ServiceReference) {
			continue
		}
		if !ValidLiveRef(s.ServiceReference) {
			snap.skipped++
			continue
		}
		sb.Channels = append(sb.Channels, s)
		if _, has := readPicon(c.PiconDirs, s.ServiceReference, s.ServiceName); has {
			snap.piconRefs[s.ServiceReference] = true
		}
	}
	// An empty bouquet breaks epgmulti on some receivers (see Radio.stations).
	if hasServices(sb.Channels) {
		// One day at a time: a week in one call is a big answer for a slow box.
		for d := 0; d < days; d++ {
			c.pause(ctx)
			from := start.Add(time.Duration(d) * 24 * time.Hour)
			evs, err := e.WC.EPGMulti(ctx, b.ServiceReference, from.Unix(), from.Add(24*time.Hour).Unix())
			if err != nil {
				c.logf("feed refresh: the guide of a bouquet could not be read", "box", id, "error", err)
				if ctx.Err() != nil {
					return sb, err
				}
				break // the channels are worth having without the rest of the guide
			}
			sb.Events = append(sb.Events, evs...)
		}
	}
	return sb, nil
}

// refreshRadio adds the box's radio bouquets a feed with radio asks for
// (X4): the chosen ones, all of them for a feed with every bouquet, and
// "All radio stations" when chosen or when the box's radio bouquets hold no
// station (the reference box's radio favourites are empty). false: a read
// failed and the old copy stays.
func (c *FeedCache) refreshRadio(ctx context.Context, e boxes.Entry, id string, n *feedNeed, start time.Time, snap *boxSnap, seen map[string]bool) bool {
	list, err := e.WC.Services(ctx, webcontrol.RadioRoot)
	if err != nil {
		c.logf("feed refresh: the box's radio bouquets could not be read", "box", id, "error", err)
		return false
	}
	stations := 0
	for _, b := range list {
		if webcontrol.IsMarker(b.ServiceReference) || (!n.allRadio && !n.bouquets[b.ServiceReference]) {
			continue
		}
		seen[b.ServiceReference] = true
		c.pause(ctx)
		sb, err := c.readBouquet(ctx, e, id, b, true, n.days, start, snap)
		if err != nil {
			return false
		}
		stations += len(sb.Channels)
		snap.bouquets = append(snap.bouquets, sb)
	}
	if !n.bouquets[webcontrol.RadioAll] && !(n.allRadio && stations == 0) {
		return true
	}
	seen[webcontrol.RadioAll] = true
	c.pause(ctx)
	services, err := e.WC.Services(ctx, webcontrol.RadioAll)
	if err != nil {
		c.logf("feed refresh: the box's radio stations could not be read", "box", id, "error", err)
		return false
	}
	// Every transponder's copy and the data services are in it: once per
	// name, as RadioHub shows it. No guide: epgmulti over every radio
	// service of the box is untried and big, and few stations send one.
	sb := snapBouquet{Ref: webcontrol.RadioAll, Radio: true}
	for _, st := range mergeStations(services, nil, true) {
		if !ValidLiveRef(st.ServiceReference) {
			snap.skipped++
			continue
		}
		s := webcontrol.Service{ServiceReference: st.ServiceReference, ServiceName: st.ServiceName}
		sb.Channels = append(sb.Channels, s)
		if _, has := readPicon(c.PiconDirs, s.ServiceReference, s.ServiceName); has {
			snap.piconRefs[s.ServiceReference] = true
		}
	}
	snap.bouquets = append(snap.bouquets, sb)
	return true
}

// feedTakes says whether a feed box's choice includes a bouquet of the
// box's copy: a TV bouquet when chosen or with every bouquet; a radio one
// only for a feed with radio, and "All radio stations" with every bouquet
// only when the box's radio bouquets hold no station.
func feedTakes(f store.Feed, fb store.FeedBox, s *boxSnap, sb snapBouquet) bool {
	if sb.Radio && !f.Radio {
		return false
	}
	if len(fb.Bouquets) > 0 {
		return inRefs(fb.Bouquets, sb.Ref)
	}
	if sb.Ref != webcontrol.RadioAll {
		return true
	}
	for _, o := range s.bouquets {
		if o.Radio && o.Ref != webcontrol.RadioAll && len(o.Channels) > 0 {
			return false
		}
	}
	return true
}

func hasBouquet(l []snapBouquet, ref string) bool {
	for _, b := range l {
		if b.Ref == ref {
			return true
		}
	}
	return false
}

// streamHost is the address a player reaches the box at: the host of the
// box's WebControl address, a name resolved to an IP (".local" names do not
// resolve in every TV app). "" says to use the host the request came to — for
// the box DreamHub runs on and for an address that is only a loopback.
func (c *FeedCache) streamHost(e boxes.Entry) string {
	if e.Local && !c.Container {
		return ""
	}
	u, err := url.Parse(e.URL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.IsLoopback() || ip.IsUnspecified() {
			return ""
		}
		return host
	}
	if strings.EqualFold(host, "localhost") {
		return ""
	}
	look := c.Lookup
	if look == nil {
		look = boxes.LookupHost
	}
	addrs, err := look(host)
	if err != nil {
		return host
	}
	for _, a := range addrs {
		if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() && !ip.IsLoopback() {
			return a
		}
	}
	for _, a := range addrs {
		if ip, err := netip.ParseAddr(a); err == nil && !ip.IsLoopback() {
			return a
		}
	}
	return host
}

// builtFeed is the three files of a feed for one signature.
type builtFeed struct {
	sig        string
	playlist   []byte
	epg        []byte
	epgGz      []byte
	etagM3U    string
	etagEPG    string
	etagEPGGz  string
	picons     map[string]feedPicon  // channel id → what to look up
	streams    map[string]feedStream // channel id → its box and the box's stream (X1)
	art        map[string]bool       // poster files the guide points to
	haveBoxes  int
	skipped    int
	channelCnt int
	radioCnt   int            // of channelCnt, radio stations
	noGuide    int            // channels (listed once) without a programme
	xtream     *xtreamIndex   // the same channels and guide for the Xtream account (X2)
	covers     map[int]string // recording id → its poster on disk (X3)
	recCnt     int            // recordings in the account (X3)
	seriesCnt  int            // of them grouped into series
}

type feedPicon struct{ ref, name string }

// feedStream is where /feeds/<key>/stream/<channel id> leads.
type feedStream struct{ box, ref, direct string }

// feedFile is what ServeFeed hands out.
type feedFile struct {
	body        []byte
	etag        string
	contentType string
}

// reqBase is what the request tells about where the player reached DreamHub.
type reqBase struct {
	Scheme, Host string // Host with its port, as the request had it
}

// baseURL is the address in the files' own links (the guide, the logos).
func baseURL(f store.Feed, rb reqBase) string {
	_, reqPort := splitHost(rb.Host)
	switch f.AddressMode {
	case "own":
		if strings.HasPrefix(f.Address, "https://") {
			return f.Address
		}
		return "http://" + f.Address
	case "lan":
		if _, port := splitHost(f.Address); port == "" && reqPort != "" {
			return "http://" + net.JoinHostPort(f.Address, reqPort)
		}
		return "http://" + f.Address
	}
	scheme := rb.Scheme
	if scheme != "https" {
		scheme = "http"
	}
	return scheme + "://" + rb.Host
}

func splitHost(hp string) (host, port string) {
	if h, p, err := net.SplitHostPort(hp); err == nil {
		return h, p
	}
	return strings.Trim(hp, "[]"), ""
}

// streamURL is the box's stream of a channel. enigma2 wants the reference
// with its trailing colon.
func streamURL(snapHost, override string, f store.Feed, rb reqBase, ref string) string {
	host, port := snapHost, feedStreamPort
	if override != "" {
		host, port = splitHost(override)
		if port == "" {
			port = feedStreamPort
		}
	}
	if host == "" {
		if f.AddressMode == "lan" {
			host, _ = splitHost(f.Address)
		} else {
			host, _ = splitHost(rb.Host)
		}
	}
	if !strings.HasSuffix(ref, ":") {
		ref += ":"
	}
	return "http://" + net.JoinHostPort(host, port) + "/" + ref
}

// files returns the built files of a feed, building them from the cache when
// the feed, the cache or the address changed. ok is false while no box of
// the feed has been read yet.
func (c *FeedCache) files(f store.Feed, rb reqBase) (*builtFeed, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	base := baseURL(f, rb)
	var parts []string
	ready := 0
	for _, fb := range f.Boxes {
		s := c.snaps[fb.Box]
		if s == nil {
			parts = append(parts, fb.Box+"=none")
			continue
		}
		ready++
		parts = append(parts, fb.Box+"="+strconv.FormatInt(s.gen, 10))
	}
	if ready == 0 {
		return nil, false
	}
	// The host the request came to matters only where a stream address is not fixed.
	hostKey := ""
	if rb.Host != "" {
		hostKey, _ = splitHost(rb.Host)
	}
	j, _ := json.Marshal(struct {
		ID         int64
		Name       string
		Boxes      []store.FeedBox
		Days       int
		MaxStreams int
		Mode, Addr string
		Enrich     bool
		Via        string
		Radio      bool
		Extras     int64
		Recordings bool
	}{f.ID, f.Name, f.Boxes, f.GuideDays, f.MaxStreams, f.AddressMode, f.Address, f.Enrich, f.StreamVia, f.Radio, c.extraGenFor(f), f.Recordings})
	sig := hex.EncodeToString(sha256sum(string(j) + "|" + base + "|" + hostKey + "|" + strings.Join(parts, ",")))
	if b := c.built[f.ID]; b != nil && b.sig == sig {
		return b, true
	}
	b := c.build(f, rb, base, sig)
	if c.built == nil {
		c.built = map[int64]*builtFeed{}
	}
	c.built[f.ID] = b
	return b, true
}

func sha256sum(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

func etagOf(data []byte) string {
	h := sha256.Sum256(data)
	return `"` + hex.EncodeToString(h[:12]) + `"`
}

// build makes the three files. Called with c.mu held.
func (c *FeedCache) build(f store.Feed, rb reqBase, base, sig string) *builtFeed {
	b := &builtFeed{sig: sig, picons: map[string]feedPicon{}, streams: map[string]feedStream{}, art: map[string]bool{}, covers: map[int]string{}}
	multi := len(f.Boxes) > 1
	var entries []feeds.Entry
	var progs []feeds.Programme
	seenProg := map[string]bool{}
	number := 0
	for _, fb := range f.Boxes {
		s := c.snaps[fb.Box]
		if s == nil {
			continue
		}
		b.haveBoxes++
		b.skipped += s.skipped
		boxName := fb.Box
		if e, ok := c.Boxes.Get(fb.Box); ok && e.Name != "" {
			boxName = e.Name
		}
		for _, sb := range s.bouquets {
			if !feedTakes(f, fb, s, sb) {
				continue
			}
			group := sb.Name
			if group == "" {
				group = radioGroup
			}
			if multi {
				group = boxName + ": " + sb.Name
			}
			for _, ch := range sb.Channels {
				number++
				id := feeds.SafeID(fb.Box + ":" + ch.ServiceReference)
				logo := ""
				if s.piconRefs[ch.ServiceReference] {
					logo = base + FeedsPrefix + f.Key + "/picon/" + id + ".png"
					b.picons[id] = feedPicon{ch.ServiceReference, ch.ServiceName}
				}
				direct := streamURL(s.streamIP, fb.StreamAddress, f, rb, ch.ServiceReference)
				b.streams[id] = feedStream{box: fb.Box, ref: ch.ServiceReference, direct: direct}
				u := direct
				if f.StreamVia == feedViaRedirect || f.StreamVia == feedViaRelay {
					u = base + FeedsPrefix + f.Key + "/stream/" + id + ".ts"
				}
				entries = append(entries, feeds.Entry{Group: group, Channel: feeds.Channel{
					ID: id, Name: ch.ServiceName, Logo: logo, Number: number, URL: u, Radio: sb.Radio,
				}})
				if sb.Radio {
					b.radioCnt++
				}
			}
			for _, ev := range sb.Events {
				id := feeds.SafeID(fb.Box + ":" + ev.ServiceReference)
				k := id + "@" + strconv.FormatInt(ev.Start, 10)
				if seenProg[k] {
					continue
				}
				seenProg[k] = true
				p := feeds.Programme{
					Channel: id, Start: time.Unix(ev.Start, 0).UTC(), Stop: time.Unix(ev.Start+ev.Duration, 0).UTC(),
					Title: ev.Title, Desc: ev.Description,
				}
				if f.Enrich {
					c.enrichProgramme(&p, ev, f, base, b)
				}
				progs = append(progs, p)
			}
		}
	}
	b.channelCnt = len(entries)
	withProg := map[string]bool{}
	for _, p := range progs {
		withProg[p.Channel] = true
	}
	counted := map[string]bool{}
	for _, e := range entries {
		if counted[e.Channel.ID] {
			continue
		}
		counted[e.Channel.ID] = true
		if !withProg[e.Channel.ID] {
			b.noGuide++
		}
	}
	opt := feeds.PlaylistOptions{GuideURL: base + FeedsPrefix + f.Key + "/epg.xml.gz"}
	b.playlist = feeds.Playlist(entries, opt)
	b.epg = feeds.Guide(entries, progs, "DreamHub")
	b.epgGz = feeds.Gzip(b.epg)
	b.etagM3U, b.etagEPG, b.etagEPGGz = etagOf(b.playlist), etagOf(b.epg), etagOf(b.epgGz)
	b.xtream = newXtreamIndex(entries, progs)
	if f.Recordings {
		c.addRecordings(b.xtream, f, base, b)
	}
	return b
}

func inRefs(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// File picks one of the files by its name in the URL.
func (b *builtFeed) File(name string) (feedFile, bool) {
	switch name {
	case "playlist.m3u":
		return feedFile{b.playlist, b.etagM3U, "audio/x-mpegurl; charset=utf-8"}, true
	case "epg.xml":
		return feedFile{b.epg, b.etagEPG, "application/xml; charset=utf-8"}, true
	case "epg.xml.gz":
		return feedFile{b.epgGz, b.etagEPGGz, "application/gzip"}, true
	}
	return feedFile{}, false
}

// Forget drops what is held for a feed that was deleted.
func (c *FeedCache) Forget(id int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.built, id)
	c.mu.Unlock()
}

// FeedBoxStatus is how far the cache is for one box of a feed.
type FeedBoxStatus struct {
	Box     string     `json:"box"`
	Name    string     `json:"name"`
	Ready   bool       `json:"ready"`
	Online  bool       `json:"online"`
	Wake    bool       `json:"wake"` // set up for Wake-on-LAN, so a feed that wakes can switch it on (X5)
	At      *time.Time `json:"at,omitempty"`
	Missing []string   `json:"missing,omitempty"` // chosen bouquets the box no longer has (the last copy is served)
}

// FeedStatus is the sheet's preview of a feed: what it holds now.
type FeedStatus struct {
	Ready        bool            `json:"ready"`
	Channels     int             `json:"channels"`
	Radio        int             `json:"radio"` // of Channels, radio stations (X4)
	WithoutGuide int             `json:"withoutGuide"`
	Skipped      int             `json:"skipped"`
	Recordings   int             `json:"recordings"` // films and episodes in the Xtream account (X3)
	Series       int             `json:"series"`     // series the episodes make
	Boxes        []FeedBoxStatus `json:"boxes"`
	// Tuner is the dedicated tuner port (X6); nil when it is switched off
	// in DreamHub's configuration.
	Tuner *TunerPortStatus `json:"tunerPort,omitempty"`
}

// Status reports what a feed holds from the cache alone; it never calls a box.
func (c *FeedCache) Status(f store.Feed, rb reqBase) FeedStatus {
	st := FeedStatus{Boxes: []FeedBoxStatus{}}
	built, ready := c.files(f, rb)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, fb := range f.Boxes {
		bs := FeedBoxStatus{Box: fb.Box, Name: fb.Box}
		if e, ok := c.Boxes.Get(fb.Box); ok {
			if e.Name != "" {
				bs.Name = e.Name
			}
			bs.Wake = e.WakeMethod == boxes.WakeWOL && e.WakeMAC != ""
		}
		bs.Online = c.Boxes.Online(fb.Box)
		if s := c.snaps[fb.Box]; s != nil {
			bs.Ready = true
			at := s.at
			bs.At = &at
			for _, ref := range fb.Bouquets {
				// A radio bouquet is only read for a feed with radio.
				if !f.Radio && strings.HasPrefix(ref, radioRefPrefix) {
					continue
				}
				if !hasBouquet(s.bouquets, ref) {
					bs.Missing = append(bs.Missing, ref)
				}
			}
		}
		st.Boxes = append(st.Boxes, bs)
	}
	if ready && built != nil {
		st.Ready = true
		st.Channels, st.Radio, st.WithoutGuide, st.Skipped = built.channelCnt, built.radioCnt, built.noGuide, built.skipped
		st.Recordings, st.Series = built.recCnt, built.seriesCnt
	}
	return st
}
