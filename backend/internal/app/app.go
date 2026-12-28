// Package app wires DreamHub together: store, settings schema, connectors,
// hubs, auth and the API router. Both cmd/dreamhub and the API tests use it,
// so tests exercise exactly the production wiring.
package app

import (
	"context"
	"encoding/json"
	"github.com/antonbier/DreamHub/backend/internal/dockersetup"
	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"errors"
	"github.com/antonbier/DreamHub/backend/internal/apt"
	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/extension"
	extmock "github.com/antonbier/DreamHub/backend/internal/extension/mock"
	"github.com/antonbier/DreamHub/backend/internal/extnet"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	"github.com/antonbier/DreamHub/backend/internal/library"
	libindex "github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/library/jellyfindriver"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/omdb"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/push"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/trim"
	"github.com/antonbier/DreamHub/backend/internal/tvmaze"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/agent"
	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/aichat"
	"github.com/antonbier/DreamHub/backend/internal/api"
	"github.com/antonbier/DreamHub/backend/internal/apitoken"
	"github.com/antonbier/DreamHub/backend/internal/auth"
	"github.com/antonbier/DreamHub/backend/internal/autotimer"
	"github.com/antonbier/DreamHub/backend/internal/configfs"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/dashboard"
	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"github.com/antonbier/DreamHub/backend/internal/dockerd"
	"github.com/antonbier/DreamHub/backend/internal/dockerhub"
	"github.com/antonbier/DreamHub/backend/internal/edm"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/fanart"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	hubs_ "github.com/antonbier/DreamHub/backend/internal/hubs"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/jobs"
	"github.com/antonbier/DreamHub/backend/internal/journald"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/logging"
	"github.com/antonbier/DreamHub/backend/internal/logosearch"
	"github.com/antonbier/DreamHub/backend/internal/mcp"
	"github.com/antonbier/DreamHub/backend/internal/mediainfo"
	"github.com/antonbier/DreamHub/backend/internal/meminfo"
	"github.com/antonbier/DreamHub/backend/internal/peer"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/proposal"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/scripts"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/systemd"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/tvpair"
	"github.com/antonbier/DreamHub/backend/internal/vavooproxy"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Options configure the application.
type Options struct {
	DataDir string
	// TLS is the HTTPS port's certificate authority (internal/localca); nil
	// means HTTPS is off.
	TLS *localca.Holder
	// ExtGuard replaces the network guard of declarative extensions (tests
	// point it at a fake device; nil: the real guard with the host policy).
	ExtGuard *extnet.Guard
	// WebControl, Series and AutoTimer are the first box's connections
	// (the box with ID box.DefaultID, the one DreamHub runs on or was
	// pointed at by the configuration). Further boxes, saved in the
	// store, get theirs from BoxFactory.
	WebControl webcontrol.Client
	// BoxFactory builds the connections of a further box from its saved
	// row (address and login); nil means DreamHub knows only its first
	// box and ignores saved rows of others.
	BoxFactory func(store.Box) (boxes.Clients, error)
	// Series is the SerienRecorder API client (internal/serienrecorder),
	// used by SeriesHub and the SerienRecorder connector's reachability
	// check. Required whenever Mock is false.
	Series serienrecorder.Client
	// AI is the AI provider's client (internal/ai): DiscoveryHub's
	// recommendations and MediaHub's name suggestions.
	AI ai.Client
	// TMDB is the TMDB client (internal/tmdb), for name suggestions; nil
	// means TMDB suggestions report "not configured".
	TMDB tmdb.Client
	// TVmaze is the TVmaze client (internal/tvmaze), for SeriesHub's
	// episode lists; nil leaves them out.
	TVmaze tvmaze.Client
	// OMDb and Fanart (optional) add ratings and logos to a title's
	// detail view (internal/enrich, extras.go).
	// Push sends notifications to the phone (internal/push); nil turns
	// them off.
	Push push.Client
	// Plex is the Plex client (internal/plex) for PlexHub; nil turns the
	// connector into "not configured" for good.
	Plex plex.Client
	// Jellyfin is the Jellyfin / Emby client (internal/jellyfin) for the
	// Jellyfin hub; nil turns the connector into "not configured" for good.
	Jellyfin jellyfin.Client
	// StreamBase is how the box reaches this DreamHub ("http://127.0.0.1:
	// 8765"), set only when DreamHub runs on the box; PlexHub plays films
	// there through it.
	StreamBase string
	// StreamPort is the port the other boxes reach this DreamHub on.
	StreamPort string
	// TunerAddr is where the dedicated tuner port of a feed listens
	// (docs/archive/PLAN_FEEDS.md, X6; ":8767"), and only while a feed switches it
	// on; "" switches it off.
	TunerAddr string
	// Peer pairs with the DreamHub on other boxes (internal/peer); nil
	// turns pairing off.
	Peer peer.Client
	// PiconDirs are where channel logos are looked for (GuideHub); nil
	// means the box's usual places.
	PiconDirs []string
	// GPSettings and StandardPicons say which picon set the TV shows (R5);
	// "" and nil mean the box's own places.
	GPSettings     string
	StandardPicons []string
	OMDb           omdb.Client
	// Jellyseerr is the optional request manager's client; nil leaves it out.
	Jellyseerr jellyseerr.Client
	Fanart     fanart.Client
	// DMI is the optional DreamMediaInfo plugin's database (read-only), the
	// first enrichment source; nil in mock mode.
	DMI *dmi.Reader
	// RecordingsFS is where MediaHub's file operations act: recfs.OS{} on
	// the box, the mock's in-memory FS in mock mode, nil to disable them.
	RecordingsFS recfs.FS
	// ReadOnlyFiles refuses to apply MediaHub file changes (see
	// hubs.Media.ReadOnly).
	ReadOnlyFiles bool
	// NoTVWizard switches the TV's first-start wizard and the pairing of a phone off (DREAMHUB_TV_WIZARD=0).
	NoTVWizard bool
	// AutoTimer is the optional AutoTimer plugin's API (internal/autotimer);
	// nil behaves like a box without the plugin.
	AutoTimer autotimer.Client
	// Logs is AdminHub's journal reader (internal/journald): journald.Exec{}
	// on the box, the mock in mock mode.
	Logs journald.Reader
	// Systemd is AdminHub's service status (internal/systemd): Exec{} on
	// the box, the in-memory mock otherwise; nil hides the section.
	Systemd systemd.Manager
	// Scripts runs AdminHub's uploaded scripts (internal/scripts): Exec{}
	// on the box, the in-memory mock otherwise; nil hides the library.
	Scripts scripts.Runner
	// Apt lists AdminHub's packages (internal/apt): Exec{} on the box, the
	// in-memory mock otherwise; nil hides the package browser.
	Apt apt.Lister
	// SelfUpdate finds and installs a newer DreamHub (internal/selfupdate):
	// Exec on the box, the mock otherwise; nil hides it.
	SelfUpdate selfupdate.Updater
	// DockerHub is AppsHub's free-search and arch-check connector
	// (internal/dockerhub): NewHTTPClient() on the box, the deterministic
	// mock otherwise; nil disables free search and the manifest check
	// (the curated catalog itself still works, it needs no live call).
	DockerHub dockerhub.Client
	// LogoSearch finds a channel's logo online for ChannelHub (internal/logosearch);
	// nil hides that.
	LogoSearch logosearch.Source
	// IPTV reads playlists for ChannelHub (internal/iptv); nil means the
	// default, which refuses addresses on this machine.
	IPTV *iptv.Fetcher
	// Docker reaches AppsHub's isolated Docker helper
	// (internal/dockerd.HTTPClient on the box, the in-memory mock
	// otherwise): nil disables install/remove/start/stop and the
	// installed list.
	Docker dockerd.Client
	// Mem reads free memory for AppsHub's install-time resource budget
	// check (internal/meminfo); nil refuses every install with a clear
	// reason.
	Mem meminfo.Reader
	// AppsStorageRoot is where an installed app's own config directory
	// lives, one subdirectory per app id — the box's recording HDD by
	// default ("/media/hdd/dreamhub-apps"); nil/"" still works, it just
	// means a path under this empty root, fine for mock mode and tests.
	AppsStorageRoot string
	// AppsMountPolicy decides which host paths a container may mount
	// (AppsHub's install plan applies it before the helper does); nil means
	// /media only, with DataDir protected.
	AppsMountPolicy *dockerd.MountPolicy
	// DockerSetup sets Docker up on the box from AppsHub
	// (internal/dockersetup): Exec{} on the box, ./mock otherwise; nil
	// hides "Set up Docker".
	DockerSetup dockersetup.Setup
	// AppsConfigFS backs the apps backup section's directory
	// reads/writes (App6, internal/configfs); nil means configfs.OS, the
	// real file system — tests inject configfs/mock instead.
	AppsConfigFS configfs.FS
	// BackupDir is where "Save on the box" keeps backup files (App15); ""
	// leaves it out.
	BackupDir string
	// AppsSettle is how long an updated container must keep running before
	// the update counts as good (App14); zero is one minute, two seconds in
	// mock mode.
	AppsSettle time.Duration
	// AppsLocation is the zone the update night window is read in (tests);
	// nil is the box's own.
	AppsLocation *time.Location
	// TerminalTarget overrides shellinaboxd's address (tests only); empty
	// means the box's real "http://127.0.0.1:4200".
	TerminalTarget string
	// Mock is true when running against the mock WebControl/Series clients;
	// the SerienRecorder connector then reports OK without a real check.
	Mock bool
	// Container: DreamHub runs as the container image (config.Container):
	// the self-update only notices, and the web UI hides the Docker tab.
	Container bool
	// ContainerBoxURL: the first box's address from DREAMHUB_WEBCONTROL_URL
	// (container image only; "" when unset). In the container that box is on
	// another machine: set, the address wins at every start; unset, the one
	// saved from the setup assistant is used.
	ContainerBoxURL string
	// AllowedHosts are further Host names always accepted (the container's
	// DREAMHUB_ALLOWED_HOSTS), besides network.allowedHosts in settings.
	AllowedHosts []string
	// LANAddress is this machine's address in the home network (host:port),
	// reported by /health; empty when unknown.
	LANAddress string
	// LookPath finds binaries for capability checks (exec.LookPath).
	LookPath func(string) (string, error)
	Logger   *slog.Logger
	// Now overrides the clock (tests); nil means time.Now.
	Now func() time.Time
	// ConnectorTTL is how long connector checks are cached; 0 means 30s.
	ConnectorTTL time.Duration
	// Level is the runtime log level shared with the logger; nil creates one.
	Level *logging.Level
	// WebUI serves the embedded frontend (internal/webui) for every path
	// the API router doesn't claim. Nil (the default, and what the tests
	// use) means the handler answers /api/v1/* only, exactly as before the
	// frontend existed.
	WebUI http.Handler
}

// App is a wired DreamHub instance.
type App struct {
	Handler    http.Handler
	Store      *store.Store
	Settings   *settings.Service
	Connectors *connector.Registry
	Hubs       *hub.Registry
	Plans      *plan.Service
	Dashboard  *dashboard.Service
	Tokens     *apitoken.Service
	Profiles   *profile.Service
	// Capabilities is the catalog of what assistants, rules and extensions
	// may read, hear of and plan (internal/capability).
	Capabilities *capability.Registry
	// AIChat builds the tool-using chat from the settings with the shared
	// daily token budget (internal/aichat); the Ask agent (A2) uses it.
	AIChat *aichat.Factory
	// Agent is the built-in assistant behind the Ask tab (internal/agent).
	Agent *agent.Agent
	// Boxes are the registered boxes (docs/MULTIDEVICE_PLAN.md, M1).
	Boxes *boxes.Registry
	// BoxManager adds, changes and removes boxes (tests reach its hooks).
	BoxManager *boxes.Manager
	// Routes are the protected API routes with their permissions.
	Routes []api.Route
	// Library is the hub of every media server (tests ask it to sweep).
	Library *hubs_.LibraryHub
	Level   *logging.Level
	User    store.User
	// Events is the core event bus (internal/events, docs/archive/V1_PLAN.md WP7).
	// Poller isn't started here — cmd/dreamhub runs it as long as the
	// process does; tests just use the Bus directly, no background polling.
	Events *events.Bus
	// FeedCache is the copy the feed files are built from (tests refresh it).
	FeedCache *hubs_.FeedCache
	// TunerPort is the dedicated tuner port of a feed (X6); Background runs it.
	TunerPort *hubs_.TunerPort
	// Poller runs one poller per box.
	Poller *events.Fleet
	// Jobs is the background queue (internal/jobs); hubs register their
	// job kinds on it, cmd/dreamhub runs it with Background.
	Jobs *jobs.Service
	// Background are further long-running jobs cmd/dreamhub starts next to
	// the Poller: push notifications, SeriesHub's missing-episode watch.
	Background []func(context.Context)

	credMu      sync.Mutex
	credLoaded  bool
	credVersion uint64
	credUser    string
	credPass    string
}

// BoxCredentials returns the WebControl login configured in settings
// (connector "webcontrol"), or empty strings. Cached per settings version,
// since the WebControl/SerienRecorder clients ask on every request.
func (a *App) BoxCredentials() (user, password string) {
	version := a.Settings.Version()
	a.credMu.Lock()
	defer a.credMu.Unlock()
	if !a.credLoaded || a.credVersion != version {
		v, err := a.Settings.Values(context.Background(), a.User)
		if err != nil {
			return a.credUser, a.credPass // keep the last known login
		}
		a.credUser, a.credPass = v.String(connector.KeyWebControlUsername), v.String(connector.KeyWebControlPassword)
		a.credLoaded, a.credVersion = true, version
	}
	return a.credUser, a.credPass
}

// New builds the application. Close the returned App's Store when done.
func New(ctx context.Context, o Options) (*App, error) {
	if o.ConnectorTTL == 0 {
		o.ConnectorTTL = 30 * time.Second
	}

	st, err := store.Open(o.DataDir)
	if err != nil {
		return nil, err
	}
	user, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		st.Close()
		return nil, err
	}

	// The registry of boxes: the first one from the options, the others
	// from the store. Everything below uses the registry's clients, which
	// forward each call to the box the request's context names.
	boxReg := boxes.NewRegistry()
	saved, err := st.Boxes(ctx)
	if err != nil {
		st.Close()
		return nil, err
	}
	for _, b := range saved {
		switch {
		case b.ID == box.DefaultID && o.Container && !o.Mock && o.BoxFactory != nil:
			// The container is not the box: its first box is reached by the
			// address and login saved on it, like any further one. It stays
			// the default entry (and "local": the container's own admin).
			if u, user, pass, has := boxes.ParseAddress(o.ContainerBoxURL); u != "" {
				b.URL = u
				if has {
					b.Username, b.Password = user, pass
				}
				if err := st.SaveBox(ctx, b); err != nil {
					st.Close()
					return nil, err
				}
			} else if o.ContainerBoxURL != "" && o.Logger != nil {
				o.Logger.Warn("DREAMHUB_WEBCONTROL_URL ignored: not an http(s) address")
			}
			c, err := o.BoxFactory(b)
			if err != nil {
				st.Close()
				return nil, err
			}
			boxReg.Add(b, c, true)
		case b.ID == box.DefaultID:
			boxReg.Add(b, boxes.Clients{WC: o.WebControl, Series: o.Series, AutoTimer: o.AutoTimer}, true)
		case o.BoxFactory != nil:
			c, err := o.BoxFactory(b)
			if err != nil {
				if o.Logger != nil {
					o.Logger.Warn("box ignored: connecting failed", "box", b.ID, "error", err)
				}
				continue
			}
			boxReg.Add(b, c, false)
		}
	}
	if boxReg.DefaultID() == "" { // the first box was removed or never seeded
		st.Close()
		return nil, errors.New("app: no box registered")
	}
	boxReg.SetStreamBase(o.StreamBase, o.StreamPort)
	// Every call that goes out to TMDB is counted (what the caches above answer never reaches it).
	var tmdbCounts *tmdb.Counting
	if o.TMDB != nil {
		tmdbCounts = tmdb.NewCounting(o.TMDB)
		o.TMDB = tmdbCounts
	}
	wc, sr, at := webcontrol.Client(boxReg.WebControl()), boxReg.Series(), boxReg.AutoTimer()

	conns := connector.NewRegistry(o.ConnectorTTL)
	conns.Add(connector.WebControl{Client: wc})
	conns.Add(connector.SerienRecorder{Client: sr, Mock: o.Mock})
	conns.Add(connector.AutoTimer{Client: at})
	conns.Add(connector.OpenAI{})
	conns.Add(connector.TMDB{})
	conns.Add(connector.TVmaze{})
	conns.Add(connector.OMDb{})
	conns.Add(connector.Fanart{})
	conns.Add(connector.Push{})
	conns.Add(connector.Plex{Client: o.Plex})
	conns.Add(connector.Jellyfin{Client: o.Jellyfin})
	conns.Add(connector.Jellyseerr{Client: o.Jellyseerr})

	hubs := hub.NewRegistry()
	for _, d := range hub.V1() {
		if err := hubs.Add(d); err != nil {
			st.Close()
			return nil, err
		}
	}
	for _, c := range hub.DefaultCapabilities(o.LookPath) {
		hubs.AddCapability(c)
	}
	if o.Container {
		hubs.IgnoreCapabilities()
	}

	// Settings schema: core first, then each connector's own sections, then
	// the per-hub enable switches.
	sections := settings.CoreSections()
	for _, c := range conns.All() {
		sections = append(sections, c.Settings()...)
	}
	// Hubs' own sections, then the per-hub enable switches.
	sections = append(sections, hubs_.MediaSettingsSection())
	sections = append(sections, hubs_.LibrarySettingsSection())
	sections = append(sections, hubs_.ChannelsSettingsSection())
	sections = append(sections, hubs_.AppsSettingsSection())
	sections = append(sections, tv.SettingsSection(), tv.ImmichSection())
	sections = append(sections, hubs.SettingsSection())
	reg := settings.NewRegistry()
	for _, sec := range sections {
		if err := reg.Register(sec); err != nil {
			st.Close()
			return nil, err
		}
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		st.Close()
		return nil, err
	}

	now := o.Now
	if now == nil {
		now = time.Now
	}
	aiChat := &aichat.Factory{Settings: svc, Store: st, Now: now}
	// Recommendations and the other fixed tasks run on the same provider and
	// count their tokens into the same daily pool as the Assistant.
	if tc, ok := o.AI.(*ai.TaskClient); ok && tc.Wrap == nil {
		tc.Wrap = aiChat.WrapTasks
	}
	if err := aichat.Migrate(context.Background(), st); err != nil {
		st.Close()
		return nil, err
	}
	level := o.Level
	if level == nil {
		level = logging.NewLevel(now)
	}
	plans := plan.NewService(st, now)
	plans.Logger = o.Logger
	dash := dashboard.NewService(st)
	tokens := apitoken.NewService(st, now)
	profiles := profile.NewService(st, now)
	watcher := hub.NewStatusWatcher()
	eventBus := events.NewBus(st, now)
	// The background queue (#41) holds while the box records: the tuner,
	// the disk and enigma2 belong to the recording.
	jobQueue := &jobs.Service{Store: st, Logger: o.Logger, Now: now,
		Blockers: []jobs.Blocker{recordingBlocker(wc)}}
	// feedCache is made further down; a box that comes back asks it for a refresh.
	var feedCache *hubs_.FeedCache
	poller := &events.Fleet{IDs: boxReg.IDs, New: func(id string) *events.Poller {
		return &events.Poller{WC: wc, Bus: eventBus, Logger: o.Logger, Now: now, BoxID: id,
			Tag: func() bool { return len(boxReg.List()) > 1 },
			OnReach: func(online bool) {
				// A feed was not read while its box was off and would wait for
				// the next half hour; a box that is back is read at once.
				if boxReg.Reached(id, online) {
					feedCache.Kick()
				}
			},
			FilesHere: func() bool {
				bid := id
				if bid == "" {
					bid = boxReg.DefaultID()
				}
				e, ok := boxReg.Get(bid)
				return ok && e.Local
			}}
	}}

	var enricher *enrich.Service
	if o.TMDB != nil {
		enricher = &enrich.Service{
			DMI: o.DMI, TMDB: o.TMDB, OMDb: o.OMDb, Fanart: o.Fanart, Store: st, Now: now, Logger: o.Logger,
			Images: &enrich.ImageCache{Dir: filepath.Join(o.DataDir, "cache", "tmdb"), MaxBytes: enrich.DefaultImageCacheBytes},
			PluginData: func(ctx context.Context) bool {
				v, err := svc.Values(ctx, user)
				return err == nil && connector.PluginDataOn(v)
			},
		}
	}

	channelsHub := &hubs_.Channels{WC: wc, Plans: plans, Store: st, Settings: svc, User: user, PiconDirs: o.PiconDirs, GPSettings: o.GPSettings, StandardPicons: o.StandardPicons, LogoDir: filepath.Join(o.DataDir, "logos"), Logos: o.LogoSearch, IPTV: o.IPTV, Now: now, ProviderPause: 250 * time.Millisecond}
	channelsHub.Boxes = boxReg.IDs
	vavooProxy := &vavooproxy.Manager{}
	channelsHub.Vavoo = vavooProxy
	channelsHub.VavooHere = boxReg.Full // the addon's script is on the machine DreamHub runs on only
	channelsHub.Init(ctx)
	netcastHub := &hubs_.Netcast{Channels: channelsHub, VavooProxy: func(ctx context.Context) error {
		if !boxReg.Full(ctx) { // the addon's script is on the machine DreamHub runs on only
			return vavooproxy.ErrNoScript
		}
		return vavooProxy.Ensure(ctx)
	}}
	timerHub := &hubs_.Timer{WC: wc, Plans: plans, Now: now, AT: at, Owners: st}
	mediaHub := &hubs_.Media{WC: wc, Plans: plans, FS: o.RecordingsFS, ReadOnly: o.ReadOnlyFiles,
		Settings: svc, Store: st, AI: o.AI, TMDB: o.TMDB, TVmaze: o.TVmaze, Enrich: enricher, Now: now,
		AdScan: adScanOpener(o), Trim: trimCutter(o), Info: mediaProber(o)}
	mediaHub.RegisterJobs(jobQueue)
	// Built before GuideHub/DiscoveryHub: both flag a broadcast already in
	// the library (#32) through it.
	plexHub := &hubs_.Plex{Client: o.Plex, Settings: svc, Store: st, Plans: plans, WC: wc, User: user,
		StreamBase: o.StreamBase, StreamBaseFor: boxReg.StreamBase, Now: now, Logger: o.Logger}
	if o.Plex != nil {
		if err := plexHub.EnsureClientID(context.Background()); err != nil && o.Logger != nil {
			o.Logger.Warn("plex: no client identifier yet", "err", err)
		}
	}
	jellyfinHub := &hubs_.Jellyfin{Client: o.Jellyfin, Settings: svc, Store: st, Plans: plans, WC: wc, User: user,
		StreamBase: o.StreamBase, StreamBaseFor: boxReg.StreamBase, Now: now, Logger: o.Logger}
	// The library hub (internal/library): one hub for every media server, on
	// the index. The legacy hubs above keep serving their own routes until the
	// adapters replace them; both answer "already in a library".
	var libDrivers []library.Driver
	if o.Plex != nil {
		libDrivers = append(libDrivers, plexdriver.New(o.Plex))
	}
	if o.Jellyfin != nil {
		libDrivers = append(libDrivers, jellyfindriver.New(o.Jellyfin, "jellyfin"))
	}
	libTable := &instances.TableSource{Store: st, Legacy: instances.SettingsSource{Settings: svc, User: user}, Now: now}
	libraryHub := &hubs_.LibraryHub{
		Index: libindex.New(st.DB()),
		Table: libTable,
		Plex:  o.Plex, Settings: svc, SettingsUser: user,
		Seerr:     o.Jellyseerr,
		Instances: instances.New(st.DB(), libTable, libDrivers...),
		Images:    &enrich.ImageCache{Dir: filepath.Join(o.DataDir, "cache", "library"), MaxBytes: enrich.DefaultImageCacheBytes},
		Now:       now, Logger: o.Logger,
		Store: st, Plans: plans, WC: wc, StreamBase: o.StreamBase, StreamBaseFor: boxReg.StreamBase,
		// The recordings of the box a request is addressed to are entries of
		// the library too (L3e); the series SerienRecorder records name them.
		Recordings: mediaHub,
		BoxSources: boxReg,
		Guides:     mediaHub,
		SR:         boxReg.Series(),
		Markers: func(ctx context.Context) []string {
			ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			ms, err := boxReg.Series().Markers(ctx)
			if err != nil {
				return nil
			}
			names := make([]string, 0, len(ms))
			for _, m := range ms {
				names = append(names, m.Name)
			}
			return names
		},
	}
	tvHub := &hubs_.TVHub{
		Settings: svc, SettingsUser: user, Profiles: profiles, Store: st,
		WC: wc, Library: libraryHub, Boxes: boxReg, SR: sr, Now: now, Logger: o.Logger,
		Plans: plans, Pair: tvpair.New(now), NoWizard: o.NoTVWizard,
	}
	// Box recordings without a year in their guide text, and the pictures of
	// every box entry, come from TMDB when it is set up and switched on (L3e-1).
	if o.TMDB != nil {
		var boxClient tmdb.Client = o.TMDB
		if enricher != nil {
			boxClient = enricher.Client() // the web interface's searches and this one share answers
		}
		libraryHub.BoxLookup = &hubs_.TMDBBoxLookup{Client: boxClient, Now: now, Config: func(ctx context.Context) (string, string, bool) {
			v, err := svc.Values(ctx, user)
			if err != nil || !connector.EnrichOn(v) {
				return "", "", false
			}
			return v.String(connector.KeyTMDBAPIKey), enrich.Language(v.String(settings.KeyLanguage)), true
		}}
		libraryHub.BoxImages = o.TMDB
		if enricher != nil {
			libraryHub.Pictures = enricher
		}
	}
	// Pictures from what EventDataManager already knows (library.pluginData, local receiver only): named while
	// a row is read, never stored.
	edmReader := &edm.Reader{}
	libraryHub.Plugin = &hubs_.PluginPosters{Source: edmReader, Allowed: func(ctx context.Context, instance string) bool {
		v, err := svc.Values(ctx, user)
		if err != nil || !connector.PluginDataOn(v) {
			libraryHub.Plugin.Forget()
			return false
		}
		for _, id := range boxReg.IDs() {
			if libindex.BoxInstance(id) == instance {
				e, ok := boxReg.Get(id)
				return ok && e.Local
			}
		}
		return false
	}}
	if o.DMI != nil {
		libraryHub.Plugin.Titles = o.DMI
	}
	libraryHub.Index.PosterFill = libraryHub.Plugin.Poster
	if tmdbCounts != nil {
		libraryHub.Outside = tmdbCounts.Counts
	}
	// A media server's entry without a picture of its own, but with a TMDB id: TMDB's picture by that id (S4).
	if enricher != nil {
		lang := func(ctx context.Context) (key, language string, ok bool) {
			v, err := svc.Values(ctx, user)
			if err != nil {
				return "", "", false
			}
			return v.String(connector.KeyTMDBAPIKey), enrich.Language(v.String(settings.KeyLanguage)), connector.EnrichOn(v) && connector.PicturesOn(v)
		}
		libraryHub.Servers = &hubs_.ServerPosters{
			Allowed: func(ctx context.Context) bool { k, _, ok := lang(ctx); return ok && k != "" },
			Stored: func(ctx context.Context, kind string, id int64, title string, year int) (string, bool, bool) {
				_, l, _ := lang(ctx)
				rec, ok := enricher.StoredByID(ctx, l, kind, id)
				if !ok {
					return "", false, false
				}
				return rec.Poster, enrich.SameTitle(rec, title, year), true
			},
			Warm: func(ctx context.Context, kind string, id int64) error {
				k, l, ok := lang(ctx)
				if !ok || k == "" {
					return nil
				}
				return enricher.WarmByID(ctx, k, l, kind, id)
			},
		}
		libraryHub.Index.ServerPosterFill = libraryHub.Servers.Poster
	}
	// What the old hubs gave the rest of the program, derived data, now comes
	// from the library hub: the batch rename's scan steps, the search palette,
	// the start page's library rows and the "already in a library" flag. Their
	// routes keep answering until the screens have moved (L2).
	plexHub.OnChange, jellyfinHub.OnChange = libraryHub.Kick, libraryHub.Kick
	plexHub.Library, jellyfinHub.Library = libraryHub, libraryHub
	removeOldPictureCaches(o.DataDir)
	mediaHub.PlexScan = hubs_.NewPlexScan(libraryHub)
	mediaHub.JellyfinScan = hubs_.NewJellyfinScan(libraryHub)
	guideHub := &hubs_.Guide{WC: wc, Now: now, PiconDirs: o.PiconDirs, Library: libraryHub}
	radioHub := &hubs_.Radio{WC: wc, Now: now, PiconDirs: o.PiconDirs}
	streamHub := &hubs_.Stream{WC: wc, FS: o.RecordingsFS, PiconDirs: o.PiconDirs, Boxes: boxReg, Now: now, Feeds: st, Log: o.Logger}
	feedCache = &hubs_.FeedCache{Feeds: st, Boxes: boxReg, Touch: st.TouchFeed, PiconDirs: o.PiconDirs, Now: now, Log: o.Logger, FS: o.RecordingsFS, Container: o.Container}
	streamHub.FeedCache = feedCache
	streamHub.Tuner = &hubs_.TunerPort{Addr: o.TunerAddr, Stream: streamHub, Logger: o.Logger, Now: now, SSDP: true,
		AllowedHosts: func(r *http.Request) []string {
			v, err := svc.Values(r.Context(), user)
			if err != nil {
				return nil
			}
			return append(v.AllowedHosts(), o.AllowedHosts...)
		},
		Enabled: func(r *http.Request) bool {
			v, err := svc.Values(r.Context(), user)
			return err == nil && v.Bool(hub.EnabledKey(hub.IDStream))
		}}
	if enricher != nil {
		feedCache.Enrich = enricher
		feedCache.PicturesOn = func(ctx context.Context) bool {
			v, err := svc.Values(ctx, user)
			return err == nil && connector.PicturesOn(v)
		}
		feedCache.EnrichConfig = func(ctx context.Context) (string, string, bool) {
			v, err := svc.Values(ctx, user)
			if err != nil {
				return "", "", false
			}
			return v.String(connector.KeyTMDBAPIKey), enrich.Language(v.String(settings.KeyLanguage)), connector.EnrichOn(v)
		}
	}
	seriesHub := &hubs_.Series{SR: sr, WC: wc, FS: o.RecordingsFS, TVmaze: o.TVmaze, Store: st, Settings: svc, DMI: o.DMI, Now: now}
	discoveryHub := &hubs_.Discovery{WC: wc, SR: sr, AT: at, AI: o.AI, Store: st, Settings: svc, Now: now, Library: libraryHub}
	tvHub.Discovery = discoveryHub
	systemHub := &hubs_.System{LibraryTable: libTable, Store: st, Settings: svc, Dashboard: dash, Plans: plans, Now: now, Container: o.Container, TLS: o.TLS,
		SelfTest: &hubs_.SelfTest{WC: wc, SR: sr, AT: at, DMI: o.DMI, Systemd: o.Systemd, FS: o.RecordingsFS,
			PiconDirs: o.PiconDirs, Dir: filepath.Join(o.DataDir, "selftest"), Writes: !o.ReadOnlyFiles, Now: now}}
	// Apt's own Lister value usually also implements FeedLister (Exec{},
	// the mock) — asserted here rather than a separate Options field, since
	// there's never a reason for one without the other.
	feeds, _ := o.Apt.(apt.FeedLister)
	// Same for install/remove (apt.Manager, A2): both Exec{} and the mock
	// implement it.
	pkgManager, _ := o.Apt.(apt.Manager)
	feedManager, _ := o.Apt.(apt.FeedManager)
	adminHub := &hubs_.Admin{Store: st, Level: level, Logs: o.Logs, FS: o.RecordingsFS,
		Systemd: o.Systemd, Scripts: o.Scripts, Apt: o.Apt, Feeds: feeds, Packages: pkgManager, FeedManager: feedManager, AI: o.AI, Settings: svc,
		Auth: svc, TerminalTarget: o.TerminalTarget, Plans: plans, WC: wc, Now: now, ReadOnly: o.ReadOnlyFiles,
		SelfUpdate: o.SelfUpdate, AppVersion: api.Version, NoSelfUpdateWatch: o.Mock, Container: o.Container}
	// A package a hub names was installed, upgraded or removed: look at the
	// hubs' status now, so a hub that became (un)available shows in the
	// change log and the navigation at once.
	adminHub.AfterPackages = func(ctx context.Context, _ []string) {
		conns.Forget(ctx)
		v, err := svc.Values(ctx, user)
		if err != nil {
			return
		}
		statuses := hubs.StatusesFor(ctx, v, conns.Reports(ctx, v, svc.Version()))
		for _, t := range watcher.DiffBox(box.Key(ctx), statuses) {
			detail, _ := json.Marshal(map[string]any{"hub": t.HubID, "from": t.From, "to": t.To})
			_ = st.AppendChange(ctx, store.ChangeEntry{Action: "hub.statusChanged", Summary: t.Summary(), Detail: detail})
		}
	}
	controlHub := &hubs_.Control{WC: wc}
	boxSettingsHub := &hubs_.BoxSettings{WC: wc, Plans: plans, Now: now, CheckPin: profiles.CheckPin, Boxes: boxReg.IDs}

	// Extension Hub (docs/archive/EXTENSIONHUB_PLAN.md, E1): the registry is
	// always created (an extension can register at any time, over the
	// loopback handshake); in mock mode it's pre-seeded with a demo
	// "smart socket" so the nav entry has something to show without a
	// real extension process (PRINCIPLES.md, "Mock-first development").
	extRegistry := extension.NewRegistry()
	if o.Mock {
		extRegistry.Register(extension.Entry{
			Registration: extension.Registration{ID: "demo.socket", Name: "Smart socket (demo)", Icon: "control", SchemaVersion: extension.SchemaVersion, Settings: true, TV: true},
			Client:       extmock.New(),
		})
	}
	extensionsHub := &hubs_.Extensions{Registry: extRegistry, Plans: plans, ReadOnly: o.ReadOnlyFiles}
	appsHub := &hubs_.Apps{
		DockerHub: o.DockerHub, Docker: o.Docker, Mem: o.Mem, WC: wc,
		StorageRoot: o.AppsStorageRoot, DataDir: o.DataDir, Policy: o.AppsMountPolicy, Plans: plans, ReadOnly: o.ReadOnlyFiles,
		Store: st, Auth: svc, ConfigFS: o.AppsConfigFS, Setup: o.DockerSetup, Now: now,
		Settings: svc, User: user, Admin: adminHub, Settle: o.AppsSettle, Loc: o.AppsLocation,
	}
	if o.Mock && appsHub.Settle == 0 {
		appsHub.Settle = 2 * time.Second
	}
	if o.Mock {
		// Two demo disks, so the install dialog's storage choice has
		// something to show without a box.
		appsHub.Storage = func(context.Context) []hubs_.StorageChoice {
			return []hubs_.StorageChoice{
				{Path: o.AppsStorageRoot, Label: "/media/hdd", FreeBytes: 216 << 30, Default: true},
				{Path: "/media/usb/dreamhub-apps", Label: "/media/usb", FreeBytes: 29 << 30},
			}
		}
	}
	// App6: AppsHub's own installed-app configs join the existing
	// Backup & Restore screen as an opt-in section (system.go's
	// BackupSection) — wired here rather than inside hubs_.System since
	// System has no reason to import AppsHub's package.
	systemHub.Sections = []hubs_.BackupSection{appsHub, appsHub.AppList(), &hubs_.IPTVBackup{Store: st}, &hubs_.FeedsBackup{Store: st}}
	systemHub.BackupDir = o.BackupDir

	// Search providers (internal/hub/search.go): every hub with content of
	// its own; ControlHub has none (its results would be actions).
	hubs.AddSearchProvider(hub.IDTimer, timerHub)
	hubs.AddSearchProvider(hub.IDMedia, mediaHub)
	hubs.AddSearchProvider(hub.IDSeries, seriesHub)
	hubs.AddSearchProvider(hub.IDGuide, guideHub)
	hubs.AddSearchProvider(hub.IDRadio, radioHub)
	hubs.AddSearchProvider(hub.IDDiscovery, discoveryHub)
	hubs.AddSearchProvider(hub.IDDevice, hubs_.DeviceSearch{System: systemHub, Admin: adminHub, BoxSettings: boxSettingsHub})
	hubs.AddSearchProvider(hub.IDPlex, hubs_.LibrarySlot{Hub: libraryHub, Slot: "plex"})
	hubs.AddSearchProvider(hub.IDJellyfin, hubs_.LibrarySlot{Hub: libraryHub, Slot: "jellyfin"})
	hubs.AddSearchProvider(hub.IDChannels, channelsHub)
	hubs.AddSearchProvider(hub.IDNetcast, netcastHub)
	hubs.AddSearchProvider(hub.IDApps, appsHub)
	// The capability catalog (docs/assistant/CAPABILITIES_PLAN.md). Its hub
	// availability follows the hub's status on the first box.
	hubStatus := func(ctx context.Context, u store.User) ([]hub.Status, error) {
		v, err := svc.Values(ctx, u)
		if err != nil {
			return nil, err
		}
		return hubs.StatusesFor(ctx, v, conns.Reports(ctx, v, svc.Version())), nil
	}
	caps := capability.NewRegistry()
	caps.Guard = capability.NewGuard(capability.TokenLimits{})
	caps.Log = func(c capability.CallRecord) {
		err := st.AppendCall(context.Background(), store.Call{At: c.At, TokenID: c.TokenID, TokenName: c.TokenName,
			Capability: c.Capability, Kind: string(c.Kind), Result: c.Result, Code: c.Code, DurationMS: c.Duration.Milliseconds()})
		if err != nil {
			o.Logger.Error("writing the call log failed", "error", err)
		}
	}
	caps.Available = func(e capability.Entry) (bool, string) {
		if e.Hub == "core" {
			return true, ""
		}
		all, err := hubStatus(context.Background(), user)
		if err != nil {
			return false, "hub status could not be read"
		}
		for _, s := range all {
			if s.ID != e.Hub {
				continue
			}
			switch {
			case !s.Enabled:
				return false, "the " + s.ID + " hub is switched off"
			case s.Level == status.Unavailable:
				return false, "the " + s.ID + " hub is unavailable"
			}
		}
		return true, ""
	}
	if err := hubs_.RegisterCapabilities(caps, hubs_.CapabilityHubs{
		Timer: timerHub, Media: mediaHub, Guide: guideHub, Series: seriesHub, Settings: svc, Statuses: hubStatus,
	}); err != nil {
		st.Close()
		return nil, err
	}
	if err := hubs_.RegisterEventCapabilities(caps); err != nil {
		st.Close()
		return nil, err
	}
	if err := hubs_.RegisterPlanCapabilities(caps, timerHub, mediaHub, netcastHub, libraryHub); err != nil {
		st.Close()
		return nil, err
	}
	if err := hubs_.RegisterLibraryCapabilities(caps, libraryHub); err != nil {
		st.Close()
		return nil, err
	}
	proposals := &proposal.Service{Store: st, Caps: caps, CheckPin: profiles.CheckPin, Logger: o.Logger, Now: now,
		Publish: func(ctx context.Context, key string, params any) { _, _ = eventBus.Publish(ctx, key, params) }}
	proposals.CheckRule = func(raw []byte, owner store.User, allowed func(id string) bool) (json.RawMessage, error) {
		_, canon, err := rules.PrepareProposal(caps, raw, perm.For(owner), allowed)
		return canon, err
	}
	askAgent := &agent.Agent{
		Chat: aiChat.New, Caps: caps, Proposals: proposals, Tokens: tokens, Now: now, Logger: o.Logger,
		Settings: func(ctx context.Context, u store.User) (agent.Settings, error) {
			v, err := svc.Values(ctx, u)
			if err != nil {
				return agent.Settings{}, err
			}
			var allowed []string
			for _, id := range strings.FieldsFunc(v.String(connector.KeyAgentAllowed), func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
				allowed = append(allowed, id)
			}
			return agent.Settings{Allowed: allowed, QuestionTokens: v.Int(connector.KeyAgentQuestionTokens)}, nil
		},
		Usage: func(ctx context.Context, u store.User) (int64, int64, error) {
			b := aiChat.Budget(u)
			used, err := b.Used(ctx)
			return used, b.Limit(ctx), err
		},
	}
	ruleZone := func(ctx context.Context, u store.User) *time.Location {
		v, err := svc.Values(ctx, u)
		if err != nil || v.String(settings.KeyTimezoneMode) != "fixed" {
			return time.Local // the box's own zone
		}
		if l, err := time.LoadLocation(v.String(settings.KeyTimezone)); err == nil {
			return l
		}
		return time.Local
	}
	tvHub.Zone = func(ctx context.Context) *time.Location { return ruleZone(ctx, user) }
	ruleEval := &rules.Evaluator{Backend: caps, Catalog: caps, Now: now}
	ruleTools := &mcp.RuleTools{Catalog: caps, Eval: ruleEval, Journal: st, Zone: ruleZone}
	askAgent.Rules = ruleTools // the built-in assistant may propose rules, never extensions (U3)
	ruleEngine := &rules.Engine{
		Store: st, Caps: caps, Proposer: ruleProposer{proposals}, Users: st.User, Logger: o.Logger, Now: now,
		Eval:    ruleEval,
		Zone:    ruleZone,
		Publish: func(ctx context.Context, key string, params any) { _, _ = eventBus.Publish(ctx, key, params) },
		// The run stage (R4): the plan service applies on the rule's behalf,
		// the recording blocker holds it while the box records (or cannot be
		// asked), and the two global switches gate it. Chain is set below.
		Applier: plans,
		Hold:    recordingBlocker(wc),
		Switches: func(ctx context.Context, u store.User) rules.Switches {
			v, err := svc.Values(ctx, u)
			if err != nil {
				return rules.Switches{PauseAll: true} // cannot read the switches: stop
			}
			return rules.Switches{RunEnabled: v.Bool(settings.KeyAutomationRunEnabled), PauseAll: v.Bool(settings.KeyAutomationPauseAll)}
		},
	}
	ruleEngine.Chain = ruleEngine.ChainOf
	// Declarative extensions (X3): the one network guard of the box (its
	// concurrency cap is global) and the poller that reads their sources.
	// Nothing polls until a page, tile or rule needs a source.
	extGuard := o.ExtGuard
	if extGuard == nil {
		extGuard = &extnet.Guard{Own: ownAddrs, Now: now}
	}
	extSvc := &extdecl.Service{Store: st, Catalog: caps}
	extPoller := &extdecl.Poller{
		Service: extSvc, Guard: extGuard, Catalog: caps, Logger: o.Logger, Now: now,
		Owner: func(ctx context.Context, id int64) (capability.Caller, bool) {
			u, err := st.User(ctx, id)
			if err != nil {
				return capability.Caller{}, false
			}
			return rules.CallerFor(u, perm.For(u), 0), true
		},
	}
	extensionsHub.Declarative, extensionsHub.Catalog = extPoller, caps
	tvHub.Ext = extPoller
	tvHub.ExtRegistry, tvHub.ExtHub, tvHub.Catalog = extRegistry, extensionsHub, caps
	// Actions (X4): plan capabilities ext.<id>.<action>; applying one runs its
	// steps through the same guard. The poller keeps them in step with the
	// manifests.
	extPoller.Actions = &extdecl.Actions{
		Service: extSvc, Guard: extGuard, Catalog: caps, Plans: plans, Logger: o.Logger,
		Publish: func(ctx context.Context, key string, params any) { _, _ = eventBus.Publish(ctx, key, params) },
		WOL:     extdecl.SendMagicPacket,
	}
	// Assistants (X8): list, describe, validate, probe and propose. Applying
	// stays a person's step; see extdecl/assistant.go.
	extAssistant := &extdecl.Assistant{
		Service: extSvc, Poller: extPoller, Catalog: caps,
		Planner: &extdecl.Planner{Service: extSvc, Plans: plans, After: extPoller.Actions.Sync},
	}
	if err := extAssistant.Register(); err != nil {
		st.Close()
		return nil, err
	}
	// View sources for custom dashboard tiles (internal/hub/view.go).
	hubs.AddViewProvider(hub.IDMedia, mediaHub)
	hubs.AddViewProvider(hub.IDTimer, timerHub)
	hubs.AddViewProvider(hub.IDGuide, guideHub)
	hubs.AddViewProvider(hub.IDSeries, seriesHub)
	hubs.AddViewProvider(hub.IDDiscovery, discoveryHub)
	hubs.AddViewProvider(hub.IDRadio, radioHub)
	hubs.AddViewProvider(hub.IDPlex, hubs_.LibrarySlot{Hub: libraryHub, Slot: "plex"})
	hubs.AddViewProvider(hub.IDJellyfin, hubs_.LibrarySlot{Hub: libraryHub, Slot: "jellyfin"})
	dash.KnownSource = hubs.KnownSource

	var notifier *push.Notifier
	if o.Push != nil {
		notifier = &push.Notifier{Bus: eventBus, Settings: svc, User: user, Client: o.Push, Logger: o.Logger}
		notifier.BoxName = func(params json.RawMessage) string {
			if len(boxReg.List()) < 2 {
				return ""
			}
			b, ok := boxReg.EventBox(params)
			if !ok {
				return ""
			}
			return b.Name
		}
	}

	// The pairing code is also put on this box's TV (the first box is the
	// one DreamHub runs on); a box with writes off just shows it in the UI.
	peerSvc := &peer.Service{Tokens: tokens, Now: now, Announce: func(ctx context.Context, code string) error {
		return wc.Message(box.With(ctx, boxReg.DefaultID()), "DreamHub pairing code: "+code, webcontrol.MessageInfo, 600)
	}}
	boxManager := &boxes.Manager{Store: st, Registry: boxReg, Factory: o.BoxFactory, Peer: o.Peer, OnWake: poller.Boost, MainRemote: o.Container}
	tvHub.Wake = boxManager.Wake
	// "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6).
	systemHub.Publish = func(ctx context.Context, key string, params any) { _, _ = eventBus.Publish(ctx, key, params) }
	if o.Peer != nil {
		systemHub.Boxes, systemHub.Peer = boxReg, o.Peer
	}
	if o.Mock {
		// Nothing leaves the machine in mock mode.
		boxManager.SendWOL = func(string) error { return nil }
	}
	feedCache.Wake = boxManager.Wake
	handler, routes := api.NewRouterWithRoutes(api.Deps{
		PairCode:     tvHub.Pair.CodeOf,
		Container:    o.Container,
		AllowedHosts: o.AllowedHosts,
		LANAddress:   o.LANAddress,
		TLS:          o.TLS,
		WebControl:   wc,
		Boxes:        boxReg,
		BoxManager:   boxManager,
		Extensions:   extRegistry,
		Peer:         peerSvc,
		Verifier:     auth.NewSettingsVerifier(svc, tokens),
		Settings:     svc,
		Connectors:   conns,
		Hubs:         hubs,
		Plans:        plans,
		Dashboard:    dash,
		Tokens:       tokens,
		Capabilities: caps,
		Agent:        askAgent,
		AIChat:       aiChat,
		Proposals:    proposals,
		Rules:        &rules.Service{Store: st, Catalog: caps},
		RuleEval:     ruleEval,
		RuleZone:     ruleZone,
		DeclExt:      extSvc,
		DeclPoller:   extPoller,
		Hooks:        &extdecl.Hooks{Service: extSvc, Feed: caps.FeedID, Now: now, Logger: o.Logger},
		MCP: mcp.New(mcp.Server{
			Enabled: func(ctx context.Context) bool {
				v, err := svc.Values(ctx, user)
				return err == nil && v.Bool(settings.KeyMCPEnabled)
			},
			Tokens: tokens, Users: st.User, Caps: caps, Proposals: proposals,
			Rules:     ruleTools,
			Resources: mcp.StandardResources(caps, hubStatus, api.Version),
			Prompts:   mcp.StandardPrompts(),
			Version:   api.Version, Logger: o.Logger,
		}),
		Profiles: profiles,
		Watcher:  watcher,
		Store:    st,
		Events:   eventBus,
		Enrich:   enricher,
		Push:     notifier,
		Jobs:     jobQueue,
		Mounts: []api.Mount{
			{HubID: hub.IDTimer, Prefixes: []string{"/api/v1/timers"}, Register: timerHub.Mount, Perms: timerHub.Perms()},
			{HubID: hub.IDMedia, Prefixes: []string{"/api/v1/media"}, Register: mediaHub.Mount, Perms: mediaHub.Perms()},
			{HubID: hub.IDGuide, Prefixes: []string{"/api/v1/guide"}, Register: guideHub.Mount},
			{HubID: hub.IDRadio, Prefixes: []string{"/api/v1/radio"}, Register: radioHub.Mount},
			{HubID: hub.IDStream, Prefixes: []string{"/api/v1/stream"}, Register: streamHub.Mount, Perms: streamHub.Perms()},
			{HubID: hub.IDSeries, Prefixes: []string{"/api/v1/series"}, Register: seriesHub.Mount},
			{HubID: hub.IDDiscovery, Prefixes: []string{"/api/v1/discovery"}, Register: discoveryHub.Mount, Perms: discoveryHub.Perms()},
			{HubID: hub.IDDevice, Prefixes: []string{"/api/v1/changes", "/api/v1/system", "/api/v1/peer/takeover"}, Register: systemHub.Mount, Perms: systemHub.Perms()},
			{HubID: hub.IDDevice, Prefixes: []string{"/api/v1/admin"}, Register: adminHub.Mount},
			{HubID: hub.IDDevice, Prefixes: []string{"/api/v1/boxsettings"}, Register: boxSettingsHub.Mount},
			{HubID: hub.IDControl, Prefixes: []string{"/api/v1/control"}, Register: controlHub.Mount, Perms: controlHub.Perms()},
			{HubID: hub.IDChannels, Prefixes: []string{"/api/v1/channels"}, Register: channelsHub.Mount, Perms: channelsHub.Perms()},
			{HubID: hub.IDNetcast, Prefixes: []string{"/api/v1/netcast"}, Register: netcastHub.Mount, Perms: netcastHub.Perms()},
			{HubID: hub.IDPlex, Prefixes: []string{"/api/v1/plex"}, Register: plexHub.Mount, Perms: plexHub.Perms()},
			{HubID: hub.IDJellyfin, Prefixes: []string{"/api/v1/jellyfin"}, Register: jellyfinHub.Mount, Perms: jellyfinHub.Perms()},
			// The contract of the native TV screens: no hub of its own either.
			{Prefixes: []string{"/api/v1/tv"}, Register: tvHub.Mount, Perms: tvHub.Perms()},
			// No hub of its own: the library routes serve every media server.
			{Prefixes: []string{"/api/v1/library"}, Register: libraryHub.Mount, Perms: libraryHub.Perms()},
			{HubID: hub.IDApps, Prefixes: []string{"/api/v1/extensions"}, Register: extensionsHub.Mount, Perms: extensionsHub.Perms()},
			{HubID: hub.IDApps, Prefixes: []string{"/api/v1/apps"}, Register: appsHub.Mount, Perms: appsHub.Perms()},
		},
		// The box's media player fetches a Plex film without a DreamHub
		// login; the handler itself admits only the box (loopback) with a
		// ticket. An extension's own process registers itself the same
		// way — loopback only, no DreamHub login of its own.
		Public: []api.PublicRoute{
			{HubID: hub.IDPlex, Pattern: "GET /api/v1/plex/stream/{ticket}/{name}", Handler: http.HandlerFunc(plexHub.Stream)},
			{HubID: hub.IDJellyfin, Pattern: "GET /api/v1/jellyfin/stream/{ticket}/{name}", Handler: http.HandlerFunc(jellyfinHub.Stream)},
			{Pattern: "GET /api/v1/library/stream/{ticket}/{name}", Handler: http.HandlerFunc(libraryHub.Stream)},
			// The TV plugin signs the TV in as its profile; loopback only, checked inside.
			{Pattern: "POST /api/v1/tv/session", Handler: http.HandlerFunc(tvHub.Session)},
			// A phone pairs with the TV: the one-time code is its credential; the TV must confirm (internal/tvpair).
			{Pattern: "POST /api/v1/tv/pair/claim", Handler: http.HandlerFunc(tvHub.PairClaim)},
			{Pattern: "POST /api/v1/tv/pair/{id}/session", Handler: http.HandlerFunc(tvHub.PairSession)},
			{HubID: hub.IDStream, Pattern: "GET /api/v1/stream/relay/{ticket}/{name}", Handler: http.HandlerFunc(streamHub.Relay)},
			// A feed's files for other players: the key in the path is the credential.
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.FeedsPrefix, Handler: http.HandlerFunc(streamHub.ServeFeed)},
			// A network tuner's channel scan (X6): a no-op past the CSRF check.
			{HubID: hub.IDStream, Pattern: "POST " + hubs_.FeedsPrefix, Handler: http.HandlerFunc(streamHub.ServeFeed)},
			// A feed as an Xtream account (X2): the login is the feed's number and key.
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamAPI, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamXMLTV, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamM3U, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamLive, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamMovie, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDStream, Pattern: "GET " + hubs_.XtreamSeries, Handler: http.HandlerFunc(streamHub.ServeXtream)},
			{HubID: hub.IDNetcast, Pattern: "GET /api/v1/netcast/watch/{ticket}/{n}", Handler: http.HandlerFunc(netcastHub.Relay)},
			{HubID: hub.IDApps, Pattern: "POST /api/v1/extensions/register", Handler: http.HandlerFunc(extensionsHub.Register)},
		},
		User:   user,
		Logger: o.Logger,
		Now:    now,
	})
	if o.WebUI != nil {
		outer := http.NewServeMux()
		outer.Handle("/api/v1/", handler)
		// The API reference (Scalar) and its scripts, not the web UI's 404 page.
		outer.Handle("/api", handler)
		outer.Handle("/api/{$}", handler)
		outer.Handle("/api/docs/", handler)
		outer.Handle(hubs_.FeedsPrefix, handler)
		for _, p := range hubs_.XtreamPaths {
			if p == hubs_.XtreamSeries {
				continue
			}
			outer.Handle(p, handler)
		}
		// /series/ is both: a recording's stream address (Xtream) and the web UI's pages
		// /series and /series/<id>. Only the first kind belongs to the stream handler.
		inner := handler
		outer.Handle(hubs_.XtreamSeries, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hubs_.IsXtreamSeriesStream(r.URL.Path) {
				inner.ServeHTTP(w, r)
				return
			}
			o.WebUI.ServeHTTP(w, r)
		}))
		outer.Handle("/series", o.WebUI)
		// The assistant endpoint is not under /api/v1/ and must not fall
		// through to the web UI's index page.
		outer.Handle("/mcp", handler)
		outer.Handle("/", o.WebUI)
		handler = outer
	}
	return &App{
		Handler: handler, Store: st, Settings: svc, Connectors: conns, Hubs: hubs,
		Plans: plans, Dashboard: dash, Tokens: tokens, Profiles: profiles, Capabilities: caps, AIChat: aiChat, Agent: askAgent, Routes: routes, Library: libraryHub, Level: level, User: user,
		Events: eventBus, FeedCache: feedCache, TunerPort: streamHub.Tuner, Poller: poller, Jobs: jobQueue, Boxes: boxReg, BoxManager: boxManager,
		Background: append(background(notifier, caps, mediaHub, seriesHub, adminHub, appsHub, plexHub, jellyfinHub, libraryHub, eventBus, o.Logger),
			func(ctx context.Context) { channelsHub.Watch(ctx, o.Logger) }, func(ctx context.Context) { channelsHub.WatchVavoo(ctx, o.Logger) }, jobQueue.Run, feedCache.Run, streamHub.Tuner.Run, proposals.Run, ruleEngine.Run, extPoller.Run, func(ctx context.Context) { pruneCalls(ctx, st, o.Logger) }, func(ctx context.Context) { pruneNotifications(ctx, st, o.Logger) }),
	}, nil
}

