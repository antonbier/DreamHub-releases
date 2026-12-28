package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// FeedBox is one box in a feed and what of it the feed carries.
type FeedBox struct {
	// Box is the box's id.
	Box string `json:"box"`
	// Bouquets are bouquet references; empty means every bouquet.
	Bouquets []string `json:"bouquets"`
	// StreamAddress overrides the host the box's streams are written with;
	// empty: the box's own address, resolved to an IP.
	StreamAddress string `json:"streamAddress,omitempty"`
}

// Feed is a saved selection of channels, served to other players as an M3U
// and an XMLTV file (docs/archive/PLAN_FEEDS.md).
type Feed struct {
	// ID is the number the admin API addresses the feed by.
	ID int64
	// Key is the credential in the feed's URLs. It is not an ID on purpose:
	// nothing that is logged or shown outside the sheet may carry it.
	Key  string
	Name string
	// AddressMode is "auto" (the address DreamHub was opened with), "lan" (one
	// of the machine's addresses) or "own" (an address of the owner's).
	AddressMode string
	Address     string
	Boxes       []FeedBox
	// GuideDays is how many days of guide the XMLTV file holds (1, 3 or 7).
	GuideDays int
	// MaxStreams is the number of simultaneous streams to promise a player; 0 says nothing.
	MaxStreams int
	// Enrich switches on the guide enrichment of step F5.
	Enrich bool
	// StreamVia is how the playlist's stream addresses reach the box (X1):
	// "box" (port 8001 directly), "redirect" (DreamHub's stream address,
	// which redirects to port 8001) or "relay" (DreamHub passes the stream
	// through, with the box's login).
	StreamVia string
	// Radio adds the box's radio stations (X4): its radio bouquets, chosen
	// in Boxes[].Bouquets like the TV ones, or all of them.
	Radio bool
	// Wake switches a box that is off on (X5) when a player asks for a
	// stream that passes DreamHub (redirect or relay); Wake-on-LAN only.
	Wake bool
	// Recordings offers the boxes' recordings as films and series through
	// the feed's Xtream account (X3).
	Recordings bool
	// TunerPort serves this feed's network tuner (X6) at the root of the
	// dedicated tuner port, without the key. One feed at most holds it.
	TunerPort bool
	CreatedAt time.Time
	// The last time each file was read, and by which player (its User-Agent).
	PlaylistAt, EPGAt       time.Time
	PlaylistAgent, EPGAgent string
}

// Which file of a feed was fetched, for TouchFeed.
const (
	FeedFilePlaylist = "playlist"
	FeedFileEPG      = "epg"
)

const feedColumns = `id, feed_key, name, address_mode, address, boxes, guide_days, max_streams, enrich, stream_via, radio, wake, recordings, tuner_port, created_at,
	last_playlist_at, last_playlist_agent, last_epg_at, last_epg_agent`

func scanFeed(row scannable) (Feed, error) {
	var f Feed
	var boxes, created, plAt, epgAt string
	var enrich, radio, wake, recordings, tunerPort int
	if err := row.Scan(&f.ID, &f.Key, &f.Name, &f.AddressMode, &f.Address, &boxes, &f.GuideDays, &f.MaxStreams, &enrich, &f.StreamVia, &radio, &wake, &recordings, &tunerPort, &created,
		&plAt, &f.PlaylistAgent, &epgAt, &f.EPGAgent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Feed{}, ErrNotFound
		}
		return Feed{}, err
	}
	if err := json.Unmarshal([]byte(boxes), &f.Boxes); err != nil {
		return Feed{}, err
	}
	for i := range f.Boxes {
		if f.Boxes[i].Bouquets == nil {
			f.Boxes[i].Bouquets = []string{}
		}
	}
	f.Enrich = enrich != 0
	f.Radio = radio != 0
	f.Wake = wake != 0
	f.Recordings = recordings != 0
	f.TunerPort = tunerPort != 0
	f.CreatedAt = parseTime(created)
	if plAt != "" {
		f.PlaylistAt = parseTime(plAt)
	}
	if epgAt != "" {
		f.EPGAt = parseTime(epgAt)
	}
	return f, nil
}

