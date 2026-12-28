// Package tv is the contract between DreamHub's backend and the native TV
// screens of the Enigma2 plugin (docs/PLAN_TV.md, docs/TV_CONTRACT.md): which
// pages a TV may open, which building blocks draw them, the TV's own
// settings, and the version handshake that keeps an old plugin from breaking.
//
// The backend describes, the plugin draws: nothing here carries layout or a
// finished sentence, only codes, routes and numbers.
package tv

import (
	"errors"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// Version is the version of the TV contract. A field is never removed within
// a version; the plugin ignores fields it does not know.
const Version = 1

// HandshakeHeader is the header the plugin sends on /tv/pages:
// "v=1; blocks=tiles,grid,...".
const HandshakeHeader = "X-DreamHub-TV"

// Handshake is what the plugin says it can do.
type Handshake struct {
	V      int
	Blocks map[string]bool
}

// Handshake errors; the routes turn them into plain codes.
var (
	ErrHandshakeMissing = errors.New("tv: no " + HandshakeHeader + " header")
	ErrHandshakeInvalid = errors.New("tv: unreadable " + HandshakeHeader + " header")
)

// ParseHandshake reads "v=1; blocks=a,b". Keys and block names are case
// insensitive, spaces are ignored, unknown keys are skipped (a newer plugin
// may add some), a repeated block counts once. Without blocks the plugin can
// draw nothing, which is a valid answer.
func ParseHandshake(s string) (Handshake, error) {
	if strings.TrimSpace(s) == "" {
		return Handshake{}, ErrHandshakeMissing
	}
	h := Handshake{Blocks: map[string]bool{}}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return Handshake{}, ErrHandshakeInvalid
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "v":
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 1 {
				return Handshake{}, ErrHandshakeInvalid
			}
			h.V = n
		case "blocks":
			for _, b := range strings.Split(v, ",") {
				if b = strings.ToLower(strings.TrimSpace(b)); b != "" {
					h.Blocks[b] = true
				}
			}
		}
	}
	if h.V == 0 {
		return Handshake{}, ErrHandshakeInvalid
	}
	return h, nil
}

// Needs is what a page asks of the plugin: a contract version and the blocks
// it is drawn with.
type Needs struct {
	V      int      `json:"v"`
	Blocks []string `json:"blocks"`
}

// Page is one entry of the TV's menu. Title is a code (the plugin's gettext
// has the words); Source is the route that fills the page.
type Page struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Icon   string   `json:"icon"`
	Block  string   `json:"block"`
	Source string   `json:"source"`
	Needs  Needs    `json:"needs"`
	Rights []string `json:"rights"`
	// Titles are an extension page's names per language (two letters, always
	// "en"); Title is then the English one. Built-in pages have none.
	Titles map[string]string `json:"titles,omitempty"`
	// Tabs are the row ids a grid page shows as tabs, in order (each also a
	// code for the tab's title: tv.tab.<id>). Only the Mediathek has them.
	Tabs []string `json:"tabs,omitempty"`
	// App is set on the page of an extension: the page is a tile of the Apps
	// page and, with App.Start, of the start page (docs/TV_CONTRACT.md, "Apps").
	App *App `json:"app,omitempty"`
}

// App is the tile of an app: its one status line (codes and plain data, the
// plugin writes the words) and whether it also has a start tile.
type App struct {
	Status AppStatus `json:"status"`
	Start  bool      `json:"start,omitempty"`
}

// Status codes of an app's line. Text is data from the app (an event's title,
// a reading such as "212 W") and shown as plain text; At is a Unix time.
const (
	AppNext    = "next"    // the next event: Text = title, At = start
	AppNone    = "none"    // nothing to show (no event)
	AppOn      = "on"      // a switch is on; Text may carry a reading
	AppOff     = "off"     // a switch is off
	AppCount   = "count"   // several switches: Text = "2/3" on
	AppText    = "text"    // Text is the line
	AppUnknown = "unknown" // the state is not known
	AppOffline = "offline" // the app's source cannot be read
	AppPending = "pending" // not read yet
)

// AppStatus is the status line of an app.
type AppStatus struct {
	Code string `json:"code"`
	Text string `json:"text,omitempty"`
	At   int64  `json:"at,omitempty"`
}

