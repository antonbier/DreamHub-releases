package store

import (
	"context"
	"testing"
	"time"
)

func TestCalls_FilterAndRetention(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	clock := time.Now().UTC()
	st.now = func() time.Time { return clock }

	add := func(token int64, at time.Time) {
		t.Helper()
		if err := st.AppendCall(ctx, Call{At: at, TokenID: token, TokenName: "t", Capability: "timers.list", Kind: "read", Result: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	add(1, clock.Add(-31*24*time.Hour))
	add(1, clock.Add(-time.Hour))
	add(2, clock)

	if all, _ := st.Calls(ctx, 0, 10); len(all) != 3 || all[0].TokenID != 2 {
		t.Fatalf("all: %+v", all)
	}
	if one, _ := st.Calls(ctx, 1, 10); len(one) != 2 {
		t.Fatalf("token 1: %+v", one)
	}
	if n, err := st.PruneCalls(ctx); err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if all, _ := st.Calls(ctx, 0, 10); len(all) != 2 {
		t.Fatalf("after prune: %+v", all)
	}
}

func TestCalls_RowCap(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now().UTC()
	st.now = func() time.Time { return now }
	if _, err := st.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO capability_calls (at, token_id, token_name, capability, kind, result, code, duration_ms)
		SELECT ?, 1, 't', 'timers.list', 'read', 'limited', '', 0 FROM n`, MaxCalls+25, now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if n, err := st.PruneCalls(ctx); err != nil || n != 25 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if all, _ := st.Calls(ctx, 0, MaxCalls+100); len(all) != MaxCalls {
		t.Fatalf("left %d", len(all))
	}
}
