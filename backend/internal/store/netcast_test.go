package store

import (
	"context"
	"fmt"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
)

func TestNetcastMarks(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	anna, err := s.CreateUser(ctx, User{Name: "Anna", Role: RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	ben, err := s.CreateUser(ctx, User{Name: "Ben", Role: RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	yes, two := true, 2
	if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "pluto", Channel: "News", Favourite: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "vavoo", Channel: "F1", Variant: &two, Played: true}); err != nil {
		t.Fatal(err)
	}
	m, err := s.NetcastMarks(ctx, anna.ID)
	if err != nil || len(m) != 2 || m[0].Channel != "F1" || m[0].Variant != 2 || m[0].PlayedAt.IsZero() || !m[1].Favourite || !m[1].PlayedAt.IsZero() {
		t.Fatalf("marks: %+v %v", m, err)
	}
	// another profile and another box keep their own
	if m, _ := s.NetcastMarks(ctx, ben.ID); len(m) != 0 {
		t.Fatalf("Ben sees %+v", m)
	}
	if m, _ := s.NetcastMarks(box.With(ctx, "second"), anna.ID); len(m) != 0 {
		t.Fatalf("another box sees %+v", m)
	}
	// a mark that keeps nothing is gone
	no := false
	if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "pluto", Channel: "News", Favourite: &no}); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.NetcastMarks(ctx, anna.ID); len(m) != 1 || m[0].Channel != "F1" {
		t.Fatalf("after unfavourite: %+v", m)
	}
	// only the last NetcastRecentMax played stay played; a favourite among the older stays
	if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "pluto", Channel: "Old", Favourite: &yes, Played: true}); err != nil {
		t.Fatal(err)
	}
	for i := range NetcastRecentMax {
		if err := s.ChangeNetcastMark(ctx, anna.ID, NetcastMarkChange{Source: "pluto", Channel: fmt.Sprint("C", i), Played: true}); err != nil {
			t.Fatal(err)
		}
	}
	m, _ = s.NetcastMarks(ctx, anna.ID)
	played, old := 0, false
	for _, x := range m {
		if !x.PlayedAt.IsZero() {
			played++
		}
		if x.Channel == "Old" {
			old = x.Favourite && x.PlayedAt.IsZero()
		}
		if x.Channel == "F1" && !x.PlayedAt.IsZero() {
			t.Fatalf("F1 still played: %+v", x)
		}
	}
	if played != NetcastRecentMax || !old {
		t.Fatalf("played %d, old %v: %+v", played, old, m)
	}
	// deleting the profile deletes its marks
	if err := s.DeleteUser(ctx, anna.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM netcast_marks`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("left: %d %v", n, err)
	}
}