// catalogue is the built-in pages in menu order. An extension's page is not
// given to Pages by the caller (docs/PLAN_TV.md, stage 6).
var catalogue = []Page{
	{
		ID: "home", Title: "tv.page.home", Icon: "home", Block: "tiles",
		Source: "/api/v1/tv/home",
		Needs:  Needs{V: 1, Blocks: []string{"tiles", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "tonight", Title: "tv.page.tonight", Icon: "tonight", Block: "listdetail",
		Source: "/api/v1/tv/tonight",
		Needs:  Needs{V: 1, Blocks: []string{"listdetail", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "mediathek", Title: "tv.page.mediathek", Icon: "library", Block: "grid",
		Source: "/api/v1/library/tv/rows/{id}", Tabs: []string{"films", "series", "continue", "watchlist"},
		Needs: Needs{V: 1, Blocks: []string{"grid", "filterbar", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "recordings", Title: "tv.page.recordings", Icon: "record", Block: "listdetail",
		Source: "/api/v1/library/tv/recordings",
		Needs:  Needs{V: 1, Blocks: []string{"listdetail", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "boxes", Title: "tv.page.boxes", Icon: "boxes", Block: "listdetail",
		Source: "/api/v1/tv/boxes",
		Needs:  Needs{V: 1, Blocks: []string{"listdetail", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "photos", Title: "tv.page.photos", Icon: "photos", Block: "slideshow",
		Source: "/api/v1/tv/photos",
		Needs:  Needs{V: 1, Blocks: []string{"slideshow", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "music", Title: "tv.page.music", Icon: "music", Block: "player",
		Source: "/api/v1/library/tv/music",
		Needs:  Needs{V: 1, Blocks: []string{"player", "states"}}, Rights: []string{string(perm.Watch)},
	},
	{
		ID: "settings", Title: "tv.page.settings", Icon: "settings", Block: "settings",
		Source: "/api/v1/tv/settings",
		Needs:  Needs{V: 1, Blocks: []string{"settings"}}, Rights: []string{string(perm.Watch)},
	},
}

// PagesAnswer is the answer of GET /tv/pages.
type PagesAnswer struct {
	V int `json:"v"`
	// Update: one side is too old for the other. Older says which one
	// ("plugin" or "backend"); both are empty when nothing is wrong.
	Update bool   `json:"update"`
	Older  string `json:"older,omitempty"`
	Pages  []Page `json:"pages"`
	// ConfirmExit: the plugin asks before the start page's EXIT ends it (tv.confirmExit).
	ConfirmExit bool `json:"confirmExit,omitempty"`
	// LargeText: the plugin draws its small texts larger (tv.largeText).
	LargeText bool `json:"largeText,omitempty"`
	// Discover: the profile may open Discovery and requests (only set for a plugin that negotiated the
	// folders; an older plugin gets the "discover" tab instead).
	Discover bool `json:"discover,omitempty"`
}

// FoldersBlocks are the blocks a plugin must say it can draw before the Library shows the folder tab
// (docs/PLAN_TV_LIBRARY_FOLDERS.md, B0): the grid, the list and the filter bar of the Library, the states, and
// the folder page itself.
var FoldersBlocks = []string{"grid", "listdetail", "filterbar", "states", "folders"}

// FoldersTabs are the tabs of the Mediathek when the folders are negotiated.
var FoldersTabs = []string{"films", "series", "recordings", "continue", "watchlist"}

func visibleTabs(hidden []string) []string {
	out := []string{}
	for _, id := range FoldersTabs {
		skip := false
		for _, h := range hidden {
			skip = skip || h == id
		}
		if !skip {
			out = append(out, id)
		}
	}
	if len(out) == 0 { // never a Mediathek without a tab
		return append(out, FoldersTabs...)
	}
	return out
}

// ShortcutsBlock is the block a plugin names when it can draw the start page shortcuts (`target`, `title`, `fact`
// on the tiles of `tv/home`) and knows the hidden Mediathek tabs (K5a / K-01). It is separate from the folders: a plugin
// that has only the folders keeps the answers it always had.
const ShortcutsBlock = "shortcuts"

// CanShortcuts says whether the plugin can draw the shortcut tiles and leave out hidden tabs.
func (h Handshake) CanShortcuts() bool { return h.Blocks[ShortcutsBlock] }

// CanFolders says whether the plugin can draw the folder tab.
func (h Handshake) CanFolders() bool { return knowsAll(h, FoldersBlocks) }

// UseFolders gives the Mediathek its five tabs (less the hidden ones, KeyMediathekHidden) and takes the separate Recordings page out of the menu. It does
// nothing, and says so, when the menu has no Mediathek (the user would be left without a way to the recordings).
func (a *PagesAnswer) UseFolders(hidden ...string) bool {
	have := false
	for _, p := range a.Pages {
		if p.ID == "mediathek" {
			have = true
		}
	}
	if !have {
		return false
	}
	kept := make([]Page, 0, len(a.Pages))
	for _, p := range a.Pages {
		switch p.ID {
		case "recordings":
			continue
		case "mediathek":
			p.Tabs = visibleTabs(hidden)
		}
		kept = append(kept, p)
	}
	a.Pages = kept
	return true
}

// Pages lists the pages the profile may open and the plugin can draw, in menu
// order. A page whose block the plugin does not know, or that needs a higher
// version than the plugin has, is left out; the latter also says the plugin
// is the old side. A plugin newer than this contract gets no pages: the
// backend is the old side.
func Pages(have perm.Set, h Handshake, extra ...Page) PagesAnswer {
	a := PagesAnswer{V: Version, Pages: []Page{}}
	if h.V > Version {
		a.Update, a.Older = true, "backend"
		return a
	}
	all := make([]Page, 0, len(catalogue)+len(extra))
	for _, p := range catalogue {
		if p.ID == "settings" { // the extensions' pages come before the settings
			all = append(all, extra...)
		}
		all = append(all, p)
	}
	for _, p := range all {
		if !mayOpen(have, p) {
			continue
		}
		if p.Needs.V > h.V {
			a.Update, a.Older = true, "plugin"
			continue
		}
		if !knowsAll(h, p.Needs.Blocks) {
			continue
		}
		a.Pages = append(a.Pages, p)
	}
	return a
}

func mayOpen(have perm.Set, p Page) bool {
	for _, r := range p.Rights {
		if !have.Has(perm.Perm(r)) {
			return false
		}
	}
	return true
}

func knowsAll(h Handshake, blocks []string) bool {
	for _, b := range blocks {
		if !h.Blocks[b] {
			return false
		}
	}
	return true
}

// The TV's own settings, all under "tv." and the box's (global): there is one
// TV profile per box, chosen by an administrator.
const (
	// KeyProfile is the id of the profile the TV signs in as; 0 means the
	// household's only profile (when there is exactly one, without a PIN).
	KeyProfile = "tv.profile"
	// KeyAutoSignIn: the TV signs in without asking for the profile's PIN.
	KeyAutoSignIn = "tv.autoSignIn"
	// KeyPinRemember: hours a PIN asked on the TV is remembered; 0 asks every time.
	KeyPinRemember = "tv.pinRemember"
	// KeyNextEpisode: offer the next episode when one ends.
	KeyNextEpisode = "tv.nextEpisode"
	// KeyNextEpisodeWait: seconds the offer waits before it plays.
	KeyNextEpisodeWait = "tv.nextEpisodeWait"
	// KeyConfirmExit: ask "quit DreamHub TV?" before the start page's EXIT ends the plugin. Off by default.
	KeyConfirmExit = "tv.confirmExit"
	// KeyLargeText: the plugin draws its small texts larger for the sofa. Off by default.
	KeyLargeText = "tv.largeText"
	// KeyForYouAI: the optional one-sentence "for the evening" row of the
	// start page, written by the AI. Off by default.
	KeyForYouAI = "tv.forYouAI"
	// KeyHomeParts: the parts of the start page in their order, comma
	// separated; a part that is not listed is off (HomeParts).
	KeyHomeParts = "tv.home.parts"
	// KeyHomeTiles: the start page's tiles in their order, comma separated;
	// empty means every tile there is, the built-in ones first (HomeTiles).
	KeyHomeTiles = "tv.home.tiles"
	// (KeyMediathekHidden is in shortcuts.go.)
	// KeyHomePhoneURL: the address the start page's *Open on your phone* tile puts into its QR code, for a
	// household that reaches DreamHub through a reverse proxy; empty = the box's own LAN address.
	KeyHomePhoneURL = "tv.home.phoneUrl"
)

// HomeParts are the parts of start page B, in the default order.
var HomeParts = []string{"continue", "tiles", "new"}

// DefaultHomeParts is the default of KeyHomeParts.
const DefaultHomeParts = "continue,tiles,new"

// SplitList reads a comma separated setting: trimmed, no empty and no double
// entries, at most max entries.
func SplitList(s string, max int) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] || len(out) >= max {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// PartsOf is the start page's parts the setting asks for: known ones only,
// in the order given.
func PartsOf(setting string) []string {
	out := []string{}
	for _, p := range SplitList(setting, len(HomeParts)) {
		for _, k := range HomeParts {
			if p == k {
				out = append(out, p)
			}
		}
	}
	return out
}

func ptr(n int64) *int64 { return &n }

// The photo server (Immich) the TV's photo page shows. The web only connects
// the source; there is no photo library in the web UI (docs/PLAN_TV.md, T-D9).
const (
	KeyImmichURL      = "immich.url"
	KeyImmichAPIKey   = "immich.apiKey"
	KeyImmichInterval = "immich.slideshowSeconds"
	KeyImmichAlbums   = "immich.albums" // the albums the TV shows: ids with commas, empty = every album
	KeyImmichScope    = "immich.scope"  // what the Photos timeline reads: "albums" (the chosen albums, default) or "library" (every picture of the server)
)

// ImmichSection registers the photo server's settings (shown by the generic
// form, Settings → Library).
func ImmichSection() settings.Section {
	g := settings.ScopeGlobal
	return settings.Section{
		ID: "immich", Label: "settings.immich", Tab: settings.TabTV,
		Fields: []settings.Field{
			{Key: KeyImmichURL, Type: settings.TypeString, Scope: g, Label: "settings.immich.url"},
			{Key: KeyImmichAPIKey, Type: settings.TypeSecret, Scope: g, Label: "settings.immich.apiKey"},
			{Key: KeyImmichInterval, Type: settings.TypeInt, Scope: g, Label: "settings.immich.slideshowSeconds", Default: int64(8), Min: ptr(3), Max: ptr(60)},
			{Key: KeyImmichAlbums, Type: settings.TypeString, Scope: g, Label: "settings.immich.albums", Default: "", Hidden: true},
			{Key: KeyImmichScope, Type: settings.TypeEnum, Scope: g, Label: "settings.immich.scope", Default: "albums", Options: []string{"albums", "library"}, Hidden: true},
		},
	}
}

// SettingsSection registers the TV's settings. The fields are hidden from the
// generic web form: the TV card of the settings edits them (docs/PLAN_TV.md,
// T-D10).
func SettingsSection() settings.Section {
	g := settings.ScopeGlobal
	return settings.Section{
		ID: "tv", Label: "settings.tv", Tab: settings.TabTV,
		Fields: []settings.Field{
			{Key: KeyProfile, Type: settings.TypeInt, Scope: g, Label: "settings.tv.profile", Default: int64(0), Min: ptr(0), Hidden: true},
			{Key: KeyAutoSignIn, Type: settings.TypeBool, Scope: g, Label: "settings.tv.autoSignIn", Default: true, Hidden: true},
			{Key: KeyPinRemember, Type: settings.TypeInt, Scope: g, Label: "settings.tv.pinRemember", Default: int64(0), Min: ptr(0), Max: ptr(720), Hidden: true},
			{Key: KeyNextEpisode, Type: settings.TypeBool, Scope: g, Label: "settings.tv.nextEpisode", Default: true, Hidden: true},
			{Key: KeyNextEpisodeWait, Type: settings.TypeInt, Scope: g, Label: "settings.tv.nextEpisodeWait", Default: int64(10), Min: ptr(3), Max: ptr(60), Hidden: true},
			{Key: KeyConfirmExit, Type: settings.TypeBool, Scope: g, Label: "settings.tv.confirmExit", Default: false, Hidden: true},
			{Key: KeyLargeText, Type: settings.TypeBool, Scope: g, Label: "settings.tv.largeText", Default: false, Hidden: true},
			{Key: KeyForYouAI, Type: settings.TypeBool, Scope: g, Label: "settings.tv.forYouAI", Default: false, Hidden: true},
			{Key: KeyHomeParts, Type: settings.TypeString, Scope: g, Label: "settings.tv.homeParts", Default: DefaultHomeParts, Hidden: true},
			{Key: KeyHomeTiles, Type: settings.TypeString, Scope: g, Label: "settings.tv.homeTiles", Default: "", Hidden: true},
			{Key: KeyMediathekHidden, Type: settings.TypeString, Scope: g, Label: "settings.tv.mediathekHidden", Default: "", Hidden: true},
			{Key: KeyHomePhoneURL, Type: settings.TypeString, Scope: g, Label: "settings.tv.homePhoneUrl", Default: "", Hidden: true, WebURL: true},
			{Key: KeyOnboarded, Type: settings.TypeBool, Scope: g, Label: "settings.tv.onboarded", Default: false, Hidden: true},
			{Key: KeyOnboardingLater, Type: settings.TypeInt, Scope: g, Label: "settings.tv.onboardingLater", Default: int64(0), Min: ptr(0), Hidden: true},
		},
	}
}

// ProfileChoice is a profile the TV could sign in as.
type ProfileChoice struct {
	ID   int64
	Name string
}

// Choice is one option of a "choice" item. Value is always a string; Label is
// a code, or (for the profiles) the profile's own name.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Item is one line of the TV's settings list: type "switch", "number" or
// "choice". Label and section titles are codes.
type Item struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"`
	Label   string   `json:"label"`
	Default any      `json:"default"`
	Min     *int64   `json:"min,omitempty"`
	Max     *int64   `json:"max,omitempty"`
	Unit    string   `json:"unit,omitempty"`
	Choices []Choice `json:"choices,omitempty"`
}

// SettingsSectionView is a group of items.
type SettingsSectionView struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Items []Item `json:"items"`
}

// SettingsAnswer is the answer of GET /tv/settings: the schema the plugin's
// generic settings list draws, and the current values by key.
type SettingsAnswer struct {
	V        int                   `json:"v"`
	Sections []SettingsSectionView `json:"sections"`
	Values   map[string]any        `json:"values"`
}

// BuildSettings builds the schema and the values. The registered section is
// the single source of keys, defaults and limits.
func BuildSettings(vals settings.Values, profiles []ProfileChoice) SettingsAnswer {
	field := map[string]settings.Field{}
	for _, f := range SettingsSection().Fields {
		field[f.Key] = f
	}
	item := func(key, typ, unit string) Item {
		f := field[key]
		return Item{Key: key, Type: typ, Label: "tv.setting." + strings.TrimPrefix(key, "tv."), Default: f.Default, Min: f.Min, Max: f.Max, Unit: unit}
	}
	prof := item(KeyProfile, "choice", "")
	prof.Min, prof.Max = nil, nil
	prof.Choices = []Choice{{Value: "0", Label: "tv.settings.profileOnly"}}
	for _, p := range profiles {
		prof.Choices = append(prof.Choices, Choice{Value: strconv.FormatInt(p.ID, 10), Label: p.Name})
	}
	a := SettingsAnswer{V: Version, Values: map[string]any{}, Sections: []SettingsSectionView{
		{ID: "signin", Title: "tv.settings.signin", Items: []Item{
			prof, item(KeyAutoSignIn, "switch", ""), item(KeyPinRemember, "number", "hours"),
		}},
		{ID: "playback", Title: "tv.settings.playback", Items: []Item{
			item(KeyNextEpisode, "switch", ""), item(KeyNextEpisodeWait, "number", "seconds"),
		}},
		{ID: "plugin", Title: "tv.settings.plugin", Items: []Item{
			item(KeyConfirmExit, "switch", ""), item(KeyLargeText, "switch", ""),
		}},
		{ID: "assistant", Title: "tv.settings.assistant", Items: []Item{
			item(KeyForYouAI, "switch", ""),
		}},
	}}
	for _, f := range field {
		if f.Key == KeyHomeParts || f.Key == KeyHomeTiles || f.Key == KeyMediathekHidden || f.Key == KeyHomePhoneURL || f.Key == KeyOnboarded || f.Key == KeyOnboardingLater {
			continue // start page B's layout is set in the web; the TV's list does not carry it
		}
		if v, ok := vals[f.Key]; ok {
			a.Values[f.Key] = v
		} else {
			a.Values[f.Key] = f.Default
		}
	}
	return a
}

// SofaKeys are the settings the TV itself may change (N3): what makes sense
// with a remote in hand. Who the TV signs in as, and how long a PIN is
// remembered, are decided in the web, never from the TV.
var SofaKeys = []string{KeyNextEpisode, KeyNextEpisodeWait, KeyConfirmExit, KeyLargeText, KeyForYouAI}

// IsSofaKey says whether the TV may change key.
func IsSofaKey(key string) bool {
	for _, k := range SofaKeys {
		if k == key {
			return true
		}
	}
	return false
}
