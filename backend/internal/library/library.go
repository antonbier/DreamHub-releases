// Package library is the one interface to a media server (Plex, Jellyfin /
// Emby) that the library hub talks to: a Driver per server kind, a common
// Item, common errors and a contract test every driver must pass
// (docs/LIBRARY_MODEL.md, "The driver interface").
//
// A driver does the HTTP calls and the mapping into Item; everything shared
// (index, online state, watched plan, play tickets, the image cache, routes,
// rights) belongs to the hub and is written once. The hub and the screens
// branch on Caps, never on the kind.
package library

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Conn is one server to talk to. Secret is the Plex token or the Jellyfin
// API key; UserID is the Jellyfin account chosen for it; Dialect is
// "jellyfin" or "emby" (empty for Plex).
type Conn struct {
	URL, Secret, UserID, Dialect string
	// Libraries are the ids the settings selected (nil: no choice made). Only the music reader looks at it.
	Libraries map[string]bool
}

// PickMusic keeps the music libraries the settings selected. Until one music library is selected
// (an installation from before music libraries were listed) every music library is read.
func PickMusic(ids []string, selected map[string]bool) []string {
	var out []string
	for _, id := range ids {
		if selected[id] {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return ids
	}
	return out
}

// Identity is what a server says about itself.
type Identity struct {
	ServerID string // the server's own id (Plex machine identifier, Jellyfin server id)
	Name     string // empty when the server needs a secret to say it and none was given
	Version  string
	Dialect  string // "plex" | "jellyfin" | "emby"
}

// InstanceID is the stable id of a server inside DreamHub:
// "<kind>-<serverId>", lower case, [a-z0-9-] only, at most 80 characters.
// It does not depend on the address. "" when the server id has no usable
// characters.
func InstanceID(kind, serverID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(serverID) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return ""
	}
	id := kind + "-" + b.String()
	if len(id) > 80 {
		id = id[:80]
	}
	return id
}

// Section is one library of films or series (other types are dropped by the
// driver).
type Section struct {
	ID    string
	Title string
	Kind  string // "movie" | "show"
}

// ImageRef names a picture on its server. Ref is opaque to everyone but the
// driver that made it.
type ImageRef struct {
	Kind string // "poster" | "backdrop" | "logo"
	Ref  string
}

// Part is one file of a version.
type Part struct {
	Ref       string // what Open takes (Plex: the part key, Jellyfin: the media-source id)
	File      string
	Size      int64
	Container string
}

// Version is one way to play an item (a film can have several files).
type Version struct {
	ID            string
	Container     string
	VideoCodec    string
	AudioCodec    string
	AudioChannels int
	Resolution    string
	Bitrate       int // kbit/s
	Parts         []Part
}

// VersionRef is what Open takes.
type VersionRef struct{ ItemRef, VersionID, PartRef string }

