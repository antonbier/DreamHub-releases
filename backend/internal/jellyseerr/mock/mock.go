// Package mock implements jellyseerr.Client without a server: titles with an
// even TMDB id are unknown to the request manager, the others get a state
// from the id; a request moves a title to "pending".
package mock

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/antonbier/DreamHub/backend/internal/jellyseerr"
)

type key struct {
	kind string
	id   int64
}

// Title is a title the mock can find.
type Title struct {
	Kind   string
	TMDB   int64
	Name   string
	Year   int
	Poster string
	// Overview, Genres (manager genre ids) and Upcoming describe the title for Discover.
	Overview string
	Genres   []int
	Upcoming bool
}

type Client struct {
	// Catalog is what Search finds (a case-insensitive part of the name).
	Catalog []Title
	// GenreNames is the manager's genre list for Genres (id -> name).
	GenreNames map[int]string

	mu    sync.Mutex
	state map[key]jellyseerr.State
	// Down makes every call fail as an unreachable server.
	Down bool
	// Requests counts what was asked for (tests).
	Requests []string
	// SeasonsAsked is the seasons of the last series request (nil: all).
	SeasonsAsked []int
	// List is what ListRequests answers; Titles names titles for Title (by
	// "film:603"); TitleCalls counts the Title calls (tests).
	List       []jellyseerr.Request
	Titles     map[string]jellyseerr.TitleInfo
	TitleCalls int
	// SeasonCount is how many seasons the mock series have (default 3).
	SeasonCount int
	// SeasonStates fixes the state of single seasons of any mock series
	// (by season number); a season not listed is none.
	SeasonStates map[int]jellyseerr.State
}

func New() *Client { return &Client{state: map[key]jellyseerr.State{}} }

var _ jellyseerr.Client = (*Client)(nil)

// Set fixes a title's state.
func (c *Client) Set(kind string, id int64, s jellyseerr.State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state[key{kind, id}] = s
}

func (c *Client) check(conn jellyseerr.Conn) error {
	if conn.URL == "" || conn.APIKey == "" {
		return jellyseerr.ErrNotConfigured
	}
	if c.Down {
		return jellyseerr.ErrUnreachable
	}
	if conn.APIKey == "wrong" {
		return jellyseerr.ErrUnauthorized
	}
	return nil
}

func (c *Client) Version(_ context.Context, conn jellyseerr.Conn) (string, error) {
	if err := c.check(conn); err != nil {
		return "", err
	}
	return "2.0.0-mock", nil
}

