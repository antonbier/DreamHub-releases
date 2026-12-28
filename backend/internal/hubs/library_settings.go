package hubs

import (
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// Settings → Library: the library's own setting (the servers and the data
// sources it reads are connector sections on the same tab).

// KeyLibrarySourcePreference decides which source the big Play button
// uses when a title is on several (docs/PLAN_LIBRARY.md, decision 8).
const KeyLibrarySourcePreference = "library.sourcePreference"

// KeyLibraryPluginData: use what other plugins on this receiver already know
// about titles (EventDataManager) — read only, in memory, on the local box only.
const KeyLibraryPluginData = connector.KeyLibraryPluginData

// Values of KeyLibrarySourcePreference.
const (
	// SourceAuto: complete before incomplete, then by where it plays — the
	// box for the TV, a server for the browser — then the servers in list order.
	SourceAuto   = "auto"
	SourceBox    = "box_first"    // the box's own recording first
	SourceServer = "server_first" // a server first, the box as the last resort
)

// LibrarySettingsSection is the library's settings section.
func LibrarySettingsSection() settings.Section {
	return settings.Section{
		ID:    "library",
		Label: "settings.library",
		Tab:   settings.TabLibrary,
		Fields: []settings.Field{
			{Key: KeyLibrarySourcePreference, Type: settings.TypeEnum, Scope: settings.ScopeGlobal, Label: "settings.library.sourcePreference", Default: SourceAuto, Options: []string{SourceAuto, SourceBox, SourceServer}},
			{Key: KeyLibraryPluginData, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.library.pluginData", Default: true},
		},
	}
}
