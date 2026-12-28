package serienrecorder

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// A marker's seasons, channels and recording rules (docs/PLAN_TIMERS_UX.md,
// T3 and T4). Facts: ARCHITECTURE.md, "SerienRecorder marker settings", read
// from the plugin source and confirmed on the reference box 2026-11-26.
// Every answer is HTTP 200 {status, payload}.

// ChannelAssignment is one entry of activechannels: the plugin's own channel
// name and the box channel it stands for. A marker's channel list uses WebChannel.
type ChannelAssignment struct {
	WebChannel string `json:"webChannel"`
	Standard   struct {
		ServiceRef string `json:"serviceRef"`
		STBChannel string `json:"stbChannel"`
	} `json:"standard"`
	Alternative struct {
		ServiceRef string `json:"serviceRef"`
		STBChannel string `json:"stbChannel"`
	} `json:"alternative"`
}

// SeasonSettings is markerseasonsettings. AllSeasonsFrom: 0 = all seasons
// (specials included), -2 = by hand (the list), n > 0 = from season n,
// 999999 = no season but the list (and specials, when asked).
type SeasonSettings struct {
	ID               int   `json:"id"`
	AllSeasonsFrom   int   `json:"allSeasonsFrom"`
	FromEpisode      int   `json:"fromEpisode"`
	TimerForSpecials any   `json:"timerForSpecials"`
	MarkerSeasons    []int `json:"markerSeasons"`
	MaxSeasons       int   `json:"maxSeasons"`
}

// Specials: the marker records specials (season 0) only.
func (s SeasonSettings) Specials() bool {
	switch v := s.TimerForSpecials.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	}
	return false
}

// SeasonWrite is what setmarkerseasonsettings takes (POST). Options holds
// "Alle (inkl. Specials)", "Manuell", "Specials" and/or "Staffeln ab"; with
// "Staffeln ab" the highest of Seasons is the first season recorded.
type SeasonWrite struct {
	FSID     string   `json:"fsid"`
	MarkerID int      `json:"markerid"`
	Options  []string `json:"options"`
	Seasons  []int    `json:"seasons"`
	Episode  int      `json:"episode"`
}

// MarkerSettings is markersettings as the plugin gives it: a JSON object
// whose optional values are {enabled, value}. It is kept as it came so that
// writing it back loses nothing (the POST replaces every column).
type MarkerSettings map[string]any

type payloadEnvelope[T any] struct {
	Status  bool `json:"status"`
	Payload T    `json:"payload"`
}

// ActiveChannels is GET activechannels.
func (c *HTTPClient) ActiveChannels(ctx context.Context) ([]ChannelAssignment, error) {
	var env payloadEnvelope[[]ChannelAssignment]
	if err := c.getJSON(ctx, "/serienrecorderapi/activechannels", &env); err != nil {
		return nil, err
	}
	if !env.Status {
		return nil, ErrRefused
	}
	return env.Payload, nil
}

// MarkerSeasons is GET markerseasonsettings?fsid=.
func (c *HTTPClient) MarkerSeasons(ctx context.Context, fsid string) (SeasonSettings, error) {
	var env payloadEnvelope[SeasonSettings]
	if err := c.getJSON(ctx, "/serienrecorderapi/markerseasonsettings?"+url.Values{"fsid": {fsid}}.Encode(), &env); err != nil {
		return SeasonSettings{}, err
	}
	if !env.Status {
		return SeasonSettings{}, ErrRefused
	}
	return env.Payload, nil
}

// SetMarkerSeasons is POST setmarkerseasonsettings. It first removes every
// season row of the marker, then writes the new ones.
func (c *HTTPClient) SetMarkerSeasons(ctx context.Context, w SeasonWrite) error {
	if w.FSID == "" || w.MarkerID <= 0 {
		return ErrUnknownMarker
	}
	if w.Options == nil {
		w.Options = []string{}
	}
	if w.Seasons == nil {
		w.Seasons = []int{}
	}
	body, _ := json.Marshal(w)
	var env statusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/serienrecorderapi/setmarkerseasonsettings", body, &env); err != nil {
		return err
	}
	return env.err()
}

