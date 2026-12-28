package plexdriver

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

var _ library.Music = (*Driver)(nil)

// Albums reads the albums of every "artist" library, one page at a time. The
// cursor is "<library index>:<offset>"; a page never spans two libraries.
func (d *Driver) Albums(ctx context.Context, c library.Conn, cursor string, size int) ([]library.Album, string, error) {
	mr, ok := d.Client.(plex.MusicReader)
	if !ok {
		return nil, "", nil
	}
	if size <= 0 {
		size = defaultPage
	}
	lib, start, err := parseMusicCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	libs, err := mr.MusicLibraries(ctx, conn(c))
	if err != nil {
		return nil, "", mapErr(err)
	}
	libs = library.PickMusic(libs, c.Libraries)
	if lib >= len(libs) {
		return nil, "", nil
	}
	got, total, err := mr.MusicAlbums(ctx, conn(c), libs[lib], start, size)
	if err != nil {
		return nil, "", mapErr(err)
	}
	out := make([]library.Album, 0, len(got))
	for _, a := range got {
		out = append(out, library.Album{Ref: a.Key, Title: a.Title, Artist: a.Artist, Year: a.Year, Tracks: a.Tracks, Cover: a.Thumb})
	}
	next := ""
	switch {
	case len(got) > 0 && start+len(got) < total:
		next = fmt.Sprintf("%d:%d", lib, start+len(got))
	case lib+1 < len(libs):
		next = fmt.Sprintf("%d:0", lib+1)
	}
	return out, next, nil
}

func parseMusicCursor(s string) (lib, start int, err error) {
	if s == "" {
		return 0, 0, nil
	}
	a, b, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, fmt.Errorf("library: bad cursor %q", s)
	}
	lib, e1 := strconv.Atoi(a)
	start, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil || lib < 0 || start < 0 {
		return 0, 0, fmt.Errorf("library: bad cursor %q", s)
	}
	return lib, start, nil
}

func (d *Driver) Tracks(ctx context.Context, c library.Conn, albumRef string) ([]library.Track, error) {
	mr, ok := d.Client.(plex.MusicReader)
	if !ok {
		return nil, nil
	}
	got, err := mr.MusicTracks(ctx, conn(c), albumRef)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]library.Track, 0, len(got))
	for _, t := range got {
		out = append(out, library.Track{Ref: t.Key, Title: t.Title, Artist: t.Artist, Album: t.Album, Index: t.Index, Duration: t.Duration})
	}
	return out, nil
}
