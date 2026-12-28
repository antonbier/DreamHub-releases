package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The compact view for the TV plugin (docs/LIBRARY_MODEL.md, "The compact TV
// view"): codes and numbers, never a sentence; few and short fields; the same
// index query as the web; a version (v) that only ever gains fields.

// tvVersion is the version of the compact view.
const tvVersion = 1

const (
	tvRowSize   = 20 // a card list is at most this long
	tvNewDays   = 14 // "new" = added within this many days ...
	tvNewMin    = 7  // ... but the row is filled up to this many of the latest additions (the start page shows seven cards), so a quiet library does not show one card
	tvBadgeDays = 7  // the poster says *new* for this many days
	tvHomeRows  = "continue,new,series,films"
	tvDetailEps = 80
)

// tvCard is one title in a list. The key is "<instance>:<ref>" until the
// merge of titles (stage 3) makes it the title key; the plugin treats it as
// opaque.
type tvCard struct {
	K string `json:"k"`
	T string `json:"t"`
	Y int    `json:"y,omitempty"`
	// I is set when there is a picture; ask /library/image?k=<K>&w=240.
	I string `json:"i,omitempty"`
	// W: 0 unwatched, 1 started, 2 watched.
	W int `json:"w"`
	// P: progress 0..100, only when started.
	P int `json:"p,omitempty"`
	// S: the sources, one letter each (P Plex, J Jellyfin or Emby).
	S string `json:"s"`
	// N: the next episode, "S2E5", for a continue row.
	N string `json:"n,omitempty"`
	// Nw: added within the last tvBadgeDays (the poster says *new*).
	Nw bool `json:"nw,omitempty"`
	// Nx: in a continue row, the card offers the next episode of a series (the one it names), not a resume.
	Nx bool `json:"nx,omitempty"`
	// Na: on the watchlist but on no server and no box yet (the plugin greys it out).
	Na bool `json:"na,omitempty"`
	// Rs: the request manager's state of a title outside the library (the Discover tab): pending, processing, partial,
	// available, declined; empty when nothing was asked for. Ov is its short summary, Ty its kind ("film" or "series").
	Rs string `json:"rs,omitempty"`
	Ov string `json:"ov,omitempty"`
	Ty string `json:"ty,omitempty"`
}

func sourceLetter(instance string) string {
	switch {
	case strings.HasPrefix(instance, "plex-"):
		return "P"
	case strings.HasPrefix(instance, "jellyfin-"):
		return "J"
	case index.IsBox(instance):
		return "B"
	}
	return "?"
}

func progress(offset, duration int64, viewed, leaves int) (state, pct int) {
	switch {
	case leaves > 0 && viewed >= leaves:
		return 2, 0
	case leaves > 0 && viewed > 0:
		return 1, viewed * 100 / leaves
	case leaves == 0 && offset > 0:
		if duration > 0 {
			return 1, int(min(offset*100/duration, 99))
		}
		return 1, 0
	}
	return 0, 0
}

func cardOfRow(r index.Row) tvCard {
	c := tvCard{K: r.Instance + ":" + r.Ref, T: r.Title, Y: r.Year, S: sourceLetter(r.Instance)}
	if len(r.Sources) > 1 {
		c.S = ""
		for _, s := range r.Sources {
			if l := sourceLetter(s.Instance); !strings.Contains(c.S, l) {
				c.S += l
			}
		}
	}
	if r.Poster != "" {
		c.I = c.K
	}
	if r.Watched {
		c.W = 2
	} else {
		c.W, c.P = progress(r.ViewOffset, r.Duration, r.ViewedLeafCount, r.LeafCount)
	}
	return c
}

func cardOfItem(v libItemView) tvCard {
	title := v.Title
	var next string
	if v.Type == "episode" {
		if v.ShowTitle != "" {
			title = v.ShowTitle
		}
		next = fmt.Sprintf("S%dE%d", v.ParentIndex, v.Index)
	}
	c := tvCard{K: v.Instance + ":" + v.Ref, T: title, Y: v.Year, S: sourceLetter(v.Instance), N: next}
	// An episode's picture is the series'; the card names the item itself and
	// the image route resolves it from the index (films and series only), so
	// a card for an episode has the picture of its show when the show is known.
	if v.Poster != nil && v.Type != "episode" {
		c.I = c.K
	}
	if v.Type == "episode" && v.ShowRef != "" {
		c.I = v.Instance + ":" + v.ShowRef
	}
	if v.Watched {
		c.W = 2
	} else {
		c.W, c.P = progress(v.ViewOffset, v.Duration, v.ViewedLeafCount, v.LeafCount)
	}
	return c
}

// tvContinueCards makes the cards of the continue row. A finished title of its
// own (a film or video marked watched) is nothing to continue and stays out;
// an episode that is finished or not started offers the next episode (Nx) and
// carries no progress, so the card never shows 100 percent (review finding F-056).
func tvContinueCards(items []libItemView) []tvCard {
	cards := []tvCard{}
	for _, it := range items {
		c := cardOfItem(it)
		if it.Type == "episode" {
			if it.Watched || it.ViewOffset == 0 {
				c.Nx, c.W, c.P = true, 0, 0
			}
		} else if it.Watched {
			continue
		}
		cards = append(cards, c)
	}
	return cards
}

type tvRow struct {
	ID    string   `json:"id"`
	Items []tvCard `json:"items"`
}

// tvRowOpts are the choices of the Mediathek's filter and sort list: all optional.
type tvRowOpts struct {
	Sort   string // title | added (default) | year | rating
	Genre  string
	State  string // unwatched | started | watched
	Src    string // a source letter: P, J or B
	Decade int    // 1990, 2010 ...
	// From and To bound the year (inclusive, 0 = open): the TV's period choices (this year, 2010s, older, one year).
	// They win over Decade when set.
	From, To int
	// Total is set by tvRowCards: the size of the whole filtered list (first page only).
	Total int
}

func tvOptsOf(r *http.Request) *tvRowOpts {
	q := r.URL.Query()
	o := &tvRowOpts{Sort: q.Get("sort"), Genre: q.Get("genre"), State: q.Get("state"), Src: q.Get("src")}
	o.Decade, _ = strconv.Atoi(q.Get("decade"))
	o.From, _ = strconv.Atoi(q.Get("from"))
	o.To, _ = strconv.Atoi(q.Get("to"))
	return o
}

// tvRowCards reads one row. after is the cursor of the page before; next is
// "" when the row ends.
func (h *LibraryHub) tvRowCards(ctx context.Context, id, after string, o *tvRowOpts) (cards []tvCard, next string, ok bool, err error) {
	cards = []tvCard{}
	switch id {
	case "continue":
		if after != "" {
			return cards, "", true, nil // one page
		}
		items, _, err := h.continueItems(ctx, tvRowSize+tvContinueSpare)
		items = h.withoutHidden(ctx, items)
		if len(items) > tvRowSize {
			items = items[:tvRowSize]
		}
		return tvContinueCards(items), "", true, err
	case "watchlist":
		if after != "" {
			return cards, "", true, nil // one page
		}
		cards, err = h.tvWatchCards(ctx)
		return cards, "", true, err
	case "new", "series", "films":
		sort := "added"
		if id != "new" && o.Sort != "" {
			sort = o.Sort
		}
		q := index.Query{Limit: tvRowSize, After: after, Sort: sort, Merge: true}
		if id != "new" {
			q.Genre, q.Watched = o.Genre, o.State
			if o.Decade > 0 {
				q.YearFrom, q.YearTo = o.Decade, o.Decade+9
			}
			if o.From > 0 || o.To > 0 {
				q.YearFrom, q.YearTo = o.From, o.To
			}
		}
		if b := h.boxScope(ctx); b != "" {
			h.refreshBox(ctx)
			q.Boxes = []string{b}
		}
		if id != "new" && o.Src != "" {
			if inst := h.tvInstanceOfLetter(ctx, o.Src); inst != "" {
				q.Instance, q.Merge = inst, false // one source's own list
			} else {
				return cards, "", true, nil // no such source
			}
		}
		switch id {
		case "series":
			q.Tab = "series"
		case "films":
			q.Tab = "films"
		}
		page, err := h.Index.List(ctx, q)
		if err != nil {
			return cards, "", true, err
		}
		cutoff := h.now().Add(-tvNewDays * 24 * time.Hour).Unix()
		badge := h.now().Add(-tvBadgeDays * 24 * time.Hour).Unix()
		next = page.Next
		o.Total = page.Total
		for _, r := range page.Items {
			if id == "new" && r.AddedAt < cutoff && len(cards) >= tvNewMin {
				next = "" // sorted by added: everything after is older
				break
			}
			c := h.boxCard(ctx, r)
			c.Nw = r.AddedAt >= badge
			cards = append(cards, c)
		}
		return cards, next, true, nil
	}
	return nil, "", false, nil
}

// tvGenres lists the genres of the library for the Mediathek's filter list.
func (h *LibraryHub) tvGenres(w http.ResponseWriter, r *http.Request) {
	list, err := h.Index.Genres(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "items": list})
}

