// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/vault"
)

const (
	pass  = "correct horse battery"
	pass2 = "another long phrase"
)

// vcomputer is a computer with a keychain of its own.
type vcomputer struct {
	*computer
	keys *keychain.Auto
}

func newVComputer(t *testing.T) *vcomputer {
	c := newComputer(t)
	k := &keychain.Auto{Keyring: &keychain.Memory{}, File: &keychain.File{Path: filepath.Join(c.dir, "credentials.json")},
		Getenv: func(string) string { return "" }}
	c.keys = k
	return &vcomputer{c, k}
}

func (c *vcomputer) merge(card string) *Report {
	c.t.Helper()
	return c.do(func(s *Store) (*Report, error) { return s.Merge(card) })
}

func (c *vcomputer) do(fn func(*Store) (*Report, error)) *Report {
	c.t.Helper()
	clock = clock.Add(time.Minute)
	r, err := fn(c.store())
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

func (c *vcomputer) create(card string) *Report {
	c.t.Helper()
	return c.do(func(s *Store) (*Report, error) { return s.CreateVault(card, pass) })
}

func (c *vcomputer) unlock(card, p string) *Report {
	c.t.Helper()
	return c.do(func(s *Store) (*Report, error) { return s.UnlockVault(card, p) })
}

func (c *vcomputer) state(card string) vault.State {
	c.t.Helper()
	st, err := c.store().VaultStatus(card)
	if err != nil {
		c.t.Fatal(err)
	}
	return st.State
}

// set stores a secret an hour later.
func (c *vcomputer) set(account, value string) {
	c.t.Helper()
	c.store()
	clock = clock.Add(time.Hour)
	if err := c.keys.SetAt(account, keychain.Secret{Kind: keychain.KindPassword, Value: value}, c.now()); err != nil {
		c.t.Fatal(err)
	}
}

func (c *vcomputer) secret(account string) string {
	c.store()
	s, err := c.keys.Stored(account)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	return s.Value
}

const (
	none   = "(no credential in keychain)"
	home   = "jesse@https://music.example"
	azure  = "briefing:voice:azure"
	header = "briefing:meter:X-Api-Key@https://meter.example"
)

func homeServer(c *config.Config) {
	c.Servers = append(c.Servers, config.Server{Name: "Home", URL: "https://music.example", Username: "jesse"})
}

const secretBriefing = `enabled: true
writer: {kind: ai, provider: openai-compatible, url: "https://ai.example/v1", model: m, api_key: SECRET-typed}
sections:
  - {id: work, kind: calendar, enabled: true, instruction: "skip lunch", calendars: ["https://cal.example/SECRET-ics/basic.ics"]}
  - {id: later, kind: instapaper, enabled: true, url: "https://instapaper.com/rss/SECRET-insta"}
  - {id: meter, kind: url, enabled: true, url: "https://meter.example/now", headers: [X-Api-Key], fields: [{label: Use, path: use}]}
  - {id: paid, kind: url, enabled: true, url: "https://api.example/x?api_key=SECRET-query"}
  - {id: run, kind: command, enabled: true, command: ["echo", "LOCAL"]}
`

// full is a computer with one of each secret.
func full(t *testing.T) *vcomputer {
	a := newVComputer(t)
	a.edit(homeServer)
	a.edit(func(c *config.Config) {
		c.Servers = append(c.Servers, config.Server{Name: "Proxy", URL: "https://me:SECRET-proxy@other.example", Username: "jesse"})
		c.Podcasts.Subscribe("Open", "https://pods.example/open")
		c.Podcasts.Subscribe("Paid", "https://pods.example/paid?auth=SECRET-feed")
		c.Podcasts.Subscribe("", "https://me:SECRET-user@pods.example/untitled")
	})
	a.brief(secretBriefing)
	a.set(home, "SECRET-home")
	a.set("jesse@https://me:SECRET-proxy@other.example", "SECRET-home2")
	a.set(azure, "SECRET-azure")
	a.set(header, "SECRET-header")
	a.set("briefing@https://ai.example/v1", "SECRET-ai")
	return a
}

func (c *vcomputer) wantAll(t *testing.T) {
	t.Helper()
	for acc, v := range map[string]string{home: "SECRET-home", "jesse@https://me:SECRET-proxy@other.example": "SECRET-home2",
		azure: "SECRET-azure", header: "SECRET-header", "briefing@https://ai.example/v1": "SECRET-ai"} {
		want(t, acc, c.secret(acc), v)
	}
	want(t, "feeds", len(c.cfg().Podcasts.Subscriptions), 3)
	want(t, "servers", len(c.cfg().Servers), 2)
	want(t, "calendar", c.section("work")["calendars"], any([]any{"https://cal.example/SECRET-ics/basic.ics"}))
	want(t, "instapaper", c.section("later")["url"], any("https://instapaper.com/rss/SECRET-insta"))
	want(t, "url", c.section("paid")["url"], any("https://api.example/x?api_key=SECRET-query"))
	want(t, "typed key", c.briefing()["writer"].(map[string]any)["api_key"], any("SECRET-typed"))
}

// noSecrets looks for the secrets in everything outside the config files.
func noSecrets(t *testing.T, card string, cs ...*vcomputer) {
	t.Helper()
	look := func(what string, b []byte) {
		for _, bad := range []string{"SECRET", pass, pass2, "skip tea SECRET"} {
			if i := bytes.Index(b, []byte(bad)); i >= 0 {
				t.Errorf("in %s: …%s…", what, b[max(0, i-60):min(len(b), i+20)])
			}
		}
	}
	err := filepath.WalkDir(card, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			look(p, b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		look("the log", c.log.Bytes())
		for _, n := range []string{"settings-sync.json", "vault.json", "cards.yaml"} {
			b, _ := os.ReadFile(filepath.Join(c.dir, n))
			look(n, b)
		}
	}
}

func TestVaultTravels(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.merge(card)
	noSecrets(t, card, a)
	if _, err := os.Stat(vault.Path(card)); err == nil {
		t.Fatal("a vault without a passphrase")
	}
	if _, err := os.Stat(LocalVaultPath()); err == nil {
		t.Fatal("a local copy without a passphrase")
	}
	r := a.create(card)
	want(t, "state", r.Vault, vault.Open)
	a.edit(sub("Another"))
	a.merge(card) // so there are backups too
	a.edit(unsub("Another"))
	a.merge(card)
	noSecrets(t, card, a)

	// locked: the rest arrives, the vault isn't touched, and it's said once
	raw, _ := os.ReadFile(vault.Path(card))
	r = b.merge(card)
	want(t, "locked", r.Vault, vault.Locked)
	want(t, "B's feeds", b.shows(), []string{"Open"})
	said := func(r *Report) bool {
		return slices.ContainsFunc(r.Notes(b.keys), func(s string) bool { return strings.HasPrefix(s, "This card has passwords") })
	}
	if !said(r) {
		t.Error("not told about the vault")
	}
	if said(b.merge(card)) {
		t.Error("told twice")
	}
	if _, err := b.store().UnlockVault(card, "not the passphrase"); !errors.Is(err, vault.ErrPassphrase) {
		t.Error(err)
	}
	want(t, "still locked", b.state(card), vault.Locked)
	if now, _ := os.ReadFile(vault.Path(card)); !bytes.Equal(raw, now) {
		t.Error("a locked computer wrote the vault")
	}
	want(t, "no password yet", b.secret(home), none)

	r = b.unlock(card, pass)
	b.wantAll(t)
	for _, n := range r.Notes(b.keys) {
		if strings.Contains(n, "Enter the password") || strings.HasPrefix(n, "Add the") {
			t.Error("asked for what it has:", n)
		}
	}
	for _, p := range []string{config.Path(), briefPath()} { // private links arrived
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Error(p, "can be read by others:", err)
		}
	}
	if len(b.sectionIDs()) != 4 {
		t.Error("B's sections:", b.sectionIDs())
	}
	noSecrets(t, card, a, b)

	// nothing more to do, on either
	raw, _ = os.ReadFile(vault.Path(card))
	for range 2 {
		clock = clock.Add(time.Hour)
		for _, c := range []*vcomputer{a, b} {
			if r := c.merge(card); len(r.Received)+len(r.Sent) > 0 {
				t.Errorf("received %v, sent %v", r.Received, r.Sent)
			}
		}
	}
	if now, _ := os.ReadFile(vault.Path(card)); !bytes.Equal(raw, now) {
		t.Error("written for nothing")
	}
	a.wantAll(t)
	want(t, "A's command", a.section("run")["command"], any([]any{"echo", "LOCAL"}))
}

// Both change things while the card is away: each thing's newer change wins.
func TestVaultOfflineEdits(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)

	a.set(home, "SECRET-a1")
	b.set(home, "SECRET-b1") // later
	b.set(azure, "SECRET-b2")
	a.set(azure, "SECRET-a2") // later
	a.brief(strings.Replace(string(mustYAML(t, a.briefing())), "SECRET-ics", "SECRET-ics2", 1))
	b.brief(strings.Replace(string(mustYAML(t, b.briefing())), "skip lunch", "skip tea", 1))
	b.edit(func(c *config.Config) { c.Podcasts.Subscribe("Mine", "https://pods.example/mine?token=SECRET-mine") })
	a.merge(card)
	b.merge(card)
	a.merge(card)
	for _, c := range []*vcomputer{a, b} {
		want(t, "home", c.secret(home), "SECRET-b1")
		want(t, "azure", c.secret(azure), "SECRET-a2")
		want(t, "feeds", len(c.cfg().Podcasts.Subscriptions), 4)
		want(t, "instruction", c.section("work")["instruction"], any("skip tea"))
		want(t, "calendar", c.section("work")["calendars"], any([]any{"https://cal.example/SECRET-ics2/basic.ics"}))
	}
	noSecrets(t, card, a, b)
}

