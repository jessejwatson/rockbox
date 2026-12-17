// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/vault"
)

// Removing a server everywhere (SET-T04). Signing out of one is one
// computer's own (ownRemoval), so its password stays in the vault for the
// others. This is the other thing: an item in the vault says the server is
// removed, and each computer that opens the vault drops it, with its
// password. It's believed only from the vault: anyone can edit
// settings.json, and could sign every computer out.
//
// The item is keyRemoved + the server's key, its value the server. It's
// live while the removal stands, and a tombstone once the server was added
// again. It isn't a tombstone of the server itself, because companions
// before this one drop those from a vault; this one they carry along.
const keyRemoved = "removed/server/"

// ErrNoServer is a server that's neither here nor on the card.
var ErrNoServer = errors.New("there's no such server here or on the card")

func removedLabel(key string, v json.RawMessage) string {
	return label(keyServer+strings.TrimPrefix(key, keyRemoved), v) + ", removed everywhere"
}

// takeRemoved is takeSecret for a removal.
func takeRemoved(key string, v any) (any, bool) {
	var s server
	ok := as(v, &s) && isHTTP(s.URL) && key == keyRemoved+config.ServerKey(config.Server{URL: s.URL, Username: s.Username})
	return s, ok
}

// Servers are the servers that can be removed everywhere: this computer's
// and the card's.
func (s *Store) Servers(mount string) ([]config.Server, error) {
	unlock, err := config.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	out := slices.Clone(cfg.Servers)
	docs := make([]*Doc, 0, 2)
	if card, err := readCard(mount); err != nil {
		return nil, err
	} else if card != nil {
		docs = append(docs, card)
	}
	v, err := vault.Load(mount, s.keys())
	if err != nil {
		return nil, err
	}
	vs := &vaultSide{v: v}
	if vs.read(); vs.card != nil {
		docs = append(docs, vs.card)
	}
	for _, d := range docs {
		for k, v := range d.values() {
			var x server
			if !strings.HasPrefix(k, keyServer) || json.Unmarshal(v, &x) != nil {
				continue
			}
			sv := config.Server{Name: x.Name, URL: x.URL, Username: x.Username}
			if !slices.ContainsFunc(out, func(o config.Server) bool { return config.ServerKey(o) == config.ServerKey(sv) }) {
				out = append(out, sv)
			}
		}
	}
	return out, nil
}

// RemoveServerEverywhere takes a server and its password off the card and
// this computer, and off every other one when it next sees the card. The
// card's vault has to be open here.
func (s *Store) RemoveServerEverywhere(mount string, sv config.Server) (*Report, error) {
	return s.exchange(mount, modeMerge, request{op: opRemoveServer, server: sv})
}

// removals carries out the vault's removals: before anything is applied,
// in the documents (sd, vs) and in f. mine are this computer's server items
// as they were before the card's were merged. It reports whether the card
// had something that's now removed.
func (vs *vaultSide) removals(s *Store, f *files, sd *side, mine map[string]Item, req request) (onCard bool) {
	if vs.sd == nil {
		return false
	}
	all := vs.sd.Doc
	if vs.card != nil {
		all = merge(vs.sd.Doc, vs.card)
	}
	if req.op == opRemoveServer {
		key := config.ServerKey(req.server)
		v, _ := canon(server{Name: req.server.Name, URL: req.server.URL, Username: req.server.Username})
		at := s.now().Truncate(time.Millisecond)
		for _, x := range []Item{mine[keyServer+key], sd.Doc.Items[keyServer+key], all.Items[keyServer+key], all.Items[keySecretServer+key], all.Items[keyRemoved+key]} {
			if !at.After(x.UpdatedAt) {
				at = x.UpdatedAt.Add(time.Millisecond)
			}
		}
		it := Item{Value: v, UpdatedAt: at, UpdatedBy: vs.sd.Computer}
		delete(vs.sd.Doc.Items, keyRemoved+key) // not known before: see again below
		all.Items[keyRemoved+key] = it
	}
	var keys []string
	for k := range all.Items {
		if strings.HasPrefix(k, keyRemoved) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		it := all.Items[k]
		key := strings.TrimPrefix(k, keyRemoved)
		sk, pk := keyServer+key, keySecretServer+key
		known, had := vs.sd.Doc.Items[k]
		have := slices.ContainsFunc(f.cfg.Servers, func(x config.Server) bool { return config.ServerKey(x) == key })
		// here since it was removed here, so the user added it again; or
		// added, or given another password, after it was removed
		again := have && (had && !known.Deleted || mine[sk].UpdatedAt.After(it.UpdatedAt)) || all.Items[pk].UpdatedAt.After(it.UpdatedAt)
		if !it.Deleted && again && req.op != opRemoveServer {
			at := s.now().Truncate(time.Millisecond)
			if !at.After(it.UpdatedAt) {
				at = it.UpdatedAt.Add(time.Millisecond)
			}
			it = Item{Deleted: true, UpdatedAt: at, UpdatedBy: vs.sd.Computer}
		}
		vs.sd.Doc.Items[k] = it
		if it.Deleted {
			if vs.sd.Dropped[key] { // only because of the removal: it may come back
				delete(vs.sd.Dropped, key)
				delete(sd.Removed, sk)
				delete(vs.sd.Removed, sk)
				delete(vs.sd.Removed, pk)
			}
			continue
		}
		if !sd.Removed[sk] && !vs.sd.Removed[sk] { // else the user removed it here before
			if vs.sd.Dropped == nil {
				vs.sd.Dropped = map[string]bool{}
			}
			vs.sd.Dropped[key] = true
		}
		// until it's added again, an older companion's copy stays out too
		sd.Removed[sk], vs.sd.Removed[sk], vs.sd.Removed[pk] = true, true, true
		f.cfg.Servers = slices.DeleteFunc(f.cfg.Servers, func(x config.Server) bool { return config.ServerKey(x) == key })
		if _, ok := sd.Doc.Items[sk]; ok {
			onCard = true
		}
		delete(sd.Doc.Items, sk)
		for _, d := range []*Doc{vs.sd.Doc, vs.card} {
			if d == nil {
				continue
			}
			for _, x := range []string{sk, pk} {
				if _, ok := d.Items[x]; ok {
					onCard = true
				}
				delete(d.Items, x)
			}
		}
		if _, ok := vs.cur[pk]; ok {
			vs.drop = append(vs.drop, pk)
		}
	}
	if vs.card != nil && onCard {
		vs.v.DropBackup = true // the password is in it
	}
	return onCard
}

