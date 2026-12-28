package instances

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// TableSource reads the servers from the table library_instances (stage 3).
//
// The first Plex and the first Jellyfin / Emby server used to live in the
// settings keys plex.* and jellyfin.*. Each of those two *slots* is copied
// into a row once, the first time its keys are complete (library_import
// "instance:<slot>"). From then on the table is the truth, with one
// exception: a copied row keeps following its keys (Legacy) until it is
// edited or removed through the library routes, because the old settings
// panels still write them. The keys stay in the database, so a downgrade
// finds its settings.
type TableSource struct {
	Store *store.Store
	// Legacy reads the old keys (SettingsSource); nil: nothing to copy.
	Legacy Source
	Now    func() time.Time

	mu sync.Mutex
}

func (t *TableSource) now() int64 {
	if t.Now != nil {
		return t.Now().Unix()
	}
	return time.Now().Unix()
}

// NewSlot makes the key of a new row. It has no dash, so it can never be
// taken for an instance id ("<kind>-<server id>").
func NewSlot() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return "i" + hex.EncodeToString(b)
}

func rowFromConfig(c Config, old store.LibraryInstance) store.LibraryInstance {
	r := old
	r.Slot, r.Kind, r.Dialect, r.Secret, r.UserID, r.PlayOnBox = c.Slot, c.Kind, c.Dialect, c.Secret, c.UserID, c.PlayOnBox
	r.URL, r.FallbackURLs = "", nil
	if len(c.Addresses) > 0 {
		r.URL = c.Addresses[0]
		r.FallbackURLs = append([]string(nil), c.Addresses[1:]...)
	}
	r.Libraries = nil
	for id := range c.Libraries {
		r.Libraries = append(r.Libraries, id)
	}
	sort.Strings(r.Libraries)
	return r
}

// Rows are the servers as they are now: the copy of the legacy slots done,
// the keys of a still-following row applied. A following row whose keys are
// no longer complete comes back without address or key.
func (t *TableSource) Rows(ctx context.Context) ([]store.LibraryInstance, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var legacy []Config
	if t.Legacy != nil {
		var err error
		if legacy, err = t.Legacy.Configs(ctx); err != nil {
			return nil, err
		}
	}
	for _, c := range legacy {
		if !c.Configured() {
			continue
		}
		done, err := t.Store.LibraryImportDone(ctx, "instance:"+c.Slot)
		if err != nil {
			return nil, err
		}
		if done {
			continue
		}
		row := rowFromConfig(c, store.LibraryInstance{})
		row.Legacy = true
		if err := t.Store.PutLibraryInstance(ctx, row, t.now()); err != nil {
			return nil, err
		}
		if err := t.Store.MarkLibraryImport(ctx, "instance:"+c.Slot, t.now()); err != nil {
			return nil, err
		}
	}
	rows, err := t.Store.LibraryInstances(ctx)
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		if !r.Legacy {
			continue
		}
		for _, c := range legacy {
			if c.Slot == r.Slot {
				rows[i] = rowFromConfig(c, r)
			}
		}
	}
	return rows, nil
}

// Row is one server's row as it is now.
func (t *TableSource) Row(ctx context.Context, slot string) (store.LibraryInstance, bool, error) {
	rows, err := t.Rows(ctx)
	if err != nil {
		return store.LibraryInstance{}, false, err
	}
	for _, r := range rows {
		if r.Slot == slot {
			return r, true, nil
		}
	}
	return store.LibraryInstance{}, false, nil
}

// ConfigOf turns a row into what the registry works with.
func ConfigOf(r store.LibraryInstance) Config {
	c := Config{Slot: r.Slot, Kind: r.Kind, Secret: r.Secret, UserID: r.UserID, Dialect: r.Dialect, PlayOnBox: r.PlayOnBox}
	if u := strings.TrimRight(r.URL, "/"); u != "" {
		c.Addresses = []string{u}
		for _, f := range r.FallbackURLs {
			if f = strings.TrimRight(strings.TrimSpace(f), "/"); f != "" && !has(c.Addresses, f) {
				c.Addresses = append(c.Addresses, f)
			}
		}
	}
	for _, id := range r.Libraries {
		if c.Libraries == nil {
			c.Libraries = map[string]bool{}
		}
		c.Libraries[id] = true
	}
	return c
}

// Configs implements Source.
func (t *TableSource) Configs(ctx context.Context) ([]Config, error) {
	rows, err := t.Rows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Config, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConfigOf(r))
	}
	return out, nil
}

// Save writes a row (new when its slot is empty) and ends a legacy row's
// following of the keys. It returns the slot.
func (t *TableSource) Save(ctx context.Context, r store.LibraryInstance) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.Slot == "" {
		r.Slot = NewSlot()
	}
	r.Legacy = false
	if err := t.Store.PutLibraryInstance(ctx, r, t.now()); err != nil {
		return "", err
	}
	// A row of this slot exists now; the old keys are never copied over it.
	return r.Slot, t.Store.MarkLibraryImport(ctx, "instance:"+r.Slot, t.now())
}

// Remove deletes a row and its binding.
func (t *TableSource) Remove(ctx context.Context, slot string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Store.DeleteLibraryInstance(ctx, slot, t.now())
}
