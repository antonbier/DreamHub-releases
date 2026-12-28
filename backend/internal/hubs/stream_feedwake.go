package hubs

import (
	"context"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Wake on demand (docs/archive/PLAN_FEEDS.md, X5): a feed with Wake set switches a
// box that is off on when a player asks for a stream that passes DreamHub
// (redirect or relay), and holds the request until the box answers. Only
// Wake-on-LAN: the packet is harmless to a box that is already on, while
// an extension's action may toggle a socket and is always previewed first
// (boxes_wake.go), which a TV player cannot do.

const (
	// feedWakeWait: how long a stream request waits for a box it woke. A
	// Dreambox starts from deep standby in about a minute.
	feedWakeWait = 2 * time.Minute
	// feedWakeAgain: one packet per box in this time, however many
	// players retry.
	feedWakeAgain = 30 * time.Second
)

// wakeFor makes sure the box answers before a stream of feed f is served.
// It reports false when the box was off, a packet went out (now or a
// moment ago) and the box did not come up in time — or the player gave up.
// Everything else (the box is on, the feed does not wake, the box has no
// Wake-on-LAN) reports true and the stream is tried as before.
func (c *FeedCache) wakeFor(ctx context.Context, f store.Feed, box string) bool {
	if !f.Wake || c.Wake == nil || c.Boxes.Online(box) {
		return true
	}
	e, ok := c.Boxes.Get(box)
	if !ok || e.WakeMethod != boxes.WakeWOL || e.WakeMAC == "" {
		return true
	}
	if c.wakeDue(box) {
		if err := c.Wake(ctx, box); err != nil {
			if c.Log != nil {
				c.Log.Warn("feed: could not wake the box", "box", box, "err", err)
			}
			return false
		}
	}
	wait := c.WakeWait
	if wait <= 0 {
		wait = feedWakeWait
	}
	every := min(time.Second, max(wait/20, time.Millisecond))
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for !c.Boxes.Online(box) {
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return c.Boxes.Online(box)
		case <-tick.C:
		}
	}
	return true
}

// wakeDue reports whether a packet may go to the box now, and notes it.
func (c *FeedCache) wakeDue(box string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if at, ok := c.woken[box]; ok && now.Sub(at) < feedWakeAgain && now.Sub(at) >= 0 {
		return false
	}
	if c.woken == nil {
		c.woken = map[string]time.Time{}
	}
	c.woken[box] = now
	return true
}

// ForgetWake lets the next stream request wake the box at once (tests).
func (c *FeedCache) ForgetWake(box string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.woken, box)
}