// tvYears lists the years the library has titles of (newest first) for the Mediathek's period choice.
func (h *LibraryHub) tvYears(w http.ResponseWriter, r *http.Request) {
	list, err := h.Index.Years(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "items": list})
}

// tvInstanceOfLetter is the instance a source letter names (P a Plex server, J a Jellyfin or Emby
// server, B this box's recordings); "" when none is set up.
func (h *LibraryHub) tvInstanceOfLetter(ctx context.Context, letter string) string {
	if letter == "B" {
		return h.boxScope(ctx)
	}
	list, err := h.Instances.List(ctx)
	if err != nil {
		return ""
	}
	for _, i := range list {
		if !i.Pending && sourceLetter(i.ID) == letter {
			return i.ID
		}
	}
	return ""
}

// tvSourceNames names the sources of a card list by their letters ("P": "Unraid", "B": "Dreambox") and
// lists the letters of those that do not answer, so the plugin says *as of* for them.
func (h *LibraryHub) tvSourceNames(ctx context.Context) (names map[string]string, off []string) {
	names = map[string]string{}
	off = []string{}
	if list, err := h.Instances.List(ctx); err == nil {
		for _, i := range list {
			if i.Pending || i.ID == "" {
				continue
			}
			l := sourceLetter(i.ID)
			if _, dup := names[l]; !dup {
				names[l] = i.Name
			}
			if !i.Online {
				off = append(off, l)
			}
		}
	}
	if b := h.boxScope(ctx); b != "" {
		names["B"] = h.tvBoxName(ctx)
	}
	return names, off
}

