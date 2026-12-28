package hubs

import (
	"context"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

type recordingBus struct {
	mu   sync.Mutex
	keys []string
}

func (b *recordingBus) Publish(_ context.Context, key string, _ any) (store.Notification, error) {
	b.mu.Lock()
	b.keys = append(b.keys, key)
	b.mu.Unlock()
	return store.Notification{}, nil
}

// A new version is announced once — not again after a restart of DreamHub, which
// forgets everything it kept in memory.
func TestAnnounceSelfUpdate_OncePerVersionAcrossRestarts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bus := &recordingBus{}
	rel := &selfupdate.Release{Version: "0.14.0"}

	first := &Admin{Store: st, AppVersion: "0.13.0"}
	first.announceSelfUpdate(ctx, bus, rel)
	first.announceSelfUpdate(ctx, bus, rel)
	if len(bus.keys) != 1 {
		t.Fatalf("in one run: %v", bus.keys)
	}

	// What the bus does with it: an entry in the inbox. Then DreamHub restarts.
	if _, err := st.AppendNotification(ctx, "dreamhub.updateAvailable", []byte(`{"version":"0.14.0"}`)); err != nil {
		t.Fatal(err)
	}
	restarted := &Admin{Store: st, AppVersion: "0.13.0"}
	restarted.announceSelfUpdate(ctx, bus, rel)
	if len(bus.keys) != 1 {
		t.Fatalf("after a restart: %v", bus.keys)
	}
	restarted.announceSelfUpdate(ctx, bus, &selfupdate.Release{Version: "0.15.0"})
	if len(bus.keys) != 2 {
		t.Fatalf("a newer version: %v", bus.keys)
	}
}