// SetMarkerChannels is POST setmarkerchannels; "Alle" (or an empty list) means every channel.
func (c *HTTPClient) SetMarkerChannels(ctx context.Context, fsid string, channels []string) error {
	if fsid == "" {
		return ErrUnknownMarker
	}
	if len(channels) == 0 {
		channels = []string{"Alle"}
	}
	body, _ := json.Marshal(map[string]any{"fsid": fsid, "channels": channels})
	var env statusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/serienrecorderapi/setmarkerchannels", body, &env); err != nil {
		return err
	}
	return env.err()
}

// MarkerSettings is GET markersettings?markerid=.
func (c *HTTPClient) MarkerSettings(ctx context.Context, markerID int) (MarkerSettings, error) {
	var env payloadEnvelope[MarkerSettings]
	if err := c.getJSON(ctx, "/serienrecorderapi/markersettings?"+url.Values{"markerid": {strconv.Itoa(markerID)}}.Encode(), &env); err != nil {
		return nil, err
	}
	if !env.Status || env.Payload == nil {
		return nil, ErrRefused
	}
	return env.Payload, nil
}

// SetMarkerSettings is POST setmarkersettings. The plugin replaces every column
// with what it is given, so s must be the whole object (read, change, send).
func (c *HTTPClient) SetMarkerSettings(ctx context.Context, markerID int, s MarkerSettings) error {
	if markerID <= 0 {
		return ErrUnknownMarker
	}
	body, _ := json.Marshal(map[string]any{"markerid": markerID, "settings": s})
	var env statusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/serienrecorderapi/setmarkersettings", body, &env); err != nil {
		return err
	}
	return env.err()
}

// ChannelNames splits a marker's channel text ("Das Erste HD, ZDF HD" or
// "Alle") into names; nil means every channel.
func ChannelNames(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" && p != "Alle" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// SameNames reports whether two channel lists hold the same names.
func SameNames(a, b []string) bool {
	a, b = append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// SeasonChoice is a season rule in DreamHub's words.
type SeasonChoice struct {
	// Mode: "all" (every season, specials too), "from" (season From on,
	// from episode Episode of the first), "specials" (specials only).
	Mode    string `json:"mode"`
	From    int    `json:"from,omitempty"`
	Episode int    `json:"episode,omitempty"`
}

// Write turns the choice into what markerseasonsettings takes.
func (c SeasonChoice) Write(fsid string, markerID int) (SeasonWrite, error) {
	w := SeasonWrite{FSID: fsid, MarkerID: markerID}
	switch c.Mode {
	case "all":
		w.Options = []string{"Alle (inkl. Specials)"}
	case "specials":
		w.Options = []string{"Specials"}
	case "from":
		if c.From < 1 || c.From > 100 || c.Episode < 0 || c.Episode > 100000 {
			return w, fmt.Errorf("serienrecorder: season out of range")
		}
		w.Options = []string{"Staffeln ab"}
		w.Seasons = []int{c.From}
		w.Episode = c.Episode
	default:
		return w, fmt.Errorf("serienrecorder: unknown season mode %q", c.Mode)
	}
	return w, nil
}

// Matches reports whether the plugin's settings read back are this choice.
func (c SeasonChoice) Matches(s SeasonSettings) bool {
	switch c.Mode {
	case "all":
		return s.AllSeasonsFrom == 0
	case "specials":
		return s.AllSeasonsFrom == 999999 && s.Specials()
	case "from":
		return s.AllSeasonsFrom == c.From && s.FromEpisode == c.Episode
	}
	return false
}

// ChoiceOf describes the plugin's season settings as a SeasonChoice
// ("manual" when they are a hand-made list).
func ChoiceOf(s SeasonSettings) SeasonChoice {
	switch {
	case s.AllSeasonsFrom == 0:
		return SeasonChoice{Mode: "all"}
	case s.AllSeasonsFrom == 999999 && s.Specials():
		return SeasonChoice{Mode: "specials"}
	case s.AllSeasonsFrom > 0 && s.AllSeasonsFrom < 999999:
		return SeasonChoice{Mode: "from", From: s.AllSeasonsFrom, Episode: s.FromEpisode}
	}
	return SeasonChoice{Mode: "manual"}
}
