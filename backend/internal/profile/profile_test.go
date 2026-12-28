package profile

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// A burst of parallel wrong guesses must not get more than the free tries
// through to the (slow) compare.
func TestCheckPin_ParallelGuessesAreCountedBeforeTheCompare(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("1234"), bcrypt.MinCost)
	s := NewService(nil, func() time.Time { return time.Unix(1000, 0) })
	u := store.User{ID: 1, PinHash: string(hash)}
	var wrong, locked atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var le *LockedError
			switch err := s.checkPin(u, "0000"); {
			case errors.Is(err, ErrWrongPin):
				wrong.Add(1)
			case errors.As(err, &le):
				locked.Add(1)
			}
		}()
	}
	wg.Wait()
	// The attempt that reaches freeTries is itself answered "wrong"; all later
	// ones that find the lock are refused.
	if wrong.Load() > freeTries || wrong.Load() == 0 {
		t.Fatalf("%d guesses reached the compare, want at most %d", wrong.Load(), freeTries)
	}
	if err := s.checkPin(u, "1234"); err == nil {
		t.Fatal("the lock holds even for the right PIN until it expires")
	}
}

func TestCheckPin_RightPinClearsTheCount(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("1234"), bcrypt.MinCost)
	s := NewService(nil, nil)
	u := store.User{ID: 1, PinHash: string(hash)}
	for i := 0; i < freeTries-1; i++ {
		if err := s.checkPin(u, "0000"); !errors.Is(err, ErrWrongPin) {
			t.Fatal(err)
		}
	}
	if err := s.checkPin(u, "1234"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < freeTries-1; i++ {
		if err := s.checkPin(u, "0000"); !errors.Is(err, ErrWrongPin) {
			t.Fatalf("count was not cleared: %v", err)
		}
	}
}
