// Package jellyfindriver is the Jellyfin / Emby driver of the library hub:
// the existing internal/jellyfin client wrapped behind library.Driver. Emby
// is a dialect of the same driver (Caps.Dialect, Conn.Dialect), not a second
// one: paths, headers and a few calls differ and stay inside the client.
package jellyfindriver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library"
)

// Driver is the Jellyfin / Emby driver. Client is the HTTP client or the
// mock. Dialect is the one the driver reports in Caps and uses when a call's
// Conn names none: "jellyfin" (also for "") or "emby". A Conn that names a
// dialect wins, so one driver value can serve either.
type Driver struct {
	Client  jellyfin.Client
	Dialect string
}

// New wraps a client; dialect is "jellyfin", "emby" or "" (Jellyfin).
func New(c jellyfin.Client, dialect string) *Driver {
	return &Driver{Client: c, Dialect: jellyfin.NormalizeKind(dialect)}
}

var _ library.Driver = (*Driver)(nil)

func (d *Driver) Kind() string { return "jellyfin" }

func (d *Driver) Caps() library.Caps {
	return library.Caps{Dialect: jellyfin.NormalizeKind(d.Dialect), PickAccount: true, MultiAddress: true, Guids: true}
}

func (d *Driver) conn(c library.Conn) jellyfin.Conn {
	dialect := c.Dialect
	if dialect == "" {
		dialect = d.Dialect
	}
	return jellyfin.Conn{URL: c.URL, APIKey: c.Secret, UserID: c.UserID, Kind: jellyfin.NormalizeKind(dialect)}
}

// mapErr turns the jellyfin client's errors into the common ones, keeping
// the detail. Anything else (a cancelled context, say) passes through.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, jellyfin.ErrUnauthorized):
		return fmt.Errorf("%w: %w", library.ErrUnauthorized, err)
	case errors.Is(err, jellyfin.ErrNotFound):
		return fmt.Errorf("%w: %w", library.ErrNotFound, err)
	case errors.Is(err, jellyfin.ErrUnreachable):
		return fmt.Errorf("%w: %w", library.ErrUnreachable, err)
	case errors.Is(err, jellyfin.ErrNotJellyfinAnswer):
		return fmt.Errorf("%w: %w", library.ErrBadAnswer, err)
	}
	return err
}

// Identify reads the server's public description (no key needed) and names
// the dialect from it. With a secret it also proves the key.
func (d *Driver) Identify(ctx context.Context, c library.Conn) (library.Identity, error) {
	info, err := d.Client.PublicInfo(ctx, c.URL)
	if err != nil {
		return library.Identity{}, mapErr(err)
	}
	if info.ID == "" {
		return library.Identity{}, fmt.Errorf("%w: the public description has no server id", library.ErrBadAnswer)
	}
	kind := jellyfin.NormalizeKind(info.Kind)
	out := library.Identity{ServerID: info.ID, Name: info.Name, Version: info.Version, Dialect: kind}
	if c.Secret != "" {
		jc := d.conn(c)
		jc.Kind = kind // the dialect the server really speaks
		s, err := d.Client.Server(ctx, jc)
		if err != nil {
			return library.Identity{}, mapErr(err)
		}
		if s.Name != "" {
			out.Name = s.Name
		}
		if s.Version != "" {
			out.Version = s.Version
		}
	}
	return out, nil
}

func (d *Driver) Sections(ctx context.Context, c library.Conn) ([]library.Section, error) {
	libs, err := d.Client.Libraries(ctx, d.conn(c))
	if err != nil {
		return nil, mapErr(err)
	}
	var out []library.Section
	for _, l := range libs {
		switch l.Kind {
		case jellyfin.KindMovies:
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "movie"})
		case jellyfin.KindSeries:
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "show"})
		case "music":
			out = append(out, library.Section{ID: l.ID, Title: l.Title, Kind: "music"})
		}
	}
	return out, nil
}

// defaultPage is the page size when the caller gives none.
const defaultPage = 500

