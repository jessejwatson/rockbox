// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	gosync "sync"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/kids"
	"quaver/internal/profile"
	"quaver/internal/vault"
)

// The vault's side of a merge (SET-T01). It's a second document, with the
// same items, times and tombstones as settings.json, merged by the same
// code. This computer's copy of it (LocalVaultPath) is encrypted too, with
// a key of its own, so a change made while the card is away or its vault is
// locked gets its time, and travels later.

// Keys is the computer's keychain: *keychain.Auto.
type Keys interface {
	vault.Keys
	SetAt(account string, s keychain.Secret, at time.Time) error
	Changed(account string) (at time.Time, deleted bool)
	Move(from, to string) error
}

// LocalVaultPath is this computer's encrypted copy of what's in its vaults.
func LocalVaultPath() string { return filepath.Join(config.Dir(), "vault.json") }

// The errors of the vault's commands, besides package vault's.
var (
	ErrVaultExists = errors.New("this card has a vault already")
	ErrVaultHere   = errors.New("this computer has a vault already: the next sync puts it on this card")
	ErrVaultFine   = errors.New("the card's vault isn't damaged")
	ErrVaultNotOn  = errors.New("settings don't travel on the card: turn them on with quaver config set sync_settings_to_card on")
)

type vaultOp int

const (
	opNone vaultOp = iota
	opCreate
	opUnlock
	opChange
	opReset
	opRepair
	opRemoveServer
)

// request is what to do with the vault during an exchange.
type request struct {
	op         vaultOp
	passphrase string
	server     config.Server // opRemoveServer
	// profiles looks at or changes the profiles once this computer and
	// they met (SET-T02); an error stops it before anything is written
	profiles func(*own, profile.Items) error
}

// CreateVault makes a vault on the card, with what this computer has.
func (s *Store) CreateVault(mount, passphrase string) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opCreate, passphrase: passphrase})
}

// UnlockVault opens the card's vault on this computer, from now on, and
// merges. vault.ErrPassphrase: nothing was changed.
func (s *Store) UnlockVault(mount, passphrase string) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opUnlock, passphrase: passphrase})
}

// ChangeVaultPassphrase needs an open vault. The other computers are locked
// out until they're given the new passphrase.
func (s *Store) ChangeVaultPassphrase(mount, passphrase string) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opChange, passphrase: passphrase})
}

// ResetVault replaces the card's vault with a new one that has what this
// computer has: for a forgotten passphrase. What only another computer put
// in the old one is gone from the card.
func (s *Store) ResetVault(mount, passphrase string) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opReset, passphrase: passphrase})
}

// RepairVault writes a damaged vault again, under the same passphrase, from
// what this computer has.
func (s *Store) RepairVault(mount string) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opRepair})
}

// vaultSide is the vault during an exchange.
type vaultSide struct {
	v    *vault.Vault               // the card's
	card *Doc                       // what's in it; nil unless it's open
	sd   *side                      // this computer's copy; nil if it has no vault
	was  []byte                     // sd as it was read
	cur  map[string]json.RawMessage // this computer's items as they are
	used map[string]string          // the keychain accounts in use, by item key
	drop []string                   // passwords of servers removed everywhere, by item key
}

func (s *Store) keys() Keys {
	if s.Keys != nil {
		return s.Keys
	}
	return keychain.Default
}