// ownAddrs lists the box's own interface addresses, read at every connect so
// a DHCP change is seen. Extensions may never reach them.
func ownAddrs() []netip.Addr {
	var out []netip.Addr
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr())
		}
	}
	return out
}

// ruleProposer adapts the proposal service to what the rule engine needs.
type ruleProposer struct{ s *proposal.Service }

func (p ruleProposer) FromRule(ctx context.Context, owner store.User, ruleID int64, capID string, input json.RawMessage, reason string) error {
	_, err := p.s.FromRule(ctx, owner, ruleID, capID, input, reason)
	return err
}

// background lists the long-running jobs besides the poller.
func background(n *push.Notifier, caps *capability.Registry, media *hubs_.Media, series *hubs_.Series, admin *hubs_.Admin, apps *hubs_.Apps, _ *hubs_.Plex, _ *hubs_.Jellyfin, libraryHub *hubs_.LibraryHub, bus *events.Bus, logger *slog.Logger) []func(context.Context) {
	jobs := []func(context.Context){
		func(ctx context.Context) { hubs_.FeedCapabilities(ctx, bus, caps) },
		func(ctx context.Context) { series.WatchMissing(ctx, bus, logger) },
		func(ctx context.Context) { media.WatchAdsAfterRecording(ctx, bus, logger) },
		media.WarmIndex,
		func(ctx context.Context) { admin.WatchServices(ctx, bus, logger) },
		func(ctx context.Context) { admin.WatchPackages(ctx, bus, logger) },
		func(ctx context.Context) { admin.WatchSelfUpdate(ctx, bus, logger) },
		func(ctx context.Context) { apps.WatchApps(ctx, bus, logger) },
		func(ctx context.Context) { apps.AutostartOnBoot(ctx, logger) },
		func(ctx context.Context) { apps.WatchContainers(ctx, bus, logger) },
	}
	// The old Plex and Jellyfin hubs no longer sync in the background: the
	// library hub reads the servers; the old routes answer from what they
	// last cached until they are removed.
	if len(libraryHub.Instances.Drivers) > 0 {
		jobs = append(jobs, libraryHub.Watch)
	}
	jobs = append(jobs, func(ctx context.Context) { libraryHub.WatchRequests(ctx, bus, logger) })
	jobs = append(jobs, func(ctx context.Context) { libraryHub.WatchBoxes(ctx) })
	if n != nil {
		jobs = append(jobs, n.Run)
	}
	return jobs
}

