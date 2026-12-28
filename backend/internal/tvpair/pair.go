// Package tvpair pairs a phone with the TV (docs/PLAN_TV_HOME_SHORTCUTS.md, D8 and M1): the TV shows a one-time,
// short-lived code (a QR code with the code in the address), the phone sends it, the TV gets a pending request and
// must confirm it before the phone gets a session of the TV's profile.
//
// Everything lives in memory: a restart drops open codes and requests, and the person simply asks again. The code
// is a credential: nothing here logs it, and it is never part of an error.
package tvpair

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Lifetimes and limits.
const (
	// CodeTTL is how long a shown code can be sent.
	CodeTTL = 5 * time.Minute
	// RequestTTL is how long a pending request waits for the TV's answer, and a confirmed one for the phone.
	RequestTTL = 3 * time.Minute
	// MaxWrongCodes wrong codes from one source within FailWindow lock that source for FailWindow; the code on the
	// TV's screen stays valid for everybody else (M-07).
	MaxWrongCodes = 8
	FailWindow    = 5 * time.Minute
	// MaxWrongAll wrong codes from all sources together within FailWindow drop the shown code (a guesser with many
	// addresses): the TV shows a new one.
	MaxWrongAll = 40
	// MaxNewCodes new codes per minute (the TV's own route; a stuck plugin must not spin).
	MaxNewCodes = 6
	// MaxPending open requests at one time.
	MaxPending = 5
	codeLen    = 8
	// alphabet has no 0/O, 1/I/L: the code is typed from a TV screen.
	alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

// Errors. Wrong, expired and used codes are the same error on purpose: nothing tells a guesser which it was.
var (
	ErrWrongCode   = errors.New("tvpair: wrong or expired code")
	ErrLocked      = errors.New("tvpair: too many wrong codes, wait")
	ErrRateLimited = errors.New("tvpair: too many codes asked for")
	ErrTooMany     = errors.New("tvpair: too many open requests")
	ErrNotFound    = errors.New("tvpair: no such request")
	ErrNotPending  = errors.New("tvpair: the request is not waiting for an answer")
)

// State of a request, as the phone sees it.
type State string

const (
	Pending   State = "pending"
	Confirmed State = "confirmed"
	Denied    State = "denied"
	Expired   State = "expired"
)

// Code is a freshly made code.
type Code struct {
	// Attempt names this one showing of a code. The TV's polling, its answer and its QR picture carry the attempt,
	// never the code, so a new dialog cannot answer for an older one and the code stays out of a URL query.
	Attempt string
	// Value is the code as typed or put in the QR address: letters and digits only.
	Value string
	// Display is the same in groups of four for the screen.
	Display   string
	ExpiresAt time.Time
}

// Request is a phone that sent a valid code and waits for the TV.
type Request struct {
	ID      string
	Name    string // what the phone calls itself (optional, shortened, plain text)
	Created time.Time
	attempt string
	state   State
	secret  string // known to the phone only
	until   time.Time
	bound   Binding
}

// Binding is what the TV's yes was given for: the profile it would sign the phone in as and how that profile
// asked for its PIN at that moment (M-05). A change of either before the phone picks up its session voids the yes.
type Binding struct {
	Profile int64
	PinHash string
	// Trusted: the TV signs this profile in without a PIN (it has none, or the TV may sign in on its own).
	Trusted bool
}

// Snapshot is what the phone's poll sees of its request.
type Snapshot struct {
	State State
	Bound Binding
}

// Manager holds the open code and the requests.
type Manager struct {
	mu      sync.Mutex
	now     func() time.Time
	read    func([]byte) (int, error)
	code    string
	attempt string
	until   time.Time
	reqs    map[string]*Request
	fails   []time.Time // wrong codes of all sources
	bySrc   map[string][]time.Time
	gens    []time.Time
	// locked: after too many wrong codes a source is refused before the time given for it.
	locked map[string]time.Time
}

// New makes a manager; now may be nil.
func New(now func() time.Time) *Manager {
	if now == nil {
		now = time.Now
	}
	return &Manager{now: now, read: rand.Read, reqs: map[string]*Request{}, bySrc: map[string][]time.Time{}, locked: map[string]time.Time{}}
}

func (m *Manager) random(n int) []byte {
	b := make([]byte, n)
	if _, err := m.read(b); err != nil {
		panic("tvpair: no randomness: " + err.Error())
	}
	return b
}

// prune forgets what is over. Call with the lock held.
func (m *Manager) prune() {
	now := m.now()
	if m.code != "" && !now.Before(m.until) {
		m.code = ""
	}
	for id, r := range m.reqs {
		if !now.Before(r.until) {
			if r.state == Pending || r.state == Confirmed {
				r.state = Expired
			}
			// An answered or expired request stays one more TTL so the phone's last poll still gets its answer.
			if now.After(r.until.Add(RequestTTL)) {
				delete(m.reqs, id)
			}
		}
	}
	m.fails = within(m.fails, now, FailWindow)
	for src, ts := range m.bySrc {
		if ts = within(ts, now, FailWindow); len(ts) == 0 {
			delete(m.bySrc, src)
		} else {
			m.bySrc[src] = ts
		}
	}
	for src, until := range m.locked {
		if !now.Before(until) {
			delete(m.locked, src)
		}
	}
	m.gens = within(m.gens, now, time.Minute)
}

func within(ts []time.Time, now time.Time, d time.Duration) []time.Time {
	out := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < d {
			out = append(out, t)
		}
	}
	return out
}

