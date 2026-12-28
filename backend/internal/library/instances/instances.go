// Package instances is the library hub's view of its servers: which media
// servers there are, which stable id each one has, whether it is online, and
// which of its addresses is in use (docs/LIBRARY_MODEL.md, "Instances and
// migration").
//
// Until the credentials get their own table (stage 3) the servers still come
// from the legacy settings keys plex.* and jellyfin.*; each of those is a
// *slot*. An instance is identified by its server's own id, never by its
// address: Identify names the server, the slot is bound to "<kind>-<server
// id>" in library_slot, and a slot that later answers with another server is
// rebound while the old server's index rows stay (the data returns if the
// person goes back).
//
// The shell around a driver — online state, the one-minute backoff, failover
// between addresses — is written once here; the drivers only talk HTTP, and
// anything specific to one kind is a capability (library.Caps).
package instances

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

// Backoff: after a failed request, reads go straight to the index for this
// long instead of waiting for the server each time.
const Backoff = time.Minute

// Config is what the settings say about one slot.
type Config struct {
	Slot string // "plex" | "jellyfin"
	Kind string // the driver kind
	// Addresses: the main address first, then the fallbacks.
	Addresses []string
	Secret    string
	UserID    string
	Dialect   string          // "jellyfin" | "emby" when the settings say so
	Libraries map[string]bool // nil: every film and series library
	PlayOnBox bool
}

// Configured: there is an address and a key.
func (c Config) Configured() bool { return len(c.Addresses) > 0 && c.Secret != "" }

// Source reads the configured slots.
type Source interface {
	Configs(ctx context.Context) ([]Config, error)
}

// Instance is one media server as the hub sees it.
type Instance struct {
	// ID is "<kind>-<server id>"; empty (Pending) until the slot has been
	// bound by a successful Identify.
	ID      string
	Pending bool
	Slot    string
	Kind    string
	Dialect string
	Name    string
	Caps    library.Caps

	Addresses []string
	// Active is the address in use (the main one unless a fallback took over).
	Active string

	Libraries map[string]bool
	PlayOnBox bool
	UserID    string

	Online bool
	// Err is the last failure: "", "unreachable" or "unauthorized".
	Err string
}

// Conn is what a driver call takes for this instance.
func (i Instance) Conn(secret string) library.Conn {
	return library.Conn{URL: i.Active, Secret: secret, UserID: i.UserID, Dialect: i.Dialect, Libraries: i.Libraries}
}

// Rebind says a slot changed servers.
type Rebind struct{ Slot, From, To string }

// Registry holds the instances and the shell state of each slot.
type Registry struct {
	DB      *sql.DB
	Source  Source
	Drivers map[string]library.Driver // by kind
	Now     func() time.Time
	Logger  *slog.Logger
	// OnRebind is called after a slot was bound to another server than
	// before (not for the first binding).
	OnRebind func(Rebind)

	mu     sync.Mutex
	shells map[string]*shell
}

type shell struct {
	lastTry time.Time
	lastErr error
	active  string
	probing bool
}

// New makes a registry; Now defaults to time.Now.
func New(db *sql.DB, src Source, drivers ...library.Driver) *Registry {
	r := &Registry{DB: db, Source: src, Drivers: map[string]library.Driver{}, Now: time.Now}
	for _, d := range drivers {
		r.Drivers[d.Kind()] = d
	}
	return r
}

func (r *Registry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Registry) shellOf(slot string) *shell {
	if r.shells == nil {
		r.shells = map[string]*shell{}
	}
	s := r.shells[slot]
	if s == nil {
		s = &shell{}
		r.shells[slot] = s
	}
	return s
}

type bound struct{ ID, Name, Dialect string }

func (r *Registry) bound(ctx context.Context, slot string) (bound, error) {
	var b bound
	err := r.DB.QueryRowContext(ctx, `SELECT instance_id, name, dialect FROM library_slot WHERE slot = ?`, slot).Scan(&b.ID, &b.Name, &b.Dialect)
	if errors.Is(err, sql.ErrNoRows) {
		return bound{}, nil
	}
	return b, err
}

// Bound is the instance id the slot is bound to ("" if never).
func (r *Registry) Bound(ctx context.Context, slot string) (string, error) {
	b, err := r.bound(ctx, slot)
	return b.ID, err
}

