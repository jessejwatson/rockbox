// SPDX-License-Identifier: GPL-2.0-or-later

// Package vault keeps a card's secrets in one encrypted file (SET-T01):
// .quaver/vault.json, locked with one passphrase that's typed once on each
// computer. It knows nothing of what's in it: cardsettings decides which
// settings go there, and merges them.
//
//   - format.go: the file, sealed and opened (no secrets or files read)
//   - keys.go: the keys in the computer's keychain
//   - vault.go: a card's vault: its state, opening and writing it
//   - passphrase.go: what a passphrase must be, and generated ones
//
// The key is Argon2id of the passphrase, the cipher XChaCha20-Poly1305
// with a new random nonce for each write. The header is authenticated with
// the contents. Nothing here logs, and no error has the passphrase, the key
// or anything that was decrypted in it.
package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// Version is the file's format. A newer one is left alone.
const Version = 1

const (
	format      = "quaver-vault"
	formatLocal = "quaver-vault-local" // this computer's own copy: see SealLocal
	maxSize     = 8 << 20
	padTo       = 4096
	saltSize    = 16
)

// The errors. ErrPassphrase is also what a vault whose header was altered
// gives: nothing can tell them apart.
var (
	ErrNone       = errors.New("there's no vault on this card")
	ErrLocked     = errors.New("the vault is locked on this computer")
	ErrDamaged    = errors.New("the card's vault is damaged")
	ErrNewer      = errors.New("the card's vault is from a newer quaver: upgrade this one to use it")
	ErrPassphrase = errors.New("wrong passphrase")
	ErrNoKey      = errors.New("this computer has no key for it")
)

// kdf is how the key is made from the passphrase. It's read from a card, so
// it's bounded (ok): a bad file can't take all the memory, or an hour.
type kdf struct {
	Name      string `json:"name"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
	Salt      []byte `json:"salt"`
}

// defaultKDF is RFC 9106's second recommended choice, for computers that
// can't spare 2 GiB: a small server makes the key in about a second.
func defaultKDF() kdf {
	return kdf{Name: "argon2id", Time: 3, MemoryKiB: 64 << 10, Threads: 4, Salt: random(saltSize)}
}

func (k kdf) ok() bool {
	return k.Name == "argon2id" && k.Time >= 1 && k.Time <= 16 && k.MemoryKiB >= 8<<10 && k.MemoryKiB <= 256<<10 &&
		k.Threads >= 1 && k.Threads <= 16 && len(k.Salt) == saltSize
}

func (k kdf) same(o kdf) bool {
	return k.Name == o.Name && k.Time == o.Time && k.MemoryKiB == o.MemoryKiB && k.Threads == o.Threads && bytes.Equal(k.Salt, o.Salt)
}

func (k kdf) key(passphrase string) []byte {
	return argon2.IDKey([]byte(normal(passphrase)), k.Salt, k.Time, k.MemoryKiB, k.Threads, chacha20poly1305.KeySize)
}

func random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on the systems quaver runs on
	}
	return b
}

// header is all that can be read without the key.
type header struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	ID      string `json:"id,omitempty"`
	KDF     *kdf   `json:"kdf,omitempty"`
	Nonce   []byte `json:"nonce"`
}

type file struct {
	header
	Ciphertext []byte `json:"ciphertext"`
}

// payload is what's encrypted. Set is when the passphrase was chosen: of
// two keys for one vault, the later one is right.
type payload struct {
	Set  time.Time       `json:"set"`
	Data json.RawMessage `json:"data"`
}

// aad is the header as it's authenticated: made from what was read, so
// nothing in the file can differ from what's checked.
func (h header) aad() []byte {
	b, _ := json.Marshal(h)
	return b
}

// parse reads a file's header. It doesn't say the contents are good.
func parse(b []byte, want string) (*file, error) {
	var v struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if json.Unmarshal(b, &v) != nil || v.Format != want || v.Version < 1 {
		return nil, ErrDamaged
	}
	if v.Version > Version {
		return nil, ErrNewer
	}
	f := &file{}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields() // it wouldn't be authenticated
	if d.Decode(f) != nil || len(f.Nonce) != chacha20poly1305.NonceSizeX || len(f.Ciphertext) < chacha20poly1305.Overhead {
		return nil, ErrDamaged
	}
	if want == format && (f.ID == "" || len(f.ID) > 64 || f.KDF == nil || !f.KDF.ok()) || want == formatLocal && f.KDF != nil {
		return nil, ErrDamaged
	}
	return f, nil
}

// open decrypts a file: ErrDamaged if the key isn't the file's, or
// anything in it was changed.
func (f *file) open(key []byte) (*payload, error) {
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, ErrDamaged
	}
	b, err := c.Open(nil, f.Nonce, f.Ciphertext, f.aad())
	if err != nil {
		return nil, ErrDamaged
	}
	p := &payload{}
	if json.Unmarshal(b, p) != nil {
		return nil, ErrDamaged
	}
	return p, nil
}

// seal encrypts p under h with a new nonce.
func seal(h header, key []byte, p payload) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, errors.New("the vault's contents can't be written") // not err: it may quote them
	}
	// spaces, so the size says only roughly how much is in it
	b = append(b, bytes.Repeat([]byte(" "), padTo-len(b)%padTo)...)
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	h.Nonce = random(c.NonceSize())
	out, err := json.MarshalIndent(file{header: h, Ciphertext: c.Seal(nil, h.Nonce, b, h.aad())}, "", " ")
	if err != nil {
		return nil, err
	}
	if len(out) > maxSize {
		return nil, fmt.Errorf("the vault would be over %d MB", maxSize>>20)
	}
	return append(out, '\n'), nil
}
