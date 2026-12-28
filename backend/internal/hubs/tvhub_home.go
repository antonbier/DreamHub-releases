package hubs

import (
	"context"
	"net/http"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/weburl"
)

// The start page of the TV (N4, docs/PLAN_TV.md): rows of cards the library
// already knows, a pointer to *Heute Abend*, an evening row with an optional
// sentence, and the status line's facts, in one answer so the TV paints once.
// Codes, cards and numbers only; the plugin writes the words.

const tvEveningMax = 5 // cards of the evening row

type tvEveningSentence struct {
	// Text is the AI's reason for the pick, written when the pick was made.
	Text    string `json:"text"`
	Title   string `json:"title"`
	Service string `json:"service"`
	Start   int64  `json:"start"`
}

type tvHomeRow struct {
	ID    string   `json:"id"`
	Items []tvCard `json:"items"`
	// Broadcasts only on the tonight row: the first few of *Heute Abend* (the
	// page has them all), planned and followed ones first.
	Broadcasts []tvBroadcast `json:"broadcasts,omitempty"`
	// Link names the page (a `tv/pages` id) a row opens in full: the plugin
	// shows a *more* tile. Only "tonight" has one.
	Link string `json:"link,omitempty"`
	// Sentence only on the evening row, only when tv.forYouAI is on and a
	// saved pick of the day is still to come.
	Sentence *tvEveningSentence `json:"sentence,omitempty"`
}