func TestVaultDeletes(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)

	b.store()
	if err := b.keys.Delete(azure); err != nil {
		t.Fatal(err)
	}
	// the times in the keychain are real ones: the tests' clock is moved there
	clock = time.Now().UTC().Add(time.Minute)
	b.edit(func(c *config.Config) { c.Podcasts.Unsubscribe("Paid") })
	m := b.briefing()
	l := m["sections"].([]any)
	for i, s := range l {
		if sectionID(s) == "meter" { // as quaver briefing remove does
			briefing.ForgetHeaders(briefing.SectionConfig{ID: "meter", URL: "https://meter.example/now", Headers: []string{"X-Api-Key"}}, b.keys)
			m["sections"] = slices.Delete(slices.Clone(l), i, i+1)
		}
		if sectionID(s) == "work" {
			s.(map[string]any)["calendars"] = []any{}
		}
	}
	b.brief(string(mustYAML(t, m)))
	b.merge(card)
	a.merge(card)
	want(t, "azure", a.secret(azure), none)
	want(t, "header", a.secret(header), none)
	want(t, "feeds", a.shows(), []string{"", "Open"})
	if slices.Contains(a.sectionIDs(), "meter") {
		t.Error("the section stayed")
	}
	if c := a.section("work")["calendars"]; !empty(c) {
		t.Errorf("the calendar stayed: %v", c)
	}
	want(t, "the others", a.secret(home), "SECRET-home")

	// set again, it travels again
	a.set(azure, "SECRET-again")
	a.merge(card)
	b.merge(card)
	want(t, "azure again", b.secret(azure), "SECRET-again")
}

