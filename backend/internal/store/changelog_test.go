package store

import (
	"context"
	"testing"
	"time"
)

func TestChangesOf_ByActionAndAge(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for _, a := range []string{"media.batchRename", "timer.create", "media.batchRename.undo"} {
		if err := s.AppendChange(ctx, ChangeEntry{Action: a, Summary: a}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ChangesOf(ctx, time.Now().Add(-time.Hour), 10, "media.batchRename", "media.batchRename.undo")
	if err != nil || len(got) != 2 || got[0].Action != "media.batchRename.undo" {
		t.Fatalf("newest first, only the asked actions: %+v %v", got, err)
	}
	if got, _ := s.ChangesOf(ctx, time.Now().Add(time.Hour), 10, "media.batchRename"); len(got) != 0 {
		t.Errorf("older than since: %+v", got)
	}
}
