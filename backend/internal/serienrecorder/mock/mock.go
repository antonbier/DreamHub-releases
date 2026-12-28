// Package mock implements serienrecorder.Client against fixture data
// (ARCHITECTURE.md, issue #10), so the rest of
// DreamHub is buildable and testable without a reachable Dreambox — see
// PRINCIPLES.md, "Mock-first development".
package mock

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
)

// Client is a serienrecorder.Client backed by in-memory fixture data.
type Client struct {
	mu sync.Mutex
	// markers is the writable copy; nil until the first read or write.
	markers []serienrecorder.Marker
	// Calls counts the raw write calls by name ("toggle", "create",
	// "delete"), for tests that assert nothing was sent.
	Calls map[string]int
	// APIVersion overrides the reported API version (default "2.12").
	APIVersion string
	// Refuse makes the next create answer status false.
	Refuse bool
	// FailSeasons makes the second season call fail, to test a marker made only half.
	FailSeasons bool
	seasons     map[string]serienrecorder.SeasonSettings
	settings    map[int]serienrecorder.MarkerSettings
	// Shift moves the upcoming episodes' times (seconds), along with the
	// webcontrol mock's fixture day (DREAMHUB_MOCK_DATE).
	Shift int64
	// Demo shows invented channels and series in the upcoming episodes (the
	// website's and README's pictures, DREAMHUB_MOCK_DEMO=1).
	Demo bool
}

var _ serienrecorder.Client = (*Client)(nil)

// New returns a mock with fixture markers and upcoming episodes.
func New() *Client { return &Client{} }

func (c *Client) Info(ctx context.Context) (*serienrecorder.Info, error) {
	v := c.APIVersion
	if v == "" {
		v = serienrecorder.SupportedAPI
	}
	return &serienrecorder.Info{APIVersion: v, SRVersion: "4.8.0-beta"}, nil
}

func (c *Client) Markers(ctx context.Context) ([]serienrecorder.Marker, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	return append([]serienrecorder.Marker(nil), c.markers...), nil
}

func (c *Client) load() {
	if c.markers == nil {
		c.markers = fixtureMarkers()
	}
}

func (c *Client) call(name string) {
	if c.Calls == nil {
		c.Calls = map[string]int{}
	}
	c.Calls[name]++
}

// ToggleMarker behaves like the plugin: it flips the active bit and answers
// done even for an unknown fsid (nothing changes then).
func (c *Client) ToggleMarker(ctx context.Context, fsid string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("toggle")
	for i := range c.markers {
		if c.markers[i].FSID == fsid {
			c.markers[i].Active = !c.markers[i].Active
		}
	}
	return nil
}

// CreateMarker refuses (status false) a marker that exists already.
func (c *Client) CreateMarker(ctx context.Context, m serienrecorder.NewMarker) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("create")
	if c.Refuse {
		c.Refuse = false
		return serienrecorder.ErrRefused
	}
	if _, ok := serienrecorder.FindMarker(c.markers, m.FSID); ok {
		return serienrecorder.ErrRefused
	}
	id := 1
	for _, e := range c.markers {
		if e.ID >= id {
			id = e.ID + 1
		}
	}
	c.markers = append(c.markers, serienrecorder.Marker{ID: id, Name: m.Name, FSID: m.FSID, WLID: m.WLID, Active: true, Info: m.Info, Channels: "Alle", Seasons: "Alle", RecordFolder: "/media/hdd/movie/"})
	return nil
}

// Catalog is what SearchSeries finds (a case-insensitive part of the name);
// the default is a few series, one of them tracked by the fixture markers.
func (c *Client) catalog() []serienrecorder.SeriesHit {
	return []serienrecorder.SeriesHit{
		{Name: "Tatort", Info: "D/A/CH 1970-", WLID: "3125", FSID: "tatort"},
		{Name: "Tatort Ukraine", Info: "D 2023-", WLID: "47273", FSID: "tatort-ukraine"},
		{Name: "Dark", Info: "D 2017-2020", WLID: "21034", FSID: "dark"},
	}
}