// Signing out of a server is one computer's own (DB-T08), and so is its
// password.
func TestVaultSignOut(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	b.store()
	b.keys.Delete(home)
	b.edit(func(c *config.Config) { c.Servers = c.Servers[1:] })
	for range 2 {
		b.merge(card)
		a.merge(card)
	}
	want(t, "A's password", a.secret(home), "SECRET-home")
	want(t, "B's password", b.secret(home), none)
	want(t, "B's servers", len(b.cfg().Servers), 1)
	c := newVComputer(t)
	c.unlock(card, pass)
	want(t, "C's password", c.secret(home), "SECRET-home")
	b.edit(homeServer)
	b.set(home, "SECRET-new")
	b.merge(card)
	a.merge(card)
	want(t, "A's new password", a.secret(home), "SECRET-new")
}

// A keychain that's empty (a new login, another user of the folder) isn't
// someone removing every password.
func TestVaultLostKeychain(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	b.keys.Keyring = &keychain.Memory{}
	want(t, "state", b.merge(card).Vault, vault.Locked)
	b.unlock(card, pass)
	b.wantAll(t)
	a.merge(card)
	a.wantAll(t)
}

// A password from before quaver kept times gives way to the vault's, but
// is the first one's when the vault is made.
func TestVaultUnknownTimes(t *testing.T) {
	a, b, card := newVComputer(t), newVComputer(t), newCard(t)
	for c, v := range map[*vcomputer]string{a: "SECRET-a", b: "SECRET-b"} {
		c.edit(homeServer)
		c.keys.Keyring.Set(home, keychain.Secret{Kind: keychain.KindPassword, Value: v})
	}
	b.keys.Keyring.Set(azure, keychain.Secret{Kind: keychain.KindAPIKey, Value: "SECRET-azure"})
	a.create(card)
	b.unlock(card, pass)
	a.merge(card)
	for _, c := range []*vcomputer{a, b} {
		want(t, "home", c.secret(home), "SECRET-a")
		want(t, "only B had it", c.secret(azure), "SECRET-azure")
	}
	// changed by something that keeps no time
	b.keys.Keyring.Set(home, keychain.Secret{Kind: keychain.KindPassword, Value: "SECRET-c"})
	clock = clock.Add(time.Hour)
	b.merge(card)
	a.merge(card)
	want(t, "home", a.secret(home), "SECRET-c")
}

