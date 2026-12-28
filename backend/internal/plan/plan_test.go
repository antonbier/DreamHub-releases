package plan

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func setup(t *testing.T) (*Service, *store.Store, store.User, *time.Time) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, _ := st.EnsureDefaultUser(context.Background())
	now := time.Date(2026, 9, 23, 18, 0, 0, 0, time.UTC)
	return NewService(st, func() time.Time { return now }), st, u, &now
}

func draft(executed *int, fp string, current *string) Draft {
	return Draft{
		Action: "test.change", Summary: "did it",
		Fingerprint: fp,
		Current:     func(context.Context) (string, error) { return *current, nil },
		Execute:     func(context.Context) error { *executed++; return nil },
	}
}

func TestApply_OnceAndLogged(t *testing.T) {
	s, st, u, _ := setup(t)
	ctx := context.Background()
	n, cur := 0, "v1"
	p := s.Create(context.Background(), u, draft(&n, "v1", &cur))

	if _, err := s.Apply(ctx, u, p.ID); err != nil || n != 1 {
		t.Fatalf("expected one execution, got %d (%v)", n, err)
	}
	if _, err := s.Apply(ctx, u, p.ID); !errors.Is(err, ErrNotFound) || n != 1 {
		t.Fatalf("second apply must fail with ErrNotFound and not execute, got %v, %d executions", err, n)
	}
	changes, _ := st.Changes(ctx, 1)
	if len(changes) != 1 || changes[0].Action != "test.change" {
		t.Errorf("applied plan must be logged, got %+v", changes)
	}
}

func TestApply_Expired(t *testing.T) {
	s, _, u, now := setup(t)
	n, cur := 0, "v1"
	p := s.Create(context.Background(), u, draft(&n, "v1", &cur))
	*now = now.Add(TTL)
	if _, err := s.Apply(context.Background(), u, p.ID); !errors.Is(err, ErrNotFound) || n != 0 {
		t.Fatalf("expired plan must not execute, got %v", err)
	}
}

func TestApply_OtherUser(t *testing.T) {
	s, _, u, _ := setup(t)
	n, cur := 0, "v1"
	p := s.Create(context.Background(), u, draft(&n, "v1", &cur))
	other := store.User{ID: u.ID + 1, Role: store.RoleAdmin}
	if _, err := s.Apply(context.Background(), other, p.ID); !errors.Is(err, ErrNotOwner) || n != 0 {
		t.Fatalf("another user must not apply the plan, got %v", err)
	}
	if _, err := s.Apply(context.Background(), u, p.ID); err != nil {
		t.Fatalf("the owner must still be able to apply it: %v", err)
	}
}

func TestApply_Stale(t *testing.T) {
	s, st, u, _ := setup(t)
	n, cur := 0, "v1"
	p := s.Create(context.Background(), u, draft(&n, "v1", &cur))
	cur = "v2"
	if _, err := s.Apply(context.Background(), u, p.ID); !errors.Is(err, ErrStale) || n != 0 {
		t.Fatalf("stale plan must not execute, got %v", err)
	}
	if changes, _ := st.Changes(context.Background(), 1); len(changes) != 0 {
		t.Error("a stale plan must not be logged")
	}
}

func TestApply_ExecuteErrorNotLogged(t *testing.T) {
	s, st, u, _ := setup(t)
	d := Draft{Action: "x", Execute: func(context.Context) error { return errors.New("box said no") }}
	p := s.Create(context.Background(), u, d)
	if _, err := s.Apply(context.Background(), u, p.ID); err == nil {
		t.Fatal("expected the execution error")
	}
	if changes, _ := st.Changes(context.Background(), 1); len(changes) != 0 {
		t.Error("a failed change must not be logged as applied")
	}
}

func TestApply_RunsToTheEndWhenTheClientLeaves(t *testing.T) {
	s, _, u, _ := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	var sawCancel bool
	p := s.Create(context.Background(), u, Draft{Action: "test.change", Execute: func(ctx context.Context) error {
		cancel() // the phone locks its screen mid-change
		sawCancel = ctx.Err() != nil
		return nil
	}})
	if _, err := s.Apply(ctx, u, p.ID); err != nil {
		t.Fatal(err)
	}
	if sawCancel {
		t.Fatal("the change saw the client's cancellation")
	}
}

