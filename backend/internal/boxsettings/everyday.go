package boxsettings

import "encoding/json"

// The everyday list (docs/BOXSETTINGS_PLAN.md, "Everyday settings"): the
// settings people actually change, in categories with plain titles and
// descriptions. DreamHub's catalogue only names the setting (its key, its
// category, an id the web UI has the texts for); the value, the choices and
// the risk come from the box and the lists in lists.go. A key the box does
// not have is left out, never shown greyed.

// Category ids, in the order the page shows them (the web UI has their names).
const (
	EdCatRecording = "recording"
	EdCatTimeshift = "timeshift"
	EdCatEPG       = "epg"
	EdCatChannels  = "channels"
	EdCatPicture   = "picture"
	EdCatCEC       = "cec"
	EdCatPower     = "power"
	EdCatLanguage  = "language"
)

// Everyday is one entry of the catalogue.
type Everyday struct {
	// ID is the id of the texts (`boxsettings.everyday.item.<id>`).
	ID       string
	Category string
	// Keys are the config keys that can hold the setting, in order of
	// preference: boxes differ (DreamOS, VTi).
	Keys []string
}

// EverydayList is the catalogue.
var EverydayList = []Everyday{
	{"recMarginBefore", EdCatRecording, []string{"config.recording.margin_before"}},
	{"recMarginAfter", EdCatRecording, []string{"config.recording.margin_after"}},
	{"recFolder", EdCatRecording, []string{"config.usage.default_path"}},
	{"recTimerFolder", EdCatRecording, []string{"config.usage.timer_path"}},
	{"recInstantFolder", EdCatRecording, []string{"config.usage.instantrec_path"}},
	{"recFileName", EdCatRecording, []string{"config.recording.filename_composition"}},
	{"recAscii", EdCatRecording, []string{"config.recording.ascii_filenames"}},
	{"recAskZap", EdCatRecording, []string{"config.recording.asktozap"}},
	{"recMessage", EdCatRecording, []string{"config.usage.show_message_when_recording_starts"}},
	{"recMode", EdCatRecording, []string{"config.usage.record_mode"}},
	{"tsFolder", EdCatTimeshift, []string{"config.usage.timeshift_path"}},
	{"tsInfobarSkip", EdCatTimeshift, []string{"config.usage.show_infobar_on_skip"}},
	{"epgDays", EdCatEPG, []string{"config.misc.epgcache_timespan"}},
	{"epgOutdated", EdCatEPG, []string{"config.misc.epgcache_outdated_timespan"}},
	{"epgTransponderTime", EdCatEPG, []string{"config.misc.useTransponderTime"}},
	{"chInfobarZap", EdCatChannels, []string{"config.usage.show_infobar_on_zap"}},
	{"chInfobarEvent", EdCatChannels, []string{"config.usage.show_infobar_on_event_change"}},
	{"chInfobarTimeout", EdCatChannels, []string{"config.usage.infobar_timeout"}},
	{"chProgress", EdCatChannels, []string{"config.usage.show_event_progress_in_servicelist"}},
	{"chRadioMode", EdCatChannels, []string{"config.usage.e1like_radio_mode"}},
	{"avPort", EdCatPicture, []string{"config.av.videoport"}},
	{"avMode", EdCatPicture, []string{"config.av.videomode.HDMI"}},
	{"avColor", EdCatPicture, []string{"config.av.colorformat"}},
	{"avPolicy43", EdCatPicture, []string{"config.av.policy_43"}},
	{"avPolicy169", EdCatPicture, []string{"config.av.policy_169"}},
	{"avWss", EdCatPicture, []string{"config.av.wss"}},
	{"cecEnabled", EdCatCEC, []string{"config.hdmicec.enabled", "config.cec.enabled"}},
	{"cecTvWake", EdCatCEC, []string{"config.hdmicec.control_tv_wakeup"}},
	{"cecTvStandby", EdCatCEC, []string{"config.hdmicec.control_tv_standby"}},
	{"cecSendPower", EdCatCEC, []string{"config.cec.sendpower"}},
	{"cecReceivePower", EdCatCEC, []string{"config.cec.receivepower"}},
	{"pwZapWake", EdCatPower, []string{"config.usage.standby_zaptimer_wakeup"}},
	{"pwHddStandby", EdCatPower, []string{"config.usage.hdd_standby"}},
	{"pwDisplayBright", EdCatPower, []string{"config.lcd.bright"}},
	{"pwDisplayStandby", EdCatPower, []string{"config.lcd.standby"}},
	{"locOsd", EdCatLanguage, []string{"config.osd.language"}},
	{"locZone", EdCatLanguage, []string{"config.timezone.zone"}},
	{"locLevel", EdCatLanguage, []string{"config.usage.setup_level"}},
}

// CategoryOrder is the order of the categories.
var CategoryOrder = []string{EdCatRecording, EdCatTimeshift, EdCatEPG, EdCatChannels, EdCatPicture, EdCatCEC, EdCatPower, EdCatLanguage}

// EverydayItem is a catalogue entry found on this box.
type EverydayItem struct {
	ID         string `json:"id"`
	SectionKey string `json:"sectionKey"`
	Item       Item   `json:"item"`
}

// EverydayGroup is a category with the settings this box has.
type EverydayGroup struct {
	Category string         `json:"category"`
	Items    []EverydayItem `json:"items"`
}

// Everyday lists the catalogue's settings this box has, by category; a
// category without any is left out.
func (c *Catalog) Everyday() []EverydayGroup {
	byPath := map[string]EverydayItem{}
	for _, s := range c.sections {
		for _, it := range s.items {
			if _, seen := byPath[it.Path]; !seen {
				byPath[it.Path] = EverydayItem{SectionKey: s.info.Key, Item: it}
			}
		}
	}
	groups := map[string][]EverydayItem{}
	for _, e := range EverydayList {
		for _, k := range e.Keys {
			if found, ok := byPath[k]; ok {
				found.ID = e.ID
				groups[e.Category] = append(groups[e.Category], found)
				break
			}
		}
	}
	out := []EverydayGroup{}
	for _, cat := range CategoryOrder {
		if items := groups[cat]; len(items) > 0 {
			out = append(out, EverydayGroup{Category: cat, Items: items})
		}
	}
	return out
}

// ValueText is an item's value in words for a line of a comparison: a choice
// by the box's own label, a switch as yes / no, the rest as it is.
func ValueText(it Item) string {
	for _, c := range it.Choices {
		if sameJSON(c.Value, it.Value) {
			return c.Label
		}
	}
	switch v := it.Value.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	b, _ := json.Marshal(it.Value)
	return string(b)
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