// removedAccount is the keychain account of a server that a removal names.
func removedAccount(it Item) string {
	var x server
	if it.Deleted || json.Unmarshal(it.Value, &x) != nil || x.URL == "" {
		return ""
	}
	return keychain.Account(x.Username, x.URL)
}

// LeftOff is a setting that isn't on the card because it has a secret in
// it, and there's no vault there that this computer can open.
type LeftOff struct {
	Name string // "podcast Paid", never its address
	Why  string
}

// leftOff are the ones among this computer's settings files. With a vault
// here that isn't open on this card (after a change of passphrase), only
// what changed since it last was.
func (f *files) leftOff(vs *vaultSide) []LeftOff {
	if vs.card != nil {
		return nil
	}
	_, _, secret := f.all()
	titles := map[string]string{}
	for _, s := range sections(f.brief) {
		m, _ := s.(map[string]any)
		titles[sectionID(s)] = label(keySection+sectionID(s), mustCanon(map[string]any{"title": m["title"]}))
	}
	var out []LeftOff
	for k, v := range secret {
		if vs.sd != nil {
			// another computer's change came from a vault; this one's time is
			// by the same clock as met
			it := vs.sd.Doc.Items[k]
			if met := vs.sd.Met[vs.v.ID]; !met.IsZero() && (it.UpdatedBy != vs.sd.Computer || !met.Before(it.UpdatedAt)) {
				continue // it's in there
			}
		}
		x, err := decode(v)
		if err != nil {
			continue
		}
		l := LeftOff{Name: label(k, v), Why: "it's a secret"}
		login := hasLogin(x)
		if login {
			l.Why = "its address has a login in it"
		}
		if item, ok := strings.CutPrefix(k, keyPrivate); ok {
			name := label(item, nil)
			if id, ok := strings.CutPrefix(item, keySection); ok {
				name = titles[id]
				if m, ok := x.(map[string]any); ok && !login && (m["calendars"] != nil || m["url"] != nil) {
					l.Why = "it's a private link"
				}
			}
			l.Name = "the address for " + name
			if !login && l.Why == "it's a secret" {
				l.Name = "a key in " + name
			}
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b LeftOff) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func mustCanon(v any) json.RawMessage { b, _ := canon(v); return b }

// hasLogin looks for a URL with a login at any depth.
func hasLogin(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		for _, x := range v {
			if hasLogin(x) {
				return true
			}
		}
		return false
	case []any:
		return slices.ContainsFunc(v, hasLogin)
	}
	return hasSecretURL(v)
}

// leftOffNote is what the sync says about them.
func leftOffNote(l []LeftOff, st vault.State) string {
	by := map[string][]string{}
	var whys []string
	for _, x := range l {
		if by[x.Why] == nil {
			whys = append(whys, x.Why)
		}
		by[x.Why] = append(by[x.Why], x.Name)
	}
	slices.Sort(whys)
	var parts []string
	for _, w := range whys {
		parts = append(parts, strings.Join(by[w], ", ")+" ("+w+")")
	}
	return fmt.Sprintf("Not on the card: %s. %s", strings.Join(parts, "; "), LeftOffFix(st))
}

// LeftOffFix says how they'd travel.
func LeftOffFix(st vault.State) string {
	switch st {
	case vault.None:
		return "They travel only in an encrypted vault: quaver vault create"
	case vault.Locked:
		return "They travel once the card's vault is open here: quaver vault unlock"
	}
	return "They travel once the card's vault can be read again: quaver vault status"
}

// tellLeftOff says whether there's one the user wasn't told about.
func (s *Store) tellLeftOff(l []LeftOff) bool {
	unlock, err := config.Lock()
	if err != nil {
		return false
	}
	defer unlock()
	sd, err := loadSide()
	if err != nil {
		return false
	}
	said := len(sd.ToldLeft)
	for _, x := range l {
		if !slices.Contains(sd.ToldLeft, x.Name) {
			sd.ToldLeft = append(sd.ToldLeft, x.Name)
		}
	}
	return len(sd.ToldLeft) > said && sd.save() == nil
}
