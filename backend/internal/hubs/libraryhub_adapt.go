package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// The library hub answers to the two old hub switches for what is derived
// data: the search palette and the start page's library rows. The switches
// (hub.plex.enabled, hub.jellyfin.enabled) keep deciding whether the person
// sees them, so each is one adapter over the same hub. Everything is read
// from the index, never from a server, so it works while the server is off.
//
// A tile saved before the rework names its source "plex.library.<section>" /
// "jellyfin.library.<section>"; those ids keep answering, and are still the
// ones listed, because the screens of the old hubs label them and open their
// items. The form for the next screens, "library.<instance id>.<section>",
// is understood as well (an instance id has no dot, a section id may).

const (
	viewSourcePlex     = "plex.library."
	viewSourceJellyfin = "jellyfin.library."
	viewSourceLibrary  = "library."
	// viewLimit is how many films or series of a library a row looks at before
	// its own filters and limit apply (the rows show a handful).
	viewLimit = 1000
)

// LibrarySlot is the adapter for one of the old hub switches: "plex" or
// "jellyfin" (which also stands for Emby).
type LibrarySlot struct {
	Hub  *LibraryHub
	Slot string
}

func (a LibrarySlot) prefix() string {
	if a.Slot == "plex" {
		return viewSourcePlex
	}
	return viewSourceJellyfin
}

// path is where an item opens: the film's or the series' page of the library
// hub (the same addresses as frontend/src/lib/libraryLinks.ts).
func (a LibrarySlot) path(instance, kind, ref string) string {
	page := "film"
	if kind == "series" {
		page = "series"
	}
	return "/library/" + page + "/" + url.PathEscape(instance) + "/" + url.PathEscape(ref)
}

// configured is the server of the slot when it is set up (an address and a
// key); it may not have answered yet, so its id can still be empty (Pending).
func (a LibrarySlot) configured(ctx context.Context) (instances.Instance, bool) {
	if a.Hub == nil || a.Hub.Instances == nil || a.Hub.Index == nil {
		return instances.Instance{}, false
	}
	list, err := a.Hub.Instances.List(ctx)
	if err != nil {
		return instances.Instance{}, false
	}
	for _, i := range list {
		if i.Slot == a.Slot && len(i.Addresses) > 0 {
			if sec, err := a.Hub.Instances.Secret(ctx, a.Slot); err == nil && sec != "" {
				return i, true
			}
		}
	}
	return instances.Instance{}, false
}

// instance is the server of the slot once it is set up and has been seen: the
// derived data (search, rows) has nothing to read before that.
func (a LibrarySlot) instance(ctx context.Context) (instances.Instance, bool) {
	i, ok := a.configured(ctx)
	return i, ok && i.ID != ""
}

// live is the server of the slot for a call that needs it now (the scan):
// a server that has not answered since the start is asked, which binds it.
func (a LibrarySlot) live(ctx context.Context) (instances.Instance, error) {
	i, ok := a.configured(ctx)
	if !ok {
		return i, errNotConfigured
	}
	if i.ID != "" {
		return i, nil
	}
	if !a.Hub.Instances.WorthTrying(a.Slot) {
		return i, library.ErrUnreachable
	}
	fctx, cancel := context.WithTimeout(ctx, scanTimeoutLib)
	defer cancel()
	return a.Hub.Instances.Identify(fctx, a.Slot)
}

// shown are the libraries the index holds for the slot's server: the chosen
// ones, films and series only.
func (a LibrarySlot) shown(ctx context.Context, i instances.Instance) []index.Section {
	secs, err := a.Hub.Index.Sections(ctx, i.ID)
	if err != nil {
		return nil
	}
	var out []index.Section
	for _, s := range secs {
		if s.Kind == "music" { // music is not in the index: no tile source, no search
			continue
		}
		// What the settings choose counts at once; the index follows with its
		// next sweep (a library chosen later has no rows until then).
		if s.Selected && (i.Libraries == nil || i.Libraries[s.ID]) {
			out = append(out, s)
		}
	}
	return out
}

// libraryHubLabel names a server slot's search results as the screens do
// (*Library*), not by the old Plex / Jellyfin hubs (LQ-8).
const libraryHubLabel = "hub.library"

