package extdecl

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Limits of the inbound webhook (X5).
const (
	// MaxHookBody is the largest JSON body accepted.
	MaxHookBody = 8 << 10
	// MaxHookValue is the longest parameter value kept (characters).
	MaxHookValue = 200
	// HookPerMinute caps verified calls per extension; HookFailsPerMinute caps
	// wrong-secret calls per caller address.
	HookPerMinute      = 60
	HookFailsPerMinute = 20
)

// Hook error codes. Everything that is not a verified call looks the same
// from outside: unknown extension, no webhook, no secret yet, wrong secret.
const (
	HookNotFound    = "not_found"
	HookRateLimited = "rate_limited"
	HookPaused      = "paused"
	HookBadBody     = "bad_body"
	HookTooLarge    = "too_large"
)

// HookError is a refused call. RetryAfter is set with HookRateLimited.
type HookError struct {
	Code       string
	RetryAfter time.Duration
}

func (e *HookError) Error() string { return "webhook: " + e.Code }

// Delivery is one inbound call as the HTTP layer saw it. From identifies the
// caller for the failure throttle (the remote IP); it is never stored.
type Delivery struct {
	ID     string
	Secret string
	From   string
	Body   []byte
}

// Hooks receives webhook calls and turns them into catalog events. The
// secret is only compared here, never logged or returned.
type Hooks struct {
	Service *Service
	// Feed delivers the event (capability.Registry.FeedID).
	Feed   func(id string, params json.RawMessage, at time.Time) int
	Now    func() time.Time
	Logger *slog.Logger

	mu    sync.Mutex
	hits  map[string][]time.Time // verified calls per extension
	fails map[string][]time.Time // wrong secrets per caller
}

func (h *Hooks) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// window keeps the entries of the last minute and reports the wait until the
// oldest one expires when n are present.
func window(m map[string][]time.Time, key string, now time.Time, n int) (count int, wait time.Duration) {
	cut := now.Add(-time.Minute)
	kept := m[key][:0]
	for _, t := range m[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(m, key)
		return 0, 0
	}
	m[key] = kept
	if len(kept) >= n {
		return len(kept), kept[0].Add(time.Minute).Sub(now)
	}
	return len(kept), 0
}

func (h *Hooks) record(m *map[string][]time.Time, key string, now time.Time) {
	if *m == nil {
		*m = map[string][]time.Time{}
	}
	// Bound the table: when many callers fail, forget the quiet ones.
	if len(*m) > 4096 {
		for k := range *m {
			if c, _ := window(*m, k, now, 1<<30); c == 0 {
				delete(*m, k)
			}
		}
		if len(*m) > 4096 {
			*m = map[string][]time.Time{}
		}
	}
	(*m)[key] = append((*m)[key], now)
}

// dummyHash is compared when there is nothing real to compare against, so
// an unknown extension costs about what a wrong secret does.
var dummyHash = hashSecret("no such webhook")

// Receive checks the secret, applies the caps and feeds the event. A
// refused call returns *HookError. Order matters: nothing about the
// extension (not even whether it exists) is revealed before the secret is
// verified.
func (h *Hooks) Receive(ctx context.Context, d Delivery) error {
	d.From = throttleKey(d.From)
	now := h.now()
	h.mu.Lock()
	if n, wait := window(h.fails, d.From, now, HookFailsPerMinute); n >= HookFailsPerMinute {
		h.mu.Unlock()
		return &HookError{Code: HookRateLimited, RetryAfter: wait}
	}
	h.mu.Unlock()

	fail := func() error {
		h.mu.Lock()
		h.record(&h.fails, d.From, now)
		h.mu.Unlock()
		return &HookError{Code: HookNotFound}
	}

	want := dummyHash
	var ext store.DeclExt
	found := false
	if e, err := h.Service.Store.DeclExt(ctx, d.ID); err == nil {
		if hash, err := h.Service.Store.DeclExtWebhookHash(ctx, d.ID); err == nil {
			ext, want, found = e, hash, true
		}
	}
	ok := subtle.ConstantTimeCompare([]byte(hashSecret(d.Secret)), []byte(want)) == 1
	if !ok || !found {
		return fail()
	}
	var m Manifest
	if json.Unmarshal([]byte(ext.Body), &m) != nil || m.Webhook == nil {
		return fail() // the manifest no longer declares one
	}
	if !ext.Enabled {
		return &HookError{Code: HookPaused}
	}

	h.mu.Lock()
	if n, wait := window(h.hits, d.ID, now, HookPerMinute); n >= HookPerMinute {
		h.mu.Unlock()
		return &HookError{Code: HookRateLimited, RetryAfter: wait}
	}
	h.record(&h.hits, d.ID, now)
	h.mu.Unlock()

	if len(d.Body) > MaxHookBody {
		return &HookError{Code: HookTooLarge}
	}
	params, err := hookParams(d.Body, m.Webhook.Params)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(params)
	if h.Feed != nil {
		h.Feed(EventID(m.ID, m.Webhook.Event), raw, now)
	}
	return nil
}

// hookParams reads a JSON object and keeps only the declared names, as text:
// strings (cut to MaxHookValue characters), numbers and booleans. Nested
// values, nulls and everything undeclared are dropped.
func hookParams(body []byte, declared []string) (map[string]string, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var in map[string]any
	if err := dec.Decode(&in); err != nil || in == nil {
		return nil, &HookError{Code: HookBadBody}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &HookError{Code: HookBadBody} // trailing data
	}
	out := map[string]string{}
	for _, name := range declared {
		switch v := in[name].(type) {
		case string:
			out[name] = clip(v)
		case json.Number:
			out[name] = clip(v.String())
		case bool:
			out[name] = strconv.FormatBool(v)
		}
	}
	return out, nil
}

func clip(s string) string {
	s = strings.ToValidUTF8(s, "�")
	if utf8.RuneCountInString(s) <= MaxHookValue {
		return s
	}
	return string([]rune(s)[:MaxHookValue])
}

// throttleKey is what the wrong-secret throttle counts a caller as: an IPv4
// address as it is, an IPv6 address as its /64, because one host on a LAN
// owns a whole /64 and could otherwise start every attempt from a new
// address (and flush the bounded table with them). Anything that is not an
// address is used as given.
func throttleKey(from string) string {
	a, err := netip.ParseAddr(from)
	if err != nil {
		return from
	}
	a = a.Unmap().WithZone("")
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}
