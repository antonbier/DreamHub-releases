package feeds

import (
	"crypto/rand"
	"encoding/base64"
)

// keyBytes is the entropy of a feed's key: 128 bits, the same as the
// webhook secrets and API tokens.
const keyBytes = 16

// keyLen is the length of a key as text (unpadded base64url of 16 bytes).
const keyLen = 22

// NewKey makes the random key of a feed. It is the credential in the feed's
// URLs (/feeds/<key>/playlist.m3u): a player cannot send a header, so the
// address itself has to be unguessable. It is never written to a log.
func NewKey() (string, error) {
	b := make([]byte, keyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ValidKey reports whether s has the shape NewKey makes. A request with
// another shape is answered like an unknown key without a lookup.
func ValidKey(s string) bool {
	if len(s) != keyLen {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}