// tvBoxName is the name the owner gave this box in Settings → Boxes.
func (h *LibraryHub) tvBoxName(ctx context.Context) string {
	for _, b := range h.shownBoxes(ctx) {
		if b.Selected && b.Name != "" {
			return b.Name
		}
	}
	return "Box"
}

// tvWatchCards is the *Merkliste* tab: what the household put on the watchlist, a title a server or this
// box has as a card, one that is not there yet as a grey card.
func (h *LibraryHub) tvWatchCards(ctx context.Context) ([]tvCard, error) {
	cards := []tvCard{}
	if h.Store == nil || h.Index == nil {
		return cards, nil
	}
	ws, err := h.Store.LibraryWatchlist(ctx)
	if err != nil {
		return cards, err
	}
	box := h.boxScopes(ctx)
	for _, w := range ws {
		rows, err := h.Index.ByKey(ctx, w.TitleKey, box)
		if err != nil {
			return cards, err
		}
		if len(rows) == 0 {
			cards = append(cards, tvCard{T: w.Title, Y: w.Year, Na: true})
			continue
		}
		cards = append(cards, h.boxCard(ctx, rows[0]))
	}
	return cards, nil
}

func (h *LibraryHub) tvHome(w http.ResponseWriter, r *http.Request) {
	rows := []tvRow{}
	for _, id := range strings.Split(tvHomeRows, ",") {
		cards, _, _, err := h.tvRowCards(r.Context(), id, "", &tvRowOpts{})
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		rows = append(rows, tvRow{ID: id, Items: cards})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "rows": rows})
}

func (h *LibraryHub) tvRow(w http.ResponseWriter, r *http.Request) {
	opts := tvOptsOf(r)
	cards, next, ok, err := h.tvRowCards(r.Context(), r.PathValue("id"), r.URL.Query().Get("after"), opts)
	switch {
	case !ok:
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such row")
	case errors.Is(err, index.ErrBadQuery):
		httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadQuery, "the row can't be read from there")
	case err != nil:
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
	default:
		out := map[string]any{"v": tvVersion, "items": cards, "next": next}
		if r.URL.Query().Get("after") == "" { // the first page also names the sources
			names, off := h.tvSourceNames(r.Context())
			out["names"], out["off"], out["total"] = names, off, opts.Total
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

func (h *LibraryHub) tvSearch(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Index.Search(r.Context(), r.URL.Query().Get("q"), tvRowSize, nil)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	cards := make([]tvCard, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, h.boxCard(r.Context(), row))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "items": cards})
}

type tvSource struct {
	S    string `json:"s"`
	Name string `json:"name"`
	K    string `json:"k,omitempty"` // the key that plays from this source (`POST tv/play`)
	Q    string `json:"q,omitempty"` // the best picture size, "1080"
	Z    int64  `json:"z,omitempty"` // size of the file in bytes
	On   bool   `json:"on"`          // the server answers
}

type tvEpisode struct {
	N   string `json:"n"`
	T   string `json:"t"`
	W   int    `json:"w"`
	Src string `json:"src"`
	// K is the episode's key (play and mark as seen take it), P the progress
	// 0..100 of a started one, M the minutes, D the summary.
	K string `json:"k,omitempty"`
	P int    `json:"p,omitempty"`
	M int    `json:"m,omitempty"`
	D string `json:"d,omitempty"`
	// R is the rating 0..10, I the still (`/library/image?e=<I>`), A the air date.
	R float64 `json:"r,omitempty"`
	I string  `json:"i,omitempty"`
	A string  `json:"a,omitempty"`
}

// tvSeason is one season of a series' detail: its number, state and size.
type tvSeason struct {
	N int    `json:"n"`
	K string `json:"k"`
	W int    `json:"w"`
	C int    `json:"c,omitempty"` // episodes
	V int    `json:"v,omitempty"` // episodes seen
}