// recordingBlocker holds the job queue while a timer records. When the
// timer list can't be read, it holds too: better a late job than one that
// competes with a recording nobody could see.
func recordingBlocker(wc webcontrol.Client) jobs.Blocker {
	return func(ctx context.Context) string {
		timers, err := wc.TimerList(ctx)
		if err != nil {
			return "boxUnreachable"
		}
		for _, t := range timers {
			// Like MediaHub's "in use": a zap timer or a switched-off one
			// records nothing.
			if t.State == webcontrol.TimerRunning && !t.Disabled && !t.JustPlay {
				return "recording"
			}
		}
		return ""
	}
}

// adScanOpener picks where ad detection gets its frames: synthetic ones in
// mock mode (the mock box's recordings hold no video), else the system
// FFmpeg at low priority; nil without FFmpeg (the feature is unavailable).
func adScanOpener(o Options) adscan.Opener {
	if o.Mock {
		return adscan.Synthetic{}
	}
	if o.LookPath == nil {
		return nil
	}
	bin, err := o.LookPath("ffmpeg")
	if err != nil {
		return nil
	}
	var prefix []string
	if nice, err := o.LookPath("nice"); err == nil {
		prefix = append(prefix, nice, "-n", "19")
	}
	if ionice, err := o.LookPath("ionice"); err == nil {
		prefix = append(prefix, ionice, "-c3")
	}
	return adscan.FFmpeg{Path: bin, Prefix: prefix}
}

