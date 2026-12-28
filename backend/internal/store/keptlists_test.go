package store

import (
	"context"
	"testing"
	"time"
)

func TestKeptList_RoundTripAndReplace(t *testing.T) {
	st, _ := openTemp(t)
	ctx := context.Background()
	if _, _, ok, err := st.KeptList(ctx, "main", "vavooapi"); err != nil || ok {
		t.Fatalf("nothing kept yet: ok=%v err=%v", ok, err)
	}
	if st.HasKeptList(ctx, "main", "vavooapi") {
		t.Fatal("HasKeptList before keeping")
	}
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	if err := st.KeepList(ctx, "main", "vavooapi", []byte(`{"a":1}`), at); err != nil {
		t.Fatal(err)
	}
	if err := st.KeepList(ctx, "main", "vavooapi", []byte(`{"b":2}`), at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	data, got, ok, err := st.KeptList(ctx, "main", "vavooapi")
	if err != nil || !ok || string(data) != `{"b":2}` || !got.Equal(at.Add(time.Hour)) {
		t.Fatalf("kept = %q %v ok=%v err=%v", data, got, ok, err)
	}
	if _, _, ok, _ := st.KeptList(ctx, "other", "vavooapi"); ok {
		t.Fatal("another box has no such list")
	}
}
