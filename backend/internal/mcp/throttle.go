package mcp

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Failed-token throttle. A token is 256 random bits, so guessing one is not
// feasible; what the throttle protects is the small box: every attempt costs a
// database lookup. After maxFailures bad tokens within failWindow an address
// is refused for blockFor, without a lookup. A good token clears the address.
const (
	maxFailures = 10
	failWindow  = 5 * time.Minute
	blockFor    = 5 * time.Minute
	// maxTracked bounds the table: a flood from many addresses cannot grow it.
	maxTracked = 1024
)

type failState struct {
	first, until time.Time
	count        int
}

type failGate struct {
	now   func() time.Time
	mu    sync.Mutex
	state map[string]*failState
}

func newFailGate() *failGate { return &failGate{now: time.Now, state: map[string]*failState{}} }

// remoteHost is the peer address without the port. Behind a reverse proxy
// that is the proxy, so all clients share one budget — safe, if coarse.
func remoteHost(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// blocked reports whether addr is currently refused.
func (g *failGate) blocked(addr string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.state[addr]
	return f != nil && g.now().Before(f.until)
}

// fail records one rejected token.
func (g *failGate) fail(addr string) {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.state[addr]
	if f == nil || (now.After(f.until) && now.Sub(f.first) > failWindow) {
		if f == nil && len(g.state) >= maxTracked {
			g.evict(now)
		}
		f = &failState{first: now}
		g.state[addr] = f
	}
	f.count++
	if f.count >= maxFailures {
		f.until = now.Add(blockFor)
		f.count = 0
		f.first = now
	}
}

// evict makes room: expired entries go first; if the table is still full of
// live ones, the entry that started longest ago is dropped.
func (g *failGate) evict(now time.Time) {
	var oldest string
	var oldestAt time.Time
	for a, f := range g.state {
		if now.After(f.until) && now.Sub(f.first) > failWindow {
			delete(g.state, a)
			continue
		}
		if oldest == "" || f.first.Before(oldestAt) {
			oldest, oldestAt = a, f.first
		}
	}
	if len(g.state) >= maxTracked {
		delete(g.state, oldest)
	}
}

func (g *failGate) clear(addr string) {
	g.mu.Lock()
	delete(g.state, addr)
	g.mu.Unlock()
}