// home answers the start page: the rows continue, tonight, new, evening, in
// that order, and `status` as GET /tv/status gives it. A row whose source
// fails is empty, never an error: the start page must open.
func (h *TVHub) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _ := httpx.User(ctx)
	rows := []tvHomeRow{{ID: "continue", Items: []tvCard{}}, {ID: "tonight", Items: []tvCard{}, Link: "tonight"},
		{ID: "new", Items: []tvCard{}}, {ID: "evening", Items: []tvCard{}}}
	tonight, _ := h.tonightBroadcasts(ctx)
	if len(tonight) > 0 {
		rows[1].Broadcasts = homeTonight(tonight)
	}
	if h.Library != nil && h.Library.Index != nil {
		if c, _, _, err := h.Library.tvRowCards(ctx, "continue", "", &tvRowOpts{}); err == nil {
			rows[0].Items = c
		}
		if c, _, _, err := h.Library.tvRowCards(ctx, "new", "", &tvRowOpts{}); err == nil {
			rows[2].Items = c
		}
		rows[3].Items = h.eveningCards(ctx)
	}
	parts, tileSetting, phoneURL := tv.HomeParts, "", ""
	if h.Settings == nil {
		// no settings, no optional sentence
	} else if v, err := h.Settings.Values(ctx, h.SettingsUser); err == nil {
		if v.Bool(tv.KeyForYouAI) {
			rows[3].Sentence = h.eveningSentence(ctx)
		}
		if _, set := v[tv.KeyHomeParts]; set {
			parts = tv.PartsOf(v.String(tv.KeyHomeParts))
		}
		tileSetting = v.String(tv.KeyHomeTiles)
		// a value saved before the check existed (or by hand) that is not a usable address means "automatic", never a broken code
		if u, err := weburl.Parse(v.String(tv.KeyHomePhoneURL)); err == nil {
			phoneURL = u
		}
	}
	// Only a plugin that names the block `shortcuts` gets the shortcut tiles; any other (also one that sends no
	// handshake at all) keeps the tiles of before (K-01).
	short, folders := false, false
	if hs, err := tv.ParseHandshake(r.Header.Get(tv.HandshakeHeader)); err == nil {
		short = hs.CanShortcuts()
		folders = hs.CanFolders() && h.fileOps(ctx) // the Aufnahmen tab exists only then (K-04)
	}
	if !short {
		tileSetting = legacyTileSetting(tileSetting)
	}
	facts := h.statusFacts(ctx)
	// parts and tiles are start page B's (E2): which parts show in which
	// order, and the small tiles of the right-hand column. The rows above
	// keep their old fields, so a plugin that does not know them still works.
	out := map[string]any{"v": tv.Version, "rows": rows, "status": facts,
		"parts": parts, "tiles": h.homeTiles(ctx, u, tileSetting, phoneURL, facts, len(tonight), len(rows[0].Items), short, folders)}
	if h.Library != nil && h.Library.Instances != nil {
		// the names of the sources the cards' letters stand for (the hero says which of them hold the title)
		out["names"], out["off"] = h.Library.tvSourceNames(ctx)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// eveningCards: films not seen yet, newest first, from the same index as the
// Mediathek's films tab. No new query logic.
func (h *TVHub) eveningCards(ctx context.Context) []tvCard {
	out := []tvCard{}
	after := ""
	for page := 0; page < 3 && len(out) < tvEveningMax; page++ {
		cards, next, ok, err := h.Library.tvRowCards(ctx, "films", after, &tvRowOpts{})
		if err != nil || !ok {
			break
		}
		for _, c := range cards {
			if c.W == 0 && len(out) < tvEveningMax {
				out = append(out, c)
			}
		}
		if next == "" {
			break
		}
		after = next
	}
	return out
}

// eveningSentence is the reason of the first saved pick still to come. The
// sentence was written by the AI when the person asked for picks in the web;
// the TV never starts an AI call (budget, and "nothing automatic").
func (h *TVHub) eveningSentence(ctx context.Context) *tvEveningSentence {
	if h.Discovery == nil {
		return nil
	}
	for _, p := range h.Discovery.picks(ctx) {
		if p.Reason != "" {
			return &tvEveningSentence{Text: p.Reason, Title: p.Title, Service: p.ServiceName, Start: p.Start}
		}
	}
	return nil
}

// homeTonight picks the broadcasts of the start page's row: planned and
// followed first (what the person cares about), then prime-time, in time order.
func homeTonight(items []tvBroadcast) []tvBroadcast {
	var out []tvBroadcast
	for _, pass := range []bool{true, false} {
		for _, b := range items {
			if (b.Kind != "prime") == pass && len(out) < tvTonightRow {
				out = append(out, b)
			}
		}
	}
	sortBroadcasts(out)
	return out
}

// tvStartTile is one small tile of start page B. `kind` says how the plugin
// draws it: `recording` (the next timer, `timer`), `evening` (`count` of
// broadcasts tonight) or `app` (the app's `status` line). `page` is the
// `tv/pages` id it opens; `titles` are an app's names per language.
type tvStartTile struct {
	ID     string            `json:"id"`
	Kind   string            `json:"kind"`
	Page   string            `json:"page"`
	Icon   string            `json:"icon,omitempty"`
	Titles map[string]string `json:"titles,omitempty"`
	Status tv.AppStatus      `json:"status"`
	Timer  *tvTimer          `json:"timer,omitempty"`
	Count  int               `json:"count,omitempty"`
	// FreeBytes only on the recording tile: the free room for recordings ("room for 14 h").
	FreeBytes *int64 `json:"freeBytes,omitempty"`
	// Target, Title, Fact: what the tile opens (a page, with `tab` for a Mediathek tab), its title as a translation
	// code (an app's names are in Titles) and an optional fact line that comes from data this answer already has.
	Target *tvTileTarget `json:"target,omitempty"`
	Title  string        `json:"title,omitempty"`
	Fact   *tvTileFact   `json:"fact,omitempty"`
	// URL only on the phone tile: the address for the QR code when the household uses its own (a reverse proxy).
	URL string `json:"url,omitempty"`
}

type tvTileTarget struct {
	Page string `json:"page"`
	Tab  string `json:"tab,omitempty"`
}

// tvTileFact: `count` (Count), `timer` (Timer) or `status` (Status), one only.
type tvTileFact struct {
	Kind   string        `json:"kind"`
	Count  int           `json:"count,omitempty"`
	Timer  *tvTimer      `json:"timer,omitempty"`
	Status *tv.AppStatus `json:"status,omitempty"`
}

// tvStartTilesMax: start page B has room for this many small tiles.
const tvStartTilesMax = 6

// homeTiles lists the tiles: every built-in tile and every app's start tile when the setting is empty, otherwise
// the ids it names, in its order (D2): a shortcut id of tv.Targets, `recording`, `evening` (the old id of
// `tonight`), `app-<id>` or `phone`. An id that is unknown, twice, or not open to the profile or not there on
// this box (no other box, no photo server, ...) is left out; at most tvStartTilesMax.
func (h *TVHub) homeTiles(ctx context.Context, u store.User, setting, phoneURL string, facts map[string]any, tonight, continuing int, short, folders bool) []tvStartTile {
	out := h.homeTilesAll(ctx, u, setting, phoneURL, facts, tonight, continuing, folders)
	if !short { // the tiles as they were before K1: no target, title or fact
		for i := range out {
			out[i].Target, out[i].Title, out[i].Fact = nil, "", nil
		}
	}
	return out
}

// legacyTileSetting keeps the ids an old plugin knows: `recording`, `evening`, `app-<id>`, `phone`.
func legacyTileSetting(setting string) string {
	keep := []string{}
	for _, id := range tv.SplitList(setting, 64) {
		if id == "recording" || id == "evening" || id == "phone" || strings.HasPrefix(id, "app-") {
			keep = append(keep, id)
		}
	}
	return strings.Join(keep, ",")
}

func (h *TVHub) homeTilesAll(ctx context.Context, u store.User, setting, phoneURL string, facts map[string]any, tonight, continuing int, folders bool) []tvStartTile {
	timer, _ := facts["nextTimer"].(*tvTimer)
	var free *int64
	if d, ok := facts["disk"].(tvDisk); ok {
		free = &d.FreeBytes
	}
	rec := tv.RecordingTarget
	all := []tvStartTile{
		{ID: "recording", Kind: "recording", Page: "tonight", Icon: "record", Timer: timer, FreeBytes: free,
			Target: &tvTileTarget{Page: rec.Page}, Title: rec.Title, Fact: timerFact(timer)},
		h.targetTile("evening", "evening", tonight, continuing),
	}
	apps := h.appStartTiles(ctx)
	all = append(all, apps...)
	all = append(all, tvStartTile{ID: "phone", Kind: "phone", Icon: "phone", URL: phoneURL}) // the last one: offered, but only shown when the setting names it (BLUE → phone is the default way to it)
	want := tv.SplitList(setting, 64)
	if len(want) == 0 {
		all = all[:len(all)-1] // not by default: a hidden fourth tile pushed the first one out of the column (F-058)
		if len(all) > tvStartTilesMax {
			all = all[:tvStartTilesMax]
		}
		return all
	}
	have := perm.For(u)
	out := []tvStartTile{}
	seen := map[string]bool{} // by target, so `evening` and `tonight` are one
	for _, id := range want {
		if len(out) >= tvStartTilesMax {
			break
		}
		var t *tvStartTile
		for i := range all {
			if all[i].ID == id {
				t = &all[i]
			}
		}
		if t == nil {
			tg, ok := tv.TargetOf(id)
			if !ok || tg.ID == "recording" || !h.targetAvailable(ctx, u, tg.ID) || (tg.ID == "mediathek:recordings" && !folders) {
				continue
			}
			nt := h.targetTile(tg.ID, id, tonight, continuing)
			t = &nt
		}
		key := t.ID
		if tg, ok := tv.TargetOf(t.ID); ok {
			key = tg.ID
		}
		if seen[key] || !have.Has(perm.Watch) { // every page of the TV needs the right to watch
			continue
		}
		seen[key] = true
		out = append(out, *t)
	}
	return out
}

func timerFact(t *tvTimer) *tvTileFact {
	if t == nil {
		return nil
	}
	return &tvTileFact{Kind: "timer", Timer: t}
}

// targetTile is the tile of a shortcut. It needs no live data: name and icon are fixed, and a fact line comes
// only from what this answer holds anyway (the count of tonight's broadcasts, the cards of *continue*). `id` is
// the id as the setting wrote it (`evening` or `tonight` for the same page).
func (h *TVHub) targetTile(target, id string, tonight, continuing int) tvStartTile {
	tg, _ := tv.TargetOf(target)
	t := tvStartTile{ID: id, Kind: "target", Page: tg.Page, Icon: tg.Icon, Title: tg.Title, Target: &tvTileTarget{Page: tg.Page, Tab: tg.Tab}}
	switch tg.ID {
	case "tonight":
		t.Kind, t.Count = "evening", tonight // the plugin of start page B draws it by its kind
		t.Icon = "tonight"
		if tonight > 0 {
			t.Fact = &tvTileFact{Kind: "count", Count: tonight}
		}
	case "mediathek:continue":
		if continuing > 0 {
			t.Fact = &tvTileFact{Kind: "count", Count: continuing}
		}
	}
	return t
}

// targetAvailable: a shortcut to a page that is not in the menu on this box would be a dead tile.
func (h *TVHub) targetAvailable(ctx context.Context, u store.User, id string) bool {
	switch id {
	case "boxes":
		return len(h.otherBoxes()) > 0
	case "photos":
		return h.immichConn(ctx).Configured()
	case "music":
		return h.hasMusicServer(ctx)
	case "mediathek:recordings": // the tab is the folder screen: it needs the recording locations (the plugin's own check is in homeTiles)
		return h.fileOps(ctx)
	case "apps":
		return len(h.tvApps(ctx)) > 0
	case "discover":
		return h.discoverTab(ctx, u)
	}
	return true
}
