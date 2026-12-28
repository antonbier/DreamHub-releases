// Package iptvprovider is the one interface behind every place internet
// channels come from (docs/archive/IPTV_PLAN.md, "The model"): a Playlist today,
// Xtream and the Netcast lists next. A screen asks a Provider for groups,
// channels and streams and does not care which type answers.
package iptvprovider

import (
	"context"
	"errors"
	"time"
)

// Provider types (the "kind" stored with a provider record).
const (
	KindPlaylist = "playlist"
	KindNetcast  = "netcast"
	KindXtream   = "xtream"
	KindFile     = "file" // a list kept as it was uploaded
	// KindStreams is "My streams": the streams a person made by hand, kept as a
	// list of their own; it works like a file source.
	KindStreams = "streams"
)

var (
	// ErrNoGuide: the provider has no programme for this channel (a Playlist
	// has none of its own; its guide comes from the sources of the Guide tab).
	ErrNoGuide = errors.New("iptvprovider: no guide")
	// ErrUnknownKind: a provider record of a type this DreamHub does not know.
	ErrUnknownKind = errors.New("iptvprovider: unknown provider type")
)

// Group is a group of channels the way the provider groups them; the name is
// shown as given.
type Group struct {
	Name  string
	Count int
}

// Stream is one way to play a channel. A fixed address goes into a bouquet as
// a plain 4097 entry; Resolve marks a link that must be turned into an
// address when played (no type in I1 uses it, which keeps Stalker possible).
type Stream struct {
	URL     string
	Name    string
	Resolve bool
	// Via and ViaURL: the stream is a Netcast one, which the plugin keeps
	// resolving (a bouquet entry "netcastserver_<Via>://<ViaURL>"); empty for
	// a plain address.
	Via    string
	ViaURL string
}

// Channel has an identity that is stable per provider — never a position in
// a list that is read again — and a list of streams (one for now).
type Channel struct {
	ID      string
	Name    string
	Group   string
	Logo    string
	GuideID string // the provider's own guide id (tvg-id), "" if it has none
	Radio   bool
	Streams []Stream
}

// Programme is one entry of a channel's schedule, in UTC.
type Programme struct {
	Title string
	Start time.Time
	End   time.Time
}

// Info is what a provider says about itself in a form that may be shown and
// logged: it never holds a login.
type Info struct {
	Kind       string
	DisplayURL string
	WithLogin  bool
}

// Provider is implemented once per type. Fetching is the backend's job and
// goes through internal/iptv's Fetcher (http(s) only, size cap, timeout, no
// loopback or link-local); errors never hold an address with a login.
type Provider interface {
	Kind() string
	Info() Info
	// Check answers "does this answer, does the login work".
	Check(ctx context.Context) error
	Groups(ctx context.Context) ([]Group, error)
	Channels(ctx context.Context) ([]Channel, error)
	// Streams resolves a channel's streams when asked; for a fixed address it
	// returns them as they are.
	Streams(ctx context.Context, ch Channel) ([]Stream, error)
	// Guide is optional: ErrNoGuide when the provider has none.
	Guide(ctx context.Context, ch Channel, from, to time.Time) ([]Programme, error)
}

// IsStored reports whether a source of this kind is one the Channels screen
// opens from the box's own records (a list, an account, a file, My streams).
func IsStored(kind string) bool {
	return kind == KindPlaylist || kind == KindXtream || kind == KindFile || kind == KindStreams
}
