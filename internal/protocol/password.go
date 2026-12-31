package protocol

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
)

const (
	WrongPassword = "wrong password"
	Crowded       = "too many players from your address"
	Idle          = "you did nothing for too long"
	Busy          = "the server is busy, try again later"
	OldClient     = "the server needs a newer version of the game"
	OldServer     = "the server has an older version of the game"
)

type Key []byte

func NewKey(password string) (Key, error) {
	if password == "" {
		return nil, nil
	}
	const rounds = 200_000
	return pbkdf2.Key(sha256.New, password, []byte("tzod-go server password"), rounds, sha256.Size)
}

func (k Key) Proof(nonce [16]byte) (proof [32]byte) {
	mac := hmac.New(sha256.New, k)
	mac.Write(nonce[:])
	mac.Sum(proof[:0])
	return proof
}

func (k Key) Check(nonce [16]byte, proof [32]byte) bool {
	want := k.Proof(nonce)
	return hmac.Equal(want[:], proof[:])
}
