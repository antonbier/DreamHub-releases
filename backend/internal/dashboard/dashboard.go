// Package dashboard implements the personal dashboard (CONCEPT.md,
// "Dashboard (decided: tiles)"): a per-user layout of tiles, saved directly
// rather than through preview-and-confirm — like DreamHub's own settings,
// it's the app's own state, not a device change (PRINCIPLES.md, "Preview
// and confirm").
//
// Two kinds of tile: the built-in ones from a fixed catalog (see catalog
// below), one of each, and custom tiles — saved views with criteria over a
// hub's view source (CONCEPT.md: source + filters + sort + limit +
// display; internal/hub/view.go), any number up to MaxCustomTiles.
package dashboard

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Tile is one tile on the dashboard. For a built-in tile, Label is always
// the catalog's current value for Type — never trust or store a
// caller-supplied label. A custom tile has Type "custom", its own ID and
// Custom; its title is the user's own text, not an i18n key.
type Tile struct {
	Type   string  `json:"type"`
	ID     string  `json:"id,omitempty"`
	Label  string  `json:"label"`
	Width  int     `json:"width"`
	Hidden bool    `json:"hidden"`
	Custom *Custom `json:"custom,omitempty"`
}

// TypeCustom is the Type of every custom tile.
const TypeCustom = "custom"

// MaxCustomTiles caps custom tiles per dashboard.
const MaxCustomTiles = 12

// Custom is a custom tile's saved view.
type Custom struct {
	Title   string        `json:"title"`
	Source  string        `json:"source"`
	Query   hub.ViewQuery `json:"query"`
	Display string        `json:"display"` // "list", "count" or "posters" (items with a picture)
}

// key identifies a tile within a layout: its type for built-ins, its ID
// for custom tiles.
func (t Tile) key() string {
	if t.Type == TypeCustom {
		return "custom:" + t.ID
	}
	return t.Type
}

// Layout is a dashboard's tiles, in display order.
type Layout struct {
	Tiles []Tile `json:"tiles"`
	// FromTemplate: the profile hasn't made its own start page yet and sees
	// the one an admin designed for its role (docs/archive/PROFILES_PLAN.md, P4).
	FromTemplate bool `json:"fromTemplate,omitempty"`
}

type tileType struct {
	ID           string
	Label        string
	DefaultWidth int
	// First puts the tile at the top when a stored layout is loaded without
	// it (an upgrade added it), instead of at the end. A layout being saved
	// without it still gets it at the end, keeping the caller's order.
	First bool
	// Hidden: offered in edit mode but not shown until switched on — a
	// cover row isn't part of the default layout (CONCEPT.md, DESIGN.md).
	Hidden bool
	// Perm, when set, is needed to see the tile at all (internal/perm).
	Perm perm.Perm
}