func feedBoxesJSON(boxes []FeedBox) (string, error) {
	if boxes == nil {
		boxes = []FeedBox{}
	}
	for i := range boxes {
		if boxes[i].Bouquets == nil {
			boxes[i].Bouquets = []string{}
		}
	}
	b, err := json.Marshal(boxes)
	return string(b), err
}

// feedStreamVia is the stored form: an unset choice is "box".
func feedStreamVia(v string) string {
	if v == "" {
		return "box"
	}
	return v
}

// CreateFeed stores a new feed; f.Key must be set by the caller.
func (s *Store) CreateFeed(ctx context.Context, f Feed) (Feed, error) {
	boxes, err := feedBoxesJSON(f.Boxes)
	if err != nil {
		return Feed{}, err
	}
	now := s.timestamp()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO feeds (feed_key, name, address_mode, address, boxes, guide_days, max_streams, enrich, stream_via, radio, wake, recordings, tuner_port, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.Key, f.Name, f.AddressMode, f.Address, boxes, f.GuideDays, f.MaxStreams, boolInt(f.Enrich), feedStreamVia(f.StreamVia), boolInt(f.Radio), boolInt(f.Wake), boolInt(f.Recordings), boolInt(f.TunerPort), now)
	if err != nil {
		return Feed{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Feed{}, err
	}
	return s.Feed(ctx, id)
}

// Feeds lists the feeds, oldest first.
func (s *Store) Feeds(ctx context.Context) ([]Feed, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+feedColumns+` FROM feeds ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Feed{}
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Feed returns one feed by its ID.
func (s *Store) Feed(ctx context.Context, id int64) (Feed, error) {
	return scanFeed(s.db.QueryRowContext(ctx, `SELECT `+feedColumns+` FROM feeds WHERE id = ?`, id))
}

// FeedByKey returns the feed a request's key names; ErrNotFound for any
// other key.
func (s *Store) FeedByKey(ctx context.Context, key string) (Feed, error) {
	return scanFeed(s.db.QueryRowContext(ctx, `SELECT `+feedColumns+` FROM feeds WHERE feed_key = ?`, key))
}

// UpdateFeed replaces a feed's settings (not its key, creation time or
// last-fetch record).
func (s *Store) UpdateFeed(ctx context.Context, f Feed) error {
	boxes, err := feedBoxesJSON(f.Boxes)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE feeds SET name = ?, address_mode = ?, address = ?, boxes = ?, guide_days = ?, max_streams = ?, enrich = ?, stream_via = ?, radio = ?, wake = ?, recordings = ?, tuner_port = ? WHERE id = ?`,
		f.Name, f.AddressMode, f.Address, boxes, f.GuideDays, f.MaxStreams, boolInt(f.Enrich), feedStreamVia(f.StreamVia), boolInt(f.Radio), boolInt(f.Wake), boolInt(f.Recordings), boolInt(f.TunerPort), f.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteFeed revokes a feed: its URLs stop answering at once.
func (s *Store) DeleteFeed(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM feeds WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchFeed records that a player read a file (FeedFilePlaylist or
// FeedFileEPG). The agent is cut to a length a header cannot abuse.
func (s *Store) TouchFeed(ctx context.Context, id int64, file, agent string) error {
	if len(agent) > 200 {
		agent = agent[:200]
	}
	col := "last_playlist"
	if file == FeedFileEPG {
		col = "last_epg"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE feeds SET `+col+`_at = ?, `+col+`_agent = ? WHERE id = ?`, s.timestamp(), agent, id)
	return err
}

// RestoreFeed adds a feed from a backup under its old key, so the URLs
// already entered in players keep working. A feed whose key is already
// there is left as it is; restored reports whether one was added.
func (s *Store) RestoreFeed(ctx context.Context, f Feed) (restored bool, err error) {
	boxes, err := feedBoxesJSON(f.Boxes)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO feeds (feed_key, name, address_mode, address, boxes, guide_days, max_streams, enrich, stream_via, radio, wake, recordings, tuner_port, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (feed_key) DO NOTHING`,
		f.Key, f.Name, f.AddressMode, f.Address, boxes, f.GuideDays, f.MaxStreams, boolInt(f.Enrich), feedStreamVia(f.StreamVia), boolInt(f.Radio), boolInt(f.Wake), boolInt(f.Recordings), boolInt(f.TunerPort), s.timestamp())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
