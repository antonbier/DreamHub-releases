package mock

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

func bigConn(b *Big) jellyfin.Conn {
	if b.id.kind == jellyfin.ServerEmby {
		return jellyfin.Conn{URL: EmbyURL, APIKey: EmbyAPIKey, UserID: UserID, Kind: jellyfin.ServerEmby}
	}
	return jellyfin.Conn{URL: URL, APIKey: APIKey, UserID: UserID, Kind: jellyfin.ServerJellyfin}
}

func TestBigBothDialectsPageAndResolve(t *testing.T) {
	for name, b := range map[string]*Big{"jellyfin": NewBig(12_000, 2_000), "emby": NewBigEmby(12_000, 2_000)} {
		t.Run(name, func(t *testing.T) {
			conn, ctx := bigConn(b), context.Background()
			libs, err := b.Libraries(ctx, conn)
			if err != nil || len(libs) < 2 {
				t.Fatal(libs, err)
			}
			seen := map[string]bool{}
			for start := 0; ; start += 1000 {
				page, total, err := b.ItemsPage(ctx, conn, b.id.movies, start, 1000)
				if err != nil || total != 12_000 {
					t.Fatalf("page %d: %d %v", start, total, err)
				}
				for _, it := range page {
					if seen[it.ID] {
						t.Fatalf("duplicate id %s", it.ID)
					}
					seen[it.ID] = true
				}
				if start+1000 >= total {
					break
				}
			}
			if len(seen) != 12_000 {
				t.Fatalf("saw %d", len(seen))
			}
			shows, err := b.Items(ctx, conn, b.id.series)
			if err != nil || len(shows) != 2_000 || shows[5].Type != jellyfin.TypeSeries {
				t.Fatalf("shows: %d %v", len(shows), err)
			}
			it, err := b.Item(ctx, conn, b.FilmID(11_999))
			if err != nil || it.Type != jellyfin.TypeMovie || it.ProviderIDs["Tmdb"] == "" {
				t.Fatalf("item: %+v %v", it, err)
			}
			if _, err := b.Item(ctx, conn, b.FilmID(12_000)); !errors.Is(err, jellyfin.ErrNotFound) {
				t.Fatalf("past the end: %v", err)
			}
			if old, err := b.Item(ctx, conn, b.id.movie(1)); err != nil || old.Title == "" {
				t.Fatalf("old fixture: %+v %v", old, err)
			}
		})
	}
}

func TestBigPausedNetwork(t *testing.T) {
	b := NewBig(10, 1)
	b.Net.Pause()
	done := make(chan error, 1)
	go func() { _, _, err := b.ItemsPage(context.Background(), bigConn(b), b.id.movies, 0, 5); done <- err }()
	select {
	case <-done:
		t.Fatal("answered while paused")
	case <-time.After(50 * time.Millisecond):
	}
	b.Net.Resume()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	b.Offline = true
	if _, _, err := b.ItemsPage(context.Background(), bigConn(b), b.id.movies, 0, 5); !errors.Is(err, jellyfin.ErrUnreachable) {
		t.Fatalf("offline: %v", err)
	}
}
