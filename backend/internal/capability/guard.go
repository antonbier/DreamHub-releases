package capability

import (
	"fmt"
	"sync"
	"time"
)

// TokenLimits bound what one assistant token may do to a small box
// (docs/assistant/CAPABILITIES_PLAN.md, "Limits"). Zero fields take the
// defaults.
type TokenLimits struct {
	PerMinute  float64 // sustained calls per minute (default 30)
	Burst      int     // calls that may come at once (default 10)
	PerDay     int     // calls per UTC day (default 2000)
	Concurrent int     // calls running at the same time (default 2)
}

// Default token limits.
const (
	DefaultPerMinute  = 30
	DefaultBurst      = 10
	DefaultPerDay     = 2000
	DefaultConcurrent = 2
)

func (l TokenLimits) withDefaults() TokenLimits {
	if l.PerMinute <= 0 {
		l.PerMinute = DefaultPerMinute
	}
	if l.Burst <= 0 {
		l.Burst = DefaultBurst
	}
	if l.PerDay <= 0 {
		l.PerDay = DefaultPerDay
	}
	if l.Concurrent <= 0 {
		l.Concurrent = DefaultConcurrent
	}
	return l
}

type bucket struct {
	tokens   float64
	last     time.Time
	day      string
	today    int
	inflight int
}

// Guard enforces TokenLimits per caller key: a token bucket for the rate, a
// counter per UTC day and a cap of concurrent calls. State is in memory, so a
// restart gives a token a fresh day; the limits protect the box's CPU and
// memory, they are not a quota.
type Guard struct {
	Limits TokenLimits
	Now    func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

// NewGuard returns a Guard with the given limits (zero: the defaults).
func NewGuard(l TokenLimits) *Guard {
	return &Guard{Limits: l.withDefaults(), Now: time.Now, buckets: map[string]*bucket{}}
}

// Acquire admits one call for key. On success the returned function must be
// called when the call ends. A refused call counts against nothing, except
// that the caller still has to wait: the error carries RetryAfter.
func (g *Guard) Acquire(key string) (func(), *Error) {
	lim := g.Limits.withDefaults()
	now := g.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	b := g.buckets[key]
	if b == nil {
		g.prune(now)
		b = &bucket{tokens: float64(lim.Burst), last: now}
		g.buckets[key] = b
	}
	// Refill.
	b.tokens += now.Sub(b.last).Minutes() * lim.PerMinute
	if b.tokens > float64(lim.Burst) {
		b.tokens = float64(lim.Burst)
	}
	b.last = now
	if day := now.UTC().Format("2006-01-02"); b.day != day {
		b.day, b.today = day, 0
	}

	if b.today >= lim.PerDay {
		next := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day()+1, 0, 0, 0, 0, time.UTC)
		return nil, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("this token reached its daily limit of %d calls", lim.PerDay), RetryAfter: next.Sub(now)}
	}
	if b.tokens < 1 {
		wait := time.Duration((1 - b.tokens) / lim.PerMinute * float64(time.Minute))
		return nil, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("too many calls; at most %g per minute", lim.PerMinute), RetryAfter: wait}
	}
	if b.inflight >= lim.Concurrent {
		return nil, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("%d calls are already running; wait for one to finish", lim.Concurrent), RetryAfter: time.Second}
	}
	b.tokens--
	b.today++
	b.inflight++
	return func() {
		g.mu.Lock()
		b.inflight--
		g.mu.Unlock()
	}, nil
}

// prune forgets callers that have been idle for two days (revoked tokens),
// so the map cannot grow without bound. g.mu is held.
func (g *Guard) prune(now time.Time) {
	if len(g.buckets) < 256 {
		return
	}
	for k, b := range g.buckets {
		if b.inflight == 0 && now.Sub(b.last) > 48*time.Hour {
			delete(g.buckets, k)
		}
	}
}
