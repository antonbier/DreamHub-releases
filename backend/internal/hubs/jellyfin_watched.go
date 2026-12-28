package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Watched state lives in the server: DreamHub sets it there and nowhere
// else, for the account chosen in the settings. As with Plex, one film or
// episode is marked directly (undone with one click, logged in the change
// log); a whole series or season touches many episodes, so it goes through
// preview and confirm, listing every episode that changes. Only while the
// server answers: there is no queue that would send it later on its own.

func (h *Jellyfin) setWatched(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	var body watchedBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"watched": true|false}`)
		return
	}
	id := r.PathValue("id")
	if !requireJellyfinID(w, r, id) {
		return
	}
	it, err := h.Client.Item(r.Context(), c.conn, id)
	h.note(err)
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	if it.Type != jellyfin.TypeMovie && it.Type != jellyfin.TypeEpisode {
		httpx.WriteError(w, r, http.StatusBadRequest, "jellyfin_needs_preview", "a series or season is marked through …/watched/plan")
		return
	}
	if err := h.Client.SetWatched(r.Context(), c.conn, id, body.Watched); err != nil {
		h.note(err)
		h.writeWriteError(w, r, err)
		return
	}
	user, _ := httpx.User(r.Context())
	_ = h.Store.AppendChange(r.Context(), store.ChangeEntry{UserID: user.ID, Action: "jellyfin.watched", Summary: jfWatchedSummary(it, body.Watched)})
	updated := h.refreshAfterWatched(r.Context(), c, it)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"item": jfItemView{Item: updated, Watched: updated.Watched()}})
}

func (h *Jellyfin) writeWriteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, jellyfin.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeJellyfinNotFound, "no such item on the server")
	case errors.Is(err, jellyfin.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinUnauthorized, "the server rejected the API key")
	case errors.Is(err, jellyfin.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusConflict, CodeJellyfinOffline, "the server doesn't answer; nothing was changed")
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, CodeJellyfinBadAnswer, "the server's answer couldn't be used: "+err.Error())
	}
}

func jfWatchedSummary(it jellyfin.Item, watched bool) string {
	what := "Marked as not watched on the Jellyfin / Emby server: "
	if watched {
		what = "Marked as watched on the Jellyfin / Emby server: "
	}
	return what + jfDisplayTitle(it)
}

// jfDisplayTitle is "Dark S01E02 · Title" for an episode, the title
// otherwise.
func jfDisplayTitle(it jellyfin.Item) string {
	switch it.Type {
	case jellyfin.TypeEpisode:
		return fmt.Sprintf("%s S%02dE%02d · %s", it.SeriesTitle, it.ParentIndex, it.Index, it.Title)
	case jellyfin.TypeSeason:
		return it.SeriesTitle + " · " + it.Title
	}
	return it.Title
}

// planWatched previews marking a series or season (or, for symmetry, one
// item) — every episode whose state would change.
func (h *Jellyfin) planWatched(w http.ResponseWriter, r *http.Request) {
	c, ok := h.requireConfig(w, r)
	if !ok {
		return
	}
	var body watchedBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"watched": true|false}`)
		return
	}
	id := r.PathValue("id")
	if !requireJellyfinID(w, r, id) {
		return
	}
	it, err := h.Client.Item(r.Context(), c.conn, id)
	h.note(err)
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	leaves, err := h.leaves(r.Context(), c, it)
	h.note(err)
	if err != nil {
		h.writeWriteError(w, r, err)
		return
	}
	var changes []plan.Change
	for _, ep := range leaves {
		if ep.Watched() == body.Watched {
			continue
		}
		changes = append(changes, plan.Change{Type: "jellyfin.watched",
			Before: map[string]any{"title": jfDisplayTitle(ep), "watched": !body.Watched},
			After:  map[string]any{"title": jfDisplayTitle(ep), "watched": body.Watched}})
	}
	if len(changes) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, "jellyfin_nothing_to_change", "every episode is already marked so")
		return
	}
	fingerprint := func(ctx context.Context) (string, error) {
		fresh, err := h.Client.Item(ctx, c.conn, id)
		if err != nil {
			return "", err
		}
		return strconv.Itoa(fresh.ViewedLeafCount) + "/" + strconv.Itoa(fresh.ViewCount), nil
	}
	fp, _ := fingerprint(r.Context())
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "jellyfin.watched",
		Changes:     changes,
		Summary:     fmt.Sprintf("%s (%d episodes)", jfWatchedSummary(it, body.Watched), len(changes)),
		Fingerprint: fp,
		Current:     fingerprint,
		Execute: func(ctx context.Context) error {
			if err := h.Client.SetWatched(ctx, c.conn, id, body.Watched); err != nil {
				h.note(err)
				if errors.Is(err, jellyfin.ErrUnreachable) {
					return &plan.Failure{Status: http.StatusConflict, Code: CodeJellyfinOffline, Message: "the server doesn't answer; nothing was changed", Err: err}
				}
				return err
			}
			h.refreshAfterWatched(context.WithoutCancel(ctx), c, it)
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// leaves are the films/episodes under an item: itself, or every episode of
// a season or series.
func (h *Jellyfin) leaves(ctx context.Context, c jellyfinConfig, it jellyfin.Item) ([]jellyfin.Item, error) {
	if it.Type == jellyfin.TypeMovie || it.Type == jellyfin.TypeEpisode {
		return []jellyfin.Item{it}, nil
	}
	children, err := h.Client.Children(ctx, c.conn, it.ID)
	if err != nil {
		return nil, err
	}
	var out []jellyfin.Item
	for _, ch := range children {
		sub, err := h.leaves(ctx, c, ch)
		if err != nil {
			return nil, err
		}
		out = append(out, sub...)
	}
	return out, nil
}

// refreshAfterWatched brings the cache up to date after a change: the item
// itself, the lists it appears in (its season's episodes, its series'
// seasons, the library's films/series) and "continue watching". Returns the
// item as the server now has it. Best effort — a failure only leaves the
// cache a sync behind.
func (h *Jellyfin) refreshAfterWatched(ctx context.Context, c jellyfinConfig, it jellyfin.Item) jellyfin.Item {
	updated := it
	if fresh, err := h.Client.Item(ctx, c.conn, it.ID); err == nil {
		updated = fresh
		h.cachePut(ctx, "item:"+it.ID, fresh)
	}
	refresh := func(id string) {
		if id == "" {
			return
		}
		if children, err := h.Client.Children(ctx, c.conn, id); err == nil {
			h.cachePut(ctx, "children:"+id, children)
		}
		if fresh, err := h.Client.Item(ctx, c.conn, id); err == nil {
			h.cachePut(ctx, "item:"+id, fresh)
			h.patchLibraries(ctx, fresh)
		}
	}
	switch it.Type {
	case jellyfin.TypeMovie, jellyfin.TypeSeries:
		h.patchLibraries(ctx, updated)
		if it.Type == jellyfin.TypeSeries {
			refresh(it.ID)
		}
	case jellyfin.TypeSeason:
		refresh(it.ID)
		refresh(it.SeriesID)
	case jellyfin.TypeEpisode:
		refresh(it.SeasonID)
		refresh(it.SeriesID)
	}
	// Seasons of a series marked as a whole.
	if it.Type == jellyfin.TypeSeries {
		var seasons []jellyfin.Item
		if _, ok := h.cacheGet(ctx, "children:"+it.ID, &seasons); ok {
			for _, s := range seasons {
				if children, err := h.Client.Children(ctx, c.conn, s.ID); err == nil {
					h.cachePut(ctx, "children:"+s.ID, children)
				}
			}
		}
	}
	if cont, err := h.Client.Continue(ctx, c.conn); err == nil {
		h.cachePut(ctx, "continue", cont)
	}
	return updated
}

// patchLibraries replaces a film or series in every cached library list.
func (h *Jellyfin) patchLibraries(ctx context.Context, it jellyfin.Item) {
	if it.Type != jellyfin.TypeMovie && it.Type != jellyfin.TypeSeries {
		return
	}
	var libs []jellyfin.Library
	h.cacheGet(ctx, "libraries", &libs)
	for _, l := range libs {
		var items []jellyfin.Item
		at, ok := h.cacheGet(ctx, "items:"+l.ID, &items)
		if !ok {
			continue
		}
		for i := range items {
			if items[i].ID == it.ID {
				items[i] = it
				if b, err := jsonMarshal(items); err == nil {
					_ = h.Store.PutJellyfinCache(ctx, "items:"+l.ID, b, at)
				}
				break
			}
		}
	}
}
