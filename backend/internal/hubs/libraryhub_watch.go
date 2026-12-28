package hubs

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/match"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// The watchlist (docs/PLAN_LIBRARY.md, decisions 11 and 12): films and series
// the person wants to see, kept for the whole installation. Only the intent is
// stored; where the title is now (on a server, on the box) is derived every
// time it is read, so the list can never drift from the sources. Remembering
// changes nothing on a server or a box and *Forget* undoes it, so it is
// written directly, without a preview.

// CodeLibraryBadWatch is the answer to a watchlist entry the hub cannot store.
const CodeLibraryBadWatch = "library_bad_watch"

// watchLimit bounds the list (a household's list, not an archive).
const watchLimit = 2000

type libWatchBody struct {
	// Either a library entry (the title, year and ids are read from the index)…
	Instance string `json:"instance"`
	Ref      string `json:"ref"`
	// …or a title from elsewhere (search, a recommendation, the guide).
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Year   int      `json:"year"`
	IDs    []string `json:"ids"`
	Source string   `json:"source"`
}

type watchView struct {
	store.Watch
	Sources []index.Source `json:"sources"`
	OnBox   bool           `json:"onBox,omitempty"`
	Poster  string         `json:"poster,omitempty"`
	// Where is the entry to open when a server has the title (its first row).
	Where *index.Source `json:"where,omitempty"`
	// Box is the box's own recording title when only the box has it (no server
	// does), so the card has somewhere to go (review W38).
	Box *index.Source `json:"box,omitempty"`
}

func (h *LibraryHub) watchViews(ctx context.Context) ([]watchView, error) {
	ws, err := h.Store.LibraryWatchlist(ctx)
	if err != nil {
		return nil, err
	}
	box := h.boxScopes(ctx)
	out := make([]watchView, 0, len(ws))
	for _, w := range ws {
		rows, err := h.Index.ByKey(ctx, w.TitleKey, box)
		if err != nil {
			return nil, err
		}
		out = append(out, deriveWatch(w, rows))
	}
	return out, nil
}

// deriveWatch is pure: an entry and the index rows of its title.
func deriveWatch(w store.Watch, rows []index.Row) watchView {
	v := watchView{Watch: w, Sources: []index.Source{}}
	for _, r := range rows {
		if index.IsBox(r.Instance) {
			v.OnBox = true
			if v.Box == nil {
				b := index.Source{Instance: r.Instance, Ref: r.Ref, Watched: r.Watched}
				v.Box = &b
			}
			continue
		}
		v.Sources = append(v.Sources, index.Source{Instance: r.Instance, Ref: r.Ref, Watched: r.Watched})
		if v.Poster == "" {
			v.Poster = r.Poster
		}
	}
	if len(v.Sources) > 0 {
		s := v.Sources[0]
		v.Where = &s
	}
	return v
}

// favouritesToWatchlist is decision D2 (docs/archive/PLAN_LIBRARY_UX2.md): *Favourite*
// and *Remember* became one heart, so what the profiles starred in the
// library is put on the household's list, once. An item the index does not
// know (a server that never answered) is skipped; the item pages heal it when
// they are opened. Nothing is removed from the favourites: the simple view
// still reads them.
func (h *LibraryHub) favouritesToWatchlist(ctx context.Context) {
	const step = "favourites-to-watchlist"
	if done, err := h.Store.LibraryDone(ctx, step); err != nil || done {
		return
	}
	favs, err := h.Store.LibraryFavouriteKeys(ctx)
	if err != nil {
		return
	}
	var rows []index.Row
	for _, f := range favs {
		inst, ref, ok := strings.Cut(f[0], "/")
		if !ok {
			continue
		}
		if row, found, err := h.Index.Get(ctx, inst, ref); err == nil && found {
			rows = append(rows, row)
		}
	}
	// Nothing resolvable yet (the index is still empty): try again later,
	// so the step is not spent on an empty index.
	if len(favs) > 0 && len(rows) == 0 {
		return
	}
	if first, err := h.Store.LibraryOnce(ctx, step, h.now().Unix()); err != nil || !first {
		return
	}
	for _, row := range rows {
		if list, err := h.Store.LibraryWatchlist(ctx); err == nil && len(list) >= watchLimit {
			return
		}
		_, _ = h.Store.AddLibraryWatch(ctx, store.Watch{TitleKey: row.TitleKey, Kind: row.Kind, Title: row.Title, Year: row.Year, IDs: row.IDs, Source: "favourite"}, h.now().Unix())
	}
}

func (h *LibraryHub) watchList(w http.ResponseWriter, r *http.Request) {
	h.favouritesToWatchlist(r.Context())
	vs, err := h.watchViews(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the watchlist")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"watchlist": vs})
}

// watchKey is the key of a title that is not (yet) in the library: the same
// key the index gives it once it is there, when an id is known.
func watchKey(kind, title string, year int, ids []string) string {
	key := match.Key(kind, "watch", "", ids)
	if !strings.HasPrefix(key, "local:") {
		return key
	}
	return "local:watch:" + kind + ":" + titles.Normalize(title) + ":" + strconv.Itoa(year)
}

func (h *LibraryHub) watchAdd(w http.ResponseWriter, r *http.Request) {
	var body libWatchBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"instance","ref"} or {"kind","title"}`)
		return
	}
	var e store.Watch
	if body.Instance != "" || body.Ref != "" {
		row, ok, err := h.Index.Get(r.Context(), body.Instance, body.Ref)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		if !ok {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
			return
		}
		e = store.Watch{TitleKey: row.TitleKey, Kind: row.Kind, Title: row.Title, Year: row.Year, IDs: row.IDs}
	} else {
		title := strings.TrimSpace(body.Title)
		if (body.Kind != "film" && body.Kind != "series") || title == "" || len(title) > 200 || len(body.IDs) > 8 || idsTooLong(body.IDs) {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadWatch, "a title needs a kind (film or series) and a name")
			return
		}
		e = store.Watch{TitleKey: watchKey(body.Kind, title, body.Year, body.IDs), Kind: body.Kind, Title: title, Year: body.Year, IDs: body.IDs}
	}
	e.Source = body.Source
	if len(e.Source) > 40 {
		e.Source = strings.ToValidUTF8(cutOnLetter(e.Source, 40), "")
	}
	if list, err := h.Store.LibraryWatchlist(r.Context()); err == nil && len(list) >= watchLimit {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryBadWatch, "the watchlist is full")
		return
	}
	if _, err := h.Store.AddLibraryWatch(r.Context(), e, h.now().Unix()); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the watchlist")
		return
	}
	got, _, _ := h.Store.LibraryWatch(r.Context(), e.TitleKey)
	rows, _ := h.Index.ByKey(r.Context(), e.TitleKey, h.boxScopes(r.Context()))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entry": deriveWatch(got, rows)})
}

func (h *LibraryHub) watchRemove(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadWatch, "name the title (key)")
		return
	}
	if err := h.Store.DeleteLibraryWatch(r.Context(), key); err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the watchlist")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"removed": key})
}

// cutOnLetter cuts s to at most n bytes without splitting a multi-byte letter.
func cutOnLetter(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// idsTooLong: an id is "scheme:value" and short; none may be long.
func idsTooLong(ids []string) bool {
	for _, id := range ids {
		if len(id) > 64 {
			return true
		}
	}
	return false
}
