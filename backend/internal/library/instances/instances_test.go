package instances

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/plexdriver"
	"github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// net is a little network: which server answers at which address.
type net struct {
	library.Driver
	kind string
	mu   sync.Mutex
	at   map[string]string // address -> server id; missing = unreachable
	asks []string
	name string // when set, the server's own name (a rename)
}

func (n *net) Kind() string { return n.kind }
func (n *net) Caps() library.Caps {
	return library.Caps{Dialect: n.kind, MultiAddress: n.kind == "plex"}
}
func (n *net) set(addr, id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if id == "" {
		delete(n.at, addr)
	} else {
		n.at[addr] = id
	}
}
func (n *net) Identify(_ context.Context, c library.Conn) (library.Identity, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asks = append(n.asks, c.URL)
	id, ok := n.at[c.URL]
	if !ok {
		return library.Identity{}, library.ErrUnreachable
	}
	name := "Name of " + id
	if n.name != "" {
		name = n.name
	}
	return library.Identity{ServerID: id, Name: name, Dialect: n.kind}, nil
}

type static struct {
	mu   sync.Mutex
	cfgs []Config
}

func (s *static) Configs(context.Context) ([]Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Config(nil), s.cfgs...), nil
}
func (s *static) set(c ...Config) { s.mu.Lock(); s.cfgs = c; s.mu.Unlock() }

func setup(t *testing.T) (*Registry, *static, *net) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	n := &net{kind: "plex", at: map[string]string{}}
	src := &static{}
	r := New(st.DB(), src, n)
	now := time.Unix(1_700_000_000, 0)
	r.Now = func() time.Time { return now }
	return r, src, n
}

func plexCfg(addrs ...string) Config {
	return Config{Slot: "plex", Kind: "plex", Addresses: addrs, Secret: "k"}
}

func TestIdentifyBindsTheSlotToTheServerNotTheAddress(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://a", "ABC123")
	src.set(plexCfg("http://a"))

	l, _ := r.List(ctx)
	if len(l) != 1 || !l[0].Pending || l[0].ID != "" {
		t.Fatalf("before the first answer the instance is pending: %+v", l)
	}
	in, err := r.Identify(ctx, "plex")
	if err != nil || in.ID != "plex-abc123" || in.Pending || in.Name != "Name of ABC123" || !in.Online {
		t.Fatalf("%+v %v", in, err)
	}
	// The binding survives without the server: offline after a restart still
	// has an id and a name.
	n.set("http://a", "")
	r2 := New(r.DB, src, n)
	l, _ = r2.List(ctx)
	if l[0].ID != "plex-abc123" || l[0].Name != "Name of ABC123" || l[0].Online {
		t.Fatalf("%+v", l[0])
	}

	// An address change keeps the id.
	n.set("http://new", "ABC123")
	src.set(plexCfg("http://new"))
	in, err = r.Identify(ctx, "plex")
	if err != nil || in.ID != "plex-abc123" {
		t.Fatalf("%+v %v", in, err)
	}
}

func TestSameServerTwiceIsOneInstanceWithTwoAddresses(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://lan", "M1")
	n.set("https://public", "M1")
	src.set(plexCfg("http://lan", "https://public"))
	in, err := r.Identify(ctx, "plex")
	if err != nil {
		t.Fatal(err)
	}
	l, _ := r.List(ctx)
	if len(l) != 1 || l[0].ID != in.ID || len(l[0].Addresses) != 2 || in.Active != "http://lan" {
		t.Fatalf("%+v", l)
	}
	var rows int
	r.DB.QueryRow(`SELECT COUNT(*) FROM library_slot`).Scan(&rows)
	if rows != 1 {
		t.Fatalf("one binding, got %d", rows)
	}
}

func TestADifferentServerBehindTheSlotRebindsAndKeepsTheOldIndex(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	var got []Rebind
	r.OnRebind = func(b Rebind) { got = append(got, b) }
	n.set("http://a", "OLD")
	src.set(plexCfg("http://a"))
	if _, err := r.Identify(ctx, "plex"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatal("the first binding is not a rebinding")
	}
	r.DB.Exec(`INSERT INTO library_item (instance_id, item_id, section_id, kind, title, norm_title, sort_title) VALUES ('plex-old','1','s','film','T','t','t')`)

	n.set("http://a", "NEW")
	in, err := r.Identify(ctx, "plex")
	if err != nil || in.ID != "plex-new" {
		t.Fatalf("%+v %v", in, err)
	}
	if len(got) != 1 || got[0] != (Rebind{"plex", "plex-old", "plex-new"}) {
		t.Fatalf("%+v", got)
	}
	var items int
	r.DB.QueryRow(`SELECT COUNT(*) FROM library_item WHERE instance_id = 'plex-old'`).Scan(&items)
	if items != 1 {
		t.Fatal("the old server's rows must stay")
	}
	// Going back finds the old data's id again.
	n.set("http://a", "OLD")
	in, _ = r.Identify(ctx, "plex")
	if in.ID != "plex-old" || len(got) != 2 {
		t.Fatalf("%+v %+v", in, got)
	}
}

