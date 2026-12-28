package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestProposals_CapExpiryAndCascade(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, _ := st.EnsureDefaultUser(ctx)
	tok, err := st.CreateAPIToken(ctx, u.ID, "helper", "hash", "mcp", "[]")
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now().UTC()
	st.now = func() time.Time { return clock }

	n := 0
	mk := func() (Proposal, error) {
		n++
		return st.CreateProposal(ctx, Proposal{TokenID: tok.ID, UserID: u.ID, Origin: "helper", Capability: "timer.create", Input: fmt.Sprintf(`{"n":%d}`, n)}, time.Hour, 2)
	}
	first, err := mk()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mk(); err != nil {
		t.Fatal(err)
	}
	if _, err := mk(); !errors.Is(err, ErrProposalLimit) {
		t.Fatalf("third proposal: %v, want ErrProposalLimit", err)
	}

	// Expired proposals are invisible, do not count against the cap, and are
	// swept.
	clock = clock.Add(2 * time.Hour)
	if _, err := st.Proposal(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired proposal: %v, want ErrNotFound", err)
	}
	if l, _ := st.Proposals(ctx, 0); len(l) != 0 {
		t.Errorf("expired proposals listed: %d", len(l))
	}
	if _, err := mk(); err != nil {
		t.Errorf("expired ones count against the cap: %v", err)
	}
	if n, _ := st.DeleteExpiredProposals(ctx); n != 2 {
		t.Errorf("swept %d, want 2", n)
	}

	// Revoking the token removes its proposals.
	if err := st.DeleteAPIToken(ctx, u.ID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Proposals(ctx, 0); len(l) != 0 {
		t.Errorf("proposals of a revoked token remain: %d", len(l))
	}
}

// A rule's proposals have no token, so the per-token cap does not see them;
// without a cap of their own a busy rule at perDay 1000 would flood the list.
func TestProposals_RuleOriginIsCapped(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, _ := st.EnsureDefaultUser(ctx)
	n := 0
	mk := func(origin string) error {
		n++
		_, err := st.CreateProposal(ctx, Proposal{UserID: u.ID, Origin: origin, Capability: "timer.create", Input: fmt.Sprintf(`{"n":%d}`, n)}, time.Hour, 2)
		return err
	}
	for i := 0; i < 2; i++ {
		if err := mk("rule:7"); err != nil {
			t.Fatal(err)
		}
	}
	if err := mk("rule:7"); !errors.Is(err, ErrProposalLimit) {
		t.Fatalf("third proposal of one rule: %v, want ErrProposalLimit", err)
	}
	if err := mk("rule:8"); err != nil {
		t.Errorf("another rule is limited by the first: %v", err)
	}
}

// The same intent proposed twice while the first one waits is that proposal:
// the Inbox shows one card, and the repeat does not use up the cap.
func TestProposals_TheSameIntentIsNotProposedTwice(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, _ := st.EnsureDefaultUser(ctx)
	tok, err := st.CreateAPIToken(ctx, u.ID, "helper", "hash", "mcp", "[]")
	if err != nil {
		t.Fatal(err)
	}
	mk := func(tokenID int64, origin, input string) Proposal {
		p, err := st.CreateProposal(ctx, Proposal{TokenID: tokenID, UserID: u.ID, Origin: origin, Capability: "timer.create", Input: input}, time.Hour, 5)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := mk(tok.ID, "helper", `{"x":1}`)
	if b := mk(tok.ID, "helper", `{"x":1}`); b.ID != a.ID {
		t.Errorf("a repeat made proposal %d next to %d", b.ID, a.ID)
	}
	if c := mk(tok.ID, "helper", `{"x":2}`); c.ID == a.ID {
		t.Error("another input is another proposal")
	}
	r := mk(0, "rule:7", `{"x":1}`)
	if r2 := mk(0, "rule:7", `{"x":1}`); r2.ID != r.ID {
		t.Errorf("a rule firing twice made proposal %d next to %d", r2.ID, r.ID)
	}
	if r.ID == a.ID {
		t.Error("a rule's proposal is not the assistant's")
	}
	if l, _ := st.Proposals(ctx, 0); len(l) != 3 {
		t.Errorf("%d open proposals, want 3", len(l))
	}
}