// bind stores the slot's server. It reports the id it replaced when the slot
// pointed at another server before.
func (r *Registry) bind(ctx context.Context, slot string, b bound) (replaced string, err error) {
	old, err := r.bound(ctx, slot)
	if err != nil {
		return "", err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO library_slot (slot, instance_id, name, dialect, bound_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (slot) DO UPDATE SET instance_id = excluded.instance_id, name = excluded.name, dialect = excluded.dialect,
			bound_at = CASE WHEN library_slot.instance_id = excluded.instance_id THEN library_slot.bound_at ELSE excluded.bound_at END`,
		slot, b.ID, b.Name, b.Dialect, r.now().Unix())
	if err != nil {
		return "", err
	}
	if old.ID != "" && old.ID != b.ID {
		return old.ID, nil
	}
	return "", nil
}

func (r *Registry) driver(kind string) (library.Driver, error) {
	d := r.Drivers[kind]
	if d == nil {
		return nil, errors.New("instances: no driver for " + kind)
	}
	return d, nil
}

func (r *Registry) build(c Config, b bound) Instance {
	inst := Instance{
		ID: b.ID, Pending: b.ID == "", Slot: c.Slot, Kind: c.Kind, Name: b.Name,
		Addresses: append([]string(nil), c.Addresses...),
		Libraries: c.Libraries, PlayOnBox: c.PlayOnBox, UserID: c.UserID,
	}
	if d := r.Drivers[c.Kind]; d != nil {
		inst.Caps = d.Caps()
	}
	inst.Dialect = inst.Caps.Dialect
	if b.Dialect != "" {
		inst.Dialect = b.Dialect
	}
	if c.Dialect != "" {
		inst.Dialect = c.Dialect
	}
	if inst.Name == "" {
		inst.Name = strings.ToUpper(inst.Kind[:1]) + inst.Kind[1:]
	}
	r.mu.Lock()
	s := r.shellOf(c.Slot)
	inst.Active = c.Addresses[0]
	for _, a := range c.Addresses {
		if a == s.active {
			inst.Active = a
		}
	}
	inst.Online = !s.lastTry.IsZero() && s.lastErr == nil
	switch {
	case s.lastErr == nil:
	case errors.Is(s.lastErr, library.ErrUnauthorized):
		inst.Err = "unauthorized"
	default:
		inst.Err = "unreachable"
	}
	r.mu.Unlock()
	return inst
}

// List builds the instance list from the settings and the slot table. It
// asks no server. A slot without address or key is not an instance.
func (r *Registry) List(ctx context.Context) ([]Instance, error) {
	cfgs, err := r.Source.Configs(ctx)
	if err != nil {
		return nil, err
	}
	var out []Instance
	for _, c := range cfgs {
		if !c.Configured() {
			continue
		}
		b, err := r.bound(ctx, c.Slot)
		if err != nil {
			return nil, err
		}
		// The same server twice (two slots that answered with one id) is
		// one instance; the first row keeps it.
		dup := false
		for _, o := range out {
			if b.ID != "" && o.ID == b.ID {
				dup = true
			}
		}
		if !dup {
			out = append(out, r.build(c, b))
		}
	}
	return out, nil
}

func (r *Registry) config(ctx context.Context, slot string) (Config, error) {
	cfgs, err := r.Source.Configs(ctx)
	if err != nil {
		return Config{}, err
	}
	for _, c := range cfgs {
		if c.Slot == slot && c.Configured() {
			return c, nil
		}
	}
	return Config{}, library.ErrNotFound
}

// Get is one instance by slot, without asking a server.
func (r *Registry) Get(ctx context.Context, slot string) (Instance, error) {
	c, err := r.config(ctx, slot)
	if err != nil {
		return Instance{}, err
	}
	b, err := r.bound(ctx, slot)
	if err != nil {
		return Instance{}, err
	}
	return r.build(c, b), nil
}

// ByID finds the instance with this id among the configured slots.
func (r *Registry) ByID(ctx context.Context, id string) (Instance, bool, error) {
	list, err := r.List(ctx)
	if err != nil {
		return Instance{}, false, err
	}
	for _, i := range list {
		if i.ID == id && id != "" {
			return i, true, nil
		}
	}
	return Instance{}, false, nil
}

// Identify asks the slot's server who it is and binds the slot.
//
// The main address decides: when it answers with a server other than the one
// the slot was bound to, the settings point somewhere else now and the slot
// is rebound. A fallback address only counts when the same server answers
// there — one that is another server is ignored, as today. Addresses that
// answer with the same id are one instance with several addresses, not two.
// The address that answered becomes the one in use, so the main address is
// taken back as soon as it answers again.
func (r *Registry) Identify(ctx context.Context, slot string) (Instance, error) {
	c, err := r.config(ctx, slot)
	if err != nil {
		return Instance{}, err
	}
	d, err := r.driver(c.Kind)
	if err != nil {
		return Instance{}, err
	}
	old, err := r.bound(ctx, slot)
	if err != nil {
		return Instance{}, err
	}
	var firstErr error
	for i, addr := range c.Addresses {
		ictx, cancel := context.WithTimeout(ctx, 10*time.Second)
		id, ierr := d.Identify(ictx, library.Conn{URL: addr, Secret: c.Secret, UserID: c.UserID, Dialect: c.Dialect})
		cancel()
		if ierr != nil {
			if firstErr == nil {
				firstErr = ierr
			}
			continue
		}
		iid := library.InstanceID(c.Kind, id.ServerID)
		if iid == "" {
			if firstErr == nil {
				firstErr = library.ErrBadAnswer
			}
			continue
		}
		if old.ID != "" && iid != old.ID && i > 0 {
			continue // a fallback that is another server
		}
		nb := bound{ID: iid, Name: id.Name, Dialect: id.Dialect}
		if nb.Name == "" && iid == old.ID {
			nb.Name = old.Name
		}
		if c.Kind == "plex" {
			nb.Dialect = ""
		}
		replaced, err := r.bind(ctx, slot, nb)
		if err != nil {
			return Instance{}, err
		}
		r.mu.Lock()
		s := r.shellOf(slot)
		s.active, s.lastErr, s.lastTry = addr, nil, r.now()
		r.mu.Unlock()
		if replaced != "" {
			if r.Logger != nil {
				r.Logger.Info("library: slot rebound", "slot", slot, "from", replaced, "to", iid)
			}
			if r.OnRebind != nil {
				r.OnRebind(Rebind{Slot: slot, From: replaced, To: iid})
			}
		}
		return r.build(c, nb), nil
	}
	if firstErr == nil {
		firstErr = library.ErrUnreachable // every answer was another server
	}
	r.Note(slot, firstErr)
	return r.build(c, old), firstErr
}

// Note records how the last request to the slot's server went. Only "no
// connection" and "key refused" mean offline: any other failure came from a
// server that is there, and taking it for offline would send every read to
// the index for a minute.
func (r *Registry) Note(slot string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.shellOf(slot)
	s.lastTry = r.now()
	if err != nil && !library.Offline(err) {
		if !errors.Is(err, library.ErrNotFound) && r.Logger != nil {
			r.Logger.Warn("library: answer not usable", "slot", slot, "err", err)
		}
		err = nil
	}
	s.lastErr = err
}

// WorthTrying reports whether to ask the server now, or answer from the
// index because it just failed.
func (r *Registry) WorthTrying(slot string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.shellOf(slot)
	return s.lastErr == nil || r.now().Sub(s.lastTry) > Backoff
}

// Failover looks for an address the same server answers at when the one in
// use does not. It is a policy of the hub, not of a kind: it applies to any
// driver with Caps.MultiAddress and more than one address. It returns the
// address now in use.
func (r *Registry) Failover(ctx context.Context, slot string) (string, bool) {
	c, err := r.config(ctx, slot)
	if err != nil || len(c.Addresses) < 2 {
		return "", false
	}
	d, err := r.driver(c.Kind)
	if err != nil || !d.Caps().MultiAddress {
		return "", false
	}
	b, err := r.bound(ctx, slot)
	if err != nil {
		return "", false
	}
	r.mu.Lock()
	cur := r.shellOf(slot).active
	r.mu.Unlock()
	if cur == "" {
		cur = c.Addresses[0]
	}
	for _, a := range c.Addresses {
		if a == cur {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		id, err := d.Identify(pctx, library.Conn{URL: a, Secret: c.Secret, UserID: c.UserID, Dialect: c.Dialect})
		cancel()
		if err != nil || (b.ID != "" && library.InstanceID(c.Kind, id.ServerID) != b.ID) {
			continue
		}
		r.mu.Lock()
		s := r.shellOf(slot)
		s.active, s.lastErr, s.lastTry = a, nil, time.Time{}
		r.mu.Unlock()
		if r.Logger != nil {
			r.Logger.Info("library: switched address", "slot", slot, "from", cur, "to", a)
		}
		return a, true
	}
	return "", false
}

// FailoverSoon runs Failover in the background, once at a time per slot; the
// read that found the server unreachable answers from the index meanwhile.
func (r *Registry) FailoverSoon(slot string) {
	r.mu.Lock()
	s := r.shellOf(slot)
	if s.probing {
		r.mu.Unlock()
		return
	}
	s.probing = true
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			s.probing = false
			r.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r.Failover(ctx, slot)
	}()
}

// Secret is the slot's key, for the one place that builds a library.Conn.
func (r *Registry) Secret(ctx context.Context, slot string) (string, error) {
	c, err := r.config(ctx, slot)
	return c.Secret, err
}
