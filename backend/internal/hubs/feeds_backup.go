package hubs

import (
	"context"
	"encoding/json"

	"github.com/antonbier/DreamHub/backend/internal/feeds"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// FeedsBackup is the backup section "feeds": the feeds of Live TV → On other
// devices (docs/archive/PLAN_FEEDS.md). A feed's key is the credential in the
// addresses already entered in players, so the file holds it and a restore
// keeps it — a restored DreamHub serves the same URLs again. The file is
// therefore as secret as an API token; the item says so. Restoring only adds:
// a feed whose key is already there is left as it is, a box this DreamHub
// does not know is dropped from the feed, and a feed that is left with no
// box (or fails the same checks as a new one) is skipped.
type FeedsBackup struct {
	Store interface {
		FeedStore
		RestoreFeed(ctx context.Context, f store.Feed) (bool, error)
	}
}

const (
	feedsBackupSectionID = "feeds"
	feedsBackupItem      = "feeds"
	feedsBackupVersion   = 1
)

type feedsBackupPayload struct {
	Version int               `json:"version"`
	Feeds   []feedsBackupFeed `json:"feeds"`
}

type feedsBackupFeed struct {
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	AddressMode string          `json:"addressMode"`
	Address     string          `json:"address,omitempty"`
	Boxes       []store.FeedBox `json:"boxes"`
	GuideDays   int             `json:"guideDays"`
	MaxStreams  int             `json:"maxStreams,omitempty"`
	Enrich      bool            `json:"enrich,omitempty"`
	StreamVia   string          `json:"streamVia,omitempty"`
	Radio       bool            `json:"radio,omitempty"`
	Wake        bool            `json:"wake,omitempty"`
	Recordings  bool            `json:"recordings,omitempty"`
	TunerPort   bool            `json:"tunerPort,omitempty"`
}

func (b *FeedsBackup) ID() string { return feedsBackupSectionID }

func (b *FeedsBackup) payload(ctx context.Context) (feedsBackupPayload, error) {
	out := feedsBackupPayload{Version: feedsBackupVersion, Feeds: []feedsBackupFeed{}}
	list, err := b.Store.Feeds(ctx)
	if err != nil {
		return out, err
	}
	for _, f := range list {
		out.Feeds = append(out.Feeds, feedsBackupFeed{Key: f.Key, Name: f.Name, AddressMode: f.AddressMode, Address: f.Address,
			Boxes: f.Boxes, GuideDays: f.GuideDays, MaxStreams: f.MaxStreams, Enrich: f.Enrich, StreamVia: f.StreamVia, Radio: f.Radio, Wake: f.Wake, Recordings: f.Recordings, TunerPort: f.TunerPort})
	}
	return out, nil
}

func (b *FeedsBackup) Items(ctx context.Context) ([]BackupItem, error) {
	p, err := b.payload(ctx)
	if err != nil || len(p.Feeds) == 0 {
		return nil, err // nothing made yet: nothing to offer
	}
	raw, _ := json.Marshal(p)
	return []BackupItem{{ID: feedsBackupItem, Name: "Feeds for other players (the file holds the keys of their addresses)", SizeBytes: int64(len(raw)), DefaultIncluded: true}}, nil
}

func (b *FeedsBackup) Export(ctx context.Context, itemIDs []string) (json.RawMessage, error) {
	p, err := b.payload(ctx)
	if err != nil {
		return nil, err
	}
	if itemIDs != nil {
		want := false
		for _, id := range itemIDs {
			want = want || id == feedsBackupItem
		}
		if !want {
			p.Feeds = []feedsBackupFeed{}
		}
	}
	return json.Marshal(p)
}

// Restore adds the feeds of a file; what does not fit is skipped, never an error.
func (b *FeedsBackup) Restore(ctx context.Context, data json.RawMessage) error {
	var in feedsBackupPayload
	if err := json.Unmarshal(data, &in); err != nil || in.Version != feedsBackupVersion {
		return nil // a payload from another format is not ours to restore
	}
	boxes, err := b.Store.Boxes(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, bx := range boxes {
		known[bx.ID] = true
	}
	for _, x := range in.Feeds {
		if !feeds.ValidKey(x.Key) {
			continue
		}
		kept := []store.FeedBox{}
		for _, bx := range x.Boxes {
			if known[bx.Box] {
				kept = append(kept, bx)
			}
		}
		in := store.Feed{Key: x.Key, Name: x.Name, AddressMode: x.AddressMode, Address: x.Address,
			Boxes: kept, GuideDays: x.GuideDays, MaxStreams: x.MaxStreams, Enrich: x.Enrich, StreamVia: x.StreamVia, Radio: x.Radio, Wake: x.Wake, Recordings: x.Recordings, TunerPort: x.TunerPort}
		f, err := feedInput{}.apply(ctx, b.Store, in)
		if err != nil && in.TunerPort {
			// Another feed holds the tuner port: the restored one comes without it.
			in.TunerPort = false
			f, err = feedInput{}.apply(ctx, b.Store, in)
		}
		if err != nil {
			continue
		}
		if _, err := b.Store.RestoreFeed(ctx, f); err != nil {
			return err
		}
	}
	return nil
}
