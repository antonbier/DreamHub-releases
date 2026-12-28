package iptvprovider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

// Playlist is an M3U/M3U8 list read from an address — what N1 does today,
// behind the interface.
type Playlist struct {
	f   *iptv.Fetcher
	url string // may hold a login; never returned or put into an error
}

// NewPlaylist returns the provider for the list at rawURL.
func NewPlaylist(f *iptv.Fetcher, rawURL string) *Playlist {
	return &Playlist{f: f, url: rawURL}
}

func (p *Playlist) Kind() string { return KindPlaylist }

func (p *Playlist) Info() Info {
	return Info{Kind: KindPlaylist, DisplayURL: iptv.Display(p.url), WithLogin: iptv.HasLogin(p.url)}
}

// Read fetches and parses the list, keeping its entries as they are (the
// address of each stays on the server).
func (p *Playlist) Read(ctx context.Context) (*iptv.Playlist, error) { return p.read(ctx) }

func (p *Playlist) read(ctx context.Context) (*iptv.Playlist, error) {
	body, err := p.f.Fetch(ctx, p.url)
	if err != nil {
		return nil, err
	}
	return iptv.Parse(bytes.NewReader(body))
}

func (p *Playlist) Check(ctx context.Context) error {
	pl, err := p.read(ctx)
	if err != nil {
		return err
	}
	if len(pl.Entries) == 0 {
		return iptv.ErrNotPlaylist
	}
	return nil
}

func (p *Playlist) Groups(ctx context.Context) ([]Group, error) {
	chs, err := p.Channels(ctx)
	if err != nil {
		return nil, err
	}
	return groupsOf(chs), nil
}

func (p *Playlist) Channels(ctx context.Context) ([]Channel, error) {
	pl, err := p.read(ctx)
	if err != nil {
		return nil, err
	}
	return channelsOf(pl), nil
}

// ChannelIDs is the stable identity of each entry of a read list, in the
// list's order — what a favourite names a channel by.
func ChannelIDs(pl *iptv.Playlist) []string {
	chs := channelsOf(pl)
	out := make([]string, len(chs))
	for i, c := range chs {
		out[i] = c.ID
	}
	return out
}

// groupsOf counts the channels per group, in the order the groups first appear.
func groupsOf(chs []Channel) []Group {
	var out []Group
	at := map[string]int{}
	for _, c := range chs {
		i, ok := at[c.Group]
		if !ok {
			i = len(out)
			at[c.Group] = i
			out = append(out, Group{Name: c.Group})
		}
		out[i].Count++
	}
	return out
}

// channelsOf turns a read list into channels with stable identities.
func channelsOf(pl *iptv.Playlist) []Channel {
	out := make([]Channel, 0, len(pl.Entries))
	used := map[string]bool{}
	for _, e := range pl.Entries {
		id := playlistID(e)
		// A tvg-id some lists give to several channels would make two
		// channels one; the later ones fall back to the hash of address and name.
		if used[id] {
			id = hashID(e)
		}
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s#%d", hashID(e), n)
		}
		used[id] = true
		// Alts, when there are any, are all the channel's streams and the
		// first is the one URL holds.
		streams := []Stream{{URL: e.URL, Via: e.Netcast, ViaURL: e.NetcastURL}}
		if len(e.Alts) > 0 {
			streams = streams[:0]
			for _, a := range e.Alts {
				streams = append(streams, Stream{URL: a.URL, Name: a.Name})
			}
		}
		out = append(out, Channel{ID: id, Name: e.Name, Group: e.Group, Logo: e.Logo,
			GuideID: strings.TrimSpace(e.TvgID), Radio: e.Radio, Streams: streams})
	}
	return out
}

// playlistID is the list's own word for the channel (its tvg-id), else a hash
// of address and name.
func playlistID(e iptv.Entry) string {
	if id := strings.ToLower(strings.TrimSpace(e.TvgID)); id != "" {
		return "t:" + id
	}
	return hashID(e)
}

func hashID(e iptv.Entry) string {
	sum := sha256.Sum256([]byte(e.URL + "\n" + e.Name))
	return "h:" + hex.EncodeToString(sum[:8])
}

// Streams: a playlist's addresses are fixed, nothing is resolved.
func (p *Playlist) Streams(_ context.Context, ch Channel) ([]Stream, error) {
	return ch.Streams, nil
}

func (p *Playlist) Guide(context.Context, Channel, time.Time, time.Time) ([]Programme, error) {
	return nil, ErrNoGuide
}

// FromRecord builds the provider of a stored record from its type and config.
func FromRecord(f *iptv.Fetcher, kind, config string) (Provider, error) {
	switch kind {
	case KindPlaylist:
		var c struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(config), &c); err != nil {
			return nil, errors.New("iptvprovider: unreadable playlist config")
		}
		if c.URL == "" {
			return nil, errors.New("iptvprovider: playlist without an address")
		}
		return NewPlaylist(f, c.URL), nil
	case KindXtream:
		return xtreamFromConfig(f, config)
	case KindFile, KindStreams:
		return fileFromConfig(config)
	}
	return nil, ErrUnknownKind
}
