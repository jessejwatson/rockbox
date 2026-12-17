// SPDX-License-Identifier: GPL-2.0-or-later

package vault

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"quaver/internal/config"
)

// State is a card's vault as this computer sees it.
type State int

const (
	// None: the card has no vault.
	None State = iota
	// Locked: this computer hasn't been given its passphrase, or not since
	// it was changed.
	Locked
	// Open: this computer has the key.
	Open
	// Damaged: it can't be read, whatever the passphrase.
	Damaged
	// Newer: a newer quaver wrote it.
	Newer
)

func (s State) String() string {
	return [...]string{"none", "locked", "open", "damaged", "from a newer quaver"}[s]
}

// Path is the vault on a card.
func Path(mount string) string { return filepath.Join(mount, ".quaver", "vault.json") }

// Vault is a card's vault. Only an open one (State) has Data.
type Vault struct {
	State State
	// ID is the vault's, when it can be read.
	ID string
	// Changed: it's locked because its passphrase was changed elsewhere.
	Changed bool
	// Data is what's in it.
	Data []byte
	// Stale: it should be written even if Data stays the same. It was read
	// from its backup, or has the passphrase before the last change.
	Stale bool
	// Repaired: the file was damaged, and the copy before it was used.
	Repaired bool
	// DropBackup: Write leaves no backup, which would still have what was
	// just taken out.
	DropBackup bool

	mount string
	keys  Keys
	kdf   kdf
	key   []byte
	set   time.Time
	fresh bool // a new key: not in the keychain or on the card until Write
}

// Mark identifies a locked vault and its passphrase: it changes when
// either does.
func (v *Vault) Mark() string {
	return v.State.String() + ":" + v.ID + ":" + base64.StdEncoding.EncodeToString(v.kdf.Salt)
}