func TestAFallbackThatIsAnotherServerIsNotUsed(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://a", "S1")
	src.set(plexCfg("http://a", "http://b"))
	r.Identify(ctx, "plex")

	n.set("http://a", "") // main address down, the fallback is someone else
	n.set("http://b", "OTHER")
	in, err := r.Identify(ctx, "plex")
	if !errors.Is(err, library.ErrUnreachable) || in.ID != "plex-s1" || in.Online || in.Err != "unreachable" {
		t.Fatalf("%+v %v", in, err)
	}
	if b, _ := r.Bound(ctx, "plex"); b != "plex-s1" {
		t.Fatalf("the slot must not move to a fallback: %s", b)
	}
	if _, ok := r.Failover(ctx, "plex"); ok {
		t.Fatal("failover must not accept another server")
	}

	n.set("http://b", "S1") // the same server at the fallback
	in, err = r.Identify(ctx, "plex")
	if err != nil || in.Active != "http://b" || in.ID != "plex-s1" || !in.Online {
		t.Fatalf("%+v %v", in, err)
	}
	// The main address is taken back as soon as it answers.
	n.set("http://a", "S1")
	in, _ = r.Identify(ctx, "plex")
	if in.Active != "http://a" {
		t.Fatalf("%+v", in)
	}
}

func TestShellOnlyOfflineForUnreachableAndUnauthorizedWithBackoff(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://a", "S1")
	src.set(plexCfg("http://a"))
	now := time.Unix(1_700_000_000, 0)
	r.Now = func() time.Time { return now }
	r.Identify(ctx, "plex")

	r.Note("plex", library.ErrBadAnswer)
	if in, _ := r.Get(ctx, "plex"); !in.Online || !r.WorthTrying("plex") {
		t.Fatal("an unreadable answer is not offline")
	}
	r.Note("plex", library.ErrNotFound)
	if !r.WorthTrying("plex") {
		t.Fatal("not found is not offline")
	}
	r.Note("plex", library.ErrUnauthorized)
	in, _ := r.Get(ctx, "plex")
	if in.Online || in.Err != "unauthorized" || r.WorthTrying("plex") {
		t.Fatalf("%+v", in)
	}
	now = now.Add(Backoff + time.Second)
	if !r.WorthTrying("plex") {
		t.Fatal("after the backoff the server is asked again")
	}
	r.Note("plex", library.ErrUnreachable)
	if in, _ := r.Get(ctx, "plex"); in.Err != "unreachable" {
		t.Fatalf("%+v", in)
	}
	r.Note("plex", nil)
	if in, _ := r.Get(ctx, "plex"); !in.Online || in.Err != "" {
		t.Fatalf("%+v", in)
	}
}

func TestFailoverIsAPolicyOfTheCapability(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://a", "S1")
	n.set("http://b", "S1")
	src.set(plexCfg("http://a", "http://b"))
	r.Identify(ctx, "plex")
	n.set("http://a", "")
	a, ok := r.Failover(ctx, "plex")
	if !ok || a != "http://b" {
		t.Fatalf("%q %v", a, ok)
	}
	if in, _ := r.Get(ctx, "plex"); in.Active != "http://b" {
		t.Fatalf("%+v", in)
	}

	// A driver without the capability never fails over.
	n.kind = "jellyfin"
	n.set("http://j1", "J")
	n.set("http://j2", "J")
	src.set(Config{Slot: "jellyfin", Kind: "jellyfin", Addresses: []string{"http://j1", "http://j2"}, Secret: "k"})
	r.Drivers["jellyfin"] = n
	r.Identify(ctx, "jellyfin")
	n.set("http://j1", "")
	if _, ok := r.Failover(ctx, "jellyfin"); ok {
		t.Fatal("no MultiAddress, no failover")
	}
}

func TestUnconfiguredSlotsAreNotInstances(t *testing.T) {
	r, src, _ := setup(t)
	src.set(Config{Slot: "plex", Kind: "plex"}, Config{Slot: "jellyfin", Kind: "jellyfin", Addresses: []string{"http://x"}})
	if l, _ := r.List(context.Background()); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if _, err := r.Identify(context.Background(), "plex"); !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestByIDAndRealPlexDriverOnTheMock(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src := &static{}
	src.set(Config{Slot: "plex", Kind: "plex", Addresses: []string{mock.URL}, Secret: mock.Token})
	r := New(st.DB(), src, plexdriver.New(mock.New()))
	in, err := r.Identify(context.Background(), "plex")
	if err != nil || in.ID == "" || !in.Caps.SignInByCode || !in.Caps.ServerLink {
		t.Fatalf("%+v %v", in, err)
	}
	got, ok, _ := r.ByID(context.Background(), in.ID)
	if !ok || got.Slot != "plex" {
		t.Fatalf("%+v", got)
	}
	if _, ok, _ := r.ByID(context.Background(), ""); ok {
		t.Fatal("an empty id matches nothing")
	}
	if _, ok, _ := r.ByID(context.Background(), "plex-other"); ok {
		t.Fatal("unknown id")
	}
}

// U9: a renamed server shows its new name the next time it is identified,
// in the list as well as after a restart.
func TestARenamedServerKeepsNoOldName(t *testing.T) {
	r, src, n := setup(t)
	ctx := context.Background()
	n.set("http://a", "ABC123")
	src.set(plexCfg("http://a"))
	if in, _ := r.Identify(ctx, "plex"); in.Name != "Name of ABC123" {
		t.Fatalf("%+v", in)
	}
	n.mu.Lock()
	n.name = "Cellar"
	n.mu.Unlock()
	if in, _ := r.Identify(ctx, "plex"); in.Name != "Cellar" {
		t.Fatalf("after the rename: %+v", in)
	}
	l, _ := New(r.DB, src, n).List(ctx)
	if l[0].Name != "Cellar" {
		t.Fatalf("a restarted registry lists %q", l[0].Name)
	}
}
