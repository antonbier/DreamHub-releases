package peer

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"
)

// Taking over another installation from its box (docs/archive/PLAN_TAKEOVER.md, T6):
// the hub asks the DreamHub on a paired box for its backup, an administrator
// there confirms, and the hub fetches the file once.
//
// The password that seals the file is typed on the hub, but the box seals
// with it, and the peer channel is plain HTTP on the LAN. So the password
// itself never crosses it in the clear: the box hands out a fresh X25519 key
// for each request (TakeoverKey), and the hub sends the password sealed to
// it (SealPassword) — someone listening on the LAN sees neither the password
// nor, without it, the secrets in the file.

// TakeoverAPILevel is the first peer API level that knows the takeover.
const TakeoverAPILevel = 2

// TakeoverLife is how long a request waits for the box's confirmation and,
// once confirmed, for the hub to fetch the file.
const TakeoverLife = 10 * time.Minute

// Errors of a takeover.
var (
	// ErrTakeoverPending: the box's administrator has not answered yet.
	ErrTakeoverPending = errors.New("peer: the takeover waits for the box's confirmation")
	// ErrTakeoverDeclined: an administrator on the box said no.
	ErrTakeoverDeclined = errors.New("peer: the box declined the takeover")
	// ErrTakeoverGone: no such request (expired, fetched, cancelled, or one
	// of another hub).
	ErrTakeoverGone = errors.New("peer: the takeover request is gone")
	// ErrBadPassword: a sealed password that does not open with the key.
	ErrBadPassword = errors.New("peer: the sealed password does not open")
)

// RemoteError is a refusal of the other end with its own error code
// (backup_password_short, backup_ca_unavailable …), passed on as it is.
type RemoteError struct {
	Status int
	Code   string
}

func (e *RemoteError) Error() string { return "peer: refused: " + e.Code }

// TakeoverKey is the box's public key for one request's password.
type TakeoverKey struct {
	PublicKey []byte `json:"publicKey"`
}

// SealedPassword is the password sealed to a TakeoverKey: the hub's own
// one-time public key, the nonce and the AES-256-GCM ciphertext.
type SealedPassword struct {
	PublicKey  []byte `json:"publicKey"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// TakeoverRequest is what the hub asks for: the secrets part and the CA
// (both need the password), and the password, sealed. Without a password
// the box hands out a plain backup — no secret in it.
type TakeoverRequest struct {
	Secrets  bool            `json:"secrets"`
	CA       bool            `json:"ca"`
	Password *SealedPassword `json:"password,omitempty"`
}

// TakeoverTicket is the box's answer to a request.
type TakeoverTicket struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// TakeoverState is the box's answer to "is it ready": "pending", or "ready"
// with the file (sealed when it was asked with a password).
type TakeoverState struct {
	State     string          `json:"state"`
	ExpiresAt time.Time       `json:"expiresAt,omitzero"`
	File      json.RawMessage `json:"file,omitempty"`
}

// The states of a TakeoverState.
const (
	TakeoverPending = "pending"
	TakeoverReady   = "ready"
)

const passwordInfo = "dreamhub takeover password v1"

// NewTakeoverKey makes a one-time key pair for one request's password.
func NewTakeoverKey() (*ecdh.PrivateKey, error) {
	return ecdh.X25519().GenerateKey(rand.Reader)
}

func passwordAEAD(shared, hubPub, boxPub []byte) (cipher.AEAD, error) {
	salt := append(append([]byte{}, hubPub...), boxPub...)
	key, err := hkdf.Key(sha256.New, shared, salt, passwordInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SealPassword seals password to the box's key (the hub's end).
func SealPassword(boxKey []byte, password string) (SealedPassword, error) {
	pub, err := ecdh.X25519().NewPublicKey(boxKey)
	if err != nil {
		return SealedPassword{}, ErrBadPassword
	}
	mine, err := NewTakeoverKey()
	if err != nil {
		return SealedPassword{}, err
	}
	shared, err := mine.ECDH(pub)
	if err != nil {
		return SealedPassword{}, ErrBadPassword
	}
	aead, err := passwordAEAD(shared, mine.PublicKey().Bytes(), boxKey)
	if err != nil {
		return SealedPassword{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return SealedPassword{}, err
	}
	return SealedPassword{PublicKey: mine.PublicKey().Bytes(), Nonce: nonce, Ciphertext: aead.Seal(nil, nonce, []byte(password), nil)}, nil
}

// OpenPassword opens a sealed password with the box's key (the box's end).
func OpenPassword(key *ecdh.PrivateKey, sp SealedPassword) (string, error) {
	pub, err := ecdh.X25519().NewPublicKey(sp.PublicKey)
	if err != nil {
		return "", ErrBadPassword
	}
	shared, err := key.ECDH(pub)
	if err != nil {
		return "", ErrBadPassword
	}
	aead, err := passwordAEAD(shared, sp.PublicKey, key.PublicKey().Bytes())
	if err != nil || len(sp.Nonce) != aead.NonceSize() || len(sp.Ciphertext) > 4096 {
		return "", ErrBadPassword
	}
	plain, err := aead.Open(nil, sp.Nonce, sp.Ciphertext, nil)
	if err != nil {
		return "", ErrBadPassword
	}
	return string(plain), nil
}
