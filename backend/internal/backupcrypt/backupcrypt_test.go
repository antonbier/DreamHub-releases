package backupcrypt

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const pw = "correct horse battery"

func TestRoundTrip(t *testing.T) {
	plain := []byte(`{"version":2,"settings":{"tmdb.apiKey":"k"}}`)
	env, err := Seal(plain, pw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(env.Ciphertext, []byte("tmdb")) {
		t.Fatal("ciphertext carries the plain text")
	}
	// Through JSON, as the file travels.
	raw, _ := json.Marshal(env)
	if strings.Contains(string(raw), pw) || strings.Contains(string(raw), "apiKey") {
		t.Fatalf("envelope leaks: %s", raw)
	}
	var back Envelope
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	got, err := Open(back, pw)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: %q %v", got, err)
	}
	// Two seals of the same text differ (fresh salt and nonce).
	env2, _ := Seal(plain, pw)
	if bytes.Equal(env.Salt, env2.Salt) || bytes.Equal(env.Nonce, env2.Nonce) || bytes.Equal(env.Ciphertext, env2.Ciphertext) {
		t.Fatal("salt, nonce or ciphertext repeated")
	}
}

func TestShortPassword(t *testing.T) {
	if _, err := Seal([]byte("x"), "elevenchars"); !errors.Is(err, ErrPasswordShort) {
		t.Fatalf("got %v", err)
	}
	// Twelve characters, counted as characters rather than bytes.
	if _, err := Seal([]byte("x"), "äöüäöüäöüäöü"); err != nil {
		t.Fatalf("12 umlauts refused: %v", err)
	}
}

func TestWrongPassword(t *testing.T) {
	env, _ := Seal([]byte("secret"), pw)
	if _, err := Open(env, pw+"x"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("got %v", err)
	}
	if _, err := Open(env, ""); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("empty: got %v", err)
	}
}

func TestTampered(t *testing.T) {
	env, _ := Seal([]byte("secret settings"), pw)
	for name, mutate := range map[string]func(e *Envelope){
		"ciphertext": func(e *Envelope) { e.Ciphertext[0] ^= 1 },
		"tag":        func(e *Envelope) { e.Ciphertext[len(e.Ciphertext)-1] ^= 1 },
		"nonce":      func(e *Envelope) { e.Nonce[0] ^= 1 },
		"salt":       func(e *Envelope) { e.Salt[0] ^= 1 },
		"time":       func(e *Envelope) { e.Time++ },
		"truncated":  func(e *Envelope) { e.Ciphertext = e.Ciphertext[:len(e.Ciphertext)-1] },
	} {
		c := env
		c.Ciphertext = append([]byte(nil), env.Ciphertext...)
		c.Nonce = append([]byte(nil), env.Nonce...)
		c.Salt = append([]byte(nil), env.Salt...)
		mutate(&c)
		if _, err := Open(c, pw); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestParameterBounds(t *testing.T) {
	good, _ := Seal([]byte("x"), pw)
	for name, mutate := range map[string]func(e *Envelope){
		"memory gigabytes": func(e *Envelope) { e.MemoryKiB = 4 << 20 },
		"memory too small": func(e *Envelope) { e.MemoryKiB = 1024 },
		"time huge":        func(e *Envelope) { e.Time = 1 << 30 },
		"time zero":        func(e *Envelope) { e.Time = 0 },
		"threads zero":     func(e *Envelope) { e.Threads = 0 },
		"threads many":     func(e *Envelope) { e.Threads = 255 },
		"other kdf":        func(e *Envelope) { e.KDF = "pbkdf2" },
		"short salt":       func(e *Envelope) { e.Salt = e.Salt[:8] },
		"long salt":        func(e *Envelope) { e.Salt = make([]byte, 1<<20) },
		"bad nonce":        func(e *Envelope) { e.Nonce = e.Nonce[:8] },
		"no ciphertext":    func(e *Envelope) { e.Ciphertext = nil },
	} {
		c := good
		mutate(&c)
		if _, err := Open(c, pw); !errors.Is(err, ErrBadEnvelope) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