// Search implements hub.SearchProvider over the index: films and series of
// the chosen libraries whose title has a word starting with what was typed.
func (a LibrarySlot) Search(ctx context.Context, query string) ([]hub.SearchResult, error) {
	i, ok := a.instance(ctx)
	if !ok {
		return nil, nil
	}
	titles := map[string]string{}
	for _, s := range a.shown(ctx, i) {
		titles[s.ID] = s.Title
	}
	rows, err := a.Hub.Index.List(ctx, index.Query{Instance: i.ID, Q: query, Limit: 20})
	if err != nil {
		return nil, err
	}
	out := []hub.SearchResult{}
	for _, r := range rows.Items {
		name, shown := titles[r.Section]
		if !shown {
			continue
		}
		sub := name
		if r.Year > 0 {
			sub += " · " + strconv.Itoa(r.Year)
		}
		kind := ""
		switch r.Kind {
		case "movie":
			kind = "film"
		case "show", "series":
			kind = "series"
		}
		out = append(out, hub.SearchResult{HubLabel: libraryHubLabel, Title: r.Title, Subtitle: sub, Kind: kind, Path: a.path(i.ID, r.Kind, r.Ref)})
	}
	sort.SliceStable(out, func(x, y int) bool { return out[x].Title < out[y].Title })
	return out, nil
}

// ViewSources implements hub.ViewProvider: one source per chosen library,
// named by the library's own title.
func (a LibrarySlot) ViewSources() []hub.ViewSource {
	ctx := context.Background()
	i, ok := a.instance(ctx)
	if !ok {
		return nil
	}
	label := "dashboard.source.plexLibrary"
	if a.Slot != "plex" {
		label = "dashboard.source.jellyfinLibrary"
	}
	out := []hub.ViewSource{}
	for _, s := range a.shown(ctx, i) {
		out = append(out, hub.ViewSource{
			ID: a.prefix() + s.ID, Label: label, Name: s.Title,
			Filters: []string{hub.FilterText, hub.FilterNewerThanDays, hub.FilterUnwatched},
			Sorts:   []string{hub.SortNewest, hub.SortOldest},
		})
	}
	return out
}

// section resolves a view source id to the instance and library, through the
// slot: the old form, or the form with an instance id.
func (a LibrarySlot) section(ctx context.Context, sourceID string) (instances.Instance, string, bool) {
	i, ok := a.instance(ctx)
	if !ok {
		return i, "", false
	}
	if id, ok := strings.CutPrefix(sourceID, a.prefix()); ok && id != "" {
		return i, id, true
	}
	if rest, ok := strings.CutPrefix(sourceID, viewSourceLibrary); ok {
		if id, section, ok := strings.Cut(rest, "."); ok && id == i.ID && section != "" {
			return i, section, true
		}
	}
	return i, "", false
}

// View implements hub.ViewProvider: a library's films or series, Time being
// when they were added to the server. Image is the picture's reference as the
// screens of the old hubs take it (a Plex picture path, a Jellyfin item id).
func (a LibrarySlot) View(ctx context.Context, sourceID string, _ hub.ViewQuery, _ time.Time) ([]hub.ViewItem, error) {
	i, section, ok := a.section(ctx, sourceID)
	if !ok {
		return nil, hub.ErrUnknownSource
	}
	out := []hub.ViewItem{}
	after := ""
	for len(out) < viewLimit {
		p, err := a.Hub.Index.List(ctx, index.Query{Instance: i.ID, Section: section, Sort: "added", After: after, Limit: 200})
		if err != nil {
			return nil, err
		}
		for _, r := range p.Items {
			sub := ""
			if r.Year > 0 {
				sub = strconv.Itoa(r.Year)
			}
			out = append(out, hub.ViewItem{
				Title: r.Title, Subtitle: sub, Time: r.AddedAt, Path: a.path(i.ID, r.Kind, r.Ref),
				Image: r.Poster, Unwatched: !r.Watched && r.ViewOffset == 0 && r.ViewedLeafCount == 0,
			})
		}
		if p.Next == "" {
			break
		}
		after = p.Next
	}
	return out, nil
}

// scanTargets is what the batch rename asks of Plex: the libraries a scan
// would look at.
func (a LibrarySlot) scanTargets(ctx context.Context, shows, movies bool) ([]plex.Library, error) {
	i, err := a.live(ctx)
	if err != nil {
		return nil, plexErrOf(err)
	}
	secs, err := a.Hub.ScanTargets(ctx, i.ID, shows, movies)
	if err != nil {
		return nil, plexErrOf(err)
	}
	out := make([]plex.Library, 0, len(secs))
	for _, s := range secs {
		out = append(out, plex.Library{ID: s.ID, Title: s.Title})
	}
	return out, nil
}

