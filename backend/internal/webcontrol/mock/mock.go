// Package mock implements webcontrol.Client against fixture data instead of
// a real device, so the rest of DreamHub is buildable and testable without
// a reachable Dreambox. See PRINCIPLES.md, "Mock-first development", and
// ROADMAP.md, Foundation.
//
// Device info and the recording are taken directly from the live responses
// recorded in ARCHITECTURE.md. The two timers are the example evening used
// in the design mockup (docs/design/): "Inselherz International" and
// an overlapping "The Rookie" — a real conflict on a single-tuner box.
package mock

import (
	"context"
	"fmt"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Client is a webcontrol.Client backed by in-memory fixture data. Timers
// are stateful, so AddTimer is visible in later TimerList calls, and the
// recordings live in FS — the same in-memory file system MediaHub's file
// operations work on in mock mode, so a rename shows up in the next
// listing exactly as on a real box (ARCHITECTURE.md, #11).
type Client struct {
	mu     sync.Mutex
	timers []webcontrol.Timer
	// scanned are channels added by AddChannel.
	scanned []webcontrol.Service
	// RecordingLengths gives recordings of the file-system movie list a
	// length ("103:16"), by their path.
	RecordingLengths map[string]string
	// NoBouquetEditor plays a box without the BouquetEditor plugin.
	NoBouquetEditor bool
	// NoBoxSettings plays a box that cannot list its setup menus (a
	// Dreambox, until the TV plugin does).
	NoBoxSettings bool
	// Files are the box's small files by path (boxfiles.go); nil means the
	// sample Netcast sources. NoBoxFiles plays a box that serves no file;
	// NoFileListing one that serves files but cannot list a directory.
	Files         map[string][]byte
	NoBoxFiles    bool
	NoFileListing bool
	ReadOnlyFiles bool
	CorruptWrites bool
	// FailReadsAfterWrite: after a write of a file (not its backup copy) that
	// many reads fail, as a box that times out right after the write;
	// OnWriteBoxFile is called at the start of every write.
	FailReadsAfterWrite int
	failReads           int
	OnWriteBoxFile      func(path string)
	// OldSettingsPlugin plays a Dreambox whose DreamHub plugin has no
	// settings route yet.
	OldSettingsPlugin bool
	// ReadOnlySettings plays a box whose settings can be read but not changed
	// (a Dreambox, until the TV plugin has a set route); FailSetting makes
	// setting that path fail, IgnoreSetting makes the box accept it without
	// changing it; SettingSets records every set, in order.
	ReadOnlySettings bool
	// GUIRestarts counts RestartGUI calls.
	GUIRestarts   int
	FailSetting   string
	IgnoreSetting string
	SettingSets   []string
	settingValues map[string]any
	// FailEditor makes that BouquetEditor operation ("moveservice", …) fail;
	// Restores counts restores (bouqueteditor.go).
	FailEditor string
	Restores   int
	// ParentalOff plays a box whose parental control is not set up (no PIN,
	// an empty blacklist); FailLockRef makes locking
	// that one channel fail (bouqueteditor.go, ToggleLock).
	ParentalOff bool
	FailLockRef string
	// FailLocksAfter: once that many lock toggles have gone through, every
	// further one is refused (0 = off); lockToggles counts them.
	FailLocksAfter int
	lockToggles    int
	// Editable copies of the bouquet lists and bouquets, made on the first
	// change (bouqueteditor.go), and the backups.
	tvBouquets, radioBouquets []webcontrol.Service
	entries                   map[string][]webcontrol.Service
	backups                   map[string]editorState
	markers                   int
	// FS holds the recordings (see Root).
	FS *recfs.Mem
	// Locs, when set, are the recording locations Locations answers instead
	// of Root (test hook DREAMHUB_MOCK_LOCATIONS, see cmd/dreamhub).
	Locs []string
	// PlayLog, when set, is a file every PlayMovie appends a line to
	// ("<service reference>\t<start ms>"): the player sink a test can read
	// (test hook DREAMHUB_MOCK_PLAYLOG, see cmd/dreamhub).
	PlayLog string
	// Playing is what /web/getcurrent reports; a recording's reference
	// ("1:0:0:0:0:0:0:0:0:0:/path.ts") marks that file as in use.
	Playing string
	// Standby is what InStandby reports (ControlHub).
	Standby bool
	// StreamFile is the MPEG-TS file LiveStream plays (stream.go); empty:
	// no live streams. LastStreamed is the last service asked for.
	StreamFile   string
	LastStreamed string
	// Now is the mock's clock for EPGNowNext; nil = the fixture evening.
	Now func() time.Time
	// LastZapped and LastKey record the most recent ControlHub action, for
	// tests to assert on.
	LastZapped  string
	LastKey     int
	LastMessage string
	// MoviePlayer: the last play went to the movie player (PlayMovie), not
	// a plain zap.
	MoviePlayer bool
	// LastPlayStartMs is the resume position the last PlayMovie call asked
	// the plugin to seek to (0: played from the start).
	LastPlayStartMs int64
	// Chaos, when set, makes calls slow and sometimes fail (chaos.go).
	Chaos   *Chaos
	chaosMu sync.RWMutex // SetChaos and disturb: a test may switch the chaos on while a background job calls the mock
	// fx replaces the reference box's fixtures (second.go); nil: reference.
	fx *fixture
	// demoEPG and demoSizes hold the demo data (demo.go); empty by default.
	demoEPG   []webcontrol.EPGEvent
	demoSizes map[string]int64
	// demoTuners: the demo box has a second tuner, so its timers show no conflict.
	demoTuners bool
	// demoClean: the demo shows invented channel names and titles and no disk model (demo.go).
	demoClean bool
	// screen is the simulated on-screen state Screenshot renders (screen.go).
	screen screen
}

// Root is the mock box's recording folder.
const Root = "/media/hdd/movie/"

// recordingFixtures is the mock box's disk: a recording with its full
// sidecar set (the #11 live test's set), a manually copied non-recording,
// a SerienRecorder-style subfolder and one recording already in the trash
// (AdvancedMovieSelection's ".ts.trash" convention).
func recordingFixtures() map[string]string {
	bauer := Root + "20260608 2048 - RTL Television - Inselherz International"
	tatort := Root + "Tatort/20260920 2015 - Das Erste HD - Tatort_ Borowski und das Haus am Meer"
	old := Root + "20250101 2015 - ZDF - Alte Doku"
	return map[string]string{
		bauer + ".ts":            "recording",
		bauer + ".ts.meta":       "1:0:19:2EE3:441:1:C00000:0:0:0:\nInselherz International\nFolge 7\n1780944521\n",
		bauer + ".ts.ap":         "ap",
		bauer + ".ts.sc":         "sc",
		bauer + ".ts.cuts":       "cuts",
		bauer + ".eit":           "eit",
		bauer + ".jpg":           "cover",
		Root + "Mias Mantel.mkv": "not a recording",
		tatort + ".ts":           "recording",
		tatort + ".ts.meta":      "1:0:19:283D:3FB:1:C00000:0:0:0:\nTatort: Borowski und das Haus am Meer\n\n1790021700\n",
		tatort + ".eit":          "eit",
		// Cover art another plugin left next to the recording, as found on
		// the reference box (ARCHITECTURE.md #11).
		tatort + ".jpg":   coverJPEG(),
		old + ".ts.trash": "recording",
		old + ".ts.meta":  "1:0:19:2B66:3F2:1:C00000:0:0:0:\nAlte Doku\n\n1735758900\n",
	}
}

var _ webcontrol.Client = (*Client)(nil)

// Evening is the day the fixture timers are on (2026-09-23, Europe/Berlin);
// SetDay moves them (DREAMHUB_MOCK_DATE).
var Evening = time.Date(2026, 9, 23, 0, 0, 0, 0, time.FixedZone("CEST", 2*60*60))

// at is a wall-clock time on the fixture day — by the clock, not by
// adding hours to midnight, so a day with a clock change keeps 20:15 at
// 20:15.
func at(h, m int) int64 {
	return time.Date(Evening.Year(), Evening.Month(), Evening.Day(), h, m, 0, 0, Evening.Location()).Unix()
}

// SetDay moves the fixture day (timers, the guide, now/next) to day's date
// in Europe/Berlin, the fixture's zone — for working in the browser on
// today's evening, or on a day the clocks change. Call before New.
func SetDay(day time.Time) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		loc = Evening.Location()
	}
	d := day.In(loc)
	Evening = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
}