// Item is a film, series, season or episode in the common shape. The field
// names follow the frontend's LibraryItem so the shared components do not
// change.
type Item struct {
	Ref   string   `json:"ref"`
	Type  string   `json:"type"` // movie | show | season | episode
	Title string   `json:"title"`
	IDs   []string `json:"ids,omitempty"` // "tmdb:603", "imdb:tt0133093", "tvdb:78804"

	ShowRef     string `json:"showRef,omitempty"`
	SeasonRef   string `json:"seasonRef,omitempty"`
	ShowTitle   string `json:"showTitle,omitempty"`
	SeasonTitle string `json:"seasonTitle,omitempty"`
	Index       int    `json:"index,omitempty"`
	ParentIndex int    `json:"parentIndex,omitempty"`

	Year          int      `json:"year,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Rating        float64  `json:"rating,omitempty"` // 0-10
	ContentRating string   `json:"contentRating,omitempty"`
	Duration      int64    `json:"duration,omitempty"` // ms
	AddedAt       int64    `json:"addedAt,omitempty"`  // Unix seconds
	Aired         string   `json:"aired,omitempty"`    // YYYY-MM-DD

	ViewCount       int   `json:"viewCount,omitempty"`
	ViewOffset      int64 `json:"viewOffset,omitempty"` // ms
	LastViewedAt    int64 `json:"lastViewedAt,omitempty"`
	LeafCount       int   `json:"leafCount,omitempty"`
	ViewedLeafCount int   `json:"viewedLeafCount,omitempty"`
	ChildCount      int   `json:"childCount,omitempty"`

	Poster   *ImageRef `json:"poster,omitempty"`
	Backdrop *ImageRef `json:"backdrop,omitempty"`
	Logo     *ImageRef `json:"logo,omitempty"`

	Versions []Version `json:"versions,omitempty"`
}

// Watched reports whether the item counts as seen: a film or episode played
// to the end at least once, a series or season with every episode seen.
func (it Item) Watched() bool {
	switch it.Type {
	case "show", "season":
		return it.LeafCount > 0 && it.ViewedLeafCount >= it.LeafCount
	default:
		return it.ViewCount > 0
	}
}

// PlayEvent is one progress report. Each driver reads what its server needs.
type PlayEvent struct {
	ItemRef    string
	Version    VersionRef
	SessionID  string
	State      string // "start" | "progress" | "paused" | "stopped"
	PositionMs int64
	DurationMs int64
}

// Caps is what a driver can do beyond the common interface. The hub and the
// screens branch on these, never on Kind().
type Caps struct {
	Dialect         string // "plex" | "jellyfin" | "emby"
	SignInByCode    bool   // Plex: sign-in by code at plex.tv/link
	PickAccount     bool   // Jellyfin: the key belongs to no user, one account is chosen
	MultiAddress    bool   // fallback addresses make sense
	ScanPerSection  bool   // Scan can name one section
	ServerLink      bool   // a link "open on the server" can be built
	Incremental     bool   // the driver implements Incremental
	Guids           bool   // items carry ids
	ReportsDuration bool
}

// Driver is one server kind. It never holds a whole library: Page reads one
// page at a time.
type Driver interface {
	Kind() string // "plex" | "jellyfin"
	Caps() Caps

	// Identify asks who answers at the address. A secret is not needed for
	// the id; with one the driver may also fill Name.
	Identify(ctx context.Context, c Conn) (Identity, error)
	// Sections lists the libraries of films and series.
	Sections(ctx context.Context, c Conn) ([]Section, error)
	// Page reads one page of a section's films or series. cursor is opaque
	// ("" = the first page); next == "" ends the list. total is the
	// section's size when the server says it (else 0).
	Page(ctx context.Context, c Conn, sectionID, cursor string, size int) (items []Item, next string, total int, err error)
	// Item is one item with its versions and ids.
	Item(ctx context.Context, c Conn, ref string) (Item, error)
	// Children are a series' seasons or a season's episodes.
	Children(ctx context.Context, c Conn, ref string) ([]Item, error)
	// Continue is the server's "continue watching".
	Continue(ctx context.Context, c Conn) ([]Item, error)

	SetWatched(ctx context.Context, c Conn, ref string, watched bool) error
	// Scan asks the server to look for new files; sectionID "" means
	// everything the server allows in one go.
	Scan(ctx context.Context, c Conn, sectionID string) error

	// Open requests a file for streaming (Range forwarded); the caller
	// closes the body.
	Open(ctx context.Context, c Conn, v VersionRef, rangeHeader string) (*http.Response, error)
	// Report tells the server how far playback is (best effort).
	Report(ctx context.Context, c Conn, ev PlayEvent) error

	// Image returns a picture scaled by the server.
	Image(ctx context.Context, c Conn, ref ImageRef, width, height int) (b []byte, contentType string, err error)
	// ValidImageRef says whether the driver would ask its server for this
	// ref; the image proxy refuses everything else.
	ValidImageRef(ref ImageRef) bool
}

// Incremental is implemented by a driver whose Caps.Incremental is set: it
// lists what changed since a time.
type Incremental interface {
	Changed(ctx context.Context, c Conn, since time.Time, cursor string, size int) (items []Item, next string, err error)
}

// Errors every driver maps its own to, so the hub has one set. Wrap with
// %w to keep the detail.
var (
	ErrUnauthorized = errors.New("library: server rejected the key")
	ErrNotFound     = errors.New("library: not found")
	ErrUnreachable  = errors.New("library: server not reachable")
	ErrBadAnswer    = errors.New("library: unexpected answer")
)

// Offline reports whether an error means the server is offline for the hub's
// purposes: only unreachable and unauthorized count; an unreadable answer or
// a missing item does not.
func Offline(err error) bool {
	return errors.Is(err, ErrUnreachable) || errors.Is(err, ErrUnauthorized)
}

// Account is a person on a server whose watched state DreamHub shows.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Accounter is implemented by a driver with Caps.PickAccount: it lists the
// accounts of the server the key can see, so one can be chosen.
type Accounter interface {
	Accounts(ctx context.Context, c Conn) ([]Account, error)
}

// Album is one music album of a server (N12, the TV's music page).
type Album struct {
	Ref    string
	Title  string
	Artist string
	Year   int
	Tracks int
	Cover  string // the driver's own picture ref ("" = none)
}

// Track is one song. Duration is milliseconds.
type Track struct {
	Ref      string
	Title    string
	Artist   string
	Album    string
	Index    int
	Disc     int
	Duration int64
}

// Music is implemented by a driver that can list music. It is optional: a
// server without a music library answers with no albums, a driver without
// this interface is left out of the music page.
type Music interface {
	// Albums reads one page of the albums of every music library of the
	// server (cursor "" = the first page; next == "" ends the list).
	Albums(ctx context.Context, c Conn, cursor string, size int) (albums []Album, next string, err error)
	// Tracks are the songs of one album in play order.
	Tracks(ctx context.Context, c Conn, albumRef string) ([]Track, error)
}