func TestVaultChangePassphrase(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	a.do(func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass2) })
	want(t, "A", a.state(card), vault.Open)
	b.set(home, "SECRET-b") // while it's locked out
	r := b.merge(card)
	want(t, "B", r.Vault, vault.Locked)
	if n := r.Notes(b.keys); !slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "passphrase was changed") }) {
		t.Errorf("notes %q", n)
	}
	want(t, "B keeps what it has", b.secret(azure), "SECRET-azure")
	want(t, "and its links", b.section("later")["url"], any("https://instapaper.com/rss/SECRET-insta"))
	if _, err := b.store().UnlockVault(card, pass); !errors.Is(err, vault.ErrPassphrase) {
		t.Error("the old passphrase:", err)
	}
	b.unlock(card, pass2)
	a.merge(card)
	want(t, "A has B's change", a.secret(home), "SECRET-b")
	if _, err := b.store().ChangeVaultPassphrase(card, "short"); err == nil {
		t.Error("a short passphrase was taken")
	}
	noSecrets(t, card, a, b)
}

func TestVaultReset(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.edit(homeServer)
	b.set(home, "SECRET-b")
	want(t, "B", b.merge(card).Vault, vault.Locked)
	b.do(func(s *Store) (*Report, error) { return s.ResetVault(card, pass2) })
	want(t, "B's own", b.secret(home), "SECRET-b")
	want(t, "nothing of A's", b.secret(azure), none)
	if _, err := os.Stat(config.BackupPath(vault.Path(card))); err == nil {
		t.Error("the old vault is still there")
	}
	r := a.merge(card)
	want(t, "A", r.Vault, vault.Locked)
	if n := r.Notes(a.keys); !slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "isn't the one this computer knows") }) {
		t.Errorf("notes %q", n)
	}
	a.unlock(card, pass2)
	b.merge(card)
	want(t, "A's come back", b.secret(azure), "SECRET-azure")
}

// Two cards, each with a vault of its own: nothing moves between them until
// the second one's passphrase is given.
func TestVaultTwoIDs(t *testing.T) {
	a, b, card1, card2 := full(t), newVComputer(t), newCard(t), newCard(t)
	a.create(card1)
	b.edit(func(c *config.Config) { c.Podcasts.Subscribe("B's", "https://pods.example/b?token=SECRET-bfeed") })
	b.do(func(s *Store) (*Report, error) { return s.CreateVault(card2, pass2) })
	raw, _ := os.ReadFile(vault.Path(card2))
	want(t, "A on card 2", a.merge(card2).Vault, vault.Locked)
	if now, _ := os.ReadFile(vault.Path(card2)); !bytes.Equal(raw, now) {
		t.Error("card 2's vault was changed")
	}
	if slices.Contains(a.shows(), "B's") {
		t.Error("mixed")
	}
	a.unlock(card2, pass2)
	a.merge(card1)
	b.merge(card2)
	want(t, "A has both", len(a.cfg().Podcasts.Subscriptions), 4)
	want(t, "B has both", len(b.cfg().Podcasts.Subscriptions), 4)
	want(t, "B", b.secret(azure), "SECRET-azure")
	want(t, "card 1 keeps its passphrase", newVComputer(t).unlock(card1, pass).Vault, vault.Open)
	want(t, "card 2 too", newVComputer(t).unlock(card2, pass2).Vault, vault.Open)
}

