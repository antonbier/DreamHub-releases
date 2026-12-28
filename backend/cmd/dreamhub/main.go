// Command dreamhub is DreamHub's backend: a single static binary serving
// the /api/v1 REST API (and, later, the embedded web frontend — see
// ROADMAP.md, Foundation). See ARCHITECTURE.md for why a static Go binary
// over systemd is the right shape for this platform, and PRINCIPLES.md for
// the resource budget this is built to respect.
package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/autotimer"
	atmock "github.com/antonbier/DreamHub/backend/internal/autotimer/mock"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"github.com/antonbier/DreamHub/backend/internal/dockerd"
	dockermock "github.com/antonbier/DreamHub/backend/internal/dockerd/mock"
	"github.com/antonbier/DreamHub/backend/internal/dockerhub"
	dockerhubmock "github.com/antonbier/DreamHub/backend/internal/dockerhub/mock"
	"github.com/antonbier/DreamHub/backend/internal/dockersetup"
	dockersetupmock "github.com/antonbier/DreamHub/backend/internal/dockersetup/mock"
	"github.com/antonbier/DreamHub/backend/internal/fanart"
	fanartmock "github.com/antonbier/DreamHub/backend/internal/fanart/mock"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	jellyfinmock "github.com/antonbier/DreamHub/backend/internal/jellyfin/mock"
	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
	jellyseerrmock "github.com/antonbier/DreamHub/backend/internal/jellyseerr/mock"
	"github.com/antonbier/DreamHub/backend/internal/logosearch"
	logosearchmock "github.com/antonbier/DreamHub/backend/internal/logosearch/mock"
	"github.com/antonbier/DreamHub/backend/internal/meminfo"
	meminfomock "github.com/antonbier/DreamHub/backend/internal/meminfo/mock"
	"github.com/antonbier/DreamHub/backend/internal/omdb"
	omdbmock "github.com/antonbier/DreamHub/backend/internal/omdb/mock"
	"github.com/antonbier/DreamHub/backend/internal/peer"
	peermock "github.com/antonbier/DreamHub/backend/internal/peer/mock"
	"github.com/antonbier/DreamHub/backend/internal/plex"
	plexmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/push"
	pushmock "github.com/antonbier/DreamHub/backend/internal/push/mock"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
	selfupdatemock "github.com/antonbier/DreamHub/backend/internal/selfupdate/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	tmdbmock "github.com/antonbier/DreamHub/backend/internal/tmdb/mock"
	"github.com/antonbier/DreamHub/backend/internal/tvmaze"
	tvmazemock "github.com/antonbier/DreamHub/backend/internal/tvmaze/mock"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	aimock "github.com/antonbier/DreamHub/backend/internal/ai/mock"
	"github.com/antonbier/DreamHub/backend/internal/api"
	"github.com/antonbier/DreamHub/backend/internal/app"
	"github.com/antonbier/DreamHub/backend/internal/apt"
	aptmock "github.com/antonbier/DreamHub/backend/internal/apt/mock"
	"github.com/antonbier/DreamHub/backend/internal/config"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/journald"
	jmock "github.com/antonbier/DreamHub/backend/internal/journald/mock"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/logging"
	"github.com/antonbier/DreamHub/backend/internal/scripts"
	scriptsmock "github.com/antonbier/DreamHub/backend/internal/scripts/mock"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	srmock "github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
	"github.com/antonbier/DreamHub/backend/internal/systemd"
	sdmock "github.com/antonbier/DreamHub/backend/internal/systemd/mock"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
	"github.com/antonbier/DreamHub/backend/internal/webui"
)

