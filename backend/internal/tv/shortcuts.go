package tv

import "strings"

// The shortcuts of start page B and the hideable Mediathek tabs (docs/PLAN_TV_HOME_SHORTCUTS.md, D2 and D5).

// KeyMediathekHidden: Mediathek tabs the TV does not show, comma separated, hide only (the order is fixed).
// Never all five: such a value is ignored. Set in the web, not from the TV.
const KeyMediathekHidden = "tv.mediathek.hidden"

// HiddenTabs reads KeyMediathekHidden: known tab ids only, no doubles, in the fixed tab order. All tabs hidden
// is not allowed, so the setting is ignored then (a Mediathek with no tab would be a dead end).
func HiddenTabs(s string) []string {
	want := map[string]bool{}
	for _, id := range SplitList(s, len(FoldersTabs)*2) {
		want[id] = true
	}
	out := []string{}
	for _, id := range FoldersTabs {
		if want[id] {
			out = append(out, id)
		}
	}
	if len(out) >= len(FoldersTabs) {
		return []string{}
	}
	return out
}

// Target is what a start tile opens: a page of the menu bar, or a Mediathek tab (Tab set).
type Target struct {
	ID    string `json:"id"`
	Page  string `json:"page"`
	Tab   string `json:"tab,omitempty"`
	Icon  string `json:"icon"`
	Title string `json:"title"` // a translation code, the plugin writes the words
}

// Targets are the shortcuts a tile can have, in the order the web offers them. `recording` (the next timer)
// and `app-<id>` (an extension's start tile) are tiles of their own and not in this list; `evening` is the old
// id of `tonight`.
var Targets = []Target{
	{ID: "mediathek:films", Page: "mediathek", Tab: "films", Icon: "library", Title: "tv.tab.films"},
	{ID: "mediathek:series", Page: "mediathek", Tab: "series", Icon: "library", Title: "tv.tab.series"},
	{ID: "mediathek:recordings", Page: "mediathek", Tab: "recordings", Icon: "record", Title: "tv.tab.recordings"},
	{ID: "mediathek:continue", Page: "mediathek", Tab: "continue", Icon: "library", Title: "tv.tab.continue"},
	{ID: "mediathek:watchlist", Page: "mediathek", Tab: "watchlist", Icon: "library", Title: "tv.tab.watchlist"},
	{ID: "tonight", Page: "tonight", Icon: "tonight", Title: "tv.page.tonight"},
	{ID: "boxes", Page: "boxes", Icon: "boxes", Title: "tv.page.boxes"},
	{ID: "apps", Page: "apps", Icon: "apps", Title: "tv.page.apps"},
	{ID: "photos", Page: "photos", Icon: "photos", Title: "tv.page.photos"},
	{ID: "music", Page: "music", Icon: "music", Title: "tv.page.music"},
	{ID: "discover", Page: "discover", Icon: "discover", Title: "tv.page.discover"},
}

// RecordingTarget is the built-in `recording` tile (the next timer): it opens the evening page, as before.
var RecordingTarget = Target{ID: "recording", Page: "tonight", Icon: "record", Title: "tv.tile.recording"}

// TargetOf finds a shortcut by id. `evening` answers as `tonight`; `recording` is its own tile.
func TargetOf(id string) (Target, bool) {
	id = strings.TrimSpace(id)
	if id == "evening" {
		id = "tonight"
	}
	if id == RecordingTarget.ID {
		return RecordingTarget, true
	}
	for _, t := range Targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}