// loadLocal is this computer's copy; nil if it has none, or none it can
// read. Then it's only replaced once a card's vault is open here: another
// program of this user's may still have its key (an agent that runs without
// the desktop's keyring doesn't).
func (s *Store) loadLocal(computer string) (*side, []byte, error) {
	b, err := os.ReadFile(LocalVaultPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	sd := &side{}
	b, err = vault.OpenLocal(s.keys(), b)
	switch {
	case errors.Is(err, vault.ErrNoKey) || errors.Is(err, vault.ErrDamaged):
		return nil, nil, nil
	case err != nil:
		return nil, nil, err // the keychain is locked, say: leave it all alone
	case json.Unmarshal(b, sd) != nil:
		sd = &side{}
	}
	sd.Computer = computer
	sd.normal()
	return sd, b, nil
}

func (s *Store) saveLocal(vs *vaultSide) error {
	if bytes.Equal(vs.was, vs.sd.compact()) {
		return nil
	}
	b, err := vault.SealLocal(s.keys(), vs.sd.compact())
	if err != nil {
		return err
	}
	return config.WriteAtomic(LocalVaultPath(), b, 0o600)
}

func (sd *side) compact() []byte { b, _ := json.Marshal(sd); return b }

// openVault looks at the card's vault, does what's asked, and stamps this
// computer's secrets. Nothing is written but a key that a right passphrase
// gave. It leaves the keychain alone when there's no vault anywhere.
func (s *Store) openVault(mount string, f *files, computer string, req request) (*vaultSide, error) {
	keys := s.keys()
	local, was, err := s.loadLocal(computer)
	if err != nil {
		return nil, err
	}
	v, err := vault.Load(mount, keys)
	if err != nil {
		return nil, err
	}
	vs := &vaultSide{v: v, sd: local, was: was}
	vs.read()
	usable := local != nil && vault.HasKey(keys, local.Vault)
	creating := false
	switch req.op {
	case opNone:
		if v.State == vault.None && usable { // a new card, or a reformatted one
			vs.v, err = vault.Again(mount, local.Vault, keys)
			vs.card = newDoc()
		}
	case opCreate:
		switch {
		case v.State != vault.None:
			return nil, ErrVaultExists
		case usable:
			return nil, ErrVaultHere
		}
		creating = true
		vs.v, err = vault.New(mount, req.passphrase, keys, s.now())
		vs.card = newDoc()
	case opUnlock: // done (exchange)
	case opChange:
		switch v.State {
		case vault.None:
			return nil, vault.ErrNone
		case vault.Damaged:
			return nil, vault.ErrDamaged
		case vault.Newer:
			return nil, vault.ErrNewer
		}
		vs.v, err = v.ChangePassphrase(req.passphrase, s.now())
	case opReset:
		switch v.State {
		case vault.None:
			return nil, vault.ErrNone
		case vault.Newer:
			return nil, vault.ErrNewer
		}
		creating = true
		vs.v, err = vault.New(mount, req.passphrase, keys, s.now())
		if vs.card == nil {
			vs.card = newDoc()
		}
	case opRepair:
		if v.State != vault.Damaged {
			return nil, ErrVaultFine
		}
		id := v.ID
		if !vault.HasKey(keys, id) && local != nil {
			id = local.Vault
		}
		vs.v, err = vault.Again(mount, id, keys)
		vs.card = newDoc()
	case opRemoveServer:
		switch v.State {
		case vault.None:
			return nil, vault.ErrNone
		case vault.Locked:
			return nil, vault.ErrLocked
		case vault.Damaged:
			return nil, vault.ErrDamaged
		case vault.Newer:
			return nil, vault.ErrNewer
		}
	}
	if err != nil {
		return nil, err
	}
	if vs.card != nil && vs.sd == nil {
		vs.sd = &side{Computer: computer}
		vs.sd.normal()
	}
	if vs.sd == nil {
		return vs, nil
	}
	if vs.card != nil && (vs.sd.Vault == "" || req.op != opNone) {
		vs.sd.Vault = vs.v.ID // the one a card without any gets
	}
	f.vaulted = true
	s.stampSecrets(vs, f, creating)
	return vs, nil
}

// read takes the document out of an open vault.
func (vs *vaultSide) read() {
	vs.card = nil
	if vs.v.State != vault.Open {
		return
	}
	d, err := parseWith(vs.v.Data, takeSecret)
	switch {
	case errors.Is(err, ErrNewer):
		vs.v.State = vault.Newer
	case err != nil:
		vs.v.State = vault.Damaged
	default:
		vs.card = d
	}
}

// look reads this computer's items for the vault: from its files, and from
// the keychain the accounts its settings use and those in the vault.
func (s *Store) look(vs *vaultSide, f *files) {
	_, _, vs.cur = f.all()
	vs.used = f.accounts()
	for k, it := range vs.sd.Doc.Items {
		if key, ok := strings.CutPrefix(k, keyRemoved); ok && vs.used[keySecretServer+key] == "" {
			if a := removedAccount(it); a != "" { // one the keychain didn't delete
				vs.used[keySecretServer+key] = a
			}
			continue
		}
		if a := f.account(k, vs.used); a != "" && strings.HasPrefix(k, keySecret) {
			vs.used[k] = a
		}
	}
	for k, a := range vs.used {
		if sec, err := s.keys().Stored(a); err == nil && sec.Value != "" {
			vs.cur[k] = secretValue(sec)
		}
	}
}

// stampSecrets is stamp for the vault's items. creating: this computer's
// secrets are the vault's first, so one set before quaver kept times counts
// as set now; otherwise it gives way to what the vault has.
func (s *Store) stampSecrets(vs *vaultSide, f *files, creating bool) {
	s.look(vs, f)
	now := s.now().Truncate(time.Millisecond)
	s.stampItems(vs.sd, stamping{cur: vs.cur, skip: held(f.cfg),
		at: func(k string, was bool) time.Time {
			if !strings.HasPrefix(k, keySecret) {
				return s.changedAt(f, k)
			}
			t, _ := s.keys().Changed(vs.used[k])
			t = t.Truncate(time.Millisecond)
			switch old := vs.sd.Doc.Items[k]; {
			case !t.IsZero() && !t.After(now) && (!was || t.After(old.UpdatedAt)):
				return t
			case was || creating || t.After(now): // changed by something that keeps no time
				return now
			}
			return time.Unix(0, 0).UTC()
		},
		gone: func(k string) bool {
			if !strings.HasPrefix(k, keySecret) {
				return f.there(k)
			}
			if strings.HasPrefix(k, keySecretServer) && vs.used[k] == "" {
				return f.cfgThere // its server was removed
			}
			a := vs.used[k]
			if a == "" {
				a = strings.TrimPrefix(k, keySecret)
			}
			// a keychain that's new, or was reset, deletes nothing
			_, deleted := s.keys().Changed(a)
			return deleted
		}})
}

// merge merges the two documents and puts the result in f (in memory). It
// returns what to do in the keychain.
func (vs *vaultSide) merge(s *Store, f *files, how mode, skip func(string) bool) (todo map[string]Item) {
	if vs.card != nil {
		dropHeld(vs.sd, vs.card, skip)
	}
	for k := range vs.sd.Removed {
		delete(vs.sd.Doc.Items, k)
	}
	if vs.card != nil {
		if how != modeMerge {
			s.override(vs.sd, vs.card, how, skip)
		}
		vs.sd.Doc = merge(vs.sd.Doc, vs.card)
	}
	vs.sd.Doc.expire(s.now())
	not := func(k string) bool { return skip(k) || vs.sd.Removed[k] }
	f.apply(vs.sd.Doc, not)
	f.putSecrets(vs.sd.Doc, not)

	todo = map[string]Item{}
	before := vs.used // a removed section's header was in use until now
	vs.used = f.accounts()
	for k, it := range vs.sd.Doc.Items {
		if !strings.HasPrefix(k, keySecret) || not(k) {
			continue
		}
		a := f.account(k, vs.used)
		if a == "" && it.Deleted {
			a = before[k]
		}
		old, have := vs.cur[k]
		if a == "" || (it.Deleted && !have) || (!it.Deleted && have && bytes.Equal(old, it.Value)) {
			continue
		}
		vs.used[k], todo[k] = a, it
	}
	for _, k := range vs.drop {
		vs.used[k], todo[k] = before[k], Item{Deleted: true}
	}
	return todo
}

// after are this computer's items once todo is done.
func (vs *vaultSide) after(f *files, todo map[string]Item) map[string]json.RawMessage {
	_, _, out := f.all()
	for k, v := range vs.cur {
		if strings.HasPrefix(k, keySecret) {
			out[k] = v
		}
	}
	for k, it := range todo {
		if it.Deleted {
			delete(out, k)
		} else {
			out[k] = it.Value
		}
	}
	return out
}

// store does todo in the keychain. What fails is as it was in after, so the
// next merge tries again.
func (vs *vaultSide) store(s *Store, todo map[string]Item, after map[string]json.RawMessage) {
	for k, it := range todo {
		var err error
		if it.Deleted {
			err = s.keys().Delete(vs.used[k])
		} else {
			var x secret
			if err = json.Unmarshal(it.Value, &x); err == nil {
				err = s.keys().SetAt(vs.used[k], keychain.Secret{Kind: x.Kind, Value: x.Value}, it.UpdatedAt)
			}
		}
		if err == nil {
			continue
		}
		s.log().Warn("the keychain didn't take a secret from the card's vault", "what", label(k, nil), "err", err)
		if v, had := vs.cur[k]; had {
			after[k] = v
		} else {
			delete(after, k)
		}
	}
}

// write puts the document in the card's vault, if it isn't what's there.
func (vs *vaultSide) write() (bool, error) {
	b, err := json.Marshal(vs.sd.Doc)
	if err != nil {
		return false, errors.New("the vault's contents can't be written")
	}
	if !vs.v.Stale && bytes.Equal(b, vs.v.Data) {
		return false, nil
	}
	return true, vs.v.Write(b)
}

// renamed moves a section's secrets to its new id (separate).
func (s *Store) renamed(section any, from, to string) {
	old, _ := section.(map[string]any)
	if old == nil {
		return
	}
	was := map[string]any{}
	for k, v := range old {
		was[k] = v
	}
	was["id"] = from
	now := headerAccounts(section)
	moved := map[string]string{keyPrivate + keySection + from: keyPrivate + keySection + to}
	for i, a := range headerAccounts(was) {
		if err := s.keys().Move(a, now[i]); err != nil {
			s.log().Warn("a briefing section's header value has to be set again", "section", to, "err", err)
			continue
		}
		moved[keySecret+a] = keySecret + now[i]
	}
	sd, b, err := s.loadLocal("")
	if sd == nil || err != nil {
		return
	}
	for a, b := range moved {
		if it, ok := sd.Doc.Items[a]; ok {
			sd.Doc.Items[b] = it
			delete(sd.Doc.Items, a)
		}
		if v, ok := sd.Seen[a]; ok {
			sd.Seen[b] = v
			delete(sd.Seen, a)
		}
	}
	if err := s.saveLocal(&vaultSide{sd: sd, was: b}); err != nil {
		s.log().Warn("couldn't write this computer's copy of the vault", "err", err)
	}
}

// vaultNote is what to tell the user about the vault's state, and what
// identifies it: it's said once (Report.Notes).
func (vs *vaultSide) vaultNote() (note, mark string) {
	mark = vs.v.Mark()
	if vs.v.Repaired {
		return "The card's vault was damaged. Quaver used the copy before the last change, and wrote it again.", "repaired"
	}
	switch vs.v.State {
	case vault.Locked:
		switch {
		case vs.v.Changed:
			note = "The vault's passphrase was changed on another computer. To share passwords, private links and this computer's own settings again: quaver vault unlock"
		case vs.sd != nil && vs.sd.Vault != vs.v.ID:
			note = "This card's vault isn't the one this computer knows. To merge them, give this card's passphrase: quaver vault unlock"
		default:
			note = "This card has passwords, private links and computers' own settings in an encrypted vault. To use them on this computer: quaver vault unlock"
		}
	case vault.Damaged:
		note = "The card's vault is damaged, so passwords and this computer's own settings don't travel. To write it again from this computer: quaver vault repair"
		if vs.sd == nil {
			note = "The card's vault is damaged, so passwords and this computer's own settings don't travel. To write it again, use a computer that had it open: quaver vault repair"
		}
	case vault.Newer:
		note = "The card's vault is from a newer quaver: upgrade this one to share passwords, private links and its own settings."
	}
	return note, mark
}

// tellOnce says whether a note about the vault is new to the user.
func (s *Store) tellOnce(mark string) bool {
	unlock, err := config.Lock()
	if err != nil {
		return false
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil || sd.Told == mark {
		return false
	}
	sd.Told = mark
	return sd.save() == nil
}

// VaultStatus is a card's vault, for people.
type VaultStatus struct {
	State vault.State
	// Changed: it's locked because its passphrase was changed elsewhere.
	// Other: it's locked, and this computer has another vault.
	Changed, Other bool
	// Here: this computer has a vault.
	Here bool
	// Items are what's in an open one, without their values.
	Items []string
	// LeftOff are settings here that aren't on the card.
	LeftOff []LeftOff
}

// VaultStatus looks at the card's vault and writes nothing.
func (s *Store) VaultStatus(mount string) (*VaultStatus, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	local, _, err := s.loadLocal("")
	if err != nil {
		return nil, err
	}
	v, err := vault.Load(mount, s.keys())
	if err != nil {
		return nil, err
	}
	vs := &vaultSide{v: v, sd: local}
	vs.read()
	out := &VaultStatus{State: v.State, Changed: v.Changed, Here: local != nil && vault.HasKey(s.keys(), local.Vault)}
	out.Other = v.State == vault.Locked && !v.Changed && out.Here && local.Vault != v.ID
	if vs.card != nil {
		for k, x := range vs.card.values() {
			if l := label(k, x); l != "profile settings" { // its name is there
				out.Items = append(out.Items, l)
			}
		}
		sort.Strings(out.Items)
	}
	if v.State != vault.Open && !(v.State == vault.None && out.Here) { // the next merge puts it there
		f, err := readFiles()
		if err != nil {
			return nil, err
		}
		if local != nil {
			sd, err := loadSide()
			if err != nil {
				return nil, err
			}
			local.Computer = sd.Computer
		}
		if f.cfg.SyncSettingsOn() {
			out.LeftOff = f.leftOff(vs)
		}
	}
	return out, nil
}

// The terminal UI merges every couple of seconds. With a vault, that would
// ask the keychain for each secret every time (on a Mac, a process each), so
// a merge with nothing changed since the last is answered from here. What's
// compared is the files' contents: each write of a vault differs.
var (
	quietMu gosync.Mutex
	quiet   = map[string]quietMerge{}
)

type quietMerge struct {
	sum    [sha256.Size]byte
	at     time.Time
	report Report
}

// quietFor is how long that's trusted: the keychain can be changed by
// something that isn't quaver.
const quietFor = time.Minute

func filesSum(mount string) [sha256.Size]byte {
	h := sha256.New()
	for _, p := range []string{Path(mount), vault.Path(mount), config.BackupPath(vault.Path(mount)), config.Path(), briefing.Path(), kids.Path(),
		SidePath(), LocalVaultPath(), ProfileStatePath(), keychain.TimesPath()} {
		b, err := os.ReadFile(p)
		fmt.Fprintf(h, "%v %d\n", err == nil, len(b))
		h.Write(b)
	}
	return [sha256.Size]byte(h.Sum(nil))
}

func quietKey(mount string) string { return mount + "\x00" + config.Dir() }

func (s *Store) wasQuiet(mount string) *Report {
	quietMu.Lock()
	defer quietMu.Unlock()
	q, ok := quiet[quietKey(mount)]
	if d := s.now().Sub(q.at); !ok || d < 0 || d >= quietFor || q.sum != filesSum(mount) {
		return nil
	}
	r := q.report
	r.store = s
	return &r
}

func (s *Store) nowQuiet(mount string, r *Report) {
	quietMu.Lock()
	defer quietMu.Unlock()
	quiet[quietKey(mount)] = quietMerge{sum: filesSum(mount), at: s.now(), report: Report{Vault: r.Vault, LeftOff: r.LeftOff, note: r.note, mark: r.mark, Waiting: r.Waiting, Profile: r.Profile}}
}

// dropHeld takes what's kept off the card (About me) out of both
// documents: what this computer put there comes off; another's stays, but
// isn't put back from the copy here once that one took it off.
func dropHeld(sd *side, card *Doc, skip func(string) bool) (dropped bool) {
	for k := range sd.Doc.Items {
		if skip(k) {
			delete(sd.Doc.Items, k)
		}
	}
	for k, it := range card.Items {
		if skip(k) && it.UpdatedBy == sd.Computer {
			delete(card.Items, k)
			dropped = true
		}
	}
	return dropped
}
