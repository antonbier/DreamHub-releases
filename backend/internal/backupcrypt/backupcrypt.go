// Package backupcrypt seals a DreamHub backup with a password, so a backup
// may carry secrets (docs/archive/PLAN_TAKEOVER.md, T2): Argon2id derives the key
// from the password and a random salt, AES-256-GCM seals the plain backup,
// and the parameters, salt and nonce travel beside the ciphertext in a small
// Envelope. Nothing here logs, keeps or returns the password.
package backupcrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// KDF names the only key derivation an Envelope may name.
const KDF = "argon2id"

// MinPasswordRunes is the shortest password Seal accepts (the owner's
// decision: at least 12 characters).
const MinPasswordRunes = 12

// The parameters Seal uses: OWASP's Argon2id recommendation with more
// memory, still light enough for the box (the S922X with its 2 GB).
const (
	DefaultTime      = 3
	DefaultMemoryKiB = 64 * 1024
	DefaultThreads   = 2
)

// The bounds Open accepts. A file is input from anyone who can upload one:
// a hostile envelope must not make Argon2id take gigabytes or minutes.
const (
	MaxTime      = 10
	MinMemoryKiB = 8 * 1024
	MaxMemoryKiB = 256 * 1024
	MaxThreads   = 8
	saltLen      = 16
	keyLen       = 32
)

var (
	// ErrPasswordShort: Seal was given fewer than MinPasswordRunes.
	ErrPasswordShort = errors.New("backupcrypt: password too short")
	// ErrBadEnvelope: the envelope is malformed or outside the bounds.
	ErrBadEnvelope = errors.New("backupcrypt: not a valid envelope")
	// ErrWrongPassword: the password does not open the envelope — or the
	// ciphertext was changed; GCM cannot tell the two apart, and the
	// answer says no more than that on purpose.
	ErrWrongPassword = errors.New("backupcrypt: wrong password")
)

// Envelope is the JSON a sealed backup carries under "encrypted". Salt,
// nonce and ciphertext are base64 in JSON ([]byte's encoding).
type Envelope struct {
	KDF        string `json:"kdf"`
	Time       uint32 `json:"time"`
	MemoryKiB  uint32 `json:"memoryKiB"`
	Threads    uint8  `json:"threads"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// one derivation at a time: each takes DefaultMemoryKiB (up to MaxMemoryKiB),
// and parallel requests must not add that up on the box.
var slot = make(chan struct{}, 1)

func derive(password string, salt []byte, t, m uint32, p uint8) []byte {
	slot <- struct{}{}
	defer func() { <-slot }()
	return argon2.IDKey([]byte(password), salt, t, m, p, keyLen)
}

// Seal encrypts plain with password.
func Seal(plain []byte, password string) (Envelope, error) {
	if utf8.RuneCountInString(password) < MinPasswordRunes {
		return Envelope{}, ErrPasswordShort
	}
	env := Envelope{KDF: KDF, Time: DefaultTime, MemoryKiB: DefaultMemoryKiB, Threads: DefaultThreads, Salt: make([]byte, saltLen)}
	if _, err := rand.Read(env.Salt); err != nil {
		return Envelope{}, err
	}
	aead, err := newAEAD(derive(password, env.Salt, env.Time, env.MemoryKiB, env.Threads))
	if err != nil {
		return Envelope{}, err
	}
	env.Nonce = make([]byte, aead.NonceSize())
	if _, err := rand.Read(env.Nonce); err != nil {
		return Envelope{}, err
	}
	env.Ciphertext = aead.Seal(nil, env.Nonce, plain, env.aad())
	return env, nil
}

// Open decrypts env with password.
func Open(env Envelope, password string) ([]byte, error) {
	if err := env.check(); err != nil {
		return nil, err
	}
	aead, err := newAEAD(derive(password, env.Salt, env.Time, env.MemoryKiB, env.Threads))
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, env.aad())
	if err != nil {
		return nil, ErrWrongPassword
	}
	return plain, nil
}

// check refuses an envelope Open must not even start on.
func (e Envelope) check() error {
	switch {
	case e.KDF != KDF,
		e.Time < 1 || e.Time > MaxTime,
		e.MemoryKiB < MinMemoryKiB || e.MemoryKiB > MaxMemoryKiB,
		e.Threads < 1 || e.Threads > MaxThreads,
		len(e.Salt) < saltLen || len(e.Salt) > 64,
		len(e.Nonce) != 12,
		len(e.Ciphertext) < 16:
		return ErrBadEnvelope
	}
	return nil
}

// aad binds the KDF name to the ciphertext. The parameters and salt need no
// binding: a changed one derives another key, which GCM refuses.
func (e Envelope) aad() []byte { return []byte("dreamhub-backup/" + e.KDF) }

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