// catalog is the fixed set of built-in tile types, each backed by data an
// existing endpoint already provides — the layout (this type, its width,
// whether it is hidden, its position) is what is stored. Start page
// simplification (docs/design/start-mock.html, 2026-11-26): 26 types became
// 15; the ones that went are tileAliases of the one that took over.
var catalog = []tileType{
	// What is still open to set up (docs/archive/PLAN_AFTER_0.11.md, H3): one line that
	// opens into the list; ticks itself and goes by itself; the checks are the
	// page's own calls, nothing is stored but the person's "hide" (a global
	// setting). Setting up is the admin's to do.
	{ID: "help.firstSteps", Label: "dashboard.tile.firstSteps", DefaultWidth: 4, First: true, Perm: perm.SettingsGlobal},
	// The search field of the start page (the same search as Ctrl+K, and the assistant).
	{ID: "search.ask", Label: "dashboard.tile.searchAsk", DefaultWidth: 4, First: true},
	// What the box shows now (GET /api/v1/control/current), TV or radio.
	{ID: "control.nowPlaying", Label: "dashboard.tile.nowPlaying", DefaultWidth: 2},
	// The next timers and the episodes SerienRecorder will record, in one list.
	{ID: "timers.upcoming", Label: "dashboard.tile.timersUpcoming", DefaultWidth: 2},
	// Started films and episodes of every server and the recordings stopped
	// half-way (GET /api/v1/library/continue, /api/v1/media/continue).
	{ID: "library.continue", Label: "dashboard.tile.libraryContinue", DefaultWidth: 4},
	// Quiet while all is well; says what is not otherwise: hubs that are not
	// available, timer clashes, a full disk, updates.
	{ID: "hubs.status", Label: "dashboard.tile.hubsStatus", DefaultWidth: 4},
	// Opt-in tiles (hidden until the gallery in edit mode adds them), each
	// backed by an endpoint that exists.
	// The favourite bouquet's channels with now and next (GET /api/v1/guide/nownext).
	{ID: "guide.favourites", Label: "dashboard.tile.guideFavourites", DefaultWidth: 2, Hidden: true},
	// Seven days of timers (GET /api/v1/timers).
	{ID: "timers.week", Label: "dashboard.tile.timersWeek", DefaultWidth: 4, Hidden: true},
	// The newest titles of the servers (GET /api/v1/library/items?sort=added).
	{ID: "library.recent", Label: "dashboard.tile.libraryRecent", DefaultWidth: 4, Hidden: true},
	// The request manager's newest requests (GET /api/v1/library/requests/list).
	{ID: "library.requests", Label: "dashboard.tile.libraryRequests", DefaultWidth: 2, Hidden: true},
	// Newest, not yet watched, biggest recordings behind one switch.
	{ID: "media.recent", Label: "dashboard.tile.mediaRecent", DefaultWidth: 2, Hidden: true},
	// Long broadcasts from 20:15 in the first bouquet, and today's picks.
	{ID: "guide.tonight", Label: "dashboard.tile.tonight", DefaultWidth: 2, Hidden: true},
	// The followed series and their notes (GET /api/v1/library/follows).
	{ID: "library.follows", Label: "dashboard.tile.libraryFollows", DefaultWidth: 2, Hidden: true},
	// Channels to start in the browser (GET /api/v1/stream/channels) and the
	// favourite internet channels (GET /api/v1/netcast/library).
	{ID: "stream.channels", Label: "dashboard.tile.liveTv", DefaultWidth: 2, Hidden: true},
	// The remote's everyday keys (POST /api/v1/control/key).
	{ID: "remote.keys", Label: "dashboard.tile.remote", DefaultWidth: 1, Hidden: true, Perm: perm.Control},
	// Waiting proposals, the last runs of the rules and the change log's
	// newest lines — each part only for whoever may see it.
	{ID: "inbox.proposals", Label: "dashboard.tile.inbox", DefaultWidth: 2, Hidden: true, Perm: perm.Discovery},
	// What the installed extensions chose to show (the widgets they flag with
	// "tile"); has nothing to show until an extension offers something.
	{ID: "extensions.tiles", Label: "dashboard.tile.extensions", DefaultWidth: 2, Hidden: true},
}

// tileAliases are tile ids that were folded into another one: a stored layout
// (a profile's or the role template) that still names one of them gets the
// merged tile in the same place, with the same width and visibility. Several
// old tiles in one layout become one (the first place wins, shown when any
// was shown).
var tileAliases = map[string]string{
	// The two library hubs before they became one, and the recordings.
	"plex.continue":     "library.continue",
	"jellyfin.continue": "library.continue",
	"media.continue":    "library.continue",
	"radio.now":         "control.nowPlaying",
	"series.upcoming":   "timers.upcoming",
	"timers.conflicts":  "hubs.status",
	"media.diskSpace":   "hubs.status",
	"updates.available": "hubs.status",
	"feeds.status":      "hubs.status",
	"iptv.sources":      "hubs.status",
	"media.unwatched":   "media.recent",
	"media.largest":     "media.recent",
	"discovery.picks":   "guide.tonight",
	"iptv.favourites":   "stream.channels",
	"automation.runs":   "inbox.proposals",
	"changes.recent":    "inbox.proposals",
}

// resolveAliases rewrites old tile types to their current ones and merges the
// duplicates that follow from it (also with a tile that already has the
// current type): the first place wins, shown when any of them was shown.
func resolveAliases(tiles []Tile) []Tile {
	out := make([]Tile, 0, len(tiles))
	at := map[string]int{}
	viaAlias := map[int]bool{}
	for _, t := range tiles {
		aliased := false
		if t.Type != TypeCustom {
			if to, ok := tileAliases[t.Type]; ok {
				t.Type, aliased = to, true
			}
			// Only a tile that came in through an alias is merged: two tiles of the
			// same current type are the validator's business (Save refuses them).
			if i, dup := at[t.Type]; dup && (aliased || viaAlias[i]) {
				out[i].Hidden = out[i].Hidden && t.Hidden
				continue
			}
			if _, dup := at[t.Type]; !dup {
				at[t.Type] = len(out)
				viaAlias[len(out)] = aliased
			}
		}
		out = append(out, t)
	}
	return out
}

func catalogIndex() map[string]tileType {
	idx := make(map[string]tileType, len(catalog))
	for _, t := range catalog {
		idx[t.ID] = t
	}
	return idx
}

// ErrInvalidTile is returned by Save for an unknown tile type, a duplicate
// type, or a width outside 1-4.
var ErrInvalidTile = errors.New("dashboard: invalid tile")

// Service reads and writes dashboard layouts.
type Service struct {
	store *store.Store
	// KnownSource validates a custom tile's source (hub.Registry's
	// KnownSource); nil accepts any non-empty source.
	KnownSource func(string) bool
}