func main() {
	// `dreamhub reset-auth`, `reset-pin`, `help` (cli.go); any other argument starts the service as ever.
	if isCLICommand(os.Args[1:]) {
		_, code := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, cliEnvFromSystem())
		os.Exit(code)
	}
	level := logging.NewLevel(nil)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level.Leveler(),
		// journald already stamps every line; a second timestamp only makes it long.
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	if err := run(logger, level); err != nil {
		logger.Error("dreamhub stopped", "error", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(logger *slog.Logger, level *logging.Level) error {
	restrictFileModes()
	cfg := config.Load()

	// Bind the port before anything else is opened: a taken port must stop
	// the start before the database is migrated and the background jobs run
	// (they used to race the shutdown and log "database is closed").
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w — another program uses this port. "+
			"Set a free one with DREAMHUB_LISTEN_ADDR=:<port> in /etc/default/dreamhub "+
			"(on a DM900/DM920 port 8080 belongs to the stream server), then restart the dreamhub service", cfg.ListenAddr, err)
	}
	defer ln.Close()

	var wc webcontrol.Client
	// boxFactory builds the connections of a further box from its saved
	// row (docs/MULTIDEVICE_PLAN.md); set per mode below.
	var boxFactory func(store.Box) (boxes.Clients, error)
	var sr serienrecorder.Client
	var aiClient ai.Client
	var at autotimer.Client
	var recFS recfs.FS
	var iptvFetcher *iptv.Fetcher // nil: the defaults
	var tmdbClient tmdb.Client
	var tvmazeClient tvmaze.Client
	var omdbClient omdb.Client
	var fanartClient fanart.Client
	var pushClient push.Client
	var plexClient plex.Client
	var jellyfinClient jellyfin.Client
	var jellyseerrClient jellyseerr.Client
	var streamBase string
	var peerClient peer.Client
	var dmiReader *dmi.Reader
	var logs journald.Reader
	var services systemd.Manager
	var scriptRunner scripts.Runner
	var packages apt.Lister
	var selfUpdater selfupdate.Updater
	var dockerHub dockerhub.Client
	var logoSearch logosearch.Source
	var dockerClient dockerd.Client
	var appsStorageRoot, backupDir string
	// Which host paths a container may mount (internal/dockerd): /media,
	// and never DreamHub's own data directory. The helper enforces the same
	// rules with its own copy of this setting.
	mountPolicy := dockerd.DefaultPolicy()
	if v := os.Getenv("DREAMHUB_HELPER_MOUNT_BASES"); v != "" {
		mountPolicy.Bases = filepath.SplitList(v)
	}
	mountPolicy.Protected = []string{cfg.DataDir}
	var dockerSetup dockersetup.Setup
	var memReader meminfo.Reader
	switch cfg.Mode {
	case config.ModeLive:
		c := webcontrol.NewHTTPClient(cfg.WebControlURL)
		c.AllowWrites = cfg.EnableDeviceWrites
		wc = c
		// SerienRecorder's API lives on the same device, same host/port,
		// just a different path (ARCHITECTURE.md, issue #10).
		sr = serienrecorder.NewHTTPClient(cfg.WebControlURL)
		at = autotimer.NewHTTPClient(cfg.WebControlURL)
		boxFactory = func(b store.Box) (boxes.Clients, error) {
			creds := func() (string, string) { return b.Username, b.Password }
			w := webcontrol.NewHTTPClient(b.URL)
			w.AllowWrites, w.Credentials = cfg.EnableDeviceWrites, creds
			s := serienrecorder.NewHTTPClient(b.URL)
			s.Credentials = creds
			a := autotimer.NewHTTPClient(b.URL)
			a.Credentials = creds
			return boxes.Clients{WC: w, Series: s, AutoTimer: a}, nil
		}
		// The real file system. MediaHub only offers file operations when
		// the box's recording folders actually exist on it, i.e. when
		// DreamHub runs on the box (recfs.Available).
		recFS = recfs.OS{}
		// The AI provider is a separate, unrelated external service (not on
		// the device), but follows the same single mock/live switch as
		// everything else, per PRINCIPLES.md's "Mock-first development".
		// It still won't be called without a real API key configured in
		// Settings (connector.OpenAI's Check, and ai.NewChat's
		// ErrNotConfigured).
		aiClient = &ai.TaskClient{}
		tmdbClient = tmdb.NewHTTPClient()
		tvmazeClient = tvmaze.NewHTTPClient()
		omdbClient = omdb.NewHTTPClient()
		fh := fanart.NewHTTPClient()
		fh.Logger = logger
		fanartClient = fh
		pushClient = push.NewHTTPClient()
		peerClient = peer.NewHTTPClient()
		plexClient = plex.NewHTTPClient(api.Version)
		jellyfinClient = jellyfin.NewHTTPClient(api.Version)
		jellyseerrClient = jellyseerr.NewHTTPClient()
		// The box's media player reaches DreamHub on the same machine —
		// only when DreamHub runs on the box (its enigma2 config is here).
		if _, err := os.Stat("/etc/enigma2"); err == nil {
			streamBase = "http://127.0.0.1:" + listenPort(cfg.ListenAddr)
		}
		dmiReader = &dmi.Reader{}
		logs = journald.Exec{}
		services = systemd.Exec{}
		scriptRunner = scripts.Exec{}
		packages = apt.Exec{}
		// The container image only looks for a newer release; the host pulls
		// the next image (docs/archive/PLAN_UNRAID.md).
		selfUpdater = &selfupdate.Exec{Dir: filepath.Join(cfg.DataDir, "update"), Container: cfg.Container}
		dockerHub = dockerhub.NewHTTPClient()
		logoSearch = &logosearch.HTTP{}
		// The helper is off by default (docs/APPSHUB_PLAN.md, App2's own
		// "not yet wired into anything the box runs" gap) — its address
		// is only reachable, not guaranteed to have a process answering;
		// AppsHub's own calls degrade to ErrUnavailable exactly like any
		// other connector when nothing is listening there yet.
		dockerClient = dockerd.HTTPClient{BaseURL: envOr("DREAMHUB_DOCKERD_HELPER_ADDR", "http://127.0.0.1:8090")}
		dockerSetup = dockersetup.Exec{}
		if cfg.Container {
			// The box's Docker is not this host's: no helper, no setup, so
			// AppsHub's Docker tab has nothing to show (and the web UI hides it).
			dockerClient, dockerSetup = nil, nil
		}
		appsStorageRoot = envOr("DREAMHUB_APPS_STORAGE_ROOT", "/media/hdd/dreamhub-apps")
		backupDir = envOr("DREAMHUB_BACKUP_DIR", "/media/hdd/dreamhub-backups")
		memReader = meminfo.Exec{}
		logger.Info("webcontrol client mode", "mode", "live", "url", redactedURL(cfg.WebControlURL), "deviceWrites", cfg.EnableDeviceWrites)
	default:
		// DREAMHUB_MOCK_DATE (YYYY-MM-DD) moves the fixture evening to a
		// real day, for working in the browser on today's evening, or on
		// a day the clocks change (mock.SetDay must run before mock.New).
		var dayShift time.Duration
		if s := os.Getenv("DREAMHUB_MOCK_DATE"); s != "" {
			if day, err := time.Parse("2006-01-02", s); err == nil {
				before := mock.Evening
				mock.SetDay(day)
				dayShift = mock.Evening.Sub(before)
			} else {
				logger.Warn("DREAMHUB_MOCK_DATE ignored, not YYYY-MM-DD", "value", s)
			}
		}
		m := mock.New()
		if dayShift != 0 {
			// The fixture evening moved to a real day, so "now" should
			// follow the wall clock too, not stay pinned at 21:10.
			m.Now = time.Now
		}
		// A real MPEG-TS file to "stream live" in mock mode (StreamHub);
		// none ships with the repository.
		m.StreamFile = os.Getenv("DREAMHUB_MOCK_STREAM")
		// …and the same file as a recording, to try playing one.
		if b, err := os.ReadFile(m.StreamFile); m.StreamFile != "" && err == nil {
			m.FS.Put(mock.Root+"20260923 2015 - ZDF HD - Stream sample.ts", string(b))
		}
		// DREAMHUB_MOCK_CHAOS makes the mock box behave like a busy real
		// one ("slow") or an unreliable one ("flaky"); see chaos.go for
		// why that catches bugs an instant mock never would.
		switch os.Getenv("DREAMHUB_MOCK_CHAOS") {
		case "slow":
			m.Chaos = mock.Slow()
		case "flaky":
			m.Chaos = mock.Flaky()
		}
		// DREAMHUB_MOCK_RECORDING=1 starts the mock box with a recording
		// already running, like the real reference box right now.
		if os.Getenv("DREAMHUB_MOCK_RECORDING") == "1" {
			m.RecordNow(time.Now())
		}
		// DREAMHUB_MOCK_DEMO=1 adds invented recordings in series folders and
		// a full day of guide, for the website's screenshots (mock/demo.go).
		if os.Getenv("DREAMHUB_MOCK_DEMO") == "1" {
			m.AddDemoData()
		}
		// DREAMHUB_MOCK_BIGDATA=1 adds a large made-up IPTV catalogue (two
		// Netcast playlists and a week of guide) for trying the channel
		// screens at real size; the guide is served from this process, so
		// the guide loader may reach loopback.
		if os.Getenv("DREAMHUB_MOCK_BIGDATA") == "1" {
			if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
				go http.Serve(ln, mock.BigHandler())
				m.AddBigData("http://" + ln.Addr().String() + "/guide.xml.gz")
				iptvFetcher = &iptv.Fetcher{AllowLoopback: true}
			} else {
				logger.Warn("DREAMHUB_MOCK_BIGDATA ignored, no local port", "error", err)
			}
		}
		wc = m
		recFS = m.FS
		// DREAMHUB_MOCK_LOCATIONS (test only, enigma2-plugin/tests/integration): a
		// ':'-separated list of absolute directories on the real disk. The mock box
		// then reports them as its recording locations and MediaHub works on the
		// real disk (recfs.OS) instead of the in-memory tree. Unset: unchanged.
		if v := os.Getenv("DREAMHUB_MOCK_LOCATIONS"); v != "" {
			for _, l := range strings.Split(v, ":") {
				if l = strings.TrimSpace(l); l != "" {
					m.Locs = append(m.Locs, strings.TrimSuffix(l, "/")+"/")
				}
			}
			recFS = recfs.OS{}
		}
		// DREAMHUB_MOCK_PLAYLOG (test only): a file the mock player appends every
		// movie it is told to play to, "<service reference>\t<start ms>".
		m.PlayLog = os.Getenv("DREAMHUB_MOCK_PLAYLOG")
		// DREAMHUB_MOCK_SR=absent simulates a box without SerienRecorder
		// installed, for testing the "plugin not there" path.
		if os.Getenv("DREAMHUB_MOCK_SR") == "absent" {
			sr = srmock.Absent{}
		} else {
			sr = &srmock.Client{Shift: int64(dayShift.Seconds()), Demo: os.Getenv("DREAMHUB_MOCK_DEMO") == "1"}
		}
		at = atmock.New()
		// A further box in mock mode is the second mock box (other fixtures).
		boxFactory = func(store.Box) (boxes.Clients, error) {
			return boxes.Clients{WC: mock.NewSecond(), Series: &srmock.Client{}, AutoTimer: atmock.New()}, nil
		}
		aiClient = aimock.New()
		tmdbClient = tmdbmock.New()
		tvmazeClient = tvmazemock.New()
		omdbClient = omdbmock.New()
		fanartClient = fanartmock.New()
		pushClient = pushmock.New()
		// The pairing code of the mock "other box" is peermock.Code.
		peerClient = peermock.New()
		plexClient = plexmock.New()
		jellyfinClient = jellyfinmock.New()
		jellyseerrClient = jellyseerrmock.New()
		// The mock box "plays" whatever it's given.
		streamBase = "http://127.0.0.1:" + listenPort(cfg.ListenAddr)
		logs = jmock.New()
		services = sdmock.New()
		scriptRunner = &scriptsmock.Runner{}
		packages = aptmock.New()
		selfUpdater = &selfupdatemock.Updater{}
		dockerHub = dockerhubmock.Client{}
		logoSearch = logosearchmock.Source{}
		// The mock helper checks the same rules; the mock storage root lives
		// under /tmp, so /tmp is a base here (and only here).
		mountPolicy.Bases = []string{"/media", "/tmp"}
		rawDocker := dockermock.New()
		rawDocker.Policy = mountPolicy
		// Docker is set up by default, and "Uninstall Docker" takes it away
		// (the helper then answers as unreachable, like on a real box).
		ready := dockersetupmock.Ready()
		dockerSetup = ready
		dockerClient = dockersetupmock.Gate(rawDocker, ready)
		// DREAMHUB_MOCK_DOCKER=absent: a box without Docker (like the
		// reference box) — the helper answers only once "Set up Docker"
		// has run.
		if os.Getenv("DREAMHUB_MOCK_DOCKER") == "absent" {
			s := dockersetupmock.New()
			dockerSetup = s
			dockerClient = dockersetupmock.Gate(rawDocker, s)
		}
		appsStorageRoot = "/tmp/dreamhub-mock-apps"
		backupDir = "/tmp/dreamhub-mock-backups"
		memReader = meminfomock.New()
		logger.Info("webcontrol client mode", "mode", "mock")
	}

	// HTTPS (L5): a second listener next to the plain one, with a certificate
	// from the box's own CA. Off with DREAMHUB_TLS_ADDR=off.
	var tlsHolder *localca.Holder
	if cfg.TLSAddr != "" {
		tlsHolder = &localca.Holder{Port: listenPort(cfg.TLSAddr)}
	}
	a, err := app.New(context.Background(), app.Options{
		TLS:          tlsHolder,
		DataDir:      cfg.DataDir,
		IPTV:         iptvFetcher,
		WebControl:   wc,
		BoxFactory:   boxFactory,
		Series:       sr,
		AutoTimer:    at,
		TMDB:         tmdbClient,
		TVmaze:       tvmazeClient,
		OMDb:         omdbClient,
		Fanart:       fanartClient,
		Push:         pushClient,
		Plex:         plexClient,
		Jellyfin:     jellyfinClient,
		Jellyseerr:   jellyseerrClient,
		StreamBase:   streamBase,
		StreamPort:   listenPort(cfg.ListenAddr),
		TunerAddr:    cfg.TunerAddr,
		Peer:         peerClient,
		DMI:          dmiReader,
		RecordingsFS: recFS,
		// Same switch as WebControl writes; mock mode always writes.
		ReadOnlyFiles:   cfg.Mode == config.ModeLive && !cfg.EnableDeviceWrites,
		NoTVWizard:      !cfg.TVWizard,
		AI:              aiClient,
		Logs:            logs,
		Systemd:         services,
		Scripts:         scriptRunner,
		Apt:             packages,
		SelfUpdate:      selfUpdater,
		DockerHub:       dockerHub,
		LogoSearch:      logoSearch,
		Docker:          dockerClient,
		Mem:             memReader,
		AppsStorageRoot: appsStorageRoot,
		BackupDir:       backupDir,
		AppsMountPolicy: &mountPolicy,
		DockerSetup:     dockerSetup,
		Mock:            cfg.Mode == config.ModeMock,
		Container:       cfg.Container,
		AllowedHosts:    cfg.AllowedHosts,
		LANAddress:      lanAddress(cfg),
		ContainerBoxURL: containerBoxURL(cfg),
		LookPath:        exec.LookPath,
		Logger:          logger,
		Level:           level,
		WebUI:           webui.Handler(),
	})
	if err != nil {
		return err
	}
	defer a.Store.Close()

	// The box login lives in settings, which only exist once the app is
	// built — so the live clients get it late, per request.
	if c, ok := wc.(*webcontrol.HTTPClient); ok {
		c.Credentials = a.BoxCredentials
	}
	if c, ok := sr.(*serienrecorder.HTTPClient); ok {
		c.Credentials = a.BoxCredentials
	}
	if c, ok := at.(*autotimer.HTTPClient); ok {
		c.Credentials = a.BoxCredentials
	}

	go a.Poller.Run(context.Background())
	for _, job := range a.Background {
		go job(context.Background())
	}

	hostname, _ := os.Hostname()
	logger.Info("dreamhub starting", "version", api.Version, "addr", cfg.ListenAddr, "dataDir", cfg.DataDir,
		"hostname", hostname, "lanAddrs", lanAddrs())

	// No WriteTimeout: the event, log and live-TV streams are long-lived.
	// ReadHeaderTimeout keeps a client that never finishes its request from
	// holding a socket on a small box.
	srv := &http.Server{Handler: a.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	serveErr := make(chan error, 1)
	// The plain port answers HTTPS too (https://<box>:8765), once the
	// box's authority is there; the HTTPS port stays as it is.
	go func() { serveErr <- srv.Serve(localca.SniffListener(ln, tlsHolder)) }()
	var tlsSrv *http.Server
	if tlsHolder != nil {
		tlsSrv = &http.Server{Handler: a.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
		go serveTLS(logger, cfg, tlsHolder, tlsSrv, hostname)
	}
	select {
	case err := <-serveErr:
		return err
	case <-stop:
	}
	// A restart must not cut a plan being applied in half: finish the requests
	// in flight (streams are not waited for beyond the limit).
	logger.Info("dreamhub stopping")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if tlsSrv != nil {
		_ = tlsSrv.Shutdown(ctx)
	}
	if err := srv.Shutdown(ctx); err != nil {
		srv.Close()
	}
	return nil
}

// serveTLS runs the HTTPS listener. A box that has just started may not have
// its clock yet, and a certificate made then would be wrong for every
// device, so it waits for a plausible time. A failure here never stops the
// plain port.
func serveTLS(logger *slog.Logger, cfg config.Config, holder *localca.Holder, srv *http.Server, hostname string) {
	var auth *localca.Authority
	if left := localca.Unvouchable(cfg.TLSNames); len(left) > 0 {
		logger.Warn("DREAMHUB_TLS_NAMES: left out of the certificate (the authority only vouches for home addresses and names under .local, .lan, .home.arpa and .fritz.box)", "entries", left)
	}
	for {
		var err error
		auth, err = localca.Open(localca.Options{Dir: filepath.Join(cfg.DataDir, "tls"), Hostname: hostname, ExtraNames: cfg.TLSNames})
		if err == nil {
			break
		}
		if errors.Is(err, localca.ErrClockNotSet) {
			logger.Warn("https waits for the clock", "error", err)
			time.Sleep(30 * time.Second)
			continue
		}
		logger.Error("https is off: no certificate", "error", err)
		return
	}
	ln, err := net.Listen("tcp", cfg.TLSAddr)
	if err != nil {
		logger.Error("https is off: cannot listen", "addr", cfg.TLSAddr, "error", err)
		return
	}
	holder.Set(auth)
	srv.TLSConfig = auth.TLSConfig()
	logger.Info("https listening", "addr", cfg.TLSAddr, "caFingerprint", auth.Info().Fingerprint)
	if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("https stopped", "error", err)
	}
}

// listenPort is the port of a listen address (":8765", "0.0.0.0:8765").
func listenPort(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil && port != "" {
		return port
	}
	return "8765"
}

// lanAddrs lists the box's non-loopback IPv4/IPv6 addresses for the start-up
// line, so "which address should I open?" is answered in the log.
func lanAddrs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// containerBoxURL is DREAMHUB_WEBCONTROL_URL as the container reads it: the
// box's address, or "" when unset (the setup assistant asks for it then).
func containerBoxURL(cfg config.Config) string {
	if !cfg.Container || !cfg.WebControlURLSet {
		return ""
	}
	return cfg.WebControlURL
}

// lanAddress is the address a media server in the home network reaches this
// DreamHub on. In a container the kernel only knows the bridge address, so
// DREAMHUB_LAN_ADDRESS (host:port) has to name it there.
func lanAddress(cfg config.Config) string {
	if v := strings.TrimSpace(os.Getenv("DREAMHUB_LAN_ADDRESS")); v != "" {
		return v
	}
	if cfg.Container {
		return ""
	}
	return api.LANHostPort(cfg.ListenAddr)
}