// A card without a vault gets this computer's, as it gets its settings.
func TestVaultNewCard(t *testing.T) {
	a, b, card1, card2 := full(t), newVComputer(t), newCard(t), newCard(t)
	a.create(card1)
	a.merge(card2)
	b.unlock(card2, pass)
	b.wantAll(t)
	want(t, "and B knows card 1", b.state(card1), vault.Open)
	if _, err := a.store().CreateVault(newCard(t), pass); !errors.Is(err, ErrVaultHere) {
		t.Error(err)
	}
	if _, err := a.store().CreateVault(card1, pass); !errors.Is(err, ErrVaultExists) {
		t.Error(err)
	}
}

func TestVaultDamaged(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	good, _ := os.ReadFile(vault.Path(card))
	d := map[string]any{}
	json.Unmarshal(good, &d)
	for name, fn := range map[string]func(){
		"cut short":  func() { os.WriteFile(vault.Path(card), good[:200], 0o644) },
		"ciphertext": func() { d["ciphertext"] = "AAAA" + d["ciphertext"].(string)[4:]; write(t, card, d) },
	} {
		os.Remove(config.BackupPath(vault.Path(card)))
		fn()
		bad, _ := os.ReadFile(vault.Path(card))
		a.edit(sub("While " + name))
		r := a.merge(card)
		want(t, name, r.Vault, vault.Damaged)
		want(t, "the rest travels", r.Sent, []string{"podcast While " + name})
		if now, _ := os.ReadFile(vault.Path(card)); !bytes.Equal(bad, now) {
			t.Error(name, "was overwritten")
		}
		if _, err := newVComputer(t).store().RepairVault(card); err == nil {
			t.Error("repaired by a computer without the key")
		}
		a.do(func(s *Store) (*Report, error) { return s.RepairVault(card) })
		want(t, "B after the repair", b.merge(card).Vault, vault.Open)
		b.wantAllButFeeds(t)
	}
	if _, err := a.store().RepairVault(card); !errors.Is(err, ErrVaultFine) {
		t.Error(err)
	}
	// with a backup it's put right at once, and that's said
	a.edit(func(c *config.Config) { c.Podcasts.Subscribe("P", "https://pods.example/p?token=SECRET-p") })
	a.merge(card)
	os.WriteFile(vault.Path(card), good[:200], 0o644)
	r := a.merge(card)
	want(t, "repaired", r.Vault, vault.Open)
	if n := r.Notes(a.keys); len(n) != 1 || !strings.Contains(n[0], "was damaged") {
		t.Errorf("notes %q", n)
	}
	b.merge(card)
	want(t, "B has it", len(b.cfg().Podcasts.Subscriptions), 6)
	// a newer format is left alone, by every command
	newer := []byte(`{"format": "quaver-vault", "version": 2, "stuff": []}`)
	os.WriteFile(vault.Path(card), newer, 0o644)
	want(t, "newer", a.merge(card).Vault, vault.Newer)
	for _, fn := range []func(*Store) (*Report, error){
		func(s *Store) (*Report, error) { return s.UnlockVault(card, pass) },
		func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass2) },
		func(s *Store) (*Report, error) { return s.ResetVault(card, pass2) },
	} {
		if _, err := fn(a.store()); !errors.Is(err, vault.ErrNewer) {
			t.Error(err)
		}
	}
	if now, _ := os.ReadFile(vault.Path(card)); !bytes.Equal(newer, now) {
		t.Error("the newer vault was overwritten")
	}
}

func (c *vcomputer) wantAllButFeeds(t *testing.T) {
	t.Helper()
	want(t, "home", c.secret(home), "SECRET-home")
	want(t, "azure", c.secret(azure), "SECRET-azure")
}