// NewService returns a Service.
func NewService(st *store.Store) *Service { return &Service{store: st} }

// dashboard returns the user's one v1 dashboard (the data model supports
// several per user — CONCEPT.md — v1 just doesn't build a switcher yet).
func (s *Service) dashboard(ctx context.Context, u store.User) (store.Dashboard, error) {
	ds, err := s.store.Dashboards(ctx, u.ID)
	if err != nil {
		return store.Dashboard{}, err
	}
	if len(ds) == 0 {
		// EnsureDefaultUser always creates one; this would mean the user
		// row exists without it, which shouldn't happen outside a bug.
		return store.Dashboard{}, store.ErrNotFound
	}
	return ds[0], nil
}

// reconcile drops tiles of a type no longer in the catalog (a removed
// feature), clamps an out-of-range width back to the type's default, and
// appends any catalog type missing from the saved layout (a newly added
// tile type after an upgrade) — so the layout degrades and grows gracefully
// instead of ever silently losing a tile forever.
func reconcile(l Layout, onLoad bool) Layout {
	idx := catalogIndex()
	seen := make(map[string]bool, len(l.Tiles))
	out := Layout{Tiles: []Tile{}}
	for _, t := range resolveAliases(l.Tiles) {
		if t.Type == TypeCustom {
			if t.ID == "" || t.Custom == nil || seen[t.key()] {
				continue
			}
			seen[t.key()] = true
			if t.Width < 1 || t.Width > 4 {
				t.Width = 2
			}
			out.Tiles = append(out.Tiles, Tile{Type: TypeCustom, ID: t.ID, Width: t.Width, Hidden: t.Hidden, Custom: t.Custom})
			continue
		}
		ct, ok := idx[t.Type]
		if !ok || seen[t.Type] {
			continue
		}
		seen[t.Type] = true
		width := t.Width
		if width < 1 || width > 4 {
			width = ct.DefaultWidth
		}
		out.Tiles = append(out.Tiles, Tile{Type: ct.ID, Label: ct.Label, Width: width, Hidden: t.Hidden})
	}
	var first []Tile
	for _, ct := range catalog {
		if !seen[ct.ID] {
			tile := Tile{Type: ct.ID, Label: ct.Label, Width: ct.DefaultWidth, Hidden: ct.Hidden}
			if ct.First && onLoad {
				first = append(first, tile)
			} else {
				out.Tiles = append(out.Tiles, tile)
			}
		}
	}
	out.Tiles = append(first, out.Tiles...)
	return out
}

// visible leaves out the tiles a profile may not see; they stay in the
// stored layout, so a profile that gains the permission gets them back.
func visible(l Layout, p perm.Set) Layout {
	idx := catalogIndex()
	out := Layout{Tiles: []Tile{}}
	for _, t := range l.Tiles {
		if ct, ok := idx[t.Type]; ok && ct.Perm != "" && !p.Has(ct.Perm) {
			continue
		}
		out.Tiles = append(out.Tiles, t)
	}
	return out
}

func (s *Service) validateCustom(c *Custom) error {
	if c == nil {
		return fmt.Errorf("%w: custom tile without a view", ErrInvalidTile)
	}
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" || utf8.RuneCountInString(c.Title) > 60 {
		return fmt.Errorf("%w: custom tile title must be 1-60 characters", ErrInvalidTile)
	}
	if c.Source == "" || (s.KnownSource != nil && !s.KnownSource(c.Source)) {
		return fmt.Errorf("%w: unknown source %q", ErrInvalidTile, c.Source)
	}
	if c.Display != "list" && c.Display != "count" && c.Display != "posters" {
		return fmt.Errorf("%w: display must be list, count or posters", ErrInvalidTile)
	}
	if c.Query.Limit < 0 || c.Query.Limit > hub.MaxViewLimit {
		return fmt.Errorf("%w: limit must be 1-%d", ErrInvalidTile, hub.MaxViewLimit)
	}
	if utf8.RuneCountInString(c.Query.Text) > 100 {
		return fmt.Errorf("%w: text filter too long", ErrInvalidTile)
	}
	return nil
}

func newTileID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Get returns the user's dashboard layout, reconciled against the current
// tile catalog.
func (s *Service) Get(ctx context.Context, u store.User) (Layout, error) {
	d, err := s.dashboard(ctx, u)
	if err != nil {
		return Layout{}, err
	}
	var raw Layout
	_ = json.Unmarshal(d.Layout, &raw) // empty/invalid -> zero value; reconcile fills in the catalog
	fromTemplate := false
	if len(raw.Tiles) == 0 && u.Role != store.RoleAdmin {
		// Never customized: the role's template, when an admin made one.
		tpl, ok, err := s.store.DashboardTemplate(ctx, u.Role)
		if err != nil {
			return Layout{}, err
		}
		if ok {
			_ = json.Unmarshal(tpl, &raw)
			fromTemplate = true
		}
	}
	l := visible(reconcile(raw, true), perm.For(u))
	l.FromTemplate = fromTemplate
	return l, nil
}