// FixtureDay is the fixture day before any SetDay.
var FixtureDay = Evening

// RecordNow adds a timer that records right now (started 10 minutes ago,
// another 50 to go) into the Inselherz recording — MediaHub shows it "in use",
// the job queue waits, TimerHub lists it running.
func (c *Client) RecordNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers = append(c.timers, webcontrol.Timer{
		ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:",
		ServiceName:      "RTL Television",
		Name:             "Inselherz International",
		Begin:            now.Add(-10 * time.Minute).Unix(),
		End:              now.Add(50 * time.Minute).Unix(),
		State:            webcontrol.TimerRunning,
		Filename:         Root + "20260608 2048 - RTL Television - Inselherz International.ts",
	})
}

// New returns a mock with the fixture timers.
func New() *Client {
	return &Client{FS: recfs.NewMem(recordingFixtures()), Files: mockBoxFiles(), timers: []webcontrol.Timer{
		{
			ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:",
			ServiceName:      "RTL Television",
			Name:             "Inselherz International",
			Begin:            at(20, 15),
			End:              at(21, 15),
		},
		{
			ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:",
			ServiceName:      "zdf_neo HD",
			Name:             "The Rookie",
			Begin:            at(21, 0),
			End:              at(21, 45),
		},
	}}
}

func (c *Client) DeviceInfo(ctx context.Context) (*webcontrol.DeviceInfo, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	if c.fx != nil {
		d := c.fx.device
		return &d, nil
	}
	return &webcontrol.DeviceInfo{
		EnigmaVersion: "5.0.0r117-gutemine-2024-08-12",
		ImageVersion:  "Experimental 2023-04-24",
		WebifVersion:  "1.9.1",
		DeviceName:    "one",
		Frontends:     c.frontends(),
		// Real capture, 2026-09-24 (ARCHITECTURE.md, #14): the reference
		// device's disk really is close to full — a genuine, recurring pain
		// point MediaHub's disk-space overview exists to surface.
		HDDs: c.hdds(),
	}, nil
}