// SearchSeries answers like the plugin: a page of five, the marker flag from
// the markers, an empty search gives nothing.
func (c *Client) SearchSeries(ctx context.Context, term string, start int) (serienrecorder.SeriesSearch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("search")
	out := serienrecorder.SeriesSearch{Hits: []serienrecorder.SeriesHit{}}
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return out, nil
	}
	var all []serienrecorder.SeriesHit
	for _, h := range c.catalog() {
		if strings.Contains(strings.ToLower(h.Name), term) {
			if m, ok := serienrecorder.FindMarker(c.markers, h.FSID); ok {
				h.Marker = 2
				if m.Active {
					h.Marker = 1
				}
			}
			all = append(all, h)
		}
	}
	const page = 5
	if start < 0 || start > len(all) {
		start = len(all)
	}
	end := start + page
	if end < len(all) {
		out.Next = end
	} else {
		end = len(all)
	}
	out.Hits = append(out.Hits, all[start:end]...)
	return out, nil
}

// DeleteMarker answers done for any fsid, as the plugin does.
func (c *Client) DeleteMarker(ctx context.Context, m serienrecorder.DeleteMarker) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("delete")
	out := c.markers[:0]
	for _, e := range c.markers {
		if e.FSID != m.FSID {
			out = append(out, e)
		}
	}
	c.markers = out
	return nil
}

func fixtureMarkers() []serienrecorder.Marker {
	return []serienrecorder.Marker{
		// A daily soap: SerienRecorder numbers it absolutely (S00E8615),
		// as on the reference box.
		{ID: 8, Name: "Hafenallee", FSID: "hafenallee", WLID: "71164", Active: true, Info: "D 1992-", Channels: "Alle", NumberOfRecords: 1, Seasons: "Alle (inkl. Specials)", RecordFolder: "/media/hdd/movie/"},
		{ID: 9, Name: "And Then Some...", FSID: "and-then-some", WLID: "72185", Active: true, Info: "USA 2021-2025", Channels: "Alle", NumberOfRecords: 1, Seasons: "Alle (inkl. Specials)", RecordFolder: "/media/hdd/movie/"},
		{ID: 10, Name: "Die Täuscher - Traue Keinem!", FSID: "die-taeuscher-traue-keinem", WLID: "73241", Active: true, Info: "D 2023-", Channels: "Alle", NumberOfRecords: 1, Seasons: "Alle (inkl. Specials)", RecordFolder: "/media/hdd/movie/"},
		// Matches the mock box's "Tatort/" recording folder and its EPG,
		// so SeriesHub's detail view has something on every source.
		{ID: 11, Name: "Tatort", FSID: "tatort", WLID: "1234", Active: true, Info: "D 1970-", Channels: "Das Erste HD", NumberOfRecords: 1, Seasons: "Alle", RecordFolder: "/media/hdd/movie/"},
	}
}

func (c *Client) UpcomingEpisodes(ctx context.Context) ([]serienrecorder.UpcomingEpisode, error) {
	list := []serienrecorder.UpcomingEpisode{
		{
			Series: "Hafenallee", Title: "Alte Rechnungen",
			Channel: "RTL Television", ServiceReference: "1:0:1:2EE3:441:1:C00000:0:0:0:",
			Season: "0", Episode: "8615", StartTime: 1790319120, FSID: "hafenallee",
		},
		{
			Series: "Hafenallee", Title: "Ehrliche Reue?",
			Channel: "RTL Television", ServiceReference: "1:0:1:2EE3:441:1:C00000:0:0:0:",
			Season: "0", Episode: "8616", StartTime: 1790357520, FSID: "hafenallee",
		},
		{
			Series: "Tatort", Title: "Borowski und der gute Mensch",
			Channel: "Das Erste HD", ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:",
			Season: "2026", Episode: "31", StartTime: 1790626500, FSID: "tatort",
		},
	}
	if c.Demo {
		list[0].Series, list[0].Title, list[0].Channel = "Quay Row", "Old Bills", "Northlight TV"
		list[1].Series, list[1].Title, list[1].Channel = "Quay Row", "Honest Regret?", "Northlight TV"
		list[2].Series, list[2].Title, list[2].Channel = "Coast Inspector", "The Good Person", "Seagull HD"
		list[2].FSID = "coast-inspector"
	}
	for k := range list {
		list[k].StartTime += c.Shift
	}
	return list, nil
}

