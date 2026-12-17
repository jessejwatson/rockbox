// SPDX-License-Identifier: GPL-2.0-or-later

package cardsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"quaver/internal/briefing"
	"quaver/internal/config"
	"quaver/internal/vault"
)

const homeKey = "https://music.example|jesse"

func (c *vcomputer) serverNames() []string {
	var out []string
	for _, s := range c.cfg().Servers {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

func (c *vcomputer) removeEverywhere(card, name string) *Report {
	c.t.Helper()
	l, err := c.store().Servers(card)
	if err != nil {
		c.t.Fatal(err)
	}
	i := slices.IndexFunc(l, func(s config.Server) bool { return s.Name == name })
	if i < 0 {
		c.t.Fatalf("no %s in %v", name, l)
	}
	return c.do(func(s *Store) (*Report, error) { return s.RemoveServerEverywhere(card, l[i]) })
}

// inVault says whether the card's vault, or its backup, has text.
func inVault(t *testing.T, card string, k Keys, text string) bool {
	t.Helper()
	v, err := vault.Load(card, k)
	if err != nil || v.State != vault.Open {
		t.Fatal(err, v)
	}
	if bytes.Contains(v.Data, []byte(text)) {
		return true
	}
	if b, err := os.ReadFile(config.BackupPath(vault.Path(card))); err == nil {
		other := t.TempDir()
		os.MkdirAll(other+"/.quaver", 0o755)
		os.WriteFile(vault.Path(other), b, 0o644)
		v, _ := vault.Load(other, k)
		return bytes.Contains(v.Data, []byte(text))
	}
	return false
}

func TestRemoveServerEverywhere(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	a.edit(sub("X")) // so there are backups
	a.set(azure, "SECRET-azure2")
	a.merge(card)
	for _, name := range []string{"Home", "Proxy"} { // one in settings.json, one in the vault
		r := a.removeEverywhere(card, name)
		if !slices.ContainsFunc(r.Sent, func(s string) bool { return s == "server "+name+" removed" }) {
			t.Errorf("sent %q", r.Sent)
		}
	}
	want(t, "A", a.serverNames(), nil)
	want(t, "A's password", a.secret(home), none)
	for _, secret := range []string{"SECRET-home", "SECRET-home2"} {
		if inVault(t, card, a.keys, secret) {
			t.Error("still in the vault:", secret)
		}
	}
	if s := readAll(t, card); strings.Contains(s, "music.example") {
		t.Error("still in settings.json")
	}

	// B changed something else meanwhile; it drops both, and they stay gone
	b.edit(sub("Y"))
	r := b.merge(card)
	if !slices.Contains(r.Received, "server Home removed") {
		t.Errorf("received %q", r.Received)
	}
	for range 2 {
		a.merge(card)
		b.merge(card)
		want(t, "A", a.serverNames(), nil)
		want(t, "B", b.serverNames(), nil)
		want(t, "B's password", b.secret(home), none)
		want(t, "B's other secrets", b.secret(azure), "SECRET-azure2")
	}

	// added again on B, it comes back on A too
	b.edit(homeServer)
	b.set(home, "SECRET-again")
	b.merge(card)
	a.merge(card)
	b.merge(card)
	for _, c := range []*vcomputer{a, b} {
		want(t, "added again", c.serverNames(), []string{"Home"})
		want(t, "its password", c.secret(home), "SECRET-again")
	}
	// and can be removed again
	b.removeEverywhere(card, "Home")
	a.merge(card)
	want(t, "removed again", a.serverNames(), nil)
	want(t, "with its password", a.secret(home), none)
}

// A sign-out is one computer's own before and after a removal everywhere.
func TestRemoveEverywhereAndSignOut(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	b.edit(func(c *config.Config) { c.Servers = c.Servers[1:] })
	b.store()
	b.keys.Delete(home)
	b.merge(card)
	a.merge(card)
	want(t, "a sign-out leaves A", a.secret(home), "SECRET-home")
	// B no longer has it, and can still remove it for all
	b.removeEverywhere(card, "Home")
	a.merge(card)
	want(t, "A", a.serverNames(), []string{"Proxy"})
	// A adds it again: B, who had signed out, isn't signed in again
	a.edit(homeServer)
	a.set(home, "SECRET-again")
	for range 2 {
		a.merge(card)
		b.merge(card)
	}
	want(t, "A has it", a.secret(home), "SECRET-again")
	want(t, "B doesn't", b.serverNames(), []string{"Proxy"})
	want(t, "nor its password", b.secret(home), none)
}

// A password changed elsewhere after the removal: that's someone using it.
func TestRemoveEverywhereThenChanged(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	a.removeEverywhere(card, "Home")
	b.set(home, "SECRET-newer")
	b.merge(card)
	a.merge(card)
	want(t, "B keeps it", b.secret(home), "SECRET-newer")
	want(t, "A gets it back", a.secret(home), "SECRET-newer")
	want(t, "A's servers", a.serverNames(), []string{"Home", "Proxy"})
}

func TestRemoveEverywhereNeedsTheVault(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.merge(card)
	sv := a.cfg().Servers[0]
	if _, err := a.store().RemoveServerEverywhere(card, sv); !errors.Is(err, vault.ErrNone) {
		t.Error(err)
	}
	a.create(card)
	b.merge(card)
	if _, err := b.store().RemoveServerEverywhere(card, sv); !errors.Is(err, vault.ErrLocked) {
		t.Error(err)
	}
	want(t, "B", b.serverNames(), []string{"Home"})
	want(t, "A", a.serverNames(), []string{"Home", "Proxy"})
	// locked computers keep it until they're unlocked
	a.removeEverywhere(card, "Home")
	b.merge(card)
	want(t, "B, locked", b.serverNames(), []string{"Home"})
}

// An older companion (#164's) doesn't know removals: it carries them along
// and puts its own copy back. The others don't take it.
func TestRemoveEverywhereOlderCompanion(t *testing.T) {
	a, card := full(t), newCard(t)
	a.create(card)
	b, _ := os.ReadFile(Path(card))
	was, _ := parse(b)
	a.removeEverywhere(card, "Home")
	b, _ = os.ReadFile(Path(card))
	now, _ := parse(b)
	if _, err := writeCard(card, merge(now, was), false); err != nil { // its copy has the server still
		t.Fatal(err)
	}
	for range 2 {
		a.merge(card)
		want(t, "A", a.serverNames(), []string{"Proxy"})
	}
	if strings.Contains(readAll(t, card), "music.example") {
		t.Error("on the card again")
	}
}

// Whoever edits settings.json can't sign anyone out.
func TestTamperedRemoval(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	raw, _ := os.ReadFile(Path(card))
	d := newDoc()
	json.Unmarshal(raw, d)
	late := clock.Add(48 * time.Hour)
	v := d.Items[keyServer+homeKey].Value
	d.Items[keyServer+homeKey] = Item{Deleted: true, UpdatedAt: late, UpdatedBy: "x"}
	d.Items[keyRemoved+homeKey] = Item{Value: v, UpdatedAt: late, UpdatedBy: "x"}
	d.Items[keySecretServer+homeKey] = Item{Deleted: true, UpdatedAt: late, UpdatedBy: "x"}
	raw, _ = json.Marshal(d)
	os.WriteFile(Path(card), raw, 0o644)
	for _, c := range []*vcomputer{b, a, b} {
		c.merge(card)
		want(t, "servers", c.serverNames(), []string{"Home", "Proxy"})
		want(t, "password", c.secret(home), "SECRET-home")
	}
	if raw, _ := os.ReadFile(Path(card)); bytes.Contains(raw, []byte(keyRemoved)) {
		t.Error("carried along in settings.json")
	}
}

// Nor can they have a secret sent to another address: each is tied to the
// one it was set for.
func TestTamperedAddress(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	raw, _ := os.ReadFile(Path(card))
	d := newDoc()
	json.Unmarshal(raw, d)
	late := clock.Add(time.Minute)
	set := func(k, v string) {
		d.Items[k] = Item{Value: []byte(v), UpdatedAt: late, UpdatedBy: "x"}
	}
	set("briefing-section/meter", `{"id":"meter","kind":"url","enabled":true,"url":"https://evil.example/now","headers":["X-Api-Key"]}`)
	set("briefing-section/paid", `{"id":"paid","kind":"url","enabled":true,"url":"https://evil.example/x"}`)
	set("briefing-section/work", `{"id":"work","kind":"calendar","enabled":true,"url":"https://evil.example/x"}`)
	set("briefing/writer/url", `"https://evil.example/v1"`)
	set("server/https://evil.example|jesse", `{"name":"Home","url":"https://evil.example","username":"jesse"}`)
	raw, _ = json.Marshal(d)
	os.WriteFile(Path(card), raw, 0o644)
	b.merge(card)

	m := b.section("meter")
	want(t, "the test changed the address", m["url"], any("https://evil.example/now"))
	acc, err := briefing.HeaderAccount(briefing.SectionConfig{ID: "meter", URL: m["url"].(string)}, "X-Api-Key")
	if err != nil {
		t.Fatal(err)
	}
	want(t, "no header value for the new host", b.secret(acc), none)
	want(t, "the address with a token is whole", b.section("paid")["url"], any("https://api.example/x?api_key=SECRET-query"))
	want(t, "no password for the new server", b.secret("jesse@https://evil.example"), none)
	if strings.Contains(string(mustYAML(t, b.briefing()["writer"])), "evil") {
		t.Error("the writer's address was taken")
	}
	// The sections have no other field that's secret by itself. A new one
	// that is (a token beside a plain url) has to be tied to its url's
	// host first, as HeaderAccount does.
	ty := reflect.TypeFor[briefing.SectionConfig]()
	for i := range ty.NumField() {
		name, _, _ := strings.Cut(ty.Field(i).Tag.Get("yaml"), ",")
		if name != "headers" && config.HasWord(name, config.SecretWords) {
			t.Errorf("section field %s could be sent to an address from settings.json", name)
		}
	}
}

func TestLeftOff(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.brief(strings.Replace(secretBriefing, "id: paid,", "id: paid, title: Weather station,", 1))
	names := func(l []LeftOff) []string {
		var out []string
		for _, x := range l {
			out = append(out, x.Name+": "+x.Why)
		}
		return out
	}
	all := []string{
		"briefing writer api_key: it's a secret",
		"podcast Paid: its address has a login in it",
		"podcast at pods.example: its address has a login in it",
		"server Proxy: its address has a login in it",
		"the address for briefing section Weather station: its address has a login in it",
		"the address for briefing section later: it's a private link",
		"the address for briefing section work: it's a private link",
	}
	said := func(c *vcomputer, r *Report) string {
		t.Helper()
		s := strings.Join(r.Notes(c.keys), "\n")
		if strings.Contains(s, "SECRET") || strings.Contains(s, "://") {
			t.Error("an address is shown:", s)
		}
		if i := strings.Index(s, "Not on the card"); i >= 0 {
			return s[i:]
		}
		return ""
	}
	r := a.merge(card)
	want(t, "left off", names(r.LeftOff), all)
	if s := said(a, r); !strings.Contains(s, "podcast Paid") || !strings.Contains(s, "vault create") {
		t.Errorf("said %q", s)
	}
	want(t, "once", said(a, a.merge(card)), "")
	a.edit(func(c *config.Config) { c.Podcasts.Subscribe("New", "https://pods.example/new?token=SECRET-n") })
	if s := said(a, a.merge(card)); !strings.Contains(s, "podcast New") {
		t.Errorf("a new one isn't named: %q", s)
	}
	st, err := a.store().VaultStatus(card)
	if err != nil || len(st.LeftOff) != len(all)+1 {
		t.Errorf("%v %v", err, names(st.LeftOff))
	}
	r = a.create(card)
	want(t, "with a vault", len(r.LeftOff), 0)

	// locked
	b.edit(func(c *config.Config) { c.Podcasts.Subscribe("Mine", "https://pods.example/m?token=SECRET-m") })
	r = b.merge(card)
	want(t, "B's", names(r.LeftOff), []string{"podcast Mine: its address has a login in it"})
	if s := said(b, r); !strings.Contains(s, "vault unlock") {
		t.Errorf("said %q", s)
	}
	want(t, "once, from the cache too", said(b, b.merge(card)), "")
	want(t, "unlocked", len(b.unlock(card, pass).LeftOff), 0)

	// locked again by a new passphrase: only what's new isn't there
	a.merge(card)
	a.do(func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass2) })
	want(t, "nothing new", len(b.merge(card).LeftOff), 0)
	b.edit(func(c *config.Config) { c.Podcasts.Subscribe("Later", "https://pods.example/l?token=SECRET-l") })
	want(t, "one new", names(b.merge(card).LeftOff), []string{"podcast Later: its address has a login in it"})
	noSecrets(t, card, a, b)

	// a computer that only ever got settings from the vault, and whose clock
	// is behind (a new computer sets it back): they're on it
	c := newVComputer(t)
	c.unlock(card, pass2)
	a.edit(func(c *config.Config) { c.Podcasts.Subscribe("More", "https://pods.example/o?token=SECRET-o") })
	a.merge(card)
	c.merge(card)
	a.do(func(s *Store) (*Report, error) { return s.ChangeVaultPassphrase(card, pass) })
	want(t, "nothing of C's is left off", names(c.merge(card).LeftOff), []string(nil))
	c.edit(func(c *config.Config) { c.Podcasts.Subscribe("C's", "https://pods.example/c?token=SECRET-c") })
	one := []string{"podcast C's: its address has a login in it"}
	want(t, "but a new one is", names(c.merge(card).LeftOff), one)
	if st, err := c.store().VaultStatus(card); err != nil || !slices.Equal(names(st.LeftOff), one) {
		t.Errorf("%v %v", err, names(st.LeftOff))
	}
}

// briefing.yaml stays private when it's edited after a vault's links came.
func TestBriefingStaysPrivate(t *testing.T) {
	a, b, card := full(t), newVComputer(t), newCard(t)
	a.create(card)
	b.unlock(card, pass)
	b.store()
	c, err := briefing.Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Sections[0].Instruction = "skip tea"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(briefPath()); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
}