// mediaProber reads what is inside a file for its details: synthetic in mock
// mode, else ffprobe when the box has it, else what ffmpeg prints, at low
// priority; nil without either.
func mediaProber(o Options) mediainfo.Prober {
	if o.Mock {
		return mediainfo.Mock{}
	}
	if o.LookPath == nil {
		return nil
	}
	var prefix []string
	if nice, err := o.LookPath("nice"); err == nil {
		prefix = append(prefix, nice, "-n", "19")
	}
	if ionice, err := o.LookPath("ionice"); err == nil {
		prefix = append(prefix, ionice, "-c3")
	}
	if bin, err := o.LookPath("ffprobe"); err == nil {
		return mediainfo.FFprobe{Path: bin, Prefix: prefix}
	}
	if bin, err := o.LookPath("ffmpeg"); err == nil {
		return mediainfo.FFmpegText{Path: bin, Prefix: prefix}
	}
	return nil
}

// trimCutter is adScanOpener's counterpart for cutting: a stand-in that
// writes into the mock FS in mock mode, else the system FFmpeg.
func trimCutter(o Options) trim.Cutter {
	if o.Mock {
		return trim.Mock{FS: o.RecordingsFS}
	}
	ff, ok := adScanOpener(o).(adscan.FFmpeg)
	if !ok {
		return nil
	}
	return trim.FFmpeg{Path: ff.Path, Prefix: ff.Prefix, Probe: ff}
}

// notificationRetention is how long an inbox entry is kept: a bell that lists
// the last twenty does not need a year, and the table would only grow.
const notificationRetention = 90 * 24 * time.Hour

// pruneNotifications deletes inbox entries past their retention, daily.
func pruneNotifications(ctx context.Context, st *store.Store, logger *slog.Logger) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if _, err := st.PruneNotifications(ctx, time.Now().Add(-notificationRetention)); err != nil && ctx.Err() == nil {
			logger.Error("pruning the notifications failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// pruneCalls deletes call-log entries past their retention, hourly.
func pruneCalls(ctx context.Context, st *store.Store, logger *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if _, err := st.PruneCalls(ctx); err != nil && ctx.Err() == nil {
			logger.Error("pruning the call log failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// removeOldPictureCaches deletes the picture directories of the old Plex and
// Jellyfin hubs: the library hub's one cache (cache/library) replaces them,
// and what they held is only a copy of what the servers have.
func removeOldPictureCaches(dataDir string) {
	for _, old := range []string{"plex", "jellyfin"} {
		_ = os.RemoveAll(filepath.Join(dataDir, "cache", old))
	}
}