func (*Client) SeriesInfo(ctx context.Context, wlid, fsid string) (*serienrecorder.SeriesInfo, error) {
	if fsid == "tatort" {
		return &serienrecorder.SeriesInfo{Title: "Tatort", Year: "1970-", Info: "Krimi (90 min)",
			Description: "Die Krimireihe der ARD mit wechselnden Ermittlerteams.", Cast: []string{"Axel Milberg (Klaus Borowski)"}}, nil
	}
	return nil, nil
}

// Absent is a box without SerienRecorder: every call fails the way the
// real client does when the plugin's API isn't there.
type Absent struct{}

var _ serienrecorder.Client = Absent{}

func (Absent) Info(context.Context) (*serienrecorder.Info, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) Markers(context.Context) ([]serienrecorder.Marker, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) UpcomingEpisodes(context.Context) ([]serienrecorder.UpcomingEpisode, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) SeriesInfo(context.Context, string, string) (*serienrecorder.SeriesInfo, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) SearchSeries(context.Context, string, int) (serienrecorder.SeriesSearch, error) {
	return serienrecorder.SeriesSearch{}, serienrecorder.ErrNotInstalled
}
func (Absent) ToggleMarker(context.Context, string) error { return serienrecorder.ErrNotInstalled }
func (Absent) CreateMarker(context.Context, serienrecorder.NewMarker) error {
	return serienrecorder.ErrNotInstalled
}
func (Absent) DeleteMarker(context.Context, serienrecorder.DeleteMarker) error {
	return serienrecorder.ErrNotInstalled
}

func (Absent) ActiveChannels(context.Context) ([]serienrecorder.ChannelAssignment, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) MarkerSeasons(context.Context, string) (serienrecorder.SeasonSettings, error) {
	return serienrecorder.SeasonSettings{}, serienrecorder.ErrNotInstalled
}
func (Absent) SetMarkerSeasons(context.Context, serienrecorder.SeasonWrite) error {
	return serienrecorder.ErrNotInstalled
}
func (Absent) SetMarkerChannels(context.Context, string, []string) error {
	return serienrecorder.ErrNotInstalled
}
func (Absent) MarkerSettings(context.Context, int) (serienrecorder.MarkerSettings, error) {
	return nil, serienrecorder.ErrNotInstalled
}
func (Absent) SetMarkerSettings(context.Context, int, serienrecorder.MarkerSettings) error {
	return serienrecorder.ErrNotInstalled
}

// --- seasons, channels and rules: an in-memory plugin ---

var mockChannels = []string{"Das Erste HD", "ZDF HD", "RTL Television", "arte HD", "ZDFneo HD", "kabel eins"}

func (c *Client) ActiveChannels(ctx context.Context) ([]serienrecorder.ChannelAssignment, error) {
	var out []serienrecorder.ChannelAssignment
	for _, n := range mockChannels {
		var a serienrecorder.ChannelAssignment
		a.WebChannel = n
		a.Standard.STBChannel = n
		out = append(out, a)
	}
	return out, nil
}

func (c *Client) markerByFSID(fsid string) (int, bool) {
	for i := range c.markers {
		if c.markers[i].FSID == fsid {
			return i, true
		}
	}
	return 0, false
}

func (c *Client) MarkerSeasons(ctx context.Context, fsid string) (serienrecorder.SeasonSettings, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	i, ok := c.markerByFSID(fsid)
	if !ok {
		return serienrecorder.SeasonSettings{AllSeasonsFrom: 0, MarkerSeasons: []int{}, MaxSeasons: 30}, nil
	}
	s := c.seasons[fsid]
	s.ID, s.MaxSeasons = c.markers[i].ID, 30
	if s.MarkerSeasons == nil {
		s.MarkerSeasons = []int{}
	}
	return s, nil
}