func read(p string) (*file, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxSize {
		return nil, ErrDamaged
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return parse(b, format)
}

// Load looks at the card's vault, and opens it if this computer has the
// key. It asks for nothing and writes nothing. An error is the card's or
// the keychain's; what's wrong with the vault itself is its State.
func Load(mount string, keys Keys) (*Vault, error) {
	v := &Vault{mount: mount, keys: keys}
	p := Path(mount)
	f, err := read(p)
	missing := errors.Is(err, fs.ErrNotExist)
	switch {
	case errors.Is(err, ErrNewer):
		v.State = Newer
		return v, nil
	case err == nil:
		if err := v.use(f); err != nil {
			return nil, err
		}
		if v.State == Open {
			v.Stale = v.Stale || leftover(p, f)
		}
		if v.State != Damaged {
			return v, nil
		}
	case !missing && !errors.Is(err, ErrDamaged):
		return nil, err
	}
	// a write that stopped, or a damaged file: the copy before it
	bak, berr := read(config.BackupPath(p))
	if berr == nil {
		old := *v
		if err := v.use(bak); err != nil {
			return nil, err
		}
		if v.State == Open {
			v.Stale, v.Repaired = true, true
			return v, nil
		}
		if v.State == Locked && f == nil {
			return v, nil
		}
		*v = old
	}
	v.State = Damaged
	if missing && errors.Is(berr, fs.ErrNotExist) {
		v.State = None
	}
	return v, nil
}

// leftover says the backup is from before a change of passphrase or a
// reset: a write that stopped before removing it.
func leftover(p string, f *file) bool {
	bak, err := read(config.BackupPath(p))
	return err == nil && (bak.ID != f.ID || !bak.KDF.same(*f.KDF))
}

// use makes v the vault in f, opened if there's a key for it.
func (v *Vault) use(f *file) error {
	v.ID, v.kdf = f.ID, *f.KDF
	l, err := ring(v.keys, f.ID)
	if err != nil {
		return err
	}
	v.State, v.Changed = Locked, len(l) > 0
	for _, k := range l {
		if !k.KDF.same(v.kdf) {
			continue
		}
		v.Changed = false
		p, err := f.open(k.Key)
		if err != nil {
			v.State = Damaged
			return nil
		}
		v.State, v.key, v.set, v.Data = Open, k.Key, p.Set, p.Data
		if l[0].Set.After(p.Set) { // the passphrase was changed since, on another card
			v.kdf, v.key, v.set, v.Stale = l[0].KDF, l[0].Key, l[0].Set, true
		}
		return nil
	}
	return nil
}

// Unlock opens the card's vault with its passphrase, and keeps the key in
// the keychain. Nothing is kept if the passphrase is wrong.
func Unlock(mount, passphrase string, keys Keys) (*Vault, error) {
	v, err := Load(mount, keys)
	if err != nil {
		return nil, err
	}
	switch v.State {
	case None:
		return nil, ErrNone
	case Newer:
		return nil, ErrNewer
	case Damaged:
		return nil, ErrDamaged
	case Open:
		return v, nil
	}
	for _, p := range []string{Path(mount), config.BackupPath(Path(mount))} {
		f, err := read(p)
		if err != nil {
			continue // Load found a good one
		}
		k := f.KDF.key(passphrase)
		pl, err := f.open(k)
		if err != nil {
			continue
		}
		if err := addKey(keys, f.ID, key{KDF: *f.KDF, Key: k, Set: pl.Set}); err != nil {
			return nil, err
		}
		if v, err = Load(mount, keys); err != nil || v.State == Open {
			return v, err
		}
	}
	return nil, ErrPassphrase
}

// New is a vault with a new id and passphrase for the card, empty. Nothing
// is written before Write: then it replaces what's there.
func New(mount, passphrase string, keys Keys, now time.Time) (*Vault, error) {
	return renew(mount, config.NewID(), passphrase, keys, now)
}

// ChangePassphrase is v, which is open, with another passphrase. Nothing is
// written before Write. Other computers then need the new one.
func (v *Vault) ChangePassphrase(passphrase string, now time.Time) (*Vault, error) {
	if v.State != Open {
		return nil, ErrLocked
	}
	if !now.After(v.set) { // a clock that's behind
		now = v.set.Add(time.Millisecond)
	}
	n, err := renew(v.mount, v.ID, passphrase, v.keys, now)
	if err == nil {
		n.Data = v.Data
	}
	return n, err
}

func renew(mount, id, passphrase string, keys Keys, now time.Time) (*Vault, error) {
	if err := CheckPassphrase(passphrase); err != nil {
		return nil, err
	}
	k := defaultKDF()
	return &Vault{State: Open, ID: id, Stale: true, mount: mount, keys: keys, kdf: k, key: k.key(passphrase),
		set: now.UTC().Truncate(time.Millisecond), fresh: true}, nil
}

// Again is vault id, which this computer has the key of, for a card that
// has none, or a damaged one. Nothing is written before Write.
func Again(mount, id string, keys Keys) (*Vault, error) {
	l, err := ring(keys, id)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, ErrNoKey
	}
	return &Vault{State: Open, ID: id, Stale: true, mount: mount, keys: keys, kdf: l[0].KDF, key: l[0].Key, set: l[0].Set}, nil
}

// Write puts data in the card's vault. The copy before stays as its
// backup, except after a change of passphrase or a reset.
func (v *Vault) Write(data []byte) error {
	if v.State != Open {
		return ErrLocked
	}
	b, err := seal(header{Format: format, Version: Version, ID: v.ID, KDF: &v.kdf}, v.key, payload{Set: v.set, Data: data})
	if err != nil {
		return err
	}
	p := Path(v.mount)
	// only this vault under this passphrase is worth keeping as a backup:
	// the old passphrase mustn't open what's left
	mine := func(b []byte) bool {
		f, err := parse(b, format)
		if err != nil || f.ID != v.ID || !f.KDF.same(v.kdf) {
			return false
		}
		_, err = f.open(v.key)
		return err == nil
	}
	if v.fresh {
		before, err := ring(v.keys, v.ID)
		if err != nil {
			return err
		}
		if err := addKey(v.keys, v.ID, key{KDF: v.kdf, Key: v.key, Set: v.set}); err != nil {
			return err
		}
		if err := config.WriteAtomic(p, b, 0o644); err != nil {
			_ = saveRing(v.keys, v.ID, before)
			return err
		}
	} else if err := config.WriteBackup(p, b, 0o644, mine); err != nil {
		return err
	}
	v.fresh, v.Stale, v.Data = false, false, data
	// last, so there's a good copy at every moment; if it stops before this,
	// Load sees what's left (leftover)
	if bak, err := os.ReadFile(config.BackupPath(p)); err == nil && (v.DropBackup || !mine(bak)) {
		_ = os.Remove(config.BackupPath(p))
	}
	config.SyncDir(filepath.Dir(p))
	return nil
}
