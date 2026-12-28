package hubs

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Each box has its own live-stream limit: two streams of one box do not
// keep another box from streaming.
func TestStream_LiveLimitIsPerBox(t *testing.T) {
	h := &Stream{}
	a, b := box.With(context.Background(), "main"), box.With(context.Background(), "bedroom")
	var releases []func()
	for i := 0; i < maxLiveStreams; i++ {
		rel, ok := h.acquire(a)
		if !ok {
			t.Fatalf("stream %d of box a refused", i)
		}
		releases = append(releases, rel)
	}
	if _, ok := h.acquire(a); ok {
		t.Error("box a is over its limit")
	}
	rel, ok := h.acquire(b)
	if !ok {
		t.Fatal("box b must not be held up by box a")
	}
	rel()
	releases[0]()
	if _, ok := h.acquire(a); !ok {
		t.Error("a released slot is free again")
	}
}

// A feed's relayed streams stop at its maxStreams; 0 sets no limit, and
// one feed does not hold up another.
func TestStream_FeedRelayLimit(t *testing.T) {
	h := &Stream{}
	two := store.Feed{ID: 1, MaxStreams: 2}
	r1, ok1 := h.acquireFeedRelay(two)
	_, ok2 := h.acquireFeedRelay(two)
	if !ok1 || !ok2 {
		t.Fatal("the first two streams were refused")
	}
	if _, ok := h.acquireFeedRelay(two); ok {
		t.Error("a third stream of a feed with maxStreams 2")
	}
	if _, ok := h.acquireFeedRelay(store.Feed{ID: 2, MaxStreams: 1}); !ok {
		t.Error("another feed was held up")
	}
	r1()
	if _, ok := h.acquireFeedRelay(two); !ok {
		t.Error("a released stream is free again")
	}
	open := store.Feed{ID: 3}
	for i := 0; i < 20; i++ {
		if _, ok := h.acquireFeedRelay(open); !ok {
			t.Fatalf("maxStreams 0 refused stream %d", i)
		}
	}
}