// Page reads one page. The cursor is the offset of the next entry; it moves
// on by the number of items the page held, so an entry the client could not
// read would be read again next time (the index drops repeats by ref).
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
	jc := d.conn(c)
	var (
		items []jellyfin.Item
		total int
		err   error
	)
	if p, ok := d.Client.(jellyfin.Pager); ok {
		items, total, err = p.ItemsPage(ctx, jc, sectionID, start, size)
	} else {
		// A client without paging reads the whole list; only a stand-in.
		var all []jellyfin.Item
		if all, err = d.Client.Items(ctx, jc, sectionID); err == nil {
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
	it, err := d.Client.Item(ctx, d.conn(c), ref)
	if err != nil {
		return library.Item{}, mapErr(err)
	}
	return mapItem(it), nil
}

func (d *Driver) Children(ctx context.Context, c library.Conn, ref string) ([]library.Item, error) {
	return items(d.Client.Children(ctx, d.conn(c), ref))
}

func (d *Driver) Continue(ctx context.Context, c library.Conn) ([]library.Item, error) {
	return items(d.Client.Continue(ctx, d.conn(c)))
}

func items(list []jellyfin.Item, err error) ([]library.Item, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]library.Item, 0, len(list))
	for _, it := range list {
		out = append(out, mapItem(it))
	}
	return out, nil
}

func (d *Driver) SetWatched(ctx context.Context, c library.Conn, ref string, watched bool) error {
	return mapErr(d.Client.SetWatched(ctx, d.conn(c), ref, watched))
}

// Scan asks the server to look for new files in every library; Jellyfin has
// no per-library call that needs no extra permission, so sectionID is
// ignored (Caps.ScanPerSection is false). It needs an administrator's key.
func (d *Driver) Scan(ctx context.Context, c library.Conn, _ string) error {
	return mapErr(d.Client.Scan(ctx, d.conn(c)))
}

// sourceRef is what a media source id looks like: a GUID on Jellyfin,
// "mediasource_<n>" on Emby. Anything else never reaches the server.
var sourceRef = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// audioVersion starts the version id of a song: Open then uses the audio path.
const audioVersion = "audio"

func (d *Driver) Open(ctx context.Context, c library.Conn, v library.VersionRef, rangeHeader string) (*http.Response, error) {
	if v.PartRef != "" && !sourceRef.MatchString(v.PartRef) {
		return nil, fmt.Errorf("%w: not a file of this server", library.ErrNotFound)
	}
	if strings.HasPrefix(v.VersionID, audioVersion) {
		if ao, ok := d.Client.(jellyfin.AudioOpener); ok {
			resp, err := ao.OpenAudio(ctx, d.conn(c), v.ItemRef, v.PartRef, rangeHeader)
			return resp, mapErr(err)
		}
	}
	resp, err := d.Client.Open(ctx, d.conn(c), v.ItemRef, v.PartRef, rangeHeader)
	return resp, mapErr(err)
}

func (d *Driver) Report(ctx context.Context, c library.Conn, ev library.PlayEvent) error {
	var state string
	paused := false
	switch ev.State {
	case "start":
		state = jellyfin.StateStart
	case "progress":
		state = jellyfin.StateProgress
	case "paused":
		state, paused = jellyfin.StateProgress, true
	case "stopped":
		state = jellyfin.StateStopped
	default:
		return fmt.Errorf("library: unknown playback state %q", ev.State)
	}
	src := ev.Version.PartRef
	if !sourceRef.MatchString(src) {
		src = ""
	}
	return mapErr(d.Client.Report(ctx, d.conn(c), state, jellyfin.PlayEvent{
		ItemID: ev.ItemRef, MediaSourceID: src, PlaySessionID: ev.SessionID, PositionMs: ev.PositionMs, Paused: paused,
	}))
}

var imageKinds = map[string]string{"poster": jellyfin.ImagePrimary, "backdrop": jellyfin.ImageBackdrop, "logo": jellyfin.ImageLogo}

func (d *Driver) Image(ctx context.Context, c library.Conn, ref library.ImageRef, width, height int) ([]byte, string, error) {
	if !d.ValidImageRef(ref) {
		return nil, "", fmt.Errorf("%w: not a picture of this server", library.ErrNotFound)
	}
	b, ct, err := d.Client.Image(ctx, d.conn(c), ref.Ref, imageKinds[ref.Kind], width, height)
	return b, ct, mapErr(err)
}

