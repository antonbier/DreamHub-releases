package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestNotifications_ReadIsPerProfile(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _ := st.EnsureDefaultUser(ctx)
	b, err := st.CreateUser(ctx, User{Name: "Second", Role: RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendNotification(ctx, "x", nil); err != nil {
		t.Fatal(err)
	}
	// Profiles that exist before an event see it as unread; reading it as one
	// profile leaves it unread for the other.
	_ = st.MarkNotificationsRead(ctx, a.ID)
	if n, _ := st.UnreadNotifications(ctx, a.ID); n != 0 {
		t.Errorf("first profile still has %d unread", n)
	}
	if n, _ := st.UnreadNotifications(ctx, b.ID); n != 1 {
		t.Errorf("second profile has %d unread, want 1", n)
	}
}

func TestNotifications_AnnouncedOnceAndPruned(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.AppendNotification(ctx, "dreamhub.updateAvailable", json.RawMessage(`{"version":"0.13.0"}`)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		version string
		want    bool
	}{{"0.13.0", true}, {"0.14.0", false}} {
		if got, err := s.HasNotification(ctx, "dreamhub.updateAvailable", "version", c.version); err != nil || got != c.want {
			t.Errorf("HasNotification(%s) = %v, %v", c.version, got, err)
		}
	}
	if got, _ := s.HasNotification(ctx, "recording.started", "version", "0.13.0"); got {
		t.Error("another key matched")
	}
	// Nothing is old enough yet; a later cutoff takes it.
	if n, err := s.PruneNotifications(ctx, time.Now().Add(-24*time.Hour)); err != nil || n != 0 {
		t.Fatalf("early prune: %d, %v", n, err)
	}
	if n, err := s.PruneNotifications(ctx, time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("prune: %d, %v", n, err)
	}
}