func (c *Client) hdds() []webcontrol.HDD {
	if c.demoClean {
		return []webcontrol.HDD{{Model: "Recording disk", Capacity: "2 TB", Free: "812.4 GB"}}
	}
	return []webcontrol.HDD{{Model: "ST2000LM 015-2E8174", Capacity: "2 TB", Free: "263.947 GB"}}
}

// TunerStates: the mock's one tuner shows the channel on screen.
func (c *Client) TunerStates(ctx context.Context) ([]webcontrol.TunerState, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	st := []webcontrol.TunerState{{Name: "Tuner A", Live: demoName(c, "ZDF HD")}}
	if c.demoTuners {
		st = append(st, webcontrol.TunerState{Name: "Tuner B"})
	}
	return st, nil
}

// TunerSignal: good satellite reception with a dB reading, as a
// Dreambox's frontend gives it.
func (c *Client) TunerSignal(ctx context.Context) (*webcontrol.Signal, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	db := 12.4
	agc := 91
	return &webcontrol.Signal{SNR: 78, AGC: &agc, BER: 0, SNRdB: &db}, nil
}

func (c *Client) MovieList(ctx context.Context) ([]webcontrol.Movie, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	if c.fx != nil {
		return append([]webcontrol.Movie(nil), c.fx.movies...), nil
	}
	return []webcontrol.Movie{
		{
			ServiceReference: `1:0:0:0:0:0:0:0:0:0:/media/hdd/movie/20260608 2048 - RTL Television - Inselherz International.ts`,
			Title:            "Inselherz International",
			Description:      "Folge 7",
			ServiceName:      "RTL Television",
			Time:             1780944521,
			Length:           "103:16",
			Filename:         `//media/hdd/movie/20260608 2048 - RTL Television - Inselherz International.ts`,
			FileSize:         3802689536,
		},
		// A manually-copied, non-recording file in the same folder (real,
		// confirmed live, ARCHITECTURE.md's MediaHub note): the scanner must
		// leave these alone rather than treating them as recordings.
		{
			ServiceReference: `1:0:0:0:0:0:0:0:0:0:/media/hdd/movie/Mias Mantel.mkv`,
			Title:            "Mias Mantel.mkv",
			Filename:         `//media/hdd/movie/Mias Mantel.mkv`,
			FileSize:         1200000000,
		},
	}, nil
}

func (c *Client) TimerList(ctx context.Context) ([]webcontrol.Timer, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]webcontrol.Timer, len(c.timers))
	copy(out, c.timers)
	return out, nil
}

// Bouquet/channel references in the shape of a real box's.
var favouritesTV = webcontrol.Service{
	ServiceReference: `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet`,
	ServiceName:      "Free TV",
}

func (c *Client) baseBouquets(ctx context.Context) ([]webcontrol.Service, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	return []webcontrol.Service{favouritesTV}, nil
}

// FavouritesRadio is the mock's one radio bouquet. No radio list has been
// captured from the reference box yet, so the stations below are made up
// (well-formed references with radio service type 2, a heading between
// them), not recordings of real responses.
var FavouritesRadio = webcontrol.Service{
	ServiceReference: `1:7:2:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.radio" ORDER BY bouquet`,
	ServiceName:      "Favourites (Radio)",
}

// Radio stations of FavouritesRadio, in bouquet order.
var (
	RadioBayern3 = webcontrol.Service{ServiceReference: "1:0:2:6F37:44D:1:C00000:0:0:0:", ServiceName: "BAYERN 3"}
	RadioDLF     = webcontrol.Service{ServiceReference: "1:0:2:6F94:44D:1:C00000:0:0:0:", ServiceName: "Deutschlandfunk"}
	RadioSWR3    = webcontrol.Service{ServiceReference: "1:0:2:6F9B:44D:1:C00000:0:0:0:", ServiceName: "SWR3"}
	RadioKlassik = webcontrol.Service{ServiceReference: "1:0:2:7008:453:1:C00000:0:0:0:", ServiceName: "Klassik Radio"}
	radioMarker  = webcontrol.Service{ServiceReference: "1:64:1:0:0:0:0:0:0:0::— Musik —", ServiceName: "— Musik —"}
)