// ValidImageRef accepts a known picture kind and an item id (a GUID or a
// number), nothing that could become another path.
func (d *Driver) ValidImageRef(ref library.ImageRef) bool {
	_, ok := imageKinds[ref.Kind]
	return ok && jellyfin.ValidID(ref.Ref)
}

func mapItem(it jellyfin.Item) library.Item {
	typ := it.Type
	if typ == jellyfin.TypeSeries {
		typ = "show"
	}
	out := library.Item{
		Ref: it.ID, Type: typ, Title: it.Title, IDs: ids(typ, it.ProviderIDs),
		ShowRef: it.SeriesID, SeasonRef: it.SeasonID, ShowTitle: it.SeriesTitle, SeasonTitle: it.SeasonTitle,
		Index: it.Index, ParentIndex: it.ParentIndex, Year: it.Year, Summary: it.Summary, Genres: it.Genres,
		Rating: it.Rating, ContentRating: it.ContentRating, Duration: it.Duration, AddedAt: it.AddedAt, Aired: it.Aired,
		ViewOffset: it.ViewOffset, LastViewedAt: it.LastViewedAt,
		LeafCount: it.LeafCount, ViewedLeafCount: it.ViewedLeafCount, ChildCount: it.ChildCount,
	}
	// Jellyfin's truth is Played; the play count only says how often.
	if it.Played {
		out.ViewCount = max(it.ViewCount, 1)
	}
	img := func(kind, ref string) *library.ImageRef {
		if ref == "" {
			return nil
		}
		return &library.ImageRef{Kind: kind, Ref: ref}
	}
	out.Poster, out.Backdrop, out.Logo = img("poster", it.ThumbID), img("backdrop", it.ArtID), img("logo", it.LogoID)
	for i, m := range it.Media {
		out.Versions = append(out.Versions, library.Version{
			ID: strconv.Itoa(i), Container: m.Container, VideoCodec: m.VideoCodec, AudioCodec: m.AudioCodec,
			AudioChannels: m.AudioChannels, Resolution: m.VideoResolution, Bitrate: m.Bitrate,
			Parts: []library.Part{{Ref: m.ID, Size: m.Size, Container: m.Container}},
		})
		if typ == jellyfin.TypeTrack { // Open streams a song through the audio path
			out.Versions[len(out.Versions)-1].ID = audioVersion + strconv.Itoa(i)
		}
	}
	return out
}

// ids turns the server's provider ids ("Tmdb": "603") into namespace:id
// pairs in a fixed order. Only films and series carry ids, as for Plex.
// Provider names are matched without regard to case.
func ids(itemType string, provider map[string]string) []string {
	if itemType != "movie" && itemType != "show" {
		return nil
	}
	var out []string
	for _, ns := range []string{"tmdb", "imdb", "tvdb"} {
		for k, v := range provider {
			if !strings.EqualFold(k, ns) {
				continue
			}
			if v = strings.TrimSpace(v); v != "" && !strings.ContainsAny(v, " \t/:") {
				out = append(out, ns+":"+v)
				break
			}
		}
	}
	return out
}

// MapItem is the driver's mapping of one cached or fresh Jellyfin item, for
// the one-time import of the old cache into the library index.
func MapItem(it jellyfin.Item) library.Item { return mapItem(it) }

var _ library.Accounter = (*Driver)(nil)

// Accounts lists the server's accounts. The server's own dialect is asked
// first, so a call that names none still reaches an Emby server right.
func (d *Driver) Accounts(ctx context.Context, c library.Conn) ([]library.Account, error) {
	if c.Dialect == "" {
		if id, err := d.Identify(ctx, c); err == nil {
			c.Dialect = id.Dialect
		}
	}
	users, err := d.Client.Users(ctx, d.conn(c))
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]library.Account, 0, len(users))
	for _, u := range users {
		out = append(out, library.Account{ID: u.ID, Name: u.Name})
	}
	return out, nil
}