// tvDetail is a card plus what one page needs.
type tvDetail struct {
	tvCard
	D   string      `json:"d,omitempty"`
	Wl  bool        `json:"wl,omitempty"` // on the household's watchlist (the TV's *Merkliste*)
	Cr  string      `json:"cr,omitempty"` // the age rating, as people say it (FSK 12, PG-13)
	Bd  bool        `json:"bd,omitempty"` // there is a backdrop (`/library/image?k=<k>&kind=backdrop`)
	G   []string    `json:"g,omitempty"`
	R   float64     `json:"r,omitempty"`
	M   int         `json:"m,omitempty"` // minutes
	Src []tvSource  `json:"src"`
	Ep  []tvEpisode `json:"ep,omitempty"`
	// Se: the seasons of a series; Sn: the number of the season Ep belongs to
	// (`?season=N` asks for another one).
	Se []tvSeason `json:"se,omitempty"`
	Sn int        `json:"sn,omitempty"`
	// Next: the cursor of the next page of the all-seasons list (`?season=all`).
	Next string `json:"next,omitempty"`
	V    int    `json:"v"`
}

func (h *LibraryHub) tvTitle(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	instance, ref, ok := splitKey(key)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	if index.IsBox(instance) {
		h.tvBoxTitle(w, r, instance, ref)
		return
	}
	inst, found, err := h.Instances.ByID(r.Context(), instance)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	if !found {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	it, _, err := h.readItem(r.Context(), inst, ref)
	if err != nil {
		h.writeReadError(w, r, err)
		return
	}
	d := tvDetail{tvCard: cardOfItem(viewOf(inst.ID, it)), D: it.Summary, G: it.Genres, R: it.Rating, V: tvVersion, Cr: tvAgeRating(it.ContentRating),
		M: int(it.Duration / 60000)}
	src := tvSource{S: sourceLetter(inst.ID), Name: inst.Name, K: inst.ID + ":" + ref, On: inst.Online}
	if len(it.Versions) > 0 {
		v := it.Versions[0]
		src.Q = v.Resolution
		for _, p := range v.Parts {
			src.Z += p.Size
		}
	}
	d.Src = []tvSource{src}
	d.Src = append(d.Src, h.tvMoreSources(r.Context(), inst.ID, ref)...)
	tvBoxFirst(d.Src)
	if h.Store == nil || h.Index == nil {
		// no watchlist to look at (a hub built without them)
	} else if row, ok, err := h.Index.Get(r.Context(), inst.ID, ref); err == nil && ok {
		d.Bd = row.Backdrop != ""
		if _, on, _ := h.Store.LibraryWatch(r.Context(), row.TitleKey); on {
			d.Wl = true
		}
	}
	if it.Type == "show" && r.URL.Query().Get("season") == "all" {
		d.Ep, d.Next = h.tvAllEpisodes(r.Context(), inst, ref, it.Title, r.URL.Query().Get("state"), r.URL.Query().Get("after"), h.tvBoxOf(r.Context(), inst.ID, ref))
		httpx.WriteJSON(w, http.StatusOK, d)
		return
	}
	if it.Type == "show" {
		want := -1
		if q := r.URL.Query().Get("season"); q != "" {
			n, err := strconv.Atoi(q)
			if err != nil || n < 0 {
				httpx.WriteError(w, r, http.StatusBadRequest, "invalid_season", "season is a number")
				return
			}
			want = n
		}
		d.Ep, d.Se, d.Sn = h.tvEpisodes(r.Context(), inst, ref, it.Title, want, h.tvBoxOf(r.Context(), inst.ID, ref))
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// tvEpisodeOf is one episode of the contract.
func tvEpisodeOf(instance string, e library.Item) tvEpisode {
	state, pct := progress(e.ViewOffset, e.Duration, 0, 0)
	if e.Watched() {
		state, pct = 2, 0
	}
	ep := tvEpisode{N: "S" + strconv.Itoa(e.ParentIndex) + "E" + strconv.Itoa(e.Index), T: e.Title, W: state,
		Src: sourceLetter(instance), K: instance + ":" + e.Ref, P: pct, M: int(e.Duration / 60000), D: e.Summary, R: e.Rating, A: e.Aired}
	if e.Poster != nil && e.Poster.Ref != "" {
		ep.I = instance + ":" + e.Poster.Ref
	}
	return ep
}

const (
	tvAllPage    = 50 // episodes of one page of the all-seasons list
	tvAllSeasons = 6  // seasons one request reads at most (each is a call to the server)
)

// tvBoxSet is what this box recorded of one series, by season: the box's recordings are merged into the
// episode lists of the server that holds the series (the card is one title, so its page is one list).
type tvBoxSet struct {
	inst, ref string
	seasons   map[int][]index.BoxRec
	marks     map[string]bool
}

// tvBoxOf finds the recordings of this box that belong to the same series as inst:ref; nil when there are none.
func (h *LibraryHub) tvBoxOf(ctx context.Context, inst, ref string) *tvBoxSet {
	if h.Index == nil || h.boxScope(ctx) == "" {
		return nil
	}
	rows, err := h.Index.Members(ctx, inst, ref, h.boxScopes(ctx))
	if err != nil {
		return nil
	}
	for _, row := range rows {
		if !index.IsBox(row.Instance) {
			continue
		}
		recs, marks, err := h.tvBoxRecs(ctx, row.Instance, row.Ref)
		if err != nil || len(recs) == 0 {
			continue
		}
		set := &tvBoxSet{inst: row.Instance, ref: row.Ref, seasons: map[int][]index.BoxRec{}, marks: marks}
		for _, rec := range recs {
			set.seasons[max(rec.Season, 0)] = append(set.seasons[max(rec.Season, 0)], rec)
		}
		return set
	}
	return nil
}

// merge puts the box's recordings of a season into the server's episodes: an episode the box has is played from
// the box (no network, as everywhere on the TV); one only the box has is added. Unnumbered recordings come last.
func (b *tvBoxSet) merge(season int, show string, server []library.Item, serverInst string) []tvEpisode {
	type slot struct {
		n  int
		ep tvEpisode
	}
	var numbered []slot
	at := map[int]int{}
	for _, e := range server {
		at[e.Index] = len(numbered)
		numbered = append(numbered, slot{e.Index, tvEpisodeOf(serverInst, e)})
	}
	var loose []tvEpisode
	if b != nil {
		for _, rec := range tvBoxSorted(b.seasons[season]) {
			state, pct := tvBoxState(rec, b.marks)
			box := tvEpisode{N: tvBoxEpisodeLabel(rec), T: tvBoxEpisodeTitle(show, rec.Title), W: state, Src: "B",
				K: tvBoxKey(b.inst, b.ref, rec.Path), P: pct, M: int(max(rec.Length, rec.Duration) / 60)}
			box.D = tvBoxEpisodeText(box.T, rec.Title, rec.Text)
			if rec.Episode <= 0 {
				loose = append(loose, box)
				continue
			}
			if i, ok := at[rec.Episode]; ok {
				s := &numbered[i].ep
				if s.Src == "B" { // a second recording of the same episode: the first one stays
					continue
				}
				// the server's title, summary, rating and picture stay; the copy to play is the box's
				s.Src, s.K = "B", box.K
				if box.W > s.W || (box.W == s.W && box.P > s.P) {
					s.W, s.P = box.W, box.P
				}
				if s.M == 0 {
					s.M = box.M
				}
				continue
			}
			at[rec.Episode] = len(numbered)
			numbered = append(numbered, slot{rec.Episode, box})
		}
	}
	sort.SliceStable(numbered, func(a, c int) bool { return numbered[a].n < numbered[c].n })
	out := make([]tvEpisode, 0, len(numbered)+len(loose))
	for _, s := range numbered {
		out = append(out, s.ep)
	}
	return append(out, loose...)
}

// tvSeasonStateFrom sets the chosen season's state and seen count from the merged episode list that is shown with it, so the
// tile never contradicts the rows (the server's counts alone said "22 seen" over a list of 18 seen, 3 started, 1 unseen).
func tvSeasonStateFrom(ts *tvSeason, list []tvEpisode) {
	if len(list) == 0 {
		return
	}
	seen, started := 0, 0
	for _, e := range list {
		switch e.W {
		case 2:
			seen++
		case 1:
			started++
		}
	}
	ts.V = seen
	switch {
	case seen == len(list):
		ts.W = 2
	case seen > 0 || started > 0:
		ts.W = 1
	default:
		ts.W = 0
	}
}

// tvSeasonNumbers is the seasons of the server and of the box together, in order.
func tvSeasonNumbers(kids []library.Item, box *tvBoxSet) []int {
	seen := map[int]bool{}
	var out []int
	for _, s := range kids {
		if !seen[s.Index] {
			seen[s.Index] = true
			out = append(out, s.Index)
		}
	}
	if box != nil {
		for n := range box.seasons {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

func tvSeasonOf(kids []library.Item, n int) (library.Item, bool) {
	for _, s := range kids {
		if s.Index == n {
			return s, true
		}
	}
	return library.Item{}, false
}

// tvAllEpisodes is the *All* tile of a series: every episode of every season in order (the box's recordings
// merged in), filtered by state ("unseen", "started", "watched"), a page at a time. after is "<season position>:<episode
// position>" of the first episode the page starts with; next is "" at the end.
func (h *LibraryHub) tvAllEpisodes(ctx context.Context, inst instances.Instance, show, showTitle, state, after string, box *tvBoxSet) ([]tvEpisode, string) {
	kids, _, err := h.readChildren(ctx, inst, show)
	if err != nil {
		kids = nil
		if box == nil {
			return []tvEpisode{}, ""
		}
	}
	nums := tvSeasonNumbers(kids, box)
	si, ei := 0, 0
	if a, b, ok := strings.Cut(after, ":"); ok {
		si, _ = strconv.Atoi(a)
		ei, _ = strconv.Atoi(b)
	}
	want := map[string]int{"unseen": 0, "started": 1, "watched": 2}
	wantState, filtered := want[state]
	out := []tvEpisode{}
	asked := 0
	for ; si < len(nums); si, ei = si+1, 0 {
		s, onServer := tvSeasonOf(kids, nums[si])
		// a season of the server that cannot hold a match is not read at all (the box has nothing in it)
		if onServer && len(box.recsOf(nums[si])) == 0 && ((state == "unseen" && s.Watched()) || (state == "watched" && !s.Watched() && s.ViewedLeafCount == 0)) {
			continue
		}
		if asked == tvAllSeasons && len(out) > 0 {
			return out, strconv.Itoa(si) + ":0"
		}
		asked++
		var eps []library.Item
		if onServer {
			if eps, _, err = h.readChildren(ctx, inst, s.Ref); err != nil && len(box.recsOf(nums[si])) == 0 {
				continue
			}
		}
		list := box.merge(nums[si], showTitle, eps, inst.ID)
		for ; ei < len(list); ei++ {
			ep := list[ei]
			if filtered && ep.W != wantState {
				continue
			}
			if len(out) == tvAllPage {
				return out, strconv.Itoa(si) + ":" + strconv.Itoa(ei)
			}
			out = append(out, ep)
		}
	}
	return out, ""
}

func (b *tvBoxSet) recsOf(season int) []index.BoxRec {
	if b == nil {
		return nil
	}
	return b.seasons[season]
}

// tvEpisodes lists the seasons of a show and the episodes of one of them (the box's recordings merged in):
// season number want, else the first season not seen to the end (else the first).
func (h *LibraryHub) tvEpisodes(ctx context.Context, inst instances.Instance, show, showTitle string, want int, box *tvBoxSet) ([]tvEpisode, []tvSeason, int) {
	kids, _, err := h.readChildren(ctx, inst, show)
	if err != nil {
		kids = nil
	}
	nums := tvSeasonNumbers(kids, box)
	if len(nums) == 0 {
		return nil, nil, 0
	}
	seasons := make([]tvSeason, 0, len(nums))
	for _, n := range nums {
		s, onServer := tvSeasonOf(kids, n)
		var ts tvSeason
		if onServer {
			state, _ := progress(s.ViewOffset, s.Duration, s.ViewedLeafCount, s.LeafCount)
			if s.Watched() {
				state = 2
			}
			ts = tvSeason{N: n, K: inst.ID + ":" + s.Ref, W: state, C: s.LeafCount, V: s.ViewedLeafCount}
		} else {
			ts = tvSeason{N: n, K: box.inst + ":" + box.ref}
		}
		if recs := box.recsOf(n); len(recs) > 0 {
			ts.C = max(ts.C, len(recs))
			if !onServer {
				all, any := true, false
				for _, rec := range recs {
					st, _ := tvBoxState(rec, box.marks)
					all, any = all && st == 2, any || st > 0
					if st == 2 {
						ts.V++
					}
				}
				switch {
				case all:
					ts.W = 2
				case any:
					ts.W = 1
				}
			}
		}
		seasons = append(seasons, ts)
	}
	pick := -1
	for i, ts := range seasons {
		if want >= 0 && ts.N == want {
			pick = i
			break
		}
	}
	if pick < 0 {
		pick = 0
		for i, ts := range seasons {
			if ts.W != 2 {
				pick = i
				break
			}
		}
	}
	n := seasons[pick].N
	var eps []library.Item
	if s, onServer := tvSeasonOf(kids, n); onServer {
		if eps, _, err = h.readChildren(ctx, inst, s.Ref); err != nil && len(box.recsOf(n)) == 0 {
			return nil, seasons, n
		}
	}
	list := box.merge(n, showTitle, eps, inst.ID)
	seasons[pick].C = max(seasons[pick].C, len(list)) // this season is counted exactly (both sources together)
	tvSeasonStateFrom(&seasons[pick], list)
	if len(list) > tvDetailEps {
		list = list[:tvDetailEps]
	}
	return list, seasons, n
}

// tvWatchedPlan is the TV's "mark as seen" preview: the card's key in, the plan's
// token and a few lines out (the plugin shows them and applies the plan through
// POST /api/v1/plans/{token}/apply). It is the web's …/watched/plan, asked by key.
func (h *LibraryHub) tvWatchedPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key     string `json:"key"`
		Watched *bool  `json:"watched"` // absent = true; false is "mark as unseen"
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"key": "<card key>"}`)
		return
	}
	instance, ref, ok := splitKey(body.Key)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	r.SetPathValue("id", instance)
	r.SetPathValue("ref", ref)
	inner := `{"watched":true}`
	if body.Watched != nil && !*body.Watched {
		inner = `{"watched":false}`
	}
	r.Body = io.NopCloser(strings.NewReader(inner))
	r.ContentLength = int64(len(inner))
	rec := httptest.NewRecorder()
	h.planWatched(rec, r)
	if rec.Code != http.StatusOK {
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
		return
	}
	var out struct {
		Plan plan.Plan `json:"plan"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the plan")
		return
	}
	lines := []string{out.Plan.Summary}
	for i, c := range out.Plan.Changes {
		if i == 6 {
			lines = append(lines, "…")
			break
		}
		if after, _ := c.After.(map[string]any); after != nil {
			if t, _ := after["title"].(string); t != "" {
				lines = append(lines, t)
			}
		}
	}
	server := ""
	if len(out.Plan.Changes) > 0 {
		if after, _ := out.Plan.Changes[0].After.(map[string]any); after != nil {
			server, _ = after["server"].(string)
		}
	}
	// n and server let the plugin say the first line in the TV's own language; the titles follow in lines[1:]
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "token": out.Plan.ID, "lines": lines, "n": len(out.Plan.Changes), "server": server})
}

// tvAgeRating writes the age rating the way people say it: the servers keep "de/12" or "us/PG-13".
func tvAgeRating(s string) string {
	s = strings.TrimSpace(s)
	if c, rest, ok := strings.Cut(s, "/"); ok && len(c) == 2 {
		if strings.EqualFold(c, "de") {
			return "FSK " + rest
		}
		return rest
	}
	return s
}

// tvBoxFirst puts this box's recordings first: playing from the box needs no network, it is the default.
func tvBoxFirst(src []tvSource) {
	sort.SliceStable(src, func(i, j int) bool { return src[i].S == "B" && src[j].S != "B" })
}

// tvMoreSources are the other places the same title lies (the card of the grid names them all, so the
// page must too): the other media servers and this box's recordings, found by the title key.
func (h *LibraryHub) tvMoreSources(ctx context.Context, instance, ref string) []tvSource {
	if h.Index == nil {
		return nil
	}
	row, ok, err := h.Index.Get(ctx, instance, ref)
	if err != nil || !ok || row.TitleKey == "" {
		return nil
	}
	rows, err := h.Index.ByKey(ctx, row.TitleKey, h.boxScopes(ctx))
	if err != nil {
		return nil
	}
	var out []tvSource
	seen := map[string]bool{instance: true}
	for _, o := range rows {
		if seen[o.Instance] {
			continue
		}
		seen[o.Instance] = true
		if index.IsBox(o.Instance) {
			out = append(out, tvSource{S: "B", Name: h.tvBoxName(ctx), K: o.Instance + ":" + o.Ref, On: true})
			continue
		}
		if i, found, err := h.Instances.ByID(ctx, o.Instance); err == nil && found {
			out = append(out, tvSource{S: sourceLetter(i.ID), Name: i.Name, K: o.Instance + ":" + o.Ref, On: i.Online})
		}
	}
	return out
}

// tvWatchlist puts a title on the household's watchlist (the TV's *Merkliste*) or takes it off:
// {"key": card key, "on": bool}. The plugin shows what will happen and asks first; this only
// writes after that OK.
func (h *LibraryHub) tvWatchlist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
		On  bool   `json:"on"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"key": "<card key>", "on": true}`)
		return
	}
	instance, ref, ok := splitKey(body.Key)
	if !ok || h.Store == nil || h.Index == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	row, found, err := h.Index.Get(r.Context(), instance, ref)
	if err != nil || !found {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	if !body.On {
		if err := h.Store.DeleteLibraryWatch(r.Context(), row.TitleKey); err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the watchlist")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "wl": false})
		return
	}
	if list, err := h.Store.LibraryWatchlist(r.Context()); err == nil && len(list) >= watchLimit {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryBadWatch, "the watchlist is full")
		return
	}
	e := store.Watch{TitleKey: row.TitleKey, Kind: row.Kind, Title: row.Title, Year: row.Year, IDs: row.IDs, Source: "tv"}
	if _, err := h.Store.AddLibraryWatch(r.Context(), e, h.now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the watchlist")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "wl": true})
}