func (c *Client) Lookup(_ context.Context, conn jellyseerr.Conn, kind string, id int64) (jellyseerr.State, error) {
	if err := c.check(conn); err != nil {
		return jellyseerr.None, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.state[key{kind, id}]; ok {
		return s, nil
	}
	return jellyseerr.None, nil
}

func (c *Client) Request(_ context.Context, conn jellyseerr.Conn, kind string, id int64, seasons []int) error {
	if err := c.check(conn); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur := c.state[key{kind, id}]
	if kind == jellyseerr.Series && len(seasons) > 0 {
		// single seasons: a title that is partly there takes more seasons
		for _, n := range seasons {
			if st := c.SeasonStates[n]; st != "" && st != jellyseerr.None && st != jellyseerr.Declined {
				return jellyseerr.ErrRefused
			}
		}
		if c.SeasonStates == nil {
			c.SeasonStates = map[int]jellyseerr.State{}
		}
		for _, n := range seasons {
			c.SeasonStates[n] = jellyseerr.Pending
		}
		if cur == "" || cur == jellyseerr.None || cur == jellyseerr.Declined {
			c.state[key{kind, id}] = jellyseerr.Pending
		}
	} else {
		if cur != "" && cur != jellyseerr.None && cur != jellyseerr.Declined {
			return jellyseerr.ErrRefused
		}
		c.state[key{kind, id}] = jellyseerr.Pending
	}
	c.Requests = append(c.Requests, kind)
	c.SeasonsAsked = seasons
	return nil
}

func (c *Client) Seasons(_ context.Context, conn jellyseerr.Conn, id int64) ([]jellyseerr.Season, error) {
	if err := c.check(conn); err != nil {
		return nil, err
	}
	c.mu.Lock()
	n := c.SeasonCount
	c.mu.Unlock()
	if n == 0 {
		n = 3
	}
	out := make([]jellyseerr.Season, 0, n)
	for i := 1; i <= n; i++ {
		st := c.SeasonStates[i]
		if st == "" {
			st = jellyseerr.None
		}
		out = append(out, jellyseerr.Season{Number: i, Episodes: 8, State: st})
	}
	return out, nil
}

const mockPageSize = 20

func (c *Client) Search(_ context.Context, conn jellyseerr.Conn, query string, page int) (jellyseerr.SearchPage, error) {
	if err := c.check(conn); err != nil {
		return jellyseerr.SearchPage{}, err
	}
	if page < 1 {
		page = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var all []jellyseerr.Result
	q := strings.ToLower(strings.TrimSpace(query))
	for _, t := range c.Catalog {
		if q == "" || !strings.Contains(strings.ToLower(t.Name), q) {
			continue
		}
		st := jellyseerr.None
		if s, ok := c.state[key{t.Kind, t.TMDB}]; ok {
			st = s
		}
		all = append(all, jellyseerr.Result{Kind: t.Kind, TMDB: t.TMDB, Title: t.Name, Year: t.Year, Poster: t.Poster, State: st})
	}
	pages := max(1, (len(all)+mockPageSize-1)/mockPageSize)
	out := jellyseerr.SearchPage{Page: page, TotalPages: pages, Results: []jellyseerr.Result{}}
	lo := (page - 1) * mockPageSize
	if lo < len(all) {
		out.Results = all[lo:min(len(all), lo+mockPageSize)]
	}
	return out, nil
}

// Discover answers every row from the catalogue: trending is all of it, films and series their kind, upcoming the films
// with `Upcoming` set; `genre` keeps the titles that name it (Title.Genres).
func (c *Client) Discover(_ context.Context, conn jellyseerr.Conn, row string, genre, page int) (jellyseerr.SearchPage, error) {
	if err := c.check(conn); err != nil {
		return jellyseerr.SearchPage{}, err
	}
	if page < 1 {
		page = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var all []jellyseerr.Result
	for _, t := range c.Catalog {
		switch {
		case row == jellyseerr.RowFilms && t.Kind != jellyseerr.Film,
			row == jellyseerr.RowSeries && t.Kind != jellyseerr.Series,
			row == jellyseerr.RowUpcoming && !t.Upcoming:
			continue
		}
		if genre > 0 {
			has := false
			for _, g := range t.Genres {
				has = has || g == genre
			}
			if !has {
				continue
			}
		}
		st := jellyseerr.None
		if s, ok := c.state[key{t.Kind, t.TMDB}]; ok {
			st = s
		}
		all = append(all, jellyseerr.Result{Kind: t.Kind, TMDB: t.TMDB, Title: t.Name, Year: t.Year, Poster: t.Poster, State: st, Overview: t.Overview})
	}
	pages := max(1, (len(all)+mockPageSize-1)/mockPageSize)
	out := jellyseerr.SearchPage{Page: page, TotalPages: pages, Results: []jellyseerr.Result{}}
	lo := (page - 1) * mockPageSize
	if lo < len(all) {
		out.Results = all[lo:min(len(all), lo+mockPageSize)]
	}
	return out, nil
}

// Genres lists the catalogue's genres (GenreNames: id -> name).
func (c *Client) Genres(_ context.Context, conn jellyseerr.Conn, kind string) ([]jellyseerr.Genre, error) {
	if err := c.check(conn); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []jellyseerr.Genre{}
	for id, name := range c.GenreNames {
		out = append(out, jellyseerr.Genre{ID: id, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (c *Client) ListRequests(_ context.Context, conn jellyseerr.Conn, take int) ([]jellyseerr.Request, error) {
	if err := c.check(conn); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]jellyseerr.Request{}, c.List...)
	if take > 0 && len(out) > take {
		out = out[:take]
	}
	return out, nil
}

func (c *Client) Title(_ context.Context, conn jellyseerr.Conn, kind string, id int64) (jellyseerr.TitleInfo, error) {
	if err := c.check(conn); err != nil {
		return jellyseerr.TitleInfo{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.TitleCalls++
	if t, ok := c.Titles[kind+":"+strconv.FormatInt(id, 10)]; ok {
		return t, nil
	}
	return jellyseerr.TitleInfo{}, jellyseerr.ErrUnknownTitle
}