// NewCode makes a code and drops the one before it, together with the requests still waiting on it: a new
// showing starts clean (M-04).
func (m *Manager) NewCode() (Code, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	if len(m.gens) >= MaxNewCodes {
		return Code{}, ErrRateLimited
	}
	m.gens = append(m.gens, m.now())
	b := m.random(codeLen)
	var sb strings.Builder
	for _, x := range b {
		sb.WriteByte(alphabet[int(x)%len(alphabet)])
	}
	m.cancel()
	m.code = sb.String()
	m.attempt = hex.EncodeToString(m.random(8))
	m.until = m.now().Add(CodeTTL)
	return Code{Attempt: m.attempt, Value: m.code, Display: m.code[:4] + "-" + m.code[4:], ExpiresAt: m.until}, nil
}

// cancel drops the shown code and ends every request still waiting for the TV. Call with the lock held.
func (m *Manager) cancel() {
	for _, r := range m.reqs { // a code is used up when claimed, so the open attempt is not the one a request came in on
		if r.state == Pending {
			r.state = Expired
		}
	}
	m.code, m.attempt = "", ""
}

// Cancel ends an attempt: the TV's dialog was closed or replaced. An older attempt is left alone.
func (m *Manager) Cancel(attempt string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if attempt == "" {
		return
	}
	for _, r := range m.reqs {
		if r.attempt == attempt && r.state == Pending {
			r.state = Expired
		}
	}
	if m.attempt == attempt {
		m.code, m.attempt = "", ""
	}
}

// CodeOf is the code of a showing that is still open, for the server-side encoding of its QR picture.
func (m *Manager) CodeOf(attempt string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	if attempt == "" || m.code == "" || subtle.ConstantTimeCompare([]byte(attempt), []byte(m.attempt)) != 1 {
		return "", false
	}
	return m.code, true
}

// Normalize makes what a person typed comparable: upper case, no spaces or dashes.
func Normalize(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsSpace(r) || r == '-' {
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// Claim takes a code from a phone; `source` tells the phones apart for the throttling of wrong codes (its network
// address). A right code is used up at once. The secret goes to that phone only and proves later polls come from it.
func (m *Manager) Claim(source, code, name string) (id, secret string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	now := m.now()
	if now.Before(m.locked[source]) {
		return "", "", ErrLocked
	}
	code = Normalize(code)
	if m.code == "" || len(code) != len(m.code) || subtle.ConstantTimeCompare([]byte(code), []byte(m.code)) != 1 {
		m.fails = append(m.fails, now)
		m.bySrc[source] = append(m.bySrc[source], now)
		if len(m.bySrc[source]) >= MaxWrongCodes { // this phone is guessing; the shown code stays for the others
			m.locked[source] = now.Add(FailWindow)
			delete(m.bySrc, source)
			return "", "", ErrLocked
		}
		if len(m.fails) >= MaxWrongAll { // somebody guesses from many addresses: the shown code is gone
			m.code, m.attempt = "", "" // requests already waiting stay
			m.fails = nil
		}
		return "", "", ErrWrongCode
	}
	open := 0
	for _, r := range m.reqs {
		if r.state == Pending {
			open++
		}
	}
	if open >= MaxPending {
		return "", "", ErrTooMany
	}
	attempt := m.attempt
	m.code, m.attempt = "", ""
	r := &Request{attempt: attempt, ID: hex.EncodeToString(m.random(8)), Name: cleanName(name), Created: now, state: Pending,
		secret: hex.EncodeToString(m.random(16)), until: now.Add(RequestTTL)}
	m.reqs[r.ID] = r
	return r.ID, r.secret, nil
}

func cleanName(s string) string {
	var sb strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			continue
		}
		if n >= 40 {
			break
		}
		sb.WriteRune(r)
		n++
	}
	return strings.TrimSpace(sb.String())
}

// Waiting are the requests of one attempt the TV has to answer, oldest first.
func (m *Manager) Waiting(attempt string) []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	var out []Request
	for _, r := range m.reqs {
		if r.state == Pending && attempt != "" && r.attempt == attempt {
			out = append(out, Request{ID: r.ID, Name: r.Name, Created: r.Created})
		}
	}
	for i := 1; i < len(out); i++ { // tiny list
		for j := i; j > 0 && out[j].Created.Before(out[j-1].Created); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func (m *Manager) answer(id, attempt string, to State, b Binding) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	r, ok := m.reqs[id]
	if !ok {
		return ErrNotFound
	}
	if attempt == "" || r.attempt != attempt { // another dialog's request is not this one's to answer
		return ErrNotFound
	}
	if r.state != Pending {
		return ErrNotPending
	}
	r.state = to
	r.bound = b
	r.until = m.now().Add(RequestTTL) // the phone has this long to pick it up
	return nil
}

// Confirm is the TV's yes for one request of one attempt, bound to what it was given for. Deny is its no.
func (m *Manager) Confirm(id, attempt string, b Binding) error {
	return m.answer(id, attempt, Confirmed, b)
}
func (m *Manager) Deny(id, attempt string) error { return m.answer(id, attempt, Denied, Binding{}) }

// Status is what the phone asks, with its secret. An unknown id and a wrong secret are the same error.
func (m *Manager) Status(id, secret string) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	r, ok := m.reqs[id]
	if !ok || subtle.ConstantTimeCompare([]byte(secret), []byte(r.secret)) != 1 {
		return Snapshot{}, ErrNotFound
	}
	return Snapshot{State: r.state, Bound: r.bound}, nil
}

// Consume ends a confirmed request: the phone got its session, nobody gets a second one.
func (m *Manager) Consume(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.reqs, id)
}
