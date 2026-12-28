package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestFeedLifecycle(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	f, err := s.CreateFeed(ctx, Feed{
		Key: "KEYKEYKEYKEYKEYKEYKEYK", Name: "Shield", AddressMode: "auto", GuideDays: 3, MaxStreams: 2,
		Boxes: []FeedBox{{Box: "main"}, {Box: "dm920", Bouquets: []string{"1:7:1:0:0:0:0:0:0:0:FROM BOUQUET"}, StreamAddress: "192.168.1.50"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.ID == 0 || f.Key != "KEYKEYKEYKEYKEYKEYKEYK" || f.CreatedAt.IsZero() || !f.PlaylistAt.IsZero() {
		t.Fatalf("created: %+v", f)
	}
	if f.Boxes[0].Bouquets == nil || len(f.Boxes[0].Bouquets) != 0 || f.Boxes[1].StreamAddress != "192.168.1.50" {
		t.Fatalf("boxes: %+v", f.Boxes)
	}
	byKey, err := s.FeedByKey(ctx, f.Key)
	if err != nil || byKey.ID != f.ID {
		t.Fatalf("by key: %+v %v", byKey, err)
	}
	if _, err := s.FeedByKey(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown key: %v", err)
	}

	f.Name, f.Enrich, f.AddressMode, f.Address = "Living room", true, "own", "tv.example.org"
	if err := s.UpdateFeed(ctx, f); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Feed(ctx, f.ID)
	if got.Name != "Living room" || !got.Enrich || got.AddressMode != "own" || got.Key != f.Key {
		t.Fatalf("updated: %+v", got)
	}

	if err := s.TouchFeed(ctx, f.ID, FeedFilePlaylist, "TiviMate/5.0"); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchFeed(ctx, f.ID, FeedFileEPG, strings.Repeat("x", 500)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Feed(ctx, f.ID)
	if got.PlaylistAgent != "TiviMate/5.0" || got.PlaylistAt.IsZero() || got.EPGAt.IsZero() || len(got.EPGAgent) != 200 {
		t.Fatalf("touched: %+v", got)
	}

	list, _ := s.Feeds(ctx)
	if len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	if err := s.DeleteFeed(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FeedByKey(ctx, f.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted feed still found: %v", err)
	}
	if err := s.DeleteFeed(ctx, f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestRestoreFeedKeepsTheKeyAndNeverOverwrites(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := Feed{Key: "KEYKEYKEYKEYKEYKEYKEYK", Name: "A", AddressMode: "auto", GuideDays: 3, Boxes: []FeedBox{{Box: "main"}}}
	if ok, err := s.RestoreFeed(ctx, in); err != nil || !ok {
		t.Fatalf("restore: %v %v", ok, err)
	}
	in.Name = "B"
	if ok, err := s.RestoreFeed(ctx, in); err != nil || ok {
		t.Fatalf("second restore replaced or failed: %v %v", ok, err)
	}
	f, err := s.FeedByKey(ctx, in.Key)
	if err != nil || f.Name != "A" {
		t.Fatalf("after restore: %+v %v", f, err)
	}
}
