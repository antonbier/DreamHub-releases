package iptvprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

// File is an M3U list a person gave DreamHub as a file (docs/IPTV_REWORK.md
// §5, "A list: an address or a file"). The list is kept as it came, so the
// source works like any other without an address to read it from; it changes
// only when the file is replaced. It holds no login of its own (an address
// inside the list stays on the server like every stream address).
type File struct {
	body []byte
}

// NewFile returns the provider for a list that was uploaded.
func NewFile(body []byte) *File { return &File{body: body} }

// FileConfig is the config stored for a File: the list itself.
func FileConfig(body []byte) string {
	b, _ := json.Marshal(struct {
		Body string `json:"body"`
	}{Body: string(body)})
	return string(b)
}

func (p *File) Kind() string { return KindFile }

func (p *File) Info() Info { return Info{Kind: KindFile} }

// Read parses the kept list, entries as they are.
func (p *File) Read(context.Context) (*iptv.Playlist, error) {
	return iptv.Parse(bytes.NewReader(p.body))
}

func (p *File) Check(ctx context.Context) error {
	pl, err := p.Read(ctx)
	if err != nil {
		return err
	}
	if len(pl.Entries) == 0 {
		return iptv.ErrNotPlaylist
	}
	return nil
}

func (p *File) Groups(ctx context.Context) ([]Group, error) {
	chs, err := p.Channels(ctx)
	if err != nil {
		return nil, err
	}
	return groupsOf(chs), nil
}

func (p *File) Channels(ctx context.Context) ([]Channel, error) {
	pl, err := p.Read(ctx)
	if err != nil {
		return nil, err
	}
	return channelsOf(pl), nil
}

func (p *File) Streams(_ context.Context, ch Channel) ([]Stream, error) { return ch.Streams, nil }

func (p *File) Guide(context.Context, Channel, time.Time, time.Time) ([]Programme, error) {
	return nil, ErrNoGuide
}

func fileFromConfig(config string) (Provider, error) {
	var c struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal([]byte(config), &c); err != nil || c.Body == "" {
		return nil, errors.New("iptvprovider: unreadable file config")
	}
	return NewFile([]byte(c.Body)), nil
}

// FileBody returns the list text kept in a file-like source's config ("" if unreadable).
func FileBody(config string) string {
	var c struct {
		Body string `json:"body"`
	}
	_ = json.Unmarshal([]byte(config), &c)
	return c.Body
}
