package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The receiver has accepted the write, but reports a failure. The first
// caller cannot finish until the second confirmation reaches the plan service.
type delayedBouquetWrite struct {
	*mock.Client
	written chan struct{}
	release chan struct{}
}

func (b *delayedBouquetWrite) AddBouquet(ctx context.Context, name string, radio bool) error {
	if err := b.Client.AddBouquet(ctx, name, radio); err != nil {
		return err
	}
	if name == "First" {
		close(b.written)
		<-b.release
		return errors.New("receiver failed after writing the bouquet")
	}
	return nil
}

func TestChannelRollbackPreservesAnOverlappingEdit(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.EnsureDefaultUser(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx := box.With(httpx.WithUser(t.Context(), user), "one")
	b := &delayedBouquetWrite{mock.New(), make(chan struct{}), make(chan struct{})}
	// The second apply consumes its preview and consults the clock before
	// checking the box state. Release the failed write at that rendezvous.
	clock := func() time.Time { return time.Unix(100, 0) }
	h := &Channels{WC: b, Store: st, Plans: plan.NewService(st, func() time.Time { return clock() })}
	preview := func(name string) string {
		t.Helper()
		w := httptest.NewRecorder()
		body := strings.NewReader(`{"action":"create","kind":"tv","name":"` + name + `"}`)
		h.planBouquets(w, httptest.NewRequestWithContext(ctx, "POST", "/", body))
		var reply struct{ Plan plan.Plan }
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != 200 || reply.Plan.ID == "" {
			t.Fatalf("preview %s: %d %s", name, w.Code, w.Body)
		}
		return reply.Plan.ID
	}
	first, second := preview("First"), preview("Second")
	failed := make(chan error, 1)
	go func() { _, err := h.Plans.Apply(ctx, user, first); failed <- err }()
	<-b.written
	// At entry to the second apply the receiver still contains the partial
	// change. Checking its fingerprint before the restore would reject it.
	clock = func() time.Time { close(b.release); return time.Unix(100, 0) }
	_, secondErr := h.Plans.Apply(ctx, user, second)
	var failure *plan.Failure
	if err := <-failed; !errors.As(err, &failure) || failure.Code != CodeChannelsRestored || b.Restores != 1 {
		t.Fatalf("first apply: %v, restores %d", err, b.Restores)
	}
	if secondErr != nil {
		t.Fatalf("second apply: %v", secondErr)
	}
	list, err := h.allBouquets(ctx)
	if err != nil || hasBouquetNamed(list, "First (TV)") || !hasBouquetNamed(list, "Second (TV)") {
		t.Fatalf("after rollback and second apply: %v, %v", list, err)
	}
}
