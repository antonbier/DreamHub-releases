package mock

import (
	"context"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/library/bigdata"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// Big is the mock Plex server at the size of a large real one: Films films
// in library "1" and Shows series in library "2", generated on demand from
// their number (no list is held, so the mock itself costs no heap that grows
// with the library). Everything else — sign-in, pictures, the old small
// fixtures — comes from the embedded Client. Its Net pauses the network
// (Net.Pause) without taking the server "offline", and counts the requests in
// flight.
//
// Plex answers a library in pages (X-Plex-Container-Start and -Size);
// ItemsPage is that shape, Items reads every page the way the old client
// does.
type Big struct {
	*Client
	Films, Shows int
	Net          bigdata.Net
}

const (
	bigFilmBase = 1_000_000 // rating key of film n is bigFilmBase+n
	bigShowBase = 2_000_000
)

// NewBig returns a mock Plex server with that many films and series.
func NewBig(films, shows int) *Big { return &Big{Client: New(), Films: films, Shows: shows} }

var (
	_ plex.Client = (*Big)(nil)
	_ plex.Pager  = (*Big)(nil)
)

// FilmKey and ShowKey are the rating keys of the n-th generated film and
// series.
func FilmKey(n int) string { return strconv.Itoa(bigFilmBase + n) }
func ShowKey(n int) string { return strconv.Itoa(bigShowBase + n) }

func bigGuids(e bigdata.Entry) []string {
	return []string{"tmdb://" + e.IDs["tmdb"], "imdb://" + e.IDs["imdb"]}
}

func bigItem(e bigdata.Entry) plex.Item {
	if e.Show {
		key := ShowKey(e.N)
		it := plex.Item{RatingKey: key, Type: "show", Title: e.Title, Year: e.Year, Genres: e.Genres, Rating: e.Rating,
			Thumb: "/library/metadata/" + key + "/thumb/1", Art: "/library/metadata/" + key + "/art/1", AddedAt: e.Added,
			ChildCount: e.Seasons, LeafCount: e.Episodes, Guids: bigGuids(e)}
		if e.Watched {
			it.ViewedLeafCount = e.Episodes
		}
		return it
	}
	key := FilmKey(e.N)
	it := plex.Item{RatingKey: key, Type: "movie", Title: e.Title, Year: e.Year, Genres: e.Genres, Rating: e.Rating,
		Duration: e.Minutes * 60000, Thumb: "/library/metadata/" + key + "/thumb/1", Art: "/library/metadata/" + key + "/art/1",
		AddedAt: e.Added, ViewOffset: e.Offset, Guids: bigGuids(e)}
	if e.Watched {
		it.ViewCount = 1
	}
	return it
}

// Libraries lists the two big libraries.
func (b *Big) Libraries(ctx context.Context, conn plex.Conn) ([]plex.Library, error) {
	end, err := b.enter(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer end()
	return []plex.Library{{ID: "1", Title: "Filme", Type: "movie"}, {ID: "2", Title: "Serien", Type: "show"}}, nil
}

func (b *Big) enter(ctx context.Context, conn plex.Conn) (func(), error) {
	if err := b.Client.check(conn); err != nil {
		return nil, err
	}
	return b.Net.Enter(ctx)
}

// Total is the number of items of a library.
func (b *Big) total(libraryID string) int {
	if libraryID == "2" {
		return b.Shows
	}
	return b.Films
}

// ItemsPage is one page of a library: items [start, start+size) and the
// library's total, as Plex's MediaContainer gives them (size ≤ 0 is the
// rest). The order is the generator's — by number.
func (b *Big) ItemsPage(ctx context.Context, conn plex.Conn, libraryID string, start, size int) ([]plex.Item, int, error) {
	end, err := b.enter(ctx, conn)
	if err != nil {
		return nil, 0, err
	}
	defer end()
	total := b.total(libraryID)
	from, to := bigdata.Page(total, start, size)
	out := make([]plex.Item, 0, to-from)
	for i := from; i < to; i++ {
		if libraryID == "2" {
			out = append(out, bigItem(bigdata.Show(i)))
		} else {
			out = append(out, bigItem(bigdata.Film(i)))
		}
	}
	return out, total, nil
}

// Items reads the whole library, in pages of 1000, like the existing client.
// A large library makes a large slice: new code uses ItemsPage.
func (b *Big) Items(ctx context.Context, conn plex.Conn, libraryID string) ([]plex.Item, error) {
	var all []plex.Item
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

// Item answers a generated key, or hands the old fixtures' keys on.
func (b *Big) Item(ctx context.Context, conn plex.Conn, key string) (plex.Item, error) {
	n, err := strconv.Atoi(key)
	if err != nil || n < bigFilmBase {
		return b.Client.Item(ctx, conn, key)
	}
	end, err := b.enter(ctx, conn)
	if err != nil {
		return plex.Item{}, err
	}
	defer end()
	switch {
	case n >= bigShowBase && n-bigShowBase < b.Shows:
		return bigItem(bigdata.Show(n - bigShowBase)), nil
	case n < bigShowBase && n-bigFilmBase < b.Films:
		return bigItem(bigdata.Film(n - bigFilmBase)), nil
	}
	return plex.Item{}, plex.ErrNotFound
}
