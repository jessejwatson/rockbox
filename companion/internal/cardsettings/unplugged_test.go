// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/vault"
)

func (c *vcomputer) unplugged(fn func(s *Store, mount string) error) {
	c.t.Helper()
	c.do(func(s *Store) (*Report, error) { return nil, s.Unplugged(fn) })
}

// SET-T03: the vault's actions work without a card, and reach it later.
func TestUnplugged(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.unplugged(func(s *Store, mount string) error {
		_, err := s.CreateVault(mount, pass)
		return err
	})
	a.merge(card)
	b.merge(card)
	want(t, "locked for B", b.secret(home), none)
	b.unlock(card, pass)
	want(t, "B has what A had", b.secret(home), "SECRET-home")

	// another passphrase, while away
	a.unplugged(func(s *Store, mount string) error {
		_, err := s.ChangeVaultPassphrase(mount, pass2)
		return err
	})
	a.merge(card)
	want(t, "B needs the new one", b.merge(card).Vault, vault.Locked)
	b.do(func(s *Store) (*Report, error) {
		if _, err := s.UnlockVault(card, pass); !errors.Is(err, vault.ErrPassphrase) {
			t.Error("the old one still works:", err)
		}
		return s.UnlockVault(card, pass2)
	})

	// a removal everywhere, while away
	a.unplugged(func(s *Store, mount string) error {
		_, err := s.RemoveServerEverywhere(mount, a.cfg().Servers[0])
		return err
	})
	want(t, "gone from A", a.serverNames(), []string{"Proxy"})
	a.merge(card)
	b.merge(card)
	want(t, "gone from B", b.serverNames(), []string{"Proxy"})
	want(t, "with its password", b.secret(home), none)

	if l, _ := os.ReadDir(tmp); len(l) > 0 {
		t.Error("left behind:", l[0].Name())
	}
}

// A look without a card isn't taken for one at a card.
func TestUnpluggedNotes(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	a.do(func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass2) })
	b.merge(card).Notes(b.keys)
	b.edit(func(c *config.Config) { c.Podcasts.Subscribe("Later", "https://pods.example/l?token=SECRET-l") })
	b.merge(card).Notes(b.keys)
	b.store()
	was, _ := os.ReadFile(SidePath())
	b.unplugged(func(s *Store, mount string) error {
		st, err := s.VaultStatus(mount)
		if err != nil || st.State != vault.Open || len(st.Items) == 0 {
			t.Errorf("%v %+v", err, st)
		}
		return nil
	})
	now, _ := os.ReadFile(SidePath())
	var x, y side
	json.Unmarshal(was, &x)
	json.Unmarshal(now, &y)
	want(t, "told", y.Told, x.Told)
	want(t, "told what's left off", y.ToldLeft, x.ToldLeft)
	want(t, "cards met", len(y.Last), len(x.Last))
	r := b.merge(card)
	want(t, "still not on the card", len(r.LeftOff), 1)
	want(t, "and not said again", len(r.Notes(b.keys)), 0)
}

func TestUnpluggedCleansUp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	a := full(t)
	bad := errors.New("no")
	a.store()
	err := a.store().Unplugged(func(s *Store, mount string) error {
		if fi, _ := os.Stat(mount); fi.Mode().Perm() != 0o700 {
			t.Error(fi.Mode())
		}
		return bad
	})
	if !errors.Is(err, bad) {
		t.Error(err)
	}
	if l, _ := filepath.Glob(tmp + "/*"); len(l) > 0 {
		t.Error("left behind:", strings.Join(l, " "))
	}
}

func TestComputers(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	b.merge(card)
	raw, _ := os.ReadFile(Path(card))
	d := newDoc()
	json.Unmarshal(raw, d)
	for id := range d.Computers {
		d.Computers[id] = "zz-laptop"
	}
	raw, _ = json.Marshal(d)
	os.WriteFile(Path(card), raw, 0o644)
	a.merge(card)
	l, err := a.store().Computers()
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the others", l, []string{"zz-laptop"})
}