// tvPlay starts a card's or episode's file on the box, the web's play asked by
// key: an unseen title starts at the beginning, a started one where the server
// left off ("Continue"); `{"start": ms}` begins elsewhere (0 = from the start).
// The answer carries the ticket the observer reports with (tv/progress).
func (h *LibraryHub) tvPlay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key   string `json:"key"`
		Start *int64 `json:"start"`
		// Audio: the music page plays a song; the plugin does it without the movie player's screen.
		Audio bool `json:"audio"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"key": "<card key>"}`)
		return
	}
	if body.Audio {
		r = r.WithContext(webcontrol.WithAudioOnly(r.Context()))
	}
	instance, ref, ok := splitKey(body.Key)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	if index.IsBox(instance) {
		h.tvPlayBox(w, r, instance, ref, body.Start)
		return
	}
	r.SetPathValue("id", instance)
	r.SetPathValue("ref", ref)
	inner := "{}"
	if body.Start != nil {
		inner = `{"start":` + strconv.FormatInt(*body.Start, 10) + `}`
	}
	r.Body = io.NopCloser(strings.NewReader(inner))
	r.ContentLength = int64(len(inner))
	rec := httptest.NewRecorder()
	h.play(rec, r)
	if rec.Code != http.StatusOK {
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
		return
	}
	var out struct {
		Playing  string `json:"playing"`
		Ticket   string `json:"ticket"`
		Duration int64  `json:"duration"`
		Start    int64  `json:"start"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the answer")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "t": out.Ticket, "name": out.Playing,
		"duration": out.Duration, "start": out.Start})
}

// tvNextEp is the episode that follows the one that ended.
type tvNextEp struct {
	K string `json:"k"`
	N string `json:"n"`
	T string `json:"t"`
}

// tvNextOf finds the episode after ref: the next in its season, else the first
// of the next season. nil when ref is no episode or the series ends.
func (h *LibraryHub) tvNextOf(ctx context.Context, inst instances.Instance, ref string) *tvNextEp {
	it, _, err := h.readItem(ctx, inst, ref)
	if err != nil || it.Type != "episode" || it.SeasonRef == "" {
		return nil
	}
	pick := func(e library.Item) *tvNextEp {
		return &tvNextEp{K: inst.ID + ":" + e.Ref, N: "S" + strconv.Itoa(e.ParentIndex) + "E" + strconv.Itoa(e.Index), T: e.Title}
	}
	eps, _, err := h.readChildren(ctx, inst, it.SeasonRef)
	if err != nil {
		return nil
	}
	for i, e := range eps {
		if e.Ref == ref {
			if i+1 < len(eps) {
				return pick(eps[i+1])
			}
			break
		}
	}
	if it.ShowRef == "" {
		return nil
	}
	seasons, _, err := h.readChildren(ctx, inst, it.ShowRef)
	if err != nil {
		return nil
	}
	for i, s := range seasons {
		if s.Ref != it.SeasonRef {
			continue
		}
		for _, n := range seasons[i+1:] {
			next, _, err := h.readChildren(ctx, inst, n.Ref)
			if err == nil && len(next) > 0 {
				return pick(next[0])
			}
		}
	}
	return nil
}

// tvProgress is the observer's report on the TV: {t: ticket, ms: position,
// state: start|progress|paused|stopped|end}. The server is told through the
// driver's Report. "end" (the player reached the end, counted once by the
// plugin) reports the full length as stopped, so the server marks it seen, and
// answers the next episode and the wait of the *Next episode in n seconds*
// dialog (the settings tv.nextEpisode and tv.nextEpisodeWait).
func (h *LibraryHub) tvProgress(w http.ResponseWriter, r *http.Request) {
	var body struct {
		T     string `json:"t"`
		Ms    int64  `json:"ms"`
		State string `json:"state"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil || body.T == "" || body.Ms < 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"t": "<ticket>", "ms": <position>, "state": "start|progress|paused|stopped|end"}`)
		return
	}
	state := body.State
	switch state {
	case "start", "progress", "paused", "stopped", "end":
	default:
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_state", "state is start, progress, paused, stopped or end")
		return
	}
	h.tickets.mu.Lock()
	t, ok := h.tickets.m[body.T]
	if ok && !h.now().After(t.expires) {
		t.tvReported = true
		h.tickets.m[body.T] = t
	} else {
		ok = false
	}
	h.tickets.mu.Unlock()
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "unknown or expired ticket")
		return
	}
	if t.boxPath != "" {
		h.tvBoxProgress(w, r, t, body.State)
		return
	}
	pos := body.Ms
	if state == "end" {
		state, pos = "stopped", t.duration
	}
	if t.duration > 0 && pos > t.duration {
		pos = t.duration
	}
	ev := library.PlayEvent{ItemRef: t.version.ItemRef, Version: t.version, SessionID: body.T, State: state, PositionMs: pos, DurationMs: t.duration}
	report := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := t.driver.Report(ctx, t.conn, ev); err != nil && h.Logger != nil {
			h.Logger.Warn("library: the TV's progress report failed", "state", ev.State, "positionMs", ev.PositionMs, "err", err)
		}
	}
	out := map[string]any{"v": tvVersion, "ok": true}
	if body.State != "end" {
		go report()
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	report() // the server learns the title is seen before the next one is offered
	on, wait := true, int64(10)
	if h.Settings != nil {
		if v, err := h.Settings.Values(r.Context(), h.SettingsUser); err == nil {
			on, wait = v.Bool(tv.KeyNextEpisode), v.Int(tv.KeyNextEpisodeWait)
		}
	}
	if on {
		if inst, found, err := h.Instances.ByID(r.Context(), t.instance); err == nil && found {
			if n := h.tvNextOf(r.Context(), inst, t.version.ItemRef); n != nil {
				out["next"], out["wait"] = n, wait
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
