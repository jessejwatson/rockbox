// SPDX-License-Identifier: GPL-2.0-or-later

package vault

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"quaver/internal/keychain"
)

// Keys is the computer's keychain (keychain.Default).
type Keys interface {
	// Stored reads a secret; keychain.ErrNotFound when there's none.
	Stored(account string) (keychain.Secret, error)
	Set(account string, s keychain.Secret) error
	Delete(account string) error
}

const (
	accountPrefix = "vault:" // + the vault's id
	localAccount  = accountPrefix + "local"
	keepKeys      = 4
)

// key is a key this computer has for a vault. After a change of passphrase
// the ones before stay: another card may still have the vault under one,
// and gets the new one when it's next plugged in.
type key struct {
	KDF kdf       `json:"kdf"`
	Key []byte    `json:"key"`
	Set time.Time `json:"set"`
}

// ring is the keys of vault id, the latest passphrase's first.
func ring(keys Keys, id string) ([]key, error) {
	s, err := keys.Stored(accountPrefix + id)
	if errors.Is(err, keychain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l []key
	if json.Unmarshal([]byte(s.Value), &l) != nil {
		return nil, nil // not readable: the passphrase is asked for again
	}
	return l, nil
}

func saveRing(keys Keys, id string, l []key) error {
	if len(l) == 0 {
		return keys.Delete(accountPrefix + id)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return keys.Set(accountPrefix+id, keychain.Secret{Kind: keychain.KindPassword, Value: string(b)})
}

// addKey puts k among the keys of vault id.
func addKey(keys Keys, id string, k key) error {
	l, err := ring(keys, id)
	if err != nil {
		return err
	}
	l = slices.DeleteFunc(l, func(x key) bool { return x.KDF.same(k.KDF) })
	l = append(l, k)
	slices.SortStableFunc(l, func(a, b key) int { return b.Set.Compare(a.Set) })
	return saveRing(keys, id, l[:min(len(l), keepKeys)])
}

// HasKey says whether this computer was given the passphrase of vault id
// once (it may have changed since).
func HasKey(keys Keys, id string) bool {
	l, err := ring(keys, id)
	return id != "" && err == nil && len(l) > 0
}

// SealLocal encrypts this computer's own copy of what's in its vaults, with
// a random key of its own in the keychain: it can be read here while a
// card's vault is locked.
func SealLocal(keys Keys, data []byte) ([]byte, error) {
	k, err := localKey(keys)
	if errors.Is(err, ErrNoKey) {
		k = random(32)
		err = keys.Set(localAccount, keychain.Secret{Kind: keychain.KindPassword, Value: string(mustJSON(k))})
	}
	if err != nil {
		return nil, err
	}
	return seal(header{Format: formatLocal, Version: Version}, k, payload{Data: data})
}

// OpenLocal reads what SealLocal wrote. ErrNoKey and ErrDamaged say it
// can't be read any more; any other error, that the keychain can't be now.
func OpenLocal(keys Keys, b []byte) ([]byte, error) {
	f, err := parse(b, formatLocal)
	if err != nil {
		return nil, err
	}
	k, err := localKey(keys)
	if err != nil {
		return nil, err
	}
	p, err := f.open(k)
	if err != nil {
		return nil, err
	}
	return p.Data, nil
}

func localKey(keys Keys) ([]byte, error) {
	s, err := keys.Stored(localAccount)
	if errors.Is(err, keychain.ErrNotFound) {
		return nil, ErrNoKey
	}
	if err != nil {
		return nil, err
	}
	var k []byte
	if json.Unmarshal([]byte(s.Value), &k) != nil || len(k) != 32 {
		return nil, ErrNoKey
	}
	return k, nil
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
