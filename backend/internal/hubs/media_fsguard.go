package hubs

import (
	"context"
	"sync"
	"time"
)

// A recording folder on a network share can stall: a call into it then does not return until the share
// answers. The cover reads run inside a request (the TV's page, the Library's picture), so a stalled share
// must cost one short wait, not every request. fsGuard gives each such call a time limit; after a limit was
// hit the box's files are not touched for a while (downFor), and only a few stuck calls are ever left
// behind per box (maxStuck): a call that does not return keeps its slot until it does, and one box's stalled
// share does not use up the slots of the others.
const (
	fsLimit  = 3 * time.Second
	downFor  = 30 * time.Second
	maxStuck = 4
)

type fsGuard struct {
	mu    sync.Mutex
	down  map[string]time.Time
	stuck map[string]int // running calls per box
	now   func() time.Time
	limit time.Duration
	// slots is how many calls per key may be left running (0 = maxStuck).
	slots int
}

// isDown says whether a key's last call hit the limit and the pause is not over: the caller can answer "not
// reachable" without starting anything.
func (g *fsGuard) isDown(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.down[key]
	return ok && g.clock().Before(until)
}

func (g *fsGuard) maxSlots() int {
	if g.slots > 0 {
		return g.slots
	}
	return maxStuck
}

var coverGuard = &fsGuard{}

func (g *fsGuard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

func (g *fsGuard) wait() time.Duration {
	if g.limit > 0 {
		return g.limit
	}
	return fsLimit
}

// guarded runs fn and returns its result, or the zero value and false when the box's files are marked down,
// too many calls are stuck already, the limit passed, or the request ended first.
func guarded[T any](g *fsGuard, ctx context.Context, key string, fn func() T) (T, bool) {
	var zero T
	if ctx.Err() != nil {
		return zero, false // the request is over: nothing is started for it
	}
	g.mu.Lock()
	if until, ok := g.down[key]; ok && g.clock().Before(until) {
		g.mu.Unlock()
		return zero, false
	}
	if g.stuck[key] >= g.maxSlots() {
		g.mu.Unlock()
		return zero, false
	}
	if g.stuck == nil {
		g.stuck = map[string]int{}
	}
	g.stuck[key]++ // a running call holds a slot; it is given back when the call returns, however late
	g.mu.Unlock()

	done := make(chan T, 1)
	go func() {
		v := fn()
		g.mu.Lock()
		if g.stuck[key]--; g.stuck[key] <= 0 {
			delete(g.stuck, key)
		}
		g.mu.Unlock()
		done <- v
	}()
	t := time.NewTimer(g.wait())
	defer t.Stop()
	select {
	case v := <-done:
		return v, true
	case <-t.C:
		g.mu.Lock()
		if g.down == nil {
			g.down = map[string]time.Time{}
		}
		now := g.clock()
		for k, until := range g.down {
			if now.After(until) {
				delete(g.down, k) // pauses that are over do not pile up
			}
		}
		g.down[key] = now.Add(downFor)
		g.mu.Unlock()
		return zero, false
	case <-ctx.Done():
		return zero, false // the request ended: no verdict about the share
	}
}
