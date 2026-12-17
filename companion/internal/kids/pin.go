// SPDX-License-Identifier: GPL-2.0-or-later

package kids

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// The PIN's hash, as the player checks it (KM-T01; Rockbox's core has no
// SHA-256, so it's 64-bit FNV-1a, iterated):
//
//	text = salt + ":" + pin        the salt as its 16 lowercase hex digits
//	h = fnv1a(text)
//	Rounds times: h = fnv1a(h as 8 bytes, little-endian, then text)
//
// written as 16 lowercase hex digits. It keeps the PIN from being read in
// an editor, no more: there are 10,000 PINs to try. The PIN itself is never
// kept, logged or written anywhere.
const (
	Rounds    = 10000
	SaltBytes = 8
	PINDigits = 4
	fnvBasis  = 0xcbf29ce484222325
	fnvPrime  = 0x100000001b3
)

func fnv1a(h uint64, b []byte) uint64 {
	for _, c := range b {
		h = (h ^ uint64(c)) * fnvPrime
	}
	return h
}

// Hash is pin's hash with salt (16 hex digits), as 16 hex digits.
func Hash(pin, salt string) string {
	text := []byte(salt + ":" + pin)
	h := fnv1a(fnvBasis, text)
	var le [8]byte
	for range Rounds {
		binary.LittleEndian.PutUint64(le[:], h)
		h = fnv1a(fnv1a(fnvBasis, le[:]), text)
	}
	return fmt.Sprintf("%016x", h)
}

// CheckPIN says pin is a PIN the player accepts: PINDigits digits.
func CheckPIN(pin string) error {
	if len(pin) != PINDigits {
		return fmt.Errorf("a PIN is %d digits", PINDigits)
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
	s := hex.EncodeToString(salt)
	return &PIN{Salt: s, Hash: Hash(pin, s)}, nil
}

// SetPIN sets the PIN (also to reset a forgotten one: the player takes the
// new one at the next sync). Only its hash is kept.
func (s *Settings) SetPIN(pin string) error {
	p, err := NewPIN(pin)
	if err != nil {
		return err
	}
	p.At = stamp(Now())
	s.PIN = p
	return nil
}

// same says they're the same salt and hash, whenever they were set.
func (p *PIN) same(q *PIN) bool {
	return p != nil && q != nil && p.Salt == q.Salt && p.Hash == q.Hash
}

// Matches says pin is the PIN.
func (p *PIN) Matches(pin string) bool {
	if p == nil || !p.Valid() {
		return false
	}
	return CheckPIN(pin) == nil && subtle.ConstantTimeCompare([]byte(Hash(pin, p.Salt)), []byte(p.Hash)) == 1
}

// Valid says the salt and hash are lowercase hex of the right lengths.
func (p *PIN) Valid() bool {
	return isHex(p.Salt, SaltBytes) && isHex(p.Hash, 8)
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
