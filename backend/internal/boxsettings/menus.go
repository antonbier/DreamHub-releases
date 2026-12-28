package boxsettings

import "strings"

// Menus: a Dreambox lists its settings as about a hundred sections — ten menus
// of its own and a config tree walked by key name (Gemini plugins, every
// plugin's own settings, internal groups). That is no way to find anything, so
// each section is put under one menu named like the menus of a VU+ box with
// VTi (docs/design/box-manage-mock.html): the same names on every box. A box
// whose own list is short and clean (no config tree) keeps it as it is: Menu
// stays empty.

// Menu ids, in the order the list shows them (the UI translates the names).
const (
	MenuAV        = "av"
	MenuRecording = "recording"
	MenuUI        = "ui"
	MenuCEC       = "cec"
	MenuChannels  = "channels"
	MenuSystem    = "system"
	MenuKeys      = "keys"
	MenuTimer     = "timer"
	MenuTimeshift = "timeshift"
	MenuNetwork   = "network"
	MenuReception = "reception"
	MenuParental  = "parental"
	MenuPlugins   = "plugins"
)

// MenuOrder is the order of the menus in the list.
var MenuOrder = []string{MenuAV, MenuRecording, MenuUI, MenuCEC, MenuChannels, MenuSystem, MenuKeys, MenuTimer, MenuTimeshift, MenuNetwork, MenuReception, MenuParental, MenuPlugins}

// byName is the menu of a section by the name the box gives it (a setup menu's
// key, or the last part of a tree section's key: "tree.settings.recording" →
// "recording"). Lower case.
var byName = map[string]string{
	// the box's own setup menus
	"avsetup": MenuAV, "usage": MenuSystem, "timezone": MenuSystem, "harddisk": MenuRecording,
	"keyboard": MenuKeys, "rc": MenuKeys, "osd": MenuUI, "lcd": MenuUI, "led": MenuUI, "satconfig": MenuReception,
	// the config tree
	"av": MenuAV, "audio": MenuAV, "pep": MenuAV,
	"cec":       MenuCEC,
	"recording": MenuRecording, "movielist": MenuRecording, "storage": MenuRecording, "storage_options": MenuRecording,
	"advancedmovieselection": MenuRecording, "media_database": MenuRecording, "mediaplayer": MenuRecording, "mpgz": MenuRecording,
	"skin": MenuUI, "styles": MenuUI, "fp": MenuUI, "gbackground": MenuUI, "tv": MenuUI, "osd.": MenuUI,
	"servicelist": MenuChannels, "radio": MenuChannels, "startupservice": MenuChannels, "startupserviceleavingstandbymode": MenuChannels,
	"inputdevices": MenuKeys, "seek": MenuTimeshift,
	"sleeptimer": MenuTimer,
	"network":    MenuNetwork, "streamservices": MenuNetwork, "geminiwebremote": MenuNetwork,
	"nims": MenuReception, "sec": MenuReception, "ci": MenuReception,
	"parentalcontrol": MenuParental, "parental": MenuParental, "gemininetcast": MenuPlugins, "gsripper": MenuPlugins,
	"misc": MenuSystem, "expert": MenuSystem, "log": MenuSystem, "cmdline": MenuSystem, "usage.": MenuSystem, "timezone.": MenuSystem,
	// plugins that belong to a menu
	"plugins.autotimer": MenuTimer, "plugins.epgrefresh": MenuTimer, "plugins.epgsearch": MenuTimer,
	"plugins.automatictimerlistcleanup": MenuTimer, "plugins.serienrec": MenuTimer, "plugins.eventdatamanager": MenuTimer,
	"plugins.webinterface": MenuNetwork, "plugins.upnp": MenuNetwork, "plugins.mediaserver": MenuNetwork,
	"plugins.mediarenderer": MenuNetwork, "plugins.dreamhub": MenuNetwork,
	"plugins.servicescanupdates":  MenuReception,
	"plugins.configurationbackup": MenuSystem, "plugins.softwaremanager": MenuSystem, "plugins.updatechecker": MenuSystem,
	"plugins.githubpluginupdater": MenuSystem, "plugins.skinreloader": MenuUI,
}

// MenuOf is the menu a section belongs to: tree sections of Gemini and of the
// other plugins are "plugins" unless a plugin is named above; anything the list
// does not know goes to "system", so no setting is ever left out.
func MenuOf(key string) string {
	k := strings.ToLower(key)
	switch {
	case strings.HasPrefix(k, "tree.gp."):
		return MenuPlugins
	case strings.HasPrefix(k, "tree.settings."):
		k = strings.TrimPrefix(k, "tree.settings.")
	case strings.HasPrefix(k, "tree."):
		k = strings.TrimPrefix(k, "tree.")
	}
	if m, ok := byName[k]; ok {
		return m
	}
	if strings.HasPrefix(k, "plugins.") {
		return MenuPlugins
	}
	return MenuSystem
}