// Reset drops the profile's own start page, back to its role's template
// (or the built-in default) — "a messed-up start page is one tap from
// fixed".
func (s *Service) Reset(ctx context.Context, u store.User) (Layout, error) {
	d, err := s.dashboard(ctx, u)
	if err != nil {
		return Layout{}, err
	}
	if err := s.store.SaveDashboardLayout(ctx, u.ID, d.ID, json.RawMessage(`[]`)); err != nil {
		return Layout{}, err
	}
	_ = s.store.AppendChange(ctx, store.ChangeEntry{UserID: u.ID, Action: "dashboard.reset", Summary: "Reset dashboard to the template"})
	return s.Get(ctx, u)
}

// Template returns the start page for viewers: the saved template, or the
// built-in default as a viewer would see it.
func (s *Service) Template(ctx context.Context) (Layout, error) {
	var raw Layout
	tpl, ok, err := s.store.DashboardTemplate(ctx, store.RoleUser)
	if err != nil {
		return Layout{}, err
	}
	if ok {
		_ = json.Unmarshal(tpl, &raw)
	}
	return visible(reconcile(raw, true), perm.ForRole(store.RoleUser)), nil
}

// SaveTemplate validates and stores the viewers' start page.
func (s *Service) SaveTemplate(ctx context.Context, actor store.User, l Layout) (Layout, error) {
	if err := s.validate(&l); err != nil {
		return Layout{}, err
	}
	reconciled := reconcile(l, false)
	enc, err := json.Marshal(reconciled)
	if err != nil {
		return Layout{}, err
	}
	if err := s.store.SaveDashboardTemplate(ctx, store.RoleUser, enc); err != nil {
		return Layout{}, err
	}
	_ = s.store.AppendChange(ctx, store.ChangeEntry{UserID: actor.ID, Action: "dashboard.template", Summary: "Updated the viewers' start page"})
	return visible(reconciled, perm.ForRole(store.RoleUser)), nil
}

// Save validates and persists a layout, and records the change (without
// preview-and-confirm — see the package doc comment). The order of l.Tiles
// is the display order; a caller-supplied Label is ignored and recomputed
// from the catalog.
func (s *Service) Save(ctx context.Context, u store.User, l Layout) (Layout, error) {
	if err := s.validate(&l); err != nil {
		return Layout{}, err
	}
	d, err := s.dashboard(ctx, u)
	if err != nil {
		return Layout{}, err
	}
	reconciled := reconcile(l, false)
	enc, err := json.Marshal(reconciled)
	if err != nil {
		return Layout{}, err
	}
	if err := s.store.SaveDashboardLayout(ctx, u.ID, d.ID, enc); err != nil {
		return Layout{}, err
	}
	if err := s.store.AppendChange(ctx, store.ChangeEntry{
		UserID: u.ID, Action: "dashboard.update", Summary: "Updated dashboard layout",
	}); err != nil {
		return Layout{}, err
	}
	return visible(reconciled, perm.For(u)), nil
}

// validate checks a layout to save and gives new custom tiles their IDs.
func (s *Service) validate(l *Layout) error {
	l.Tiles = resolveAliases(l.Tiles)
	idx := catalogIndex()
	seen := make(map[string]bool, len(l.Tiles))
	customs := 0
	for i := range l.Tiles {
		t := &l.Tiles[i]
		if t.Type == TypeCustom {
			customs++
			if customs > MaxCustomTiles {
				return fmt.Errorf("%w: at most %d custom tiles", ErrInvalidTile, MaxCustomTiles)
			}
			if t.ID == "" {
				t.ID = newTileID() // a tile just created in the builder
			}
			if seen[t.key()] {
				return fmt.Errorf("%w: duplicate custom tile %q", ErrInvalidTile, t.ID)
			}
			seen[t.key()] = true
			if err := s.validateCustom(t.Custom); err != nil {
				return err
			}
			if t.Width < 1 || t.Width > 4 {
				return fmt.Errorf("%w: width must be 1-4, got %d for custom tile", ErrInvalidTile, t.Width)
			}
			continue
		}
		ct, ok := idx[t.Type]
		if !ok {
			return fmt.Errorf("%w: unknown type %q", ErrInvalidTile, t.Type)
		}
		if seen[t.Type] {
			return fmt.Errorf("%w: duplicate type %q", ErrInvalidTile, t.Type)
		}
		seen[t.Type] = true
		if t.Width < 1 || t.Width > 4 {
			return fmt.Errorf("%w: width must be 1-4, got %d for %q", ErrInvalidTile, t.Width, ct.ID)
		}
	}

	return nil
}