// TV channels the mock box knows beyond its favourites, by provider —
// made up in the shape of a typical lineup.
var (
	TVDasErste = webcontrol.Service{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", ServiceName: "Das Erste HD"}
	TVArte     = webcontrol.Service{ServiceReference: "1:0:19:283E:3FB:1:C00000:0:0:0:", ServiceName: "arte HD"}
	TVZDF      = webcontrol.Service{ServiceReference: "1:0:19:2B66:3F3:1:C00000:0:0:0:", ServiceName: "ZDF HD"}
	TVZDFNeo   = webcontrol.Service{ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:", ServiceName: "zdf_neo HD"}
	TVRTL      = webcontrol.Service{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", ServiceName: "RTL Television"}
	TVKabel1   = webcontrol.Service{ServiceReference: "1:0:1:2F1C:441:1:C00000:0:0:0:", ServiceName: "kabel eins"}
)

// tvProviders are the mock's TV providers and their channels.
var tvProviders = []provider{
	{"ARD", []webcontrol.Service{TVDasErste, TVArte}},
	{"ProSiebenSat.1", []webcontrol.Service{TVKabel1}},
	{"RTL World", []webcontrol.Service{TVRTL}},
	{"ZDFvision", []webcontrol.Service{TVZDF, TVZDFNeo}},
}

func providerRef(name string) string {
	return `1:7:1:0:0:0:0:0:0:0:(provider == "` + name + `") && (type == 1) || (type == 17) || (type == 22) || (type == 25) || (type == 31) || (type == 134) || (type == 195) ORDER BY name`
}

// ScanChannel makes the mock box know one more TV channel, as after a
// channel scan (provider "New").
func (c *Client) ScanChannel(s webcontrol.Service) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scanned = append(c.scanned, s)
}

// BouquetEditorAvailable implements webcontrol.BouquetEditorProber: the
// reference box has the plugin; NoBouquetEditor plays a box without it.
func (c *Client) BouquetEditorAvailable(ctx context.Context) bool { return !c.NoBouquetEditor }

// providers are this box's TV providers.
func (c *Client) providers() []provider {
	if c.fx != nil {
		return c.fx.providers
	}
	if c.demoClean {
		out := make([]provider, len(tvProviders))
		for i, p := range tvProviders {
			ch := make([]webcontrol.Service, len(p.channels))
			for j, s := range p.channels {
				s.ServiceName = demoChannel(s.ServiceName)
				ch[j] = s
			}
			out[i] = provider{p.name, ch}
		}
		return out
	}
	return tvProviders
}

func (c *Client) baseServices(ctx context.Context, bouquetRef string) ([]webcontrol.Service, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	scanned := append([]webcontrol.Service(nil), c.scanned...)
	c.mu.Unlock()
	switch bouquetRef {
	case webcontrol.TVAll:
		var all []webcontrol.Service
		for _, p := range c.providers() {
			all = append(all, p.channels...)
		}
		all = append(all, scanned...)
		sort.SliceStable(all, func(i, j int) bool { return strings.ToLower(all[i].ServiceName) < strings.ToLower(all[j].ServiceName) })
		return all, nil
	case webcontrol.TVProviders:
		var out []webcontrol.Service
		for _, p := range c.providers() {
			out = append(out, webcontrol.Service{ServiceReference: providerRef(p.name), ServiceName: p.name})
		}
		if len(scanned) > 0 {
			out = append(out, webcontrol.Service{ServiceReference: providerRef("New"), ServiceName: "New"})
		}
		return out, nil
	case webcontrol.RadioProviders:
		return []webcontrol.Service{{ServiceReference: `1:7:2:0:0:0:0:0:0:0:(provider == "ARD") && (type == 2) ORDER BY name`, ServiceName: "ARD"}}, nil
	case `1:7:2:0:0:0:0:0:0:0:(provider == "ARD") && (type == 2) ORDER BY name`:
		return []webcontrol.Service{RadioBayern3, RadioDLF, RadioSWR3}, nil
	case providerRef("New"):
		return scanned, nil
	}
	for _, p := range c.providers() {
		if bouquetRef == providerRef(p.name) {
			return p.channels, nil
		}
	}
	switch bouquetRef {
	case webcontrol.RadioRoot:
		return []webcontrol.Service{FavouritesRadio}, nil
	case FavouritesRadio.ServiceReference:
		return []webcontrol.Service{RadioDLF, radioMarker, RadioBayern3, RadioSWR3, RadioKlassik}, nil
	case webcontrol.RadioAll:
		// By name, a data service named "." and a station on a second
		// transponder among them — as on the reference box.
		return []webcontrol.Service{
			{ServiceReference: "1:0:2:A3:7:85:820000:0:0:0:", ServiceName: "."},
			RadioBayern3,
			{ServiceReference: "1:0:2:6F37:3F3:1:C00000:0:0:0:", ServiceName: "BAYERN 3"},
			RadioDLF, RadioKlassik, RadioSWR3,
		}, nil
	}
	if c.fx != nil {
		return append([]webcontrol.Service(nil), c.fx.favourites...), nil
	}
	if c.demoClean {
		return []webcontrol.Service{
			{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", ServiceName: "Northlight TV"},
			{ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:", ServiceName: "Lantern HD"},
			{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", ServiceName: "Seagull HD"},
			demoChan4, demoChan5,
		}, nil
	}
	return []webcontrol.Service{
		{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", ServiceName: "RTL Television"},
		{ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:", ServiceName: "zdf_neo HD"},
	}, nil
}

// epgSchedule is a full evening's worth of events for the mock's 2
// channels, so switching the guide's time window actually shows different
// programming — not just the 2 events an earlier now/next-only mock had.
// "Inselherz International" and "The Rookie" deliberately match the
// two fixture timers above (same channel, same times): the guide and
// TimerHub tell a consistent story about the same evening.
func epgSchedule() []webcontrol.EPGEvent {
	rtl := webcontrol.Service{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", ServiceName: "RTL Television"}
	zdfneo := webcontrol.Service{ServiceReference: "1:0:19:2B7A:3F3:1:C00000:0:0:0:", ServiceName: "zdf_neo HD"}
	ard := webcontrol.Service{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", ServiceName: "Das Erste HD"}
	return []webcontrol.EPGEvent{
		{ID: 1, Start: at(19, 5), Duration: 35 * 60, Title: "Explosiv – Das Magazin", ServiceReference: rtl.ServiceReference, ServiceName: rtl.ServiceName},
		{ID: 2, Start: at(19, 40), Duration: 35 * 60, Title: "RTL Aktuell", ServiceReference: rtl.ServiceReference, ServiceName: rtl.ServiceName},
		{ID: 3, Start: at(20, 15), Duration: 60 * 60, Title: "Inselherz International", ServiceReference: rtl.ServiceReference, ServiceName: rtl.ServiceName},
		{ID: 4, Start: at(21, 15), Duration: 60 * 60, Title: "Undercover Boss", ServiceReference: rtl.ServiceReference, ServiceName: rtl.ServiceName},
		{ID: 5, Start: at(22, 15), Duration: 60 * 60, Title: "stern TV", ServiceReference: rtl.ServiceReference, ServiceName: rtl.ServiceName},
		{ID: 6, Start: at(18, 30), Duration: 75 * 60, Title: "Notruf Hafenkante", ServiceReference: zdfneo.ServiceReference, ServiceName: zdfneo.ServiceName},
		{ID: 7, Start: at(19, 45), Duration: 75 * 60, Title: "heute-show", ServiceReference: zdfneo.ServiceReference, ServiceName: zdfneo.ServiceName},
		{ID: 8, Start: at(21, 0), Duration: 45 * 60, Title: "The Rookie", ServiceReference: zdfneo.ServiceReference, ServiceName: zdfneo.ServiceName},
		{ID: 9, Start: at(21, 45), Duration: 45 * 60, Title: "The Rookie: Feds", ServiceReference: zdfneo.ServiceReference, ServiceName: zdfneo.ServiceName},
		{ID: 10, Start: at(22, 30), Duration: 60 * 60, Title: "Bones", ServiceReference: zdfneo.ServiceReference, ServiceName: zdfneo.ServiceName},
		{ID: 11, Start: at(20, 15), Duration: 90 * 60, Title: "Tatort: Borowski und der gute Mensch", Description: "Kriminalfilm, D 2026", ServiceReference: ard.ServiceReference, ServiceName: ard.ServiceName},
		{ID: 12, Start: at(21, 45), Duration: 30 * 60, Title: "Tatort-Reiniger Spezial", ServiceReference: ard.ServiceReference, ServiceName: ard.ServiceName},
	}
}

// radioSchedule is the radio bouquet's evening; Klassik Radio sends no
// EPG at all, as many stations don't.
func radioSchedule() []webcontrol.EPGEvent {
	ev := func(id int64, svc webcontrol.Service, h, m, minutes int, title, desc string) webcontrol.EPGEvent {
		return webcontrol.EPGEvent{ID: id, Start: at(h, m), Duration: int64(minutes) * 60, Title: title, Description: desc,
			ServiceReference: svc.ServiceReference, ServiceName: svc.ServiceName}
	}
	return []webcontrol.EPGEvent{
		ev(101, RadioDLF, 20, 5, 55, "Konzertdokument der Woche", "Live-Mitschnitte aus Jazz und Pop"),
		ev(102, RadioDLF, 21, 0, 5, "Nachrichten", ""),
		ev(103, RadioDLF, 21, 5, 55, "Hörspiel: Der Leuchtfeuerwärter", "Nach einer Erzählung von Ida Brandt. Regie: Nora Weiss"),
		ev(104, RadioDLF, 22, 0, 50, "Musikszene", ""),
		ev(111, RadioBayern3, 19, 0, 120, "Die Abendshow", "Musik und Gäste"),
		ev(112, RadioBayern3, 21, 0, 120, "Bayern 3 Nachtmix", ""),
		ev(121, RadioSWR3, 20, 0, 120, "SWR3 Abendshow", ""),
		ev(122, RadioSWR3, 22, 0, 120, "SWR3 Pop & Weck", ""),
	}
}

func (c *Client) schedule(bouquetRef string) []webcontrol.EPGEvent {
	if bouquetRef == FavouritesRadio.ServiceReference || bouquetRef == webcontrol.RadioAll {
		return radioSchedule()
	}
	if c.fx != nil {
		return c.fx.schedule
	}
	all := append(append([]webcontrol.EPGEvent(nil), c.demoEPG...), epgSchedule()...)
	if c.demoClean {
		kept := all[:0]
		for _, e := range all {
			if e.ID != 10 { // the fixtures' last late show: it would run over the end of the guide's window
				kept = append(kept, e)
			}
		}
		all = kept
		for i := range all {
			all[i].ServiceName = demoChannel(all[i].ServiceName)
			all[i].Title = demoTitle(all[i].Title)
			if all[i].ID == 12 { // the fixtures' short extra after the film gets a length the grid can show
				all[i].Duration = 45 * 60
			}
		}
	}
	return all
}

func (c *Client) EPGMulti(ctx context.Context, bouquetRef string, start, end int64) ([]webcontrol.EPGEvent, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	var out []webcontrol.EPGEvent
	for _, e := range c.schedule(bouquetRef) {
		if e.Start >= start && e.Start < end {
			out = append(out, e)
		}
	}
	return out, nil
}

// EPGNowNext answers from the evening schedule at the mock's own clock
// (Now, else the fixture evening at 21:10), per channel of the bouquet.
func (c *Client) EPGNowNext(ctx context.Context, bouquetRef string) ([]webcontrol.NowNext, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	now := at(21, 10)
	if c.Now != nil {
		now = c.Now().Unix()
	}
	var out []webcontrol.NowNext
	index := map[string]int{}
	if bouquetRef == FavouritesRadio.ServiceReference || bouquetRef == webcontrol.RadioAll {
		// Stations without EPG come back with no events (the box's "None"),
		// in bouquet order.
		for _, svc := range []webcontrol.Service{RadioDLF, RadioBayern3, RadioSWR3, RadioKlassik} {
			index[svc.ServiceReference] = len(out)
			out = append(out, webcontrol.NowNext{ServiceReference: svc.ServiceReference, ServiceName: svc.ServiceName})
		}
	}
	for _, e := range c.schedule(bouquetRef) {
		i, ok := index[e.ServiceReference]
		if !ok {
			i = len(out)
			index[e.ServiceReference] = i
			out = append(out, webcontrol.NowNext{ServiceReference: e.ServiceReference, ServiceName: e.ServiceName})
		}
		ev := e
		switch {
		case e.Start <= now && now < e.Start+e.Duration:
			out[i].Now = &ev
		case e.Start > now && (out[i].Next == nil || e.Start < out[i].Next.Start):
			out[i].Next = &ev
		}
	}
	return out, nil
}

func (c *Client) EPGSearch(ctx context.Context, query string) ([]webcontrol.EPGEvent, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	var out []webcontrol.EPGEvent
	for _, e := range c.schedule("") {
		if strings.Contains(strings.ToLower(e.Title), q) {
			out = append(out, e)
		}
	}
	return out, nil
}

// SimilarEvents answers the other events of the schedule with the same
// title as the asked one — the box's search finds repeats of one event.
func (c *Client) SimilarEvents(ctx context.Context, serviceReference string, eventID int64) ([]webcontrol.EPGEvent, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	events := c.schedule("")
	title := ""
	for _, e := range events {
		if e.ID == eventID && e.ServiceReference == serviceReference {
			title = e.Title
		}
	}
	var out []webcontrol.EPGEvent
	for _, e := range events {
		if title != "" && e.Title == title && !(e.ID == eventID && e.ServiceReference == serviceReference) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (c *Client) Locations(ctx context.Context) ([]string, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	if len(c.Locs) > 0 {
		return append([]string(nil), c.Locs...), nil
	}
	return []string{Root}, nil
}

// MovieDir lists a folder of FS like /web/movielist?dirname= does: .ts and
// other media files (not sidecars, not trashed recordings), plus the direct
// subfolders. Titles come from .ts.meta, as on the box.
func (c *Client) MovieDir(ctx context.Context, dir string) (webcontrol.MovieFolder, error) {
	if err := c.disturb(ctx); err != nil {
		return webcontrol.MovieFolder{}, err
	}
	f := webcontrol.MovieFolder{Movies: []webcontrol.Movie{}, Subfolders: []string{}}
	entries, err := c.FS.ReadDir(dir)
	if err != nil {
		return f, nil // the box answers an empty list for a missing folder
	}
	base := strings.TrimSuffix(dir, "/") + "/"
	for _, e := range entries {
		full := base + e.Name()
		if e.IsDir() {
			f.Subfolders = append(f.Subfolders, full+"/")
			continue
		}
		if ext := strings.ToLower(path.Ext(e.Name())); ext != ".ts" && ext != ".mkv" && ext != ".mp4" {
			continue
		}
		m := webcontrol.Movie{
			ServiceReference: "1:0:0:0:0:0:0:0:0:0:" + full,
			Title:            e.Name(),
			Filename:         "/" + full,
			FileSize:         webcontrol.Int64(c.sizeOf(full)),
		}
		// Like the box: title, short description and time from .ts.meta.
		if meta, err := c.FS.ReadFile(full + ".meta"); err == nil {
			lines := strings.SplitN(string(meta), "\n", 5)
			if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
				m.Title = strings.TrimSpace(lines[1])
			}
			if len(lines) > 2 {
				m.Description = strings.TrimSpace(lines[2])
			}
			if len(lines) > 3 {
				if t, err := strconv.ParseInt(strings.TrimSpace(lines[3]), 10, 64); err == nil {
					m.Time = webcontrol.Int64(t)
				}
			}
		}
		// The box knows each recording's length; a test says it here.
		m.Length = c.RecordingLengths[full]
		f.Movies = append(f.Movies, m)
	}
	return f, nil
}

func (c *Client) CurrentServiceReference(ctx context.Context) (string, error) {
	if err := c.disturb(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Playing != "" {
		return c.Playing, nil
	}
	if c.fx != nil {
		return c.fx.live, nil
	}
	return "1:0:19:2EE3:441:1:C00000:0:0:0:", nil // RTL, live TV
}

// Zap records the requested channel as playing, like a real zap would.
func (c *Client) Zap(ctx context.Context, serviceReference string) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.LastZapped = serviceReference
	c.Playing = serviceReference
	return nil
}

// PlayMovie plays the reference like Zap, and records it as played in the
// movie player, plus the start position asked for (LastPlayStartMs).
func (c *Client) PlayMovie(ctx context.Context, serviceReference, title string, startMs int64) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.LastZapped = serviceReference
	c.Playing = serviceReference
	c.MoviePlayer = true
	c.LastPlayStartMs = startMs
	if c.PlayLog != "" {
		if f, err := os.OpenFile(c.PlayLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(f, "%s\t%d\n", serviceReference, startMs)
			f.Close()
		}
	}
	return nil
}

// SendKey records the code and applies it to the simulated screen
// (screen.go), so a key press shows up in the next Screenshot.
func (c *Client) SendKey(ctx context.Context, code int) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.LastKey = code
	c.screen.press(code, &c.Standby)
	return nil
}

// Message records the text, for tests to assert on.
func (c *Client) Message(ctx context.Context, text string, kind, timeout int) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.LastMessage = text
	return nil
}

// Screenshot renders the simulated screen: a test card, the menu overlay
// when MENU opened it, black in standby.
func (c *Client) Screenshot(ctx context.Context) ([]byte, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.screen.render(c.Standby)
}

func (c *Client) InStandby(ctx context.Context) (bool, error) {
	if err := c.disturb(ctx); err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Standby, nil
}

// AddTimer behaves like the real box (ARCHITECTURE.md, "Timer write
// endpoints"), including its quirk of reporting success for a timer it
// silently drops because one with the same service and begin already
// exists — so callers' verify-after-write logic is exercised in tests too.
func (c *Client) AddTimer(ctx context.Context, t webcontrol.NewTimer) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, existing := range c.timers {
		if existing.ServiceReference == t.ServiceReference && existing.Begin == t.Begin {
			return nil
		}
	}
	state := webcontrol.TimerWaiting
	if t.Disabled {
		state = webcontrol.TimerEnded // how the box reports a disabled timer
	}
	c.timers = append(c.timers, webcontrol.Timer{
		ServiceReference: t.ServiceReference,
		ServiceName:      knownServiceName(t.ServiceReference),
		Name:             t.Name,
		Description:      t.Description,
		Begin:            t.Begin,
		End:              t.End,
		EventID:          t.EventID,
		Disabled:         t.Disabled,
		JustPlay:         t.JustPlay,
		AfterEvent:       t.AfterEvent,
		Location:         t.Dirname,
		Tags:             t.Tags,
		Repeated:         t.Repeated,
		State:            state,
	})
	return nil
}

// knownServiceName is the channel name the box puts on a timer it was given
// only a reference for ("" for one the mock does not know).
func knownServiceName(ref string) string {
	for _, s := range []webcontrol.Service{TVDasErste, TVArte, TVZDF, TVZDFNeo, TVRTL, TVKabel1,
		RadioBayern3, RadioDLF, RadioSWR3, RadioKlassik} {
		if s.ServiceReference == ref {
			return s.ServiceName
		}
	}
	return ""
}

// DeleteTimer matches exactly like the real box and answers the same way
// when nothing matches.
func (c *Client) DeleteTimer(ctx context.Context, ref webcontrol.TimerRef) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, t := range c.timers {
		if t.ServiceReference == ref.ServiceReference && t.Begin == ref.Begin && t.End == ref.End {
			c.timers = append(c.timers[:i], c.timers[i+1:]...)
			return nil
		}
	}
	return &webcontrol.RejectedError{Op: "timerdelete", Text: "No matching Timer found"}
}

// ChangeTimer edits a timer in place like /web/timerchange with
// deleteOldOnSave=1: found by the old reference, every field overwritten,
// "No matching Timer found" otherwise.
func (c *Client) ChangeTimer(ctx context.Context, old webcontrol.TimerRef, t webcontrol.NewTimer) error {
	if err := c.disturb(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.timers {
		if e.ServiceReference != old.ServiceReference || e.Begin != old.Begin || e.End != old.End {
			continue
		}
		state := webcontrol.TimerWaiting
		if t.Disabled {
			state = webcontrol.TimerEnded
		}
		e.ServiceReference, e.Name, e.Description = t.ServiceReference, t.Name, t.Description
		if e.ServiceReference != old.ServiceReference {
			e.ServiceName = knownServiceName(e.ServiceReference)
		}
		e.Begin, e.End, e.EventID = t.Begin, t.End, t.EventID
		e.Disabled, e.JustPlay, e.AfterEvent, e.Location = t.Disabled, t.JustPlay, t.AfterEvent, t.Dirname
		e.Tags, e.Repeated, e.State = t.Tags, t.Repeated, state
		c.timers[i] = e
		return nil
	}
	return &webcontrol.RejectedError{Op: "timerchange", Text: "No matching Timer found"}
}

// Current answers from what Playing is (RTL by default): the service's
// name from the mock's channel and station lists, now/next from their
// evening schedules at the mock's clock, a recording by its file name.
func (c *Client) Current(ctx context.Context) (*webcontrol.CurrentService, error) {
	if err := c.disturb(ctx); err != nil {
		return nil, err
	}
	ref, _ := c.CurrentServiceReference(ctx)
	cur := &webcontrol.CurrentService{ServiceReference: ref, Volume: 60}
	if webcontrol.IsRecordingReference(ref) {
		name := ref[strings.LastIndex(ref, "/")+1:]
		cur.ServiceName = strings.TrimSuffix(name, ".ts")
		return cur, nil
	}
	now := at(21, 10)
	if c.Now != nil {
		now = c.Now().Unix()
	}
	for _, e := range append(c.schedule(""), radioSchedule()...) {
		if e.ServiceReference != ref {
			continue
		}
		cur.ServiceName = e.ServiceName
		ev := e
		switch {
		case e.Start <= now && now < e.Start+e.Duration:
			cur.Now = &ev
		case e.Start > now && (cur.Next == nil || e.Start < cur.Next.Start):
			cur.Next = &ev
		}
	}
	if cur.ServiceName == "" {
		for _, s := range []webcontrol.Service{RadioDLF, RadioBayern3, RadioSWR3, RadioKlassik} {
			if s.ServiceReference == ref {
				cur.ServiceName = s.ServiceName
			}
		}
	}
	return cur, nil
}

// sizeOf is the size the mock reports for a recording: the demo size when
// the demo data names one, else the stored content's length.
func (c *Client) sizeOf(full string) int64 {
	if n, ok := c.demoSizes[full]; ok {
		return n
	}
	return c.FS.Size(full)
}

// frontends is the box's tuner list: one, or two in the demo.
func (c *Client) frontends() []webcontrol.Frontend {
	f := []webcontrol.Frontend{{Name: "Tuner A", Model: " Si2169D (DVB-S2 / DVB-C / DVB-T2)"}}
	if c.demoTuners {
		f = append(f, webcontrol.Frontend{Name: "Tuner B", Model: " Si2169D (DVB-S2 / DVB-C / DVB-T2)"})
	}
	return f
}

// demoName is a channel's name as the demo shows it (the name itself outside the demo).
func demoName(c *Client, name string) string {
	if c.demoClean {
		return demoChannel(name)
	}
	return name
}
