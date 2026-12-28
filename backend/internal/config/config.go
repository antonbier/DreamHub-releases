// Package config loads DreamHub's runtime configuration from the environment.
package config

import (
	"os"
	"strings"
)

// Mode selects which WebControl backend the webcontrol client talks to.
type Mode string

const (
	// ModeLive talks to a real device's WebControl API.
	ModeLive Mode = "live"
	// ModeMock talks to the built-in mock WebControl server, matching the
	// schemas documented in ARCHITECTURE.md. See PRINCIPLES.md, "Mock-first
	// development" — this is what makes DreamHub buildable and testable
	// without a reachable physical device.
	ModeMock Mode = "mock"
)

// Config holds everything read from the environment at startup.
type Config struct {
	// Mode is ModeLive or ModeMock. Defaults to ModeLive on a box (where
	// /etc/enigma2 exists) and ModeMock elsewhere, so the backend is
	// runnable out of the box without a device.
	Mode Mode

	// ListenAddr is the address the API server binds to.
	ListenAddr string

	// TLSAddr is where the HTTPS listener binds (docs/PLAN_LIVE_TV.md, L5);
	// "" switches HTTPS off. The certificates come from the box's own CA.
	TLSAddr string
	// TLSNames are further names the box is opened under (a router's name
	// for it), for the certificate; only names under .local, .lan,
	// .home.arpa and .fritz.box can be vouched for.
	TLSNames []string

	// Container: DreamHub runs as the container image (DREAMHUB_FLAVOR=docker,
	// set in the image; docs/archive/PLAN_UNRAID.md). It does not update itself, has
	// no AppsHub Docker tab and no setup of Docker, and reads the addresses a
	// browser is opened with from DREAMHUB_TLS_NAMES (the container cannot
	// see its host's address).
	Container bool

	// AllowedHosts are further Host names always accepted, e.g. the name of
	// a reverse proxy (DREAMHUB_ALLOWED_HOSTS, comma-separated); the same as
	// the setting network.allowedHosts, for a start without the web UI.
	AllowedHosts []string

	// WebControlURLSet: DREAMHUB_WEBCONTROL_URL is set. In the container
	// the box's address is asked in the setup assistant when it is not.
	WebControlURLSet bool

	// TunerAddr is where a feed's network tuner on its own port listens
	// (docs/archive/PLAN_FEEDS.md, X6), only while a feed switches it on; "" (off)
	// never opens it.
	TunerAddr string

	// WebControlURL is the base URL of the WebControl API to call in
	// ModeLive. Ignored in ModeMock.
	WebControlURL string

	// DataDir is where DreamHub's own persistent state (SQLite database)
	// lives. On a real device this is /data/dreamhub — see PRINCIPLES.md,
	// "Data storage: one SQLite file, on /data". In mock mode it defaults to
	// a local directory so development works on any machine.
	DataDir string

	// EnableDeviceWrites allows write operations against a real box (e.g.
	// creating timers). On by default since the timer write endpoints were
	// verified live on the reference device (ARCHITECTURE.md, "Timer write
	// endpoints"); DREAMHUB_ENABLE_DEVICE_WRITES=0 switches them off, e.g.
	// for a read-only trial run. Every write still goes through
	// preview-and-confirm. Has no effect in mock mode, where writes always
	// work.
	EnableDeviceWrites bool

	// TVWizard keeps the TV's first-start wizard and the pairing of a phone on (the default).
	// DREAMHUB_TV_WIZARD=0 turns both off on the server: no wizard steps (also when reopened), the pairing routes
	// answer 404 and the plugin hides its "Set up this TV again" entry; the plain QR code of the start page stays.
	TVWizard bool
}

// Load reads configuration from the environment, applying defaults for
// anything not set. Auth is not configured here: it lives in the settings
// store and is changed through the settings API/UI.
func Load() Config {
	mode := Mode(getEnv("DREAMHUB_MODE", string(defaultMode())))
	defaultDataDir := "/data/dreamhub"
	if mode == ModeMock {
		defaultDataDir = "./.dreamhub-data"
	}
	return Config{
		Mode:             mode,
		ListenAddr:       getEnv("DREAMHUB_LISTEN_ADDR", ":8765"),
		TLSAddr:          tlsAddr(getEnv("DREAMHUB_TLS_ADDR", ":8766")),
		TLSNames:         splitList(os.Getenv("DREAMHUB_TLS_NAMES")),
		AllowedHosts:     splitList(os.Getenv("DREAMHUB_ALLOWED_HOSTS")),
		WebControlURLSet: strings.TrimSpace(os.Getenv("DREAMHUB_WEBCONTROL_URL")) != "",
		Container:        strings.EqualFold(strings.TrimSpace(os.Getenv("DREAMHUB_FLAVOR")), "docker"),
		TunerAddr:        tlsAddr(getEnv("DREAMHUB_TUNER_ADDR", ":8767")),
		WebControlURL:    getEnv("DREAMHUB_WEBCONTROL_URL", "http://127.0.0.1"),
		DataDir:          getEnv("DREAMHUB_DATA_DIR", defaultDataDir),

		EnableDeviceWrites: getEnv("DREAMHUB_ENABLE_DEVICE_WRITES", "1") != "0",
		TVWizard:           getEnv("DREAMHUB_TV_WIZARD", "1") != "0",
	}
}

// defaultMode is live on a box (enigma2's configuration directory exists)
// and mock anywhere else, so a manual start on the box does not silently run
// on demo data; the packaged service sets DREAMHUB_MODE=live explicitly.
func defaultMode() Mode {
	if fi, err := os.Stat("/etc/enigma2"); err == nil && fi.IsDir() {
		return ModeLive
	}
	return ModeMock
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// tlsAddr: "off" (or "0", "no") switches the HTTPS listener off.
func tlsAddr(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "no", "false":
		return ""
	}
	return v
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