func (c *Client) SetMarkerSeasons(ctx context.Context, w serienrecorder.SeasonWrite) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("seasons")
	if c.FailSeasons {
		return serienrecorder.ErrRefused
	}
	i, ok := c.markerByFSID(w.FSID)
	if !ok {
		return serienrecorder.ErrRefused
	}
	if c.seasons == nil {
		c.seasons = map[string]serienrecorder.SeasonSettings{}
	}
	s := serienrecorder.SeasonSettings{ID: c.markers[i].ID, MarkerSeasons: []int{}}
	text := "Alle (inkl. Specials)"
	for _, o := range w.Options {
		switch o {
		case "Alle (inkl. Specials)":
			s.AllSeasonsFrom = 0
		case "Specials":
			s.AllSeasonsFrom, s.TimerForSpecials, text = 999999, true, "Specials"
		case "Staffeln ab":
			from := 0
			for _, x := range w.Seasons {
				if x > from {
					from = x
				}
			}
			s.AllSeasonsFrom, s.FromEpisode, text = from, w.Episode, "ab "+strconv.Itoa(from)
		}
	}
	c.seasons[w.FSID] = s
	c.markers[i].Seasons = text
	return nil
}

func (c *Client) SetMarkerChannels(ctx context.Context, fsid string, channels []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("channels")
	i, ok := c.markerByFSID(fsid)
	if !ok {
		return serienrecorder.ErrRefused
	}
	names := serienrecorder.ChannelNames(strings.Join(channels, ","))
	if len(names) == 0 {
		c.markers[i].Channels = "Alle"
	} else {
		c.markers[i].Channels = strings.Join(names, ", ")
	}
	return nil
}

// defaultSettings is a fresh marker's markersettings: every optional value on
// "the plugin's global setting".
func defaultSettings() serienrecorder.MarkerSettings {
	opt := func(v any) map[string]any { return map[string]any{"enabled": false, "value": v} }
	return serienrecorder.MarkerSettings{
		"recordDir":             map[string]any{"global": []any{"/media/hdd/movie/"}, "enabled": false, "value": ""},
		"seasonDir":             map[string]any{"global": false, "value": -1},
		"epgSeriesName":         opt(""),
		"timerSeriesName":       opt(""),
		"leadTime":              opt("5"),
		"followupTime":          opt("10"),
		"numberOfRecordings":    opt("1"),
		"recordFromTime":        opt("0:0:00"),
		"recordToTime":          opt("23:59:00"),
		"preferredChannel":      1,
		"useAlternativeChannel": map[string]any{"global": false, "value": 0},
		"vps":                   map[string]any{"available": false, "enabled": false, "value": false, "savemode": false},
		"excludedWeekdays":      opt([]any{}),
		"tags":                  []any{},
		"allTags":               []any{"Serie", "Kinder"},
		"addToDatabase":         true,
		"updateFromEPG":         map[string]any{"available": true, "enabled": false, "value": true},
		"kindOfTimer":           opt(1),
		"skipSeriesServer":      map[string]any{"available": false, "enabled": false, "value": false},
		"autoAdjust":            map[string]any{"available": false, "enabled": false, "value": false},
		"forceRecording":        opt(false),
	}
}

func (c *Client) MarkerSettings(ctx context.Context, markerID int) (serienrecorder.MarkerSettings, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	for _, m := range c.markers {
		if m.ID == markerID {
			raw, _ := json.Marshal(firstSettings(c.settings[markerID]))
			var out serienrecorder.MarkerSettings
			_ = json.Unmarshal(raw, &out)
			return out, nil
		}
	}
	return nil, serienrecorder.ErrRefused
}

func firstSettings(s serienrecorder.MarkerSettings) serienrecorder.MarkerSettings {
	if s == nil {
		return defaultSettings()
	}
	return s
}

func (c *Client) SetMarkerSettings(ctx context.Context, markerID int, s serienrecorder.MarkerSettings) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.call("settings")
	// The plugin raises on a missing key.
	for k := range defaultSettings() {
		if _, ok := s[k]; !ok {
			return serienrecorder.ErrRefused
		}
	}
	if c.settings == nil {
		c.settings = map[int]serienrecorder.MarkerSettings{}
	}
	raw, _ := json.Marshal(s)
	var cp serienrecorder.MarkerSettings
	_ = json.Unmarshal(raw, &cp)
	c.settings[markerID] = cp
	return nil
}
