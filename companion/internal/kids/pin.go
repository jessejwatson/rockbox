// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
)

// The PIN's hash, as the player checks it (KM-T01):
//
//	h = SHA-256(salt || pin)
//	then Rounds times: h = SHA-256(salt || h)
//
// salt is SaltBytes random bytes and pin the digits as ASCII; both are
// written in lowercase hex. The rounds make guessing every PIN from a
// card's kids.cfg slower, but a four-digit PIN can still be found by
// anyone with the card: it keeps a child out of the settings, not an
// adult. The PIN itself is never kept, logged or written anywhere.
const (
	Rounds    = 1000
	SaltBytes = 16
	MinPIN    = 4
	MaxPIN    = 8
)

// Hash is pin's hash with salt, both as bytes.
func Hash(pin string, salt []byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte(pin))
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	for range Rounds {
		h.Reset()
		h.Write(salt)
		h.Write(sum[:])
		h.Sum(sum[:0])
	}
	return sum
}

// CheckPIN says pin is a PIN the player accepts: MinPIN to MaxPIN digits.
func CheckPIN(pin string) error {
	if len(pin) < MinPIN || len(pin) > MaxPIN {
		return fmt.Errorf("a PIN is %d to %d digits", MinPIN, MaxPIN)
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return fmt.Errorf("a PIN is digits only (0-9)")
		}
	}
	return nil
}

// NewPIN is pin's hash with a new random salt.
func NewPIN(pin string) (*PIN, error) {
	if err := CheckPIN(pin); err != nil {
		return nil, err
	}
	salt := make([]byte, SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	sum := Hash(pin, salt)
	return &PIN{Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(sum[:])}, nil
}

// SetPIN sets the PIN (also to reset a forgotten one: the player takes the
// new one at the next sync). Only its hash is kept.
func (s *Settings) SetPIN(pin string) error {
	p, err := NewPIN(pin)
	if err != nil {
		return err
	}
	s.PIN = p
	return nil
}

// Matches says pin is the PIN.
func (p *PIN) Matches(pin string) bool {
	if p == nil || !p.Valid() {
		return false
	}
	salt, _ := hex.DecodeString(p.Salt)
	want, _ := hex.DecodeString(p.Hash)
	sum := Hash(pin, salt)
	return subtle.ConstantTimeCompare(sum[:], want) == 1
}

// Valid says the salt and hash are lowercase hex of the right lengths.
func (p *PIN) Valid() bool {
	return isHex(p.Salt, SaltBytes) && isHex(p.Hash, sha256.Size)
}

func isHex(s string, n int) bool {
	if len(s) != 2*n {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// String never shows the hash: in a log it says only that there's a PIN.
func (p *PIN) String() string {
	if p == nil {
		return "none"
	}
	return "set"
}
