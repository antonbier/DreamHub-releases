// Package plexdriver is the Plex driver of the library hub: the existing
// internal/plex client wrapped behind library.Driver. It maps Plex's items
// into library.Item (with the ids Plex's agents carry), reads libraries a
// page at a time and turns the client's errors into the common ones.
package plexdriver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// Driver is the Plex driver. Client is the HTTP client or the mock.
type Driver struct{ Client plex.Client }

// New wraps a client.
func New(c plex.Client) *Driver { return &Driver{Client: c} }

var _ library.Driver = (*Driver)(nil)

func (d *Driver) Kind() string { return "plex" }

func (d *Driver) Caps() library.Caps {
	return library.Caps{Dialect: "plex", SignInByCode: true, MultiAddress: true, ScanPerSection: true,
		ServerLink: true, Guids: true, ReportsDuration: true}
}

func conn(c library.Conn) plex.Conn { return plex.Conn{URL: c.URL, Token: c.Secret} }

// mapErr turns the plex client's errors into the common ones, keeping the
// detail. Anything else (a cancelled context, say) passes through.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, plex.ErrUnauthorized):
		return fmt.Errorf("%w: %w", library.ErrUnauthorized, err)
	case errors.Is(err, plex.ErrNotFound):
		return fmt.Errorf("%w: %w", library.ErrNotFound, err)
	case errors.Is(err, plex.ErrUnreachable):
		return fmt.Errorf("%w: %w", library.ErrUnreachable, err)
	case errors.Is(err, plex.ErrNotPlexAnswer):
		return fmt.Errorf("%w: %w", library.ErrBadAnswer, err)
	}
	return err
}

func (d *Driver) Identify(ctx context.Context, c library.Conn) (library.Identity, error) {
	id, err := d.Client.Identity(ctx, conn(c))
	if err != nil {
		return library.Identity{}, mapErr(err)
	}
	if id.MachineIdentifier == "" {
		return library.Identity{}, fmt.Errorf("%w: /identity has no machine identifier", library.ErrBadAnswer)
	}
	out := library.Identity{ServerID: id.MachineIdentifier, Version: id.Version, Dialect: "plex"}
	if c.Secret != "" {
		s, err := d.Client.Server(ctx, conn(c))
		if err != nil {
			return library.Identity{}, mapErr(err)
		}
		out.Name = s.Name
		if s.Version != "" {
			out.Version = s.Version
		}
	}
	return out, nil
}

func (d *Driver) Sections(ctx context.Context, c library.Conn) ([]library.Section, error) {
	libs, err := d.Client.Libraries(ctx, conn(c))
	if err != nil {
		return nil, mapErr(err)
	}
	var out []library.Section
	for _, l := range libs {
		switch l.Type {
		case "movie", "show":
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: l.Type})
		case "artist": // music is read live (the TV's music page), not indexed
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "music"})
		}
	}
	return out, nil
}

// defaultPage is the page size when the caller gives none.
const defaultPage = 500

func (d *Driver) Page(ctx context.Context, c library.Conn, sectionID, cursor string, size int) ([]library.Item, string, int, error) {
	if size <= 0 {
		size = defaultPage
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return nil, "", 0, fmt.Errorf("library: bad cursor %q", cursor)
		}
		start = n
	}
	var (
		items []plex.Item
		total int
		err   error
	)
	if p, ok := d.Client.(plex.Pager); ok {
		items, total, err = p.ItemsPage(ctx, conn(c), sectionID, start, size)
	} else {
		// A client without paging reads the whole list; only a stand-in.
		var all []plex.Item
		if all, err = d.Client.Items(ctx, conn(c), sectionID); err == nil {
			total = len(all)
			from := min(start, len(all))
			items = all[from:min(from+size, len(all))]
		}
	}
	if err != nil {
		return nil, "", 0, mapErr(err)
	}
	out := make([]library.Item, 0, len(items))
	for _, it := range items {
		out = append(out, mapItem(it))
	}
	next := ""
	if len(items) > 0 && start+len(items) < total {
		next = strconv.Itoa(start + len(items))
	}
	return out, next, total, nil
}

func (d *Driver) Item(ctx context.Context, c library.Conn, ref string) (library.Item, error) {
	it, err := d.Client.Item(ctx, conn(c), ref)
	if err != nil {
		return library.Item{}, mapErr(err)
	}
	return mapItem(it), nil
}

func (d *Driver) Children(ctx context.Context, c library.Conn, ref string) ([]library.Item, error) {
	return d.items(d.Client.Children(ctx, conn(c), ref))
}

func (d *Driver) Continue(ctx context.Context, c library.Conn) ([]library.Item, error) {
	return d.items(d.Client.OnDeck(ctx, conn(c)))
}

func (d *Driver) items(items []plex.Item, err error) ([]library.Item, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]library.Item, 0, len(items))
	for _, it := range items {
		out = append(out, mapItem(it))
	}
	return out, nil
}

func (d *Driver) SetWatched(ctx context.Context, c library.Conn, ref string, watched bool) error {
	return mapErr(d.Client.SetWatched(ctx, conn(c), ref, watched))
}

