package jellyfindriver

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library"
)

var _ library.Music = (*Driver)(nil)

// Albums reads the albums of every music library, one page at a time. The
// cursor is "<library index>:<offset>"; a page never spans two libraries.
func (d *Driver) Albums(ctx context.Context, c library.Conn, cursor string, size int) ([]library.Album, string, error) {
	mr, ok := d.Client.(jellyfin.MusicReader)
	if !ok {
		return nil, "", nil
	}
	if size <= 0 {
		size = defaultPage
	}
	lib, start := 0, 0
	if cursor != "" {
		a, b, ok := strings.Cut(cursor, ":")
		var e1, e2 error
		if lib, e1 = strconv.Atoi(a); ok {
			start, e2 = strconv.Atoi(b)
		}
		if !ok || e1 != nil || e2 != nil || lib < 0 || start < 0 {
			return nil, "", fmt.Errorf("library: bad cursor %q", cursor)
		}
	}
	jc := d.conn(c)
	libs, err := mr.MusicLibraries(ctx, jc)
	if err != nil {
		return nil, "", mapErr(err)
	}
	libs = library.PickMusic(libs, c.Libraries)
	if lib >= len(libs) {
		return nil, "", nil
	}
	got, total, err := mr.MusicAlbums(ctx, jc, libs[lib], start, size)
	if err != nil {
		return nil, "", mapErr(err)
	}
	out := make([]library.Album, 0, len(got))
	for _, a := range got {
		out = append(out, library.Album{Ref: a.ID, Title: a.Title, Artist: a.Artist, Year: a.Year, Tracks: a.Tracks, Cover: a.Cover})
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

func (d *Driver) Tracks(ctx context.Context, c library.Conn, albumRef string) ([]library.Track, error) {
	mr, ok := d.Client.(jellyfin.MusicReader)
	if !ok {
		return nil, nil
	}
	got, err := mr.MusicTracks(ctx, d.conn(c), albumRef)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]library.Track, 0, len(got))
	for _, t := range got {
		out = append(out, library.Track{Ref: t.ID, Title: t.Title, Artist: t.Artist, Album: t.Album, Index: t.Index, Disc: t.Disc, Duration: t.Duration})
	}
	return out, nil
}
