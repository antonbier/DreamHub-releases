package mock

import (
	"context"
	"fmt"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/library/bigdata"
)

// Big is the mock Jellyfin (or Emby) server at the size of a large real one:
// Films films in the movie library and Shows series in the series library,
// generated on demand from their number (no list is held). Everything else
// comes from the embedded Client. Its Net pauses the network without taking
// the server "offline" and counts the requests in flight.
//
// Jellyfin answers in pages (StartIndex, Limit); ItemsPage is that shape,
// Items reads every page the way the existing client does.
type Big struct {
	*Client
	Films, Shows int
	Net          bigdata.Net
}

var (
	_ jellyfin.Client = (*Big)(nil)
	_ jellyfin.Pager  = (*Big)(nil)
)

// NewBig returns a big mock Jellyfin server; NewBigEmby the same as an Emby
// server (numeric ids).
func NewBig(films, shows int) *Big { return &Big{Client: New(), Films: films, Shows: shows} }

// NewBigEmby is NewBig with Emby's dialect and its numeric ids.
func NewBigEmby(films, shows int) *Big { return &Big{Client: NewEmby(), Films: films, Shows: shows} }

// Ids of the generated items: 32 hex digits on Jellyfin, plain numbers on
// Emby. Films and series do not overlap.
const (
	bigFilmBase uint64 = 1 << 40 // uint64: the constants do not fit an int on the 32-bit box
	bigShowBase uint64 = 2 << 40
	embyFilm           = 10_000_000
	embyShow           = 20_000_000
)

// FilmID and ShowID are the ids of the n-th generated film and series of
// this server.
func (b *Big) FilmID(n int) string { return b.bigID(false, n) }
func (b *Big) ShowID(n int) string { return b.bigID(true, n) }

func (b *Big) bigID(show bool, n int) string {
	if b.id.kind == jellyfin.ServerEmby {
		if show {
			return strconv.Itoa(embyShow + n)
		}
		return strconv.Itoa(embyFilm + n)
	}
	if show {
		return fmt.Sprintf("%032x", bigShowBase+uint64(n))
	}
	return fmt.Sprintf("%032x", bigFilmBase+uint64(n))
}

// parse is bigID's inverse; ok is false for an id that is not generated.
func (b *Big) parse(id string) (show bool, n int, ok bool) {
	if b.id.kind == jellyfin.ServerEmby {
		v, err := strconv.Atoi(id)
		switch {
		case err != nil:
		case v >= embyShow:
			return true, v - embyShow, true
		case v >= embyFilm:
			return false, v - embyFilm, true
		}
		return false, 0, false
	}
	v, err := strconv.ParseUint(id, 16, 64)
	switch {
	case err != nil || len(id) != 32:
	case v >= bigShowBase:
		return true, int(v - bigShowBase), true
	case v >= bigFilmBase:
		return false, int(v - bigFilmBase), true
	}
	return false, 0, false
}

func (b *Big) bigItem(e bigdata.Entry) jellyfin.Item {
	id := b.bigID(e.Show, e.N)
	it := jellyfin.Item{ID: id, Title: e.Title, Year: e.Year, Genres: e.Genres, Rating: e.Rating, AddedAt: e.Added,
		ThumbID: id, ArtID: id, Aired: strconv.Itoa(e.Year) + "-01-01",
		ProviderIDs: map[string]string{"Tmdb": e.IDs["tmdb"], "Imdb": e.IDs["imdb"]}}
	if e.Show {
		it.Type, it.ChildCount, it.LeafCount = jellyfin.TypeSeries, e.Seasons, e.Episodes
		if e.Watched {
			it.ViewedLeafCount = e.Episodes
		}
		return it
	}
	it.Type, it.Duration, it.Played, it.ViewOffset = jellyfin.TypeMovie, e.Minutes*60000, e.Watched, e.Offset
	return it
}

func (b *Big) enter(ctx context.Context, conn jellyfin.Conn) (func(), error) {
	if err := b.Client.check(conn, true); err != nil {
		return nil, err
	}
	return b.Net.Enter(ctx)
}

func (b *Big) isSeries(libraryID string) bool { return libraryID == b.id.series }

// ItemsPage is one page of a library: items [start, start+limit) and the
// library's total (limit ≤ 0 is the rest).
func (b *Big) ItemsPage(ctx context.Context, conn jellyfin.Conn, libraryID string, start, limit int) ([]jellyfin.Item, int, error) {
	end, err := b.enter(ctx, conn)
	if err != nil {
		return nil, 0, err
	}
	defer end()
	show := b.isSeries(libraryID)
	total := b.Films
	if show {
		total = b.Shows
	}
	from, to := bigdata.Page(total, start, limit)
	out := make([]jellyfin.Item, 0, to-from)
	for i := from; i < to; i++ {
		if show {
			out = append(out, b.bigItem(bigdata.Show(i)))
		} else {
			out = append(out, b.bigItem(bigdata.Film(i)))
		}
	}
	return out, total, nil
}

// Items reads the whole library in pages of 1000. A large library makes a
// large slice: new code uses ItemsPage.
func (b *Big) Items(ctx context.Context, conn jellyfin.Conn, libraryID string) ([]jellyfin.Item, error) {
	var all []jellyfin.Item
	for start := 0; ; start += 1000 {
		page, total, err := b.ItemsPage(ctx, conn, libraryID, start, 1000)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if start+1000 >= total {
			return all, nil
		}
	}
}

// Item answers a generated id, or hands the old fixtures' ids on.
func (b *Big) Item(ctx context.Context, conn jellyfin.Conn, id string) (jellyfin.Item, error) {
	show, n, ok := b.parse(id)
	if !ok {
		return b.Client.Item(ctx, conn, id)
	}
	end, err := b.enter(ctx, conn)
	if err != nil {
		return jellyfin.Item{}, err
	}
	defer end()
	switch {
	case show && n < b.Shows:
		return b.bigItem(bigdata.Show(n)), nil
	case !show && n < b.Films:
		return b.bigItem(bigdata.Film(n)), nil
	}
	return jellyfin.Item{}, jellyfin.ErrNotFound
}
