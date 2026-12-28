package capability

import (
	"encoding/json"
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"sync"
	"time"
)

// Occurrence is one occurrence of an Event capability, as handed to subscribers.
// Params follow the capability's Output schema: unknown fields are dropped
// and Secret fields removed, so a subscriber never sees more than the
// catalog promises.
type Occurrence struct {
	ID     string // capability id, e.g. "recording.finished"
	At     time.Time
	Params map[string]any
	// Ref identifies this occurrence for at-most-once handling (the bus
	// notification id, "n<id>"); empty when the source has none.
	Ref string
}

// Handler receives events. It runs on the feeding goroutine (the event
// bus's), so it must return quickly and hand real work to its own queue.
type Handler func(Occurrence)

type subscription struct {
	id string
	h  Handler
}

// Subscribe registers h for one Event capability and returns the function
// that cancels it. Permission is the subscriber's to check against the
// entry's Perm (rules do so for the rule's owner, K5/R3); the registry only
// refuses ids that are not events.
func (r *Registry) Subscribe(id string, h Handler) (func(), error) {
	e, ok := r.Get(id)
	if !ok {
		return nil, fail(CodeUnknown, "no capability %q", id)
	}
	if e.Kind != Event {
		return nil, fail(CodeNotCallable, "%s is a %s capability, not an event", id, e.Kind)
	}
	if h == nil {
		return nil, fmt.Errorf("capability %s: nil handler", id)
	}
	r.mu.Lock()
	n := r.nextSub
	r.nextSub++
	r.subs[n] = subscription{id, h}
	r.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { r.mu.Lock(); delete(r.subs, n); r.mu.Unlock() }) }, nil
}

// Feed delivers an event from the bus: key is the bus key, params its JSON.
// Keys no Event capability names are ignored (not every bus event is part
// of the catalog). It returns how many subscribers were called.
func (r *Registry) Feed(key string, params json.RawMessage, at time.Time) int {
	return r.FeedRef(key, "", params, at)
}

// FeedRef is Feed with the occurrence's Ref (the bus notification id).
func (r *Registry) FeedRef(key, ref string, params json.RawMessage, at time.Time) int {
	r.mu.Lock()
	var id string
	for _, e := range r.entries {
		if e.Kind == Event && e.Source == key {
			id = e.ID
			break
		}
	}
	r.mu.Unlock()
	if id == "" {
		return 0
	}
	return r.feed(id, ref, params, at)
}

// FeedID delivers an event by capability id (declarative extensions, later).
func (r *Registry) FeedID(id string, params json.RawMessage, at time.Time) int {
	return r.feed(id, "", params, at)
}

func (r *Registry) feed(id, ref string, params json.RawMessage, at time.Time) int {
	e, ok := r.Get(id)
	if !ok || e.Kind != Event {
		return 0
	}
	ev := Occurrence{ID: id, At: at, Params: cleanParams(e.Output, params), Ref: ref}
	r.mu.Lock()
	var hs []Handler
	for _, s := range r.subs {
		if s.id == id {
			hs = append(hs, s.h)
		}
	}
	r.mu.Unlock()
	for _, h := range hs {
		call(h, ev)
	}
	return len(hs)
}

// call isolates a failing handler from the bus and from other handlers.
func call(h Handler, ev Occurrence) {
	defer func() { _ = recover() }()
	// Each handler gets its own copy, so one cannot change what another sees.
	cp := ev
	cp.Params = make(map[string]any, len(ev.Params))
	for k, v := range ev.Params {
		cp.Params[k] = v
	}
	h(cp)
}

// cleanParams decodes raw and keeps only the fields the schema lists, minus
// Secret ones. A schema-less event carries no parameters.
func cleanParams(s *Schema, raw json.RawMessage) map[string]any {
	out := map[string]any{}
	if s == nil || len(raw) == 0 {
		return out
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for k, p := range s.Properties {
		if v, ok := m[k]; ok && !p.Secret {
			out[k] = v
		}
	}
	return out
}

// Subscribers returns how many handlers listen to the event id. Pollers use
// it to learn whether anything needs an event at all.
func (r *Registry) Subscribers(id string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, s := range r.subs {
		if s.id == id {
			n++
		}
	}
	return n
}

// Unregister removes an entry (declarative extensions come and go; built-in
// capabilities never do). Subscriptions to it stay but are never fed again.
func (r *Registry) Unregister(id string) {
	r.mu.Lock()
	old, had := r.entries[id]
	delete(r.entries, id)
	var ws []func(string, bool)
	if had && old.Kind == Event {
		ws = r.watcherList()
	}
	r.mu.Unlock()
	for _, w := range ws {
		w(id, false)
	}
}

// OnEvents calls fn whenever an Event capability is registered (added) or
// removed, so a subscriber can keep up with declarative extensions that come
// and go after it started. It returns the function that stops the calls.
func (r *Registry) OnEvents(fn func(id string, added bool)) func() {
	r.mu.Lock()
	if r.watchers == nil {
		r.watchers = map[int]func(string, bool){}
	}
	n := r.nextW
	r.nextW++
	r.watchers[n] = fn
	r.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { r.mu.Lock(); delete(r.watchers, n); r.mu.Unlock() }) }
}

// EventPerm returns the permission an Event capability needs, found by the bus
// key it is fed from — what decides who sees that event in the inbox. ok is
// false for a key no Event capability names (shown to everyone).
func (r *Registry) EventPerm(source string) (perm.Perm, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e.Kind == Event && e.Source == source {
			return e.Perm, true
		}
	}
	return "", false
}
