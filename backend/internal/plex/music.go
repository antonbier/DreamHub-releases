package plex

import (
	"context"
	"net/url"
	"strconv"
)

// Music (N12): the albums of the "artist" libraries and the songs of an album.
// Optional on a Client: the HTTP client implements it, a mock need not.

// MusicAlbum is one album.
type MusicAlbum struct {
	Key    string
	Title  string
	Artist string
	Year   int
	Tracks int
	Thumb  string
}

// MusicTrack is one song of an album (Duration in ms).
type MusicTrack struct {
	Key      string
	Title    string
	Artist   string
	Album    string
	Index    int
	Duration int64
}

// MusicReader reads music.
type MusicReader interface {
	// MusicLibraries are the ids of the libraries that hold music.
	MusicLibraries(ctx context.Context, c Conn) ([]string, error)
	// MusicAlbums is one page of one library's albums and the library's total.
	MusicAlbums(ctx context.Context, c Conn, libraryID string, start, size int) ([]MusicAlbum, int, error)
	// MusicTracks are the songs of an album in play order.
	MusicTracks(ctx context.Context, c Conn, albumKey string) ([]MusicTrack, error)
}

var _ MusicReader = (*HTTPClient)(nil)

func (h *HTTPClient) musicContainer(ctx context.Context, c Conn, path string) ([]metadata, int, error) {
	var res struct {
		MediaContainer struct {
			Size      int        `json:"size"`
			TotalSize int        `json:"totalSize"`
			Metadata  []metadata `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := h.server(ctx, c, path, &res); err != nil {
		return nil, 0, err
	}
	total := res.MediaContainer.TotalSize
	if total == 0 {
		total = max(res.MediaContainer.Size, len(res.MediaContainer.Metadata))
	}
	return res.MediaContainer.Metadata, total, nil
}

func (h *HTTPClient) MusicLibraries(ctx context.Context, c Conn) ([]string, error) {
	libs, err := h.Libraries(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range libs {
		if l.Type == "artist" {
			out = append(out, l.ID)
		}
	}
	return out, nil
}

func (h *HTTPClient) MusicAlbums(ctx context.Context, c Conn, libraryID string, start, size int) ([]MusicAlbum, int, error) {
	q := url.Values{"X-Plex-Container-Start": {strconv.Itoa(max(start, 0))}, "sort": {"artist.titleSort,album.titleSort"}}
	if size > 0 {
		q.Set("X-Plex-Container-Size", strconv.Itoa(size))
	}
	md, total, err := h.musicContainer(ctx, c, "/library/sections/"+url.PathEscape(libraryID)+"/albums?"+q.Encode())
	if err != nil {
		return nil, 0, err
	}
	out := make([]MusicAlbum, 0, len(md))
	for _, m := range md {
		if m.RatingKey == "" {
			continue
		}
		out = append(out, MusicAlbum{Key: m.RatingKey, Title: m.Title, Artist: m.ParentTitle, Year: m.Year,
			Tracks: m.LeafCount, Thumb: m.Thumb})
	}
	return out, total, nil
}

func (h *HTTPClient) MusicTracks(ctx context.Context, c Conn, albumKey string) ([]MusicTrack, error) {
	md, _, err := h.musicContainer(ctx, c, "/library/metadata/"+url.PathEscape(albumKey)+"/children")
	if err != nil {
		return nil, err
	}
	out := make([]MusicTrack, 0, len(md))
	for _, m := range md {
		if m.RatingKey == "" || m.Type != "track" {
			continue
		}
		out = append(out, MusicTrack{Key: m.RatingKey, Title: m.Title, Artist: m.GrandparentTitle, Album: m.ParentTitle,
			Index: m.Index, Duration: m.Duration})
	}
	return out, nil
}