func TestApply_RefusesAfterThePermissionIsLost(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := NewService(st, nil)
	admin := store.User{ID: 1, Role: store.RoleAdmin}
	p := svc.Create(context.Background(), admin, Draft{Action: "x", Execute: func(context.Context) error { return nil }})
	viewer := admin
	viewer.Role = store.RoleUser
	if _, err := svc.Apply(context.Background(), viewer, p.ID); !errors.Is(err, ErrPermissionLost) {
		t.Fatalf("got %v, want ErrPermissionLost", err)
	}
}

func TestApplySource_ChangeLogSaysWhereItCameFrom(t *testing.T) {
	s, st, u, _ := setup(t)
	ctx := context.Background()
	n, cur := 0, "v1"
	p := s.Create(ctx, u, draft(&n, "v1", &cur))
	if _, err := s.ApplySource(ctx, u, p.ID, "rule:7"); err != nil || n != 1 {
		t.Fatalf("apply: %v (%d)", err, n)
	}
	changes, _ := st.Changes(ctx, 1)
	if len(changes) != 1 || !strings.Contains(string(changes[0].Detail), `"source":"rule:7"`) {
		t.Errorf("change log: %+v", changes)
	}
	// A person's apply carries no source, and the staleness check still holds.
	cur = "v1"
	p = s.Create(ctx, u, draft(&n, "v1", &cur))
	cur = "v2"
	if _, err := s.ApplySource(ctx, u, p.ID, "rule:7"); !errors.Is(err, ErrStale) {
		t.Errorf("a stale plan was applied for a rule: %v", err)
	}
}

// Plans that change the same resource of the same box are applied one after the
// other, state check included (review finding F-001, 2026-12-06): without it a
// failed change restoring its backup could undo one that succeeded meanwhile.
type order struct {
	mu  sync.Mutex
	log []string
}

func (o *order) add(s string) { o.mu.Lock(); o.log = append(o.log, s); o.mu.Unlock() }
func (o *order) get() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.log...)
}

func serialDraft(o *order, name, serialize string, hold, started chan struct{}) Draft {
	return Draft{
		Action: "test." + name, Summary: name, Serialize: serialize, Fingerprint: "v",
		Current: func(context.Context) (string, error) { o.add(name + ":check"); return "v", nil },
		Execute: func(context.Context) error {
			o.add(name + ":start")
			if started != nil {
				close(started)
			}
			if hold != nil {
				<-hold
			}
			o.add(name + ":end")
			return nil
		},
	}
}

func TestApply_SameResourceOnTheSameBoxRunsOneAfterTheOther(t *testing.T) {
	s, _, u, _ := setup(t)
	o := &order{}
	hold, started := make(chan struct{}), make(chan struct{})
	ctx := box.With(context.Background(), "b1")
	a := s.Create(ctx, u, serialDraft(o, "A", "channels", hold, started))
	b := s.Create(ctx, u, serialDraft(o, "B", "channels", nil, nil))

	done := make(chan error, 2)
	go func() { _, err := s.Apply(ctx, u, a.ID); done <- err }()
	<-started // A is inside its change
	// While A is parked, arrange for B's expiry check to announce that B
	// has consumed its preview. Neither goroutine depends on wall-clock time.
	at := s.now()
	consumed := make(chan struct{})
	s.now = func() time.Time { close(consumed); return at }
	go func() { _, err := s.Apply(ctx, u, b.ID); done <- err }()
	<-consumed
	close(hold)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(o.get(), " "); got != "A:check A:start A:end B:check B:start B:end" {
		t.Fatalf("B's state check and change must follow A's end, got %q", got)
	}
}

func TestApply_OtherBoxesAndUnorderedPlansDoNotWait(t *testing.T) {
	s, _, u, _ := setup(t)
	o := &order{}
	hold, started := make(chan struct{}), make(chan struct{})
	ctx1 := box.With(context.Background(), "b1")
	ctx2 := box.With(context.Background(), "b2")
	a := s.Create(ctx1, u, serialDraft(o, "A", "channels", hold, started))
	otherBox := s.Create(ctx2, u, serialDraft(o, "B", "channels", nil, nil))
	otherResource := s.Create(ctx1, u, serialDraft(o, "C", "timers", nil, nil))
	unordered := s.Create(ctx1, u, serialDraft(o, "D", "", nil, nil))

	done := make(chan error, 1)
	go func() { _, err := s.Apply(ctx1, u, a.ID); done <- err }()
	<-started
	defer func() {
		close(hold)
		if err := <-done; err != nil {
			t.Errorf("held plan: %v", err)
		}
	}()
	for _, id := range []string{otherBox.ID, otherResource.ID, unordered.ID} {
		if _, err := s.Apply(ctx1, u, id); err != nil {
			t.Fatal(err)
		}
	}
}
