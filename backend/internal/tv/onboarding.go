package tv

import "strconv"

// The TV's first-start wizard (docs/PLAN_TV_HOME_SHORTCUTS.md, D8). The backend describes the steps with the
// blocks the plugin already draws (`settings`, `dialog`, `tiles`); nothing is written before the summary's plan is
// applied.

const (
	// KeyOnboarded: the wizard ran, or the person said *don't show again*, or the installation is older than the
	// wizard (a migration sets it for every existing database).
	KeyOnboarded = "tv.onboarded"
	// KeyOnboardingLater: Unix time of the last *later*; the wizard stays away for LaterHours after it.
	KeyOnboardingLater = "tv.onboardingLater"
)

// LaterHours is how long *Later* keeps the wizard away.
const LaterHours = 24

// Preset is a start layout of the wizard: values of D2 (tiles) and D5 (hidden tabs), nothing else. The order of the
// tabs is fixed, so "series first" hides *Filme*, which a tile still opens.
type Preset struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"` // a translation code
	Tiles  []string `json:"tiles"`
	Hidden []string `json:"hidden"`
}

// Presets in the order the wizard offers them.
var Presets = []Preset{
	{ID: "films", Label: "tv.onboarding.preset.films", Tiles: []string{"mediathek:films", "mediathek:series", "mediathek:continue", "tonight", "recording", "boxes"}, Hidden: []string{}},
	{ID: "series", Label: "tv.onboarding.preset.series", Tiles: []string{"mediathek:series", "mediathek:continue", "mediathek:films", "tonight", "recording", "boxes"}, Hidden: []string{"films"}},
	{ID: "recordings", Label: "tv.onboarding.preset.recordings", Tiles: []string{"mediathek:recordings", "mediathek:continue", "mediathek:films", "mediathek:series", "tonight", "recording"}, Hidden: []string{"films", "series"}},
}

// PresetOf finds a preset by id.
func PresetOf(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Join makes the value of a comma separated setting.
func Join(ids []string) string {
	s := ""
	for i, id := range ids {
		if i > 0 {
			s += ","
		}
		s += id
	}
	return s
}

// Step is one page of the wizard. Block is the block the plugin draws it with: `settings` (Items), `tiles`
// (Presets) or `dialog` (Actions). Titles and texts are codes.
type Step struct {
	ID       string   `json:"id"`
	Block    string   `json:"block"`
	Title    string   `json:"title"`
	Text     string   `json:"text,omitempty"`
	Optional bool     `json:"optional,omitempty"`
	Items    []Item   `json:"items,omitempty"`
	Presets  []Preset `json:"presets,omitempty"`
	Actions  []string `json:"actions,omitempty"`
}

// OnboardingAnswer is the answer of GET /tv/onboarding.
type OnboardingAnswer struct {
	V int `json:"v"`
	// Due: the plugin shows the wizard now (not onboarded, not postponed). `?reopen=1` makes it true: the TV
	// settings' entry opens it any time.
	Due bool `json:"due"`
	// Enabled: the wizard and the pairing are switched on on this server (DREAMHUB_TV_WIZARD); the plugin shows the
	// settings entry only then. An old backend does not say (and has no wizard at all).
	Enabled   bool   `json:"enabled"`
	Onboarded bool   `json:"onboarded"`
	Steps     []Step `json:"steps"`
	// Current: what the steps start with (the values now in force), by key; `preset` is the id of the matching
	// preset or empty.
	Current map[string]any `json:"current"`
	// Plan, Dismiss, Pair are the routes of the summary, of *Later* / *Don't show again* and of the phone step.
	Plan    string `json:"plan"`
	Dismiss string `json:"dismiss"`
	Pair    string `json:"pair"`
}

// BuildOnboarding builds the steps. profiles are the choices of the profile step.
func BuildOnboarding(profiles []ProfileChoice, onboarded, due bool, vals map[string]any) OnboardingAnswer {
	prof := Item{Key: KeyProfile, Type: "choice", Label: "tv.setting.profile", Default: int64(0),
		Choices: []Choice{{Value: "0", Label: "tv.settings.profileOnly"}}}
	for _, p := range profiles {
		prof.Choices = append(prof.Choices, Choice{Value: strconv.FormatInt(p.ID, 10), Label: p.Name})
	}
	steps := []Step{
		{ID: "welcome", Block: "settings", Title: "tv.onboarding.welcome", Text: "tv.onboarding.welcome.text",
			Items: []Item{{Key: KeyLargeText, Type: "switch", Label: "tv.setting.largeText", Default: false}}},
		{ID: "profile", Block: "settings", Title: "tv.onboarding.profile", Text: "tv.onboarding.profile.text", Items: []Item{prof}},
		{ID: "preset", Block: "tiles", Title: "tv.onboarding.preset", Text: "tv.onboarding.preset.text", Presets: Presets},
		{ID: "summary", Block: "dialog", Title: "tv.onboarding.summary", Text: "tv.onboarding.summary.text", Actions: []string{"apply", "back"}},
		// After the summary: a phone is signed in as the profile the TV has saved, and that is the chosen one only once the
		// summary's plan is applied (P2).
		{ID: "phone", Block: "dialog", Title: "tv.onboarding.phone", Text: "tv.onboarding.phone.text", Optional: true, Actions: []string{"pair", "skip"}},
	}
	cur := map[string]any{"preset": MatchingPreset(vals)}
	for _, k := range []string{KeyLargeText, KeyProfile} {
		if v, ok := vals[k]; ok {
			cur[k] = v
		}
	}
	return OnboardingAnswer{V: Version, Enabled: true, Due: due, Onboarded: onboarded, Steps: steps, Current: cur,
		Plan: "/api/v1/tv/onboarding/plan", Dismiss: "/api/v1/tv/onboarding/dismiss", Pair: "/api/v1/tv/pair"}
}

// MatchingPreset is the id of the preset the stored tiles and hidden tabs equal, or "".
func MatchingPreset(vals map[string]any) string {
	tiles, _ := vals[KeyHomeTiles].(string)
	hidden, _ := vals[KeyMediathekHidden].(string)
	for _, p := range Presets {
		if tiles == Join(p.Tiles) && Join(HiddenTabs(hidden)) == Join(p.Hidden) {
			return p.ID
		}
	}
	return ""
}

// DisabledOnboarding is the answer while the wizard and the pairing are switched off on the server
// (DREAMHUB_TV_WIZARD=0): no steps, never due, not even for a reopening.
func DisabledOnboarding(onboarded bool) OnboardingAnswer {
	return OnboardingAnswer{V: Version, Onboarded: onboarded, Steps: []Step{}, Current: map[string]any{}}
}
