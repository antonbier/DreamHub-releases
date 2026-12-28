package jellyfin

import (
	"context"
	"net/http"
	"sort"
	"strconv"
)

// Music (N12): the albums of the music libraries and the songs of an album.
// Optional on a Client: the HTTP client implements it, a mock need not.

// MusicAlbum is one album; Cover is the item id whose primary picture shows it.
type MusicAlbum struct {
	ID     string
	Title  string
	Artist string
	Year   int
	Tracks int
	Cover  string
}

// MusicTrack is one song (Duration in ms).
type MusicTrack struct {
	ID       string
	Title    string
	Artist   string
	Album    string
	Index    int
	Disc     int
	Duration int64
}

// MusicReader reads music.
type MusicReader interface {
	MusicLibraries(ctx context.Context, c Conn) ([]string, error)
	MusicAlbums(ctx context.Context, c Conn, libraryID string, start, size int) ([]MusicAlbum, int, error)
	MusicTracks(ctx context.Context, c Conn, albumID string) ([]MusicTrack, error)
}

// AudioOpener streams a song; the driver uses it for items of type track.
type AudioOpener interface {
	OpenAudio(ctx context.Context, c Conn, id, mediaSourceID, rangeHeader string) (*http.Response, error)
}

var (
	_ MusicReader = (*HTTPClient)(nil)
	_ AudioOpener = (*HTTPClient)(nil)
)

func (h *HTTPClient) MusicLibraries(ctx context.Context, c Conn) ([]string, error) {
	libs, err := h.Libraries(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range libs {
		if l.Kind == "music" {
			out = append(out, l.ID)
		}
	}
	return out, nil
}

func (h *HTTPClient) MusicAlbums(ctx context.Context, c Conn, libraryID string, start, size int) ([]MusicAlbum, int, error) {
	if !ValidID(libraryID) {
		return nil, 0, ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return nil, 0, err
	}
	if size <= 0 {
		size = pageSize
	}
	q.Set("parentId", libraryID)
	q.Set("recursive", "true")
	q.Set("includeItemTypes", "MusicAlbum")
	q.Set("sortBy", "AlbumArtist,SortName")
	q.Set("limit", strconv.Itoa(size))
	q.Set("startIndex", strconv.Itoa(max(start, 0)))
	page, total, err := h.query(ctx, c, "/Items", q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]MusicAlbum, 0, len(page))
	for _, d := range page {
		if d.ID == "" {
			continue
		}
		a := MusicAlbum{ID: d.ID, Title: d.Name, Artist: d.AlbumArtist, Year: d.ProductionYear, Tracks: d.ChildCount}
		if d.ImageTags["Primary"] != "" {
			a.Cover = d.ID
		}
		out = append(out, a)
	}
	return out, total, nil
}

func (h *HTTPClient) MusicTracks(ctx context.Context, c Conn, albumID string) ([]MusicTrack, error) {
	if !ValidID(albumID) {
		return nil, ErrNotFound
	}
	q, err := h.userQuery(c)
	if err != nil {
		return nil, err
	}
	q.Set("parentId", albumID)
	q.Set("includeItemTypes", "Audio")
	q.Set("limit", "500")
	page, _, err := h.query(ctx, c, "/Items", q)
	if err != nil {
		return nil, err
	}
	out := make([]MusicTrack, 0, len(page))
	for _, d := range page {
		if d.ID == "" {
			continue
		}
		out = append(out, MusicTrack{ID: d.ID, Title: d.Name, Artist: d.AlbumArtist, Album: d.Album,
			Index: d.IndexNumber, Disc: d.ParentIndexNumber, Duration: d.RunTimeTicks / ticksPerMs})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Disc != out[j].Disc {
			return out[i].Disc < out[j].Disc
		}
		return out[i].Index < out[j].Index
	})
	return out, nil
}
