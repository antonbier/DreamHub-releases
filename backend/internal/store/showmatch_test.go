package store

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

func TestShowMatch_PerBoxAndManualWins(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, ok, err := s.ShowMatch(ctx, "bones", "tmdb"); ok || err != nil {
		t.Fatalf("empty: %v %v", ok, err)
	}
	if err := s.PutShowMatch(ctx, "bones", "tmdb", ShowMatch{ID: 1004, Name: "Bones"}); err != nil {
		t.Fatal(err)
	}
	if m, ok, _ := s.ShowMatch(ctx, "bones", "tmdb"); !ok || m.ID != 1004 || m.Manual {
		t.Errorf("remembered: %+v", m)
	}
	// Another box has its own.
	other := box.With(ctx, "kitchen")
	if _, ok, _ := s.ShowMatch(other, "bones", "tmdb"); ok {
		t.Error("a match belongs to its box")
	}
	// The person's choice replaces the search's, and a later search does not replace it.
	s.PutShowMatch(ctx, "bones", "tmdb", ShowMatch{ID: 5, Name: "Anders", Manual: true})
	s.PutShowMatch(ctx, "bones", "tmdb", ShowMatch{ID: 1004, Name: "Bones"})
	if m, _, _ := s.ShowMatch(ctx, "bones", "tmdb"); m.ID != 5 || !m.Manual {
		t.Errorf("manual must win: %+v", m)
	}
	s.ForgetShowMatch(ctx, "bones", "tmdb")
	if _, ok, _ := s.ShowMatch(ctx, "bones", "tmdb"); ok {
		t.Error("forgotten")
	}
}
