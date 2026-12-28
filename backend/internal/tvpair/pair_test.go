package tvpair

import (
	"errors"
	"testing"
	"time"
)

const src = "192.168.1.30"

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newM() (*Manager, *clock) {
	c := &clock{t: time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)}
	return New(c.now), c
}

func TestHappyPath(t *testing.T) {
	m, _ := newM()
	code, err := m.NewCode()
	if err != nil || len(code.Value) != 8 || code.Display[4] != '-' {
		t.Fatalf("code %+v %v", code, err)
	}
	// typed the way a person types it
	id, secret, err := m.Claim(src, " "+code.Display[:4]+" "+toLower(code.Display[5:]), "Pixel <b>8")
	if err != nil {
		t.Fatal(err)
	}
	if sn, _ := m.Status(id, secret); sn.State != Pending {
		t.Fatalf("state %s", sn.State)
	}
	w := m.Waiting(code.Attempt)
	if len(w) != 1 || w[0].ID != id || w[0].Name != "Pixel b8" {
		t.Fatalf("waiting %+v", w)
	}
	if err := m.Confirm(id, code.Attempt, Binding{}); err != nil {
		t.Fatal(err)
	}
	if sn, _ := m.Status(id, secret); sn.State != Confirmed {
		t.Fatalf("state %s", sn.State)
	}
	m.Consume(id)
	if _, err := m.Status(id, secret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a second pick-up must fail: %v", err)
	}
}

func toLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func TestCodeIsSingleUse(t *testing.T) {
	m, _ := newM()
	code, _ := m.NewCode()
	if _, _, err := m.Claim(src, code.Value, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Claim(src, code.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("reuse: %v", err)
	}
}

func TestCodeExpires(t *testing.T) {
	m, c := newM()
	code, _ := m.NewCode()
	c.t = c.t.Add(CodeTTL)
	if _, _, err := m.Claim(src, code.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("expired: %v", err)
	}
}

func TestNewCodeReplacesTheOld(t *testing.T) {
	m, _ := newM()
	a, _ := m.NewCode()
	b, _ := m.NewCode()
	if a.Value == b.Value {
		t.Skip("same random code")
	}
	if _, _, err := m.Claim(src, a.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("old code: %v", err)
	}
	if _, _, err := m.Claim(src, b.Value, ""); err != nil {
		t.Fatal(err)
	}
}

func TestWrongCodesLock(t *testing.T) {
	m, c := newM()
	code, _ := m.NewCode()
	for i := 0; i < MaxWrongCodes-1; i++ {
		if _, _, err := m.Claim(src, "AAAAAAAA", ""); !errors.Is(err, ErrWrongCode) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, _, err := m.Claim(src, "AAAAAAAA", ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("lock: %v", err)
	}
	// the right code is not taken while locked, and the shown one is gone
	if _, _, err := m.Claim(src, code.Value, ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked: %v", err)
	}
	c.t = c.t.Add(FailWindow + time.Second)
	if _, _, err := m.Claim(src, code.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("old code after the lock: %v", err)
	}
	code2, _ := m.NewCode()
	if _, _, err := m.Claim(src, code2.Value, ""); err != nil {
		t.Fatalf("after the lock a new code works: %v", err)
	}
}

func TestNoConfirmationNoSession(t *testing.T) {
	m, c := newM()
	code, _ := m.NewCode()
	id, secret, _ := m.Claim(src, code.Value, "")
	if sn, _ := m.Status(id, secret); sn.State == Confirmed {
		t.Fatal("confirmed without the TV")
	}
	c.t = c.t.Add(RequestTTL)
	if sn, _ := m.Status(id, secret); sn.State != Expired {
		t.Fatalf("state %s", sn.State)
	}
	if err := m.Confirm(id, code.Attempt, Binding{}); !errors.Is(err, ErrNotPending) {
		t.Fatalf("late confirm: %v", err)
	}
}

func TestDeniedAndWrongSecret(t *testing.T) {
	m, _ := newM()
	code, _ := m.NewCode()
	id, secret, _ := m.Claim(src, code.Value, "")
	if _, err := m.Status(id, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong secret: %v", err)
	}
	if err := m.Deny(id, code.Attempt); err != nil {
		t.Fatal(err)
	}
	if sn, _ := m.Status(id, secret); sn.State != Denied {
		t.Fatalf("state %s", sn.State)
	}
	if err := m.Confirm(id, code.Attempt, Binding{}); !errors.Is(err, ErrNotPending) {
		t.Fatalf("confirm after deny: %v", err)
	}
	if err := m.Confirm("unknown", code.Attempt, Binding{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestCodeRateLimit(t *testing.T) {
	m, c := newM()
	for i := 0; i < MaxNewCodes; i++ {
		if _, err := m.NewCode(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.NewCode(); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("rate: %v", err)
	}
	c.t = c.t.Add(time.Minute)
	if _, err := m.NewCode(); err != nil {
		t.Fatal(err)
	}
}

// M-04: a request belongs to the attempt (the showing of a code) it came in on.
func TestRequestsBelongToTheirAttempt(t *testing.T) {
	m, _ := newM()
	a, _ := m.NewCode()
	id, secret, _ := m.Claim(src, a.Value, "Pixel")
	b, _ := m.NewCode()
	if sn, _ := m.Status(id, secret); sn.State != Expired {
		t.Fatalf("a new showing ends the requests of the old one: %s", sn.State)
	}
	if got := m.Waiting(b.Attempt); len(got) != 0 {
		t.Fatalf("the new dialog sees the old request: %+v", got)
	}
	if err := m.Confirm(id, b.Attempt, Binding{}); !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotPending) {
		t.Fatalf("the new dialog answered for the old request: %v", err)
	}
	// a request of the right attempt is not answered through another attempt's id either
	id2, secret2, _ := m.Claim(src, b.Value, "Other")
	if err := m.Confirm(id2, a.Attempt, Binding{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong attempt: %v", err)
	}
	if err := m.Confirm(id2, "", Binding{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no attempt: %v", err)
	}
	if err := m.Confirm(id2, b.Attempt, Binding{Profile: 3, Trusted: true}); err != nil {
		t.Fatal(err)
	}
	if sn, _ := m.Status(id2, secret2); sn.State != Confirmed || sn.Bound.Profile != 3 || !sn.Bound.Trusted {
		t.Fatalf("binding lost: %+v", sn)
	}
}

func TestCancelEndsTheAttempt(t *testing.T) {
	m, _ := newM()
	a, _ := m.NewCode()
	id, secret, _ := m.Claim(src, a.Value, "")
	b, _ := m.NewCode()
	m.Cancel(a.Attempt) // the old dialog closing late must not touch the new one
	if _, ok := m.CodeOf(b.Attempt); !ok {
		t.Fatal("an old attempt's cancel dropped the new code")
	}
	m.Cancel(b.Attempt)
	if _, ok := m.CodeOf(b.Attempt); ok {
		t.Fatal("cancel left the code")
	}
	if _, _, err := m.Claim(src, b.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("claim after cancel: %v", err)
	}
	_ = id
	_ = secret
}

func TestCodeOfOnlyForTheOpenAttempt(t *testing.T) {
	m, c := newM()
	a, _ := m.NewCode()
	if v, ok := m.CodeOf(a.Attempt); !ok || v != a.Value {
		t.Fatalf("open: %q %v", v, ok)
	}
	if _, ok := m.CodeOf("nope"); ok {
		t.Fatal("unknown attempt")
	}
	if _, ok := m.CodeOf(""); ok {
		t.Fatal("empty attempt")
	}
	c.t = c.t.Add(CodeTTL)
	if _, ok := m.CodeOf(a.Attempt); ok {
		t.Fatal("expired")
	}
}

// M-07: one phone's wrong guesses lock that phone, not the code on the screen.
func TestWrongGuessesLockOnlyTheirSource(t *testing.T) {
	m, _ := newM()
	code, _ := m.NewCode()
	for i := 0; i < MaxWrongCodes; i++ {
		_, _, _ = m.Claim("10.0.0.66", "AAAAAAAA", "")
	}
	if _, _, err := m.Claim("10.0.0.66", code.Value, ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("the guesser: %v", err)
	}
	if _, _, err := m.Claim(src, code.Value, ""); err != nil {
		t.Fatalf("the shown code must survive another phone's guesses: %v", err)
	}
}

func TestManySourcesGuessingDropTheCode(t *testing.T) {
	m, _ := newM()
	code, _ := m.NewCode()
	for i := 0; i < MaxWrongAll; i++ {
		_, _, _ = m.Claim("10.0.1."+string(rune('0'+i%10))+string(rune('a'+i/10)), "AAAAAAAA", "")
	}
	if _, _, err := m.Claim(src, code.Value, ""); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("a flood from many addresses must drop the code: %v", err)
	}
}
