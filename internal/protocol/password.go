package protocol

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
)

// WrongPassword is the reason that the server gives when it refuses a client.
const WrongPassword = "wrong password"

// Key is made of a password. The password itself is never sent: connections
// are often not encrypted, and people use one password in many places.
type Key []byte

// NewKey returns nil for an empty password. It is slow on purpose, so that
// those who listen to the network cannot try many passwords quickly.
func NewKey(password string) (Key, error) {
	if password == "" {
		return nil, nil
	}
	const rounds = 200_000
	return pbkdf2.Key(sha256.New, password, []byte("tzod-go server password"), rounds, sha256.Size)
}

// Proof shows to the one who has sent the nonce that the key is known.
func (k Key) Proof(nonce [16]byte) (proof [32]byte) {
	mac := hmac.New(sha256.New, k)
	mac.Write(nonce[:])
	mac.Sum(proof[:0])
	return proof
}

// Check reports whether the proof is made with the same key.
func (k Key) Check(nonce [16]byte, proof [32]byte) bool {
	want := k.Proof(nonce)
	return hmac.Equal(want[:], proof[:])
}