// plexErrOf says an error of the library hub in the words the batch rename
// knows for Plex (plexScanCode).
func plexErrOf(err error) error {
	switch {
	case errors.Is(err, library.ErrUnauthorized) && !errors.Is(err, plex.ErrUnauthorized):
		return fmt.Errorf("%w: %w", plex.ErrUnauthorized, err)
	case library.Offline(err) && !errors.Is(err, plex.ErrUnreachable) && !errors.Is(err, plex.ErrUnauthorized):
		return fmt.Errorf("%w: %w", plex.ErrUnreachable, err)
	}
	return err
}

// jellyfinErrOf is the same for the Jellyfin / Emby scan step.
func jellyfinErrOf(err error) error {
	switch {
	case errors.Is(err, library.ErrUnauthorized) && !errors.Is(err, jellyfin.ErrUnauthorized):
		return fmt.Errorf("%w: %w", jellyfin.ErrUnauthorized, err)
	case library.Offline(err) && !errors.Is(err, jellyfin.ErrUnreachable) && !errors.Is(err, jellyfin.ErrUnauthorized):
		return fmt.Errorf("%w: %w", jellyfin.ErrUnreachable, err)
	}
	return err
}

// Scan asks Plex to scan each library; it goes on after a failure and returns
// them all joined, so one library that refuses leaves no other unscanned
// (PlexScanner).
func (a LibrarySlot) scanLibraries(ctx context.Context, libs []plex.Library) error {
	i, err := a.live(ctx)
	if err != nil {
		return plexErrOf(err)
	}
	var errs []error
	for _, l := range libs {
		if err := a.Hub.Scan(ctx, i.ID, l.ID); err != nil {
			errs = append(errs, plexErrOf(err))
		}
	}
	return errors.Join(errs...)
}

// ScanTarget asks the server itself whether it is there and which dialect it
// speaks, so an answer means the scan can be asked for (JellyfinScanner).
func (a LibrarySlot) ScanTarget(ctx context.Context) (string, error) {
	i, ok := a.configured(ctx)
	if !ok {
		return "", errNotConfigured
	}
	if !a.Hub.Instances.WorthTrying(a.Slot) {
		return "", jellyfin.ErrUnreachable
	}
	fctx, cancel := context.WithTimeout(ctx, scanTimeoutLib)
	defer cancel()
	cur, err := a.Hub.Instances.Identify(fctx, i.Slot)
	if err != nil {
		return "", jellyfinErrOf(err)
	}
	return jellyfin.NormalizeKind(cur.Dialect), nil
}

// TagKind is the dialect the id tags in folder names are written in: the
// connected server's, "" when none is set up. It never calls the server.
func (a LibrarySlot) TagKind(ctx context.Context) string {
	i, ok := a.configured(ctx)
	if !ok || i.Dialect == "" {
		return ""
	}
	return jellyfin.NormalizeKind(i.Dialect)
}

// ScanAll asks the server to look for new and renamed files in all libraries
// (JellyfinScanner; Jellyfin and Emby offer no choice of library).
func (a LibrarySlot) scanAll(ctx context.Context) error {
	i, err := a.live(ctx)
	if err != nil {
		return jellyfinErrOf(err)
	}
	return jellyfinErrOf(a.Hub.Scan(ctx, i.ID, ""))
}

// PlexScan is the batch rename's Plex step on the library hub (PlexScanner).
type PlexScan struct{ LibrarySlot }

func NewPlexScan(h *LibraryHub) PlexScan { return PlexScan{LibrarySlot{Hub: h, Slot: "plex"}} }

func (p PlexScan) ScanTargets(ctx context.Context, shows, movies bool) ([]plex.Library, error) {
	return p.scanTargets(ctx, shows, movies)
}
func (p PlexScan) Scan(ctx context.Context, libs []plex.Library) error {
	return p.scanLibraries(ctx, libs)
}

// JellyfinScan is the batch rename's Jellyfin / Emby step on the library hub
// (JellyfinScanner).
type JellyfinScan struct{ LibrarySlot }

func NewJellyfinScan(h *LibraryHub) JellyfinScan {
	return JellyfinScan{LibrarySlot{Hub: h, Slot: "jellyfin"}}
}

func (j JellyfinScan) Scan(ctx context.Context) error { return j.scanAll(ctx) }

// Image serves a picture for the old picture routes (/plex/image,
// /jellyfin/image): the same one cache as the library's own route, named by
// the server the slot is bound to. The caller has checked kind, ref and width.
func (a LibrarySlot) Image(w http.ResponseWriter, r *http.Request, kind, ref string, width int) {
	i, err := a.live(r.Context())
	switch {
	case errors.Is(err, errNotConfigured):
		httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no media server is set up")
		return
	case err != nil:
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryOffline, "the media server is off and the picture isn't stored")
		return
	}
	a.Hub.serveImage(w, r, i, kind, ref, width)
}