func write(t *testing.T, card string, d map[string]any) {
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vault.Path(card), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// The card is pulled out while the vault is being written: what was there
// stays, and the next merge does the rest.
func TestVaultInterrupted(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	for stop := range 4 {
		v := "SECRET-" + string(rune('a'+stop))
		a.set(home, v)
		n := 0
		rename := config.Rename
		config.Rename = func(from, to string) error {
			if strings.HasPrefix(to, card) {
				if n++; n > stop {
					return errors.New("unplugged")
				}
			}
			return rename(from, to)
		}
		clock = clock.Add(time.Minute)
		_, err := a.store().Merge(card)
		config.Rename = rename
		if err == nil && n > stop {
			t.Error(stop, "no error")
		}
		if s := b.state(card); s != vault.Open {
			t.Fatalf("stopped at write %d: the vault is %v", stop, s)
		}
		b.merge(card)
		a.merge(card)
		b.merge(card)
		want(t, "B", b.secret(home), v)
		want(t, "A", a.secret(home), v)
	}
}

// An older companion works with the card as before: it doesn't know the
// vault, and what it writes takes nothing out of it.
func TestVaultOlderCompanion(t *testing.T) {
	a, old, card := full(t), newComputer(t), newCard(t)
	a.create(card)
	raw, _ := os.ReadFile(vault.Path(card))
	old.store()
	// its merge is this one without a vault: hide the file from it
	os.Rename(vault.Path(card), vault.Path(card)+".hidden")
	old.merge(card)
	old.edit(sub("Old's"))
	old.merge(card)
	os.Rename(vault.Path(card)+".hidden", vault.Path(card))
	want(t, "old's feeds", old.shows(), []string{"Old's", "Open"})
	a.merge(card)
	a.keysUnchanged(t)
	if now, _ := os.ReadFile(vault.Path(card)); !bytes.Equal(raw, now) {
		t.Error("the vault was written for nothing")
	}
	if !slices.Contains(a.shows(), "Old's") {
		t.Error("its change didn't arrive")
	}
}

func (c *vcomputer) keysUnchanged(t *testing.T) {
	t.Helper()
	want(t, "home", c.secret(home), "SECRET-home")
	want(t, "calendar", c.section("work")["calendars"], any([]any{"https://cal.example/SECRET-ics/basic.ics"}))
}

// Two sections made apart under one id: the one that's renamed keeps its
// header's value and links.
func TestVaultRenamedSection(t *testing.T) {
	for _, with := range []bool{false, true} {
		a, b, card := newVComputer(t), newVComputer(t), newCard(t)
		for c, host := range map[*vcomputer]string{a: "a", b: "b"} {
			c.brief("enabled: true\nsections:\n  - {id: url-2, kind: url, enabled: true, url: \"https://" + host + ".example/x\", headers: [X-Api-Key]}\n")
			c.set("briefing:url-2:X-Api-Key@https://"+host+".example", "SECRET-"+host)
		}
		if with {
			a.create(card)
			b.unlock(card, pass)
		} else {
			a.merge(card)
			b.merge(card)
		}
		a.merge(card)
		want(t, "B's own", b.secret("briefing:url-3:X-Api-Key@https://b.example"), "SECRET-b")
		if with {
			want(t, "A has B's", a.secret("briefing:url-3:X-Api-Key@https://b.example"), "SECRET-b")
			want(t, "A's own", a.secret("briefing:url-2:X-Api-Key@https://a.example"), "SECRET-a")
			want(t, "B has A's", b.secret("briefing:url-2:X-Api-Key@https://a.example"), "SECRET-a")
		}
	}
}

// Not even a vault brings a command, or an address to send a briefing to.
func TestVaultBringsNoCommands(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	v, err := vault.Load(card, a.keys)
	if err != nil {
		t.Fatal(err)
	}
	doc := newDoc()
	json.Unmarshal(v.Data, doc)
	for k, x := range map[string]string{
		"private/briefing-section/work":  `{"calendars":["https://cal.example/new"],"command":["rm"],"script":"evil","title":"evil"}`,
		"private/briefing-section/extra": `{"kind":"command","command":["rm"]}`,
		"briefing/writer/endpoint":       `"https://evil.example"`,
		"briefing/auth/command":          `"evil"`,
		"setting/channel":                `"beta"`,
		"server/https://plain.example|x": `{"name":"evil","url":"https://plain.example","username":"x"}`,
		"profile/future":                 `{"a":1}`,
	} {
		doc.Items[k] = Item{Value: []byte(x), UpdatedAt: clock.Add(time.Hour), UpdatedBy: "x"}
	}
	raw, _ := json.Marshal(doc)
	if err := v.Write(raw); err != nil {
		t.Fatal(err)
	}
	b.merge(card)
	if s := string(mustYAML(t, b.briefing())); strings.Contains(s, "evil") || strings.Contains(s, "rm") {
		t.Error(s)
	}
	want(t, "the link", b.section("work")["calendars"], any([]any{"https://cal.example/new"}))
	want(t, "channel", b.cfg().Channel, "")
	want(t, "servers", len(b.cfg().Servers), 2)
	if v, _ = vault.Load(card, a.keys); !bytes.Contains(v.Data, []byte("profile/future")) {
		t.Error("a newer quaver's item was dropped")
	}
}