func (d *Driver) Scan(ctx context.Context, c library.Conn, sectionID string) error {
	if sectionID != "" {
		return mapErr(d.Client.ScanLibrary(ctx, conn(c), sectionID))
	}
	secs, err := d.Sections(ctx, c)
	if err != nil {
		return err
	}
	for _, s := range secs {
		if s.Kind == "music" {
			continue
		}
		if err := d.Client.ScanLibrary(ctx, conn(c), s.ID); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func (d *Driver) Open(ctx context.Context, c library.Conn, v library.VersionRef, rangeHeader string) (*http.Response, error) {
	if !strings.HasPrefix(v.PartRef, "/library/parts/") || strings.Contains(v.PartRef, "..") {
		return nil, fmt.Errorf("%w: not a file of this server", library.ErrNotFound)
	}
	resp, err := d.Client.Open(ctx, conn(c), v.PartRef, rangeHeader)
	return resp, mapErr(err)
}

func (d *Driver) Report(ctx context.Context, c library.Conn, ev library.PlayEvent) error {
	var state string
	switch ev.State {
	case "start", "progress":
		state = "playing"
	case "paused":
		state = "paused"
	case "stopped":
		state = "stopped"
	default:
		return fmt.Errorf("library: unknown playback state %q", ev.State)
	}
	if err := d.Client.Timeline(ctx, conn(c), ev.ItemRef, state, ev.PositionMs, ev.DurationMs); err != nil {
		return mapErr(err)
	}
	// The box's player is not a Plex client, so Plex never marks the title
	// seen by itself: a stop at the full length is the end of the title and
	// is scrobbled at once (Jellyfin marks by the stop at the end).
	if state == "stopped" && ev.DurationMs > 0 && ev.PositionMs >= ev.DurationMs {
		return mapErr(d.Client.SetWatched(ctx, conn(c), ev.ItemRef, true))
	}
	return nil
}

func (d *Driver) Image(ctx context.Context, c library.Conn, ref library.ImageRef, width, height int) ([]byte, string, error) {
	if !d.ValidImageRef(ref) {
		return nil, "", fmt.Errorf("%w: not a picture of this server", library.ErrNotFound)
	}
	b, ct, err := d.Client.Image(ctx, conn(c), ref.Ref, width, height)
	return b, ct, mapErr(err)
}

// ValidImageRef accepts only pictures under /library/metadata/ — what
// Plex's items name — and nothing that could climb out of it or carry a query.
func (d *Driver) ValidImageRef(ref library.ImageRef) bool {
	switch ref.Kind {
	case "poster", "backdrop", "logo":
	default:
		return false
	}
	return strings.HasPrefix(ref.Ref, "/library/metadata/") &&
		!strings.ContainsAny(ref.Ref, "?#\\") && !strings.Contains(ref.Ref, "..")
}

func mapItem(it plex.Item) library.Item {
	out := library.Item{
		Ref: it.RatingKey, Type: it.Type, Title: it.Title, IDs: ParseGuids(it.Type, it.Guids),
		ShowRef: it.ShowKey, SeasonRef: it.SeasonKey, ShowTitle: it.ShowTitle, SeasonTitle: it.SeasonTitle,
		Index: it.Index, ParentIndex: it.ParentIndex, Year: it.Year, Summary: it.Summary, Genres: it.Genres,
		Rating: it.Rating, ContentRating: it.ContentRating, Duration: it.Duration, AddedAt: it.AddedAt, Aired: it.Aired,
		ViewCount: it.ViewCount, ViewOffset: it.ViewOffset, LastViewedAt: it.LastViewedAt,
		LeafCount: it.LeafCount, ViewedLeafCount: it.ViewedLeafCount, ChildCount: it.ChildCount,
	}
	img := func(kind, ref string) *library.ImageRef {
		if ref == "" {
			return nil
		}
		return &library.ImageRef{Kind: kind, Ref: ref}
	}
	out.Poster, out.Backdrop, out.Logo = img("poster", it.Thumb), img("backdrop", it.Art), img("logo", it.Logo)
	for i, m := range it.Media {
		v := library.Version{ID: strconv.Itoa(i), Container: m.Container, VideoCodec: m.VideoCodec, AudioCodec: m.AudioCodec,
			AudioChannels: m.AudioChannels, Resolution: m.VideoResolution, Bitrate: m.Bitrate}
		for _, p := range m.Parts {
			v.Parts = append(v.Parts, library.Part{Ref: p.Key, File: p.File, Size: p.Size, Container: p.Container})
		}
		out.Versions = append(out.Versions, v)
	}
	return out
}

// legacy maps Plex's old agent names to the id namespaces.
var legacy = map[string]string{
	"com.plexapp.agents.themoviedb": "tmdb",
	"com.plexapp.agents.imdb":       "imdb",
	"com.plexapp.agents.thetvdb":    "tvdb",
}

// ParseGuids turns what Plex's agents wrote into namespace:id pairs, in
// order and without repeats. Both forms are read: the new "tmdb://603" and
// the legacy "com.plexapp.agents.themoviedb://603?lang=en". Only films and
// series carry ids: a legacy episode guid names the show, season and episode
// in one string and the new one an id of the episode itself, neither is the
// title's. Anything else ("plex://movie/…", "local://…", an unknown agent,
// an empty id) gives nothing.
func ParseGuids(itemType string, guids []string) []string {
	if itemType != "movie" && itemType != "show" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, g := range guids {
		scheme, rest, ok := strings.Cut(g, "://")
		if !ok {
			continue
		}
		ns := scheme
		if n, found := legacy[scheme]; found {
			ns = n
		}
		if ns != "tmdb" && ns != "imdb" && ns != "tvdb" {
			continue
		}
		id, _, _ := strings.Cut(rest, "?")
		id, _, _ = strings.Cut(id, "/")
		if id == "" {
			continue
		}
		pair := ns + ":" + id
		if !seen[pair] {
			seen[pair] = true
			out = append(out, pair)
		}
	}
	return out
}

// MapItem is the driver's mapping of one cached or fresh Plex item, for the
// one-time import of the old cache into the library index.
func MapItem(it plex.Item) library.Item { return mapItem(it) }
