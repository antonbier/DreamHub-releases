package hubs

import (
	"bytes"
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Where a channel of the box's own service list comes from (the right column
// "All services", docs/PLAN_CHANNEL_LIST.md B8). The reference says it: the
// high half of the namespace (field 7) is the orbital position in tenths of a
// degree (0xC00000 is 19.2° E, 3600 minus the value is west), 0xEEEE is
// terrestrial and 0xFFFF is cable. The plan named `FROM SATELLITES` for this;
// that answers `<n/a>` for the names and costs one read per satellite, while
// the reference already carries the position, so nothing more is asked of the
// box. The names come from satellites.xml.

const (
	// enigma2 reads its own copy first and the system list second.
	satellitesUser   = "/etc/enigma2/satellites.xml"
	satellitesSystem = "/etc/tuxbox/satellites.xml"
	maxSatellites    = 4 << 20
	satellitesTTL    = time.Hour
	// Keys of what is not a satellite.
	keyTerrestrial = "T"
	keyCable       = "C"
)

// SatelliteView is one entry of the satellite filter: Key is what a channel's
// Satellite holds ("192" for 19.2° E, "-50" for 5° W, "T", "C"), Name what
// satellites.xml calls it ("" when it does not know the position).
type SatelliteView struct {
	Key   string `json:"key"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count"`
}

// satelliteKey is the key of a DVB reference, "" for anything that is not one
// (an internet stream, a service without a namespace).
func satelliteKey(ref string) string {
	parts := strings.Split(ref, ":")
	if len(parts) < 7 || parts[0] != "1" || parts[3] == "" || parts[3] == "0" && parts[4] == "0" {
		return ""
	}
	ns, err := strconv.ParseUint(strings.TrimSpace(parts[6]), 16, 32)
	if err != nil || ns == 0 {
		return ""
	}
	return namespaceKey(ns)
}

// namespaceKey is the key of a namespace (the reference's field 7).
func namespaceKey(ns uint64) string {
	switch pos := int(ns >> 16); {
	case pos == 0xEEEE:
		return keyTerrestrial
	case pos == 0xFFFF:
		return keyCable
	case pos > 1800:
		return strconv.Itoa(pos - 3600)
	default:
		return strconv.Itoa(pos)
	}
}

// Transponder is one transponder of a satellite in satellites.xml, in the
// units people use: MHz, kilo-symbols per second, H/V/L/R.
type Transponder struct {
	Frequency    int    `json:"frequency"`
	SymbolRate   int    `json:"symbolRate"`
	Polarization string `json:"polarization"`
	System       string `json:"system"`               // "DVB-S", "DVB-S2"
	Modulation   string `json:"modulation,omitempty"` // "QPSK", "8PSK", ...
	FEC          string `json:"fec,omitempty"`
}

// satelliteEntry is one satellite of the file.
type satelliteEntry struct {
	Key          string
	Name         string
	Transponders []Transponder
}

var (
	polarizations = []string{"H", "V", "L", "R"}
	fecNames      = []string{"auto", "1/2", "2/3", "3/4", "5/6", "7/8", "8/9", "3/5", "4/5", "9/10", "none"}
	modulations   = map[string]string{"1": "QPSK", "2": "8PSK", "3": "16APSK", "4": "32APSK"}
)

func attrOf(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}

func transponderOf(el xml.StartElement) Transponder {
	var t Transponder
	if f, err := strconv.Atoi(attrOf(el, "frequency")); err == nil {
		t.Frequency = (f + 500) / 1000
	}
	if s, err := strconv.Atoi(attrOf(el, "symbol_rate")); err == nil {
		t.SymbolRate = (s + 500) / 1000
	}
	if p, err := strconv.Atoi(attrOf(el, "polarization")); err == nil && p >= 0 && p < len(polarizations) {
		t.Polarization = polarizations[p]
	}
	t.System = "DVB-S"
	if attrOf(el, "system") == "1" {
		t.System = "DVB-S2"
	}
	t.Modulation = modulations[attrOf(el, "modulation")]
	if f, err := strconv.Atoi(attrOf(el, "fec_inner")); err == nil && f >= 0 && f < len(fecNames) {
		t.FEC = fecNames[f]
	}
	return t
}

// parseSatelliteFile reads a satellites.xml: any element with a "position" and
// a "name" is a satellite (the file calls it <sat> or <satellite>), a
// <transponder> inside it belongs to it. West positions are negative in the
// file as in the keys; an older file writes them as 3600 minus the value,
// which is turned back here. A file that stops short keeps what was read.
func parseSatelliteFile(data []byte) []satelliteEntry { return parseSatelliteEntries(data, false) }

// parseSatelliteEntries is parseSatelliteFile; keepDuplicates keeps every
// satellite of the file, also a second one at the same position (the current
// list has the C-band and the Ku satellite of one position as two entries).
func parseSatelliteEntries(data []byte, keepDuplicates bool) []satelliteEntry {
	var out []satelliteEntry
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	cur := -1
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if el.Name.Local == "transponder" {
				if cur >= 0 {
					out[cur].Transponders = append(out[cur].Transponders, transponderOf(el))
				}
				continue
			}
			name := attrOf(el, "name")
			n, err := strconv.Atoi(attrOf(el, "position"))
			if err != nil || name == "" {
				continue
			}
			if n > 1800 {
				n -= 3600
			}
			cur = -1
			key := strconv.Itoa(n)
			dup := false
			for _, s := range out {
				if s.Key == key && !keepDuplicates {
					dup = true
				}
			}
			if !dup {
				out = append(out, satelliteEntry{Key: key, Name: name})
				cur = len(out) - 1
			}
		case xml.EndElement:
			if el.Name.Local == "sat" || el.Name.Local == "satellite" {
				cur = -1
			}
		}
	}
}

