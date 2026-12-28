package iptvprovider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/netcast"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Netcast is one source of the Gemini Netcast plugin (a netcastserver_*.json
// entry) read as a provider: the list the plugin has cached on the box, or,
// for a playlist source it has not downloaded yet, the address in the
// source's own file (never one with a login) — what the Netcast page has
// always done. It is read-only and not stored by DreamHub: the box's files
// are the truth and are edited in the Netcast tab (docs/archive/IPTV_PLAN.md,
// decision 6). DreamHub asks no streaming service on its own account.
type Netcast struct {
	files BoxFiles
	f     *iptv.Fetcher
	src   netcast.Source
}

// NewNetcast returns the provider of source src. f may be nil, then a list the
// plugin has not cached is not fetched.
func NewNetcast(files BoxFiles, f *iptv.Fetcher, src netcast.Source) *Netcast {
	return &Netcast{files: files, f: f, src: src}
}

func (n *Netcast) Kind() string { return KindNetcast }

// ID is the source's id in the plugin's files.
func (n *Netcast) ID() string { return n.src.ID }

// Name is the source's name as the file has it.
func (n *Netcast) Name() string { return n.src.Name }

func (n *Netcast) Info() Info {
	return Info{Kind: KindNetcast, DisplayURL: iptv.Display(n.src.Fetch), WithLogin: n.src.HasLogin}
}

// list reads the source's channels. A source of a kind with no channel list
// DreamHub can use (the others' films and series) is ErrNetcastUnsupported.
func (n *Netcast) list(ctx context.Context) (*iptv.Playlist, error) {
	id := n.src.ID
	if !NetcastIDPattern.MatchString(id) {
		return nil, fmt.Errorf("iptvprovider: unusable Netcast source id")
	}
	var pl *iptv.Playlist
	var err error
	if id == NetcastVavooID {
		pl, err = NetcastVavooList(ctx, n.files)
	} else {
		pl, err = NetcastCachedList(ctx, n.files, id)
	}
	if errors.Is(err, webcontrol.ErrNotFound) && n.f != nil && n.src.Fetch != "" && strings.HasPrefix(n.src.MediaType, "playlist") {
		var raw []byte
		if raw, err = n.f.Fetch(ctx, n.src.Fetch); err == nil {
			pl, err = ParseNetcastPlaylist(id, raw)
		}
	}
	if err != nil {
		return nil, err
	}
	return pl, nil
}

func (n *Netcast) Check(ctx context.Context) error {
	pl, err := n.list(ctx)
	if err != nil {
		return err
	}
	if len(pl.Entries) == 0 {
		return iptv.ErrNotPlaylist
	}
	return nil
}

func (n *Netcast) Groups(ctx context.Context) ([]Group, error) {
	chs, err := n.Channels(ctx)
	if err != nil {
		return nil, err
	}
	return groupsOf(chs), nil
}

func (n *Netcast) Channels(ctx context.Context) ([]Channel, error) {
	pl, err := n.list(ctx)
	if err != nil {
		return nil, err
	}
	return channelsOf(pl), nil
}

// Streams: the addresses of a Netcast list are fixed (the plugin resolves a
// Netcast entry itself when it plays it), nothing is resolved here.
func (n *Netcast) Streams(_ context.Context, ch Channel) ([]Stream, error) {
	return ch.Streams, nil
}

// Guide: the XMLTV sources set up in Netcast (netcastepg_*.json) are read by
// the Guide tab; this provider has no guide of its own.
func (n *Netcast) Guide(context.Context, Channel, time.Time, time.Time) ([]Programme, error) {
	return nil, ErrNoGuide
}