// parseSatellites is the names alone, by key.
func parseSatellites(data []byte) map[string]string {
	out := map[string]string{}
	for _, s := range parseSatelliteFile(data) {
		out[s.Key] = s.Name
	}
	return out
}

type satelliteNames struct {
	at   time.Time
	path string // the file the list came from, "" when there is none
	list []satelliteEntry
	// names by key.
	names map[string]string
}

// satelliteFile reads satellites.xml (kept an hour): the list, the file it came
// from, and the names by key. All empty when the box serves no files or has
// none; the screen then writes the position.
func (h *Channels) satelliteFile(ctx context.Context) satelliteNames {
	key := box.Key(ctx)
	h.mu.Lock()
	if cur, ok := h.satNames[key]; ok && h.now().Sub(cur.at) < satellitesTTL {
		h.mu.Unlock()
		return cur
	}
	h.mu.Unlock()
	got := satelliteNames{at: h.now(), names: map[string]string{}}
	if files, ok := h.WC.(webcontrol.BoxFileReader); ok {
		for _, path := range []string{satellitesUser, satellitesSystem} {
			if data, err := files.ReadBoxFileMax(ctx, path, maxSatellites); err == nil {
				if list := parseSatelliteFile(data); len(list) > 0 {
					got.path, got.list = path, list
					for _, s := range list {
						got.names[s.Key] = s.Name
					}
					break
				}
			}
		}
	}
	h.mu.Lock()
	if h.satNames == nil {
		h.satNames = map[string]satelliteNames{}
	}
	h.satNames[key] = got
	h.mu.Unlock()
	return got
}

// satelliteNames is the names alone.
func (h *Channels) satelliteNames(ctx context.Context) map[string]string {
	return h.satelliteFile(ctx).names
}

// satelliteList counts the channels per place for the filter: satellites by
// position from west to east, then terrestrial and cable.
func satelliteList(channels []ChannelView, names map[string]string) []SatelliteView {
	count := map[string]int{}
	for _, c := range channels {
		if c.Satellite != "" && !c.Gone {
			count[c.Satellite]++
		}
	}
	out := make([]SatelliteView, 0, len(count))
	for k, n := range count {
		out = append(out, SatelliteView{Key: k, Name: names[k], Count: n})
	}
	rank := func(k string) int {
		switch k {
		case keyTerrestrial:
			return 100000
		case keyCable:
			return 100001
		}
		n, _ := strconv.Atoi(k)
		return n
	}
	for i := 1; i < len(out); i++ { // few entries: an insertion sort is enough
		for j := i; j > 0 && rank(out[j].Key) < rank(out[j-1].Key); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
