// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/profile"
	"quaver/internal/vault"
)

const (
	testPass  = "correct horse battery"
	testPass2 = "another long phrase"
)

// pc is a computer with its own settings, keychain and UI. All of them see
// the fixture's card.
type pc struct {
	t     *testing.T
	f     *fixture
	dir   string
	keys  *keychain.Auto
	m     *Model
	never []string // never in a view
}

func newPC(t *testing.T, f *fixture) *pc {
	dir := t.TempDir()
	c := &pc{t: t, f: f, dir: dir, never: []string{testPass, testPass2, "SECRET"},
		keys: &keychain.Auto{Keyring: &keychain.Memory{}, File: &keychain.File{Path: filepath.Join(dir, "credentials.json")},
			Getenv: func(string) string { return "" }}}
	c.on()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c.m = New(&Env{Cfg: cfg, Keys: c.keys, Version: "test", Roots: f.env.Roots, AgentRunning: f.env.AgentRunning,
		Deps: f.env.Deps, ClientFor: f.env.ClientFor, Poll: -1})
	t.Cleanup(c.m.env.shutdown)
	c.m.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	drive(t, c.m, c.m.Init())
	return c
}

// on makes this the computer the process is.
func (c *pc) on() { c.t.Setenv("QUAVER_CONFIG_DIR", c.dir) }

func (c *pc) check() {
	c.t.Helper()
	for _, x := range c.never {
		if strings.Contains(c.m.View(), x) {
			c.t.Fatalf("%q is shown:\n%s", x, c.m.View())
		}
	}
}

func (c *pc) press(keys ...string) {
	c.t.Helper()
	c.on()
	for _, k := range keys {
		press(c.t, c.m, k)
		c.check()
	}
}

// look is the UI's regular look at the cards (Home's and the settings').
func (c *pc) look() {
	c.t.Helper()
	c.on()
	probeHome(c.t, c.m)
	drive(c.t, c.m, c.m.shared(mergeCards(c.m.env)))
	c.check()
}

func (c *pc) home() {
	for len(c.m.stack) > 1 {
		c.m.pop()
	}
	c.look()
}

var spaces = regexp.MustCompile(`\s+`)

func (c *pc) shows(want ...string) {
	c.t.Helper()
	v := spaces.ReplaceAllString(c.m.View(), " ")
	for _, w := range want {
		if !strings.Contains(v, w) {
			c.t.Fatalf("no %q in:\n%s", w, c.m.View())
		}
	}
}

func (c *pc) hides(not ...string) {
	c.t.Helper()
	v := spaces.ReplaceAllString(c.m.View(), " ")
	for _, w := range not {
		if strings.Contains(v, w) {
			c.t.Fatalf("%q in:\n%s", w, c.m.View())
		}
	}
}

func (c *pc) choose(label string) {
	c.t.Helper()
	s, ok := c.m.top().(*playerScreen)
	if !ok {
		c.t.Fatalf("not on Sync to player:\n%s", c.m.View())
	}
	i := slices.IndexFunc(s.acts, func(a playerAction) bool { return strings.HasPrefix(a.label, label) })
	if i < 0 {
		c.t.Fatalf("no %s in:\n%s", label, c.m.View())
	}
	s.cursor = i
	c.press("enter")
}

func (c *pc) addServer(name, url, secret string) {
	c.t.Helper()
	c.on()
	c.keys.Set(keychain.Account("jo", url), keychain.Secret{Kind: keychain.KindPassword, Value: secret})
	c.m.env.Cfg.Servers = append(c.m.env.Cfg.Servers, config.Server{Name: name, URL: url, Username: "jo"})
	if err := c.m.env.Cfg.Save(); err != nil {
		c.t.Fatal(err)
	}
}

func (c *pc) password(url string) string {
	s, err := c.keys.Stored(keychain.Account("jo", url))
	if err != nil {
		return ""
	}
	return s.Value
}

// shot logs a screen, for the PR.
func (c *pc) shot(name string) {
	c.t.Helper()
	c.t.Logf("== %s\n%s", name, c.m.View())
}

// named gives the computers on the card names, as other hosts have.
func named(t *testing.T, card, name string) {
	t.Helper()
	b, err := os.ReadFile(cardsettings.Path(card))
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	json.Unmarshal(b, &d)
	for id := range d["computers"].(map[string]any) {
		d["computers"].(map[string]any)[id] = name
	}
	b, _ = json.Marshal(d)
	os.WriteFile(cardsettings.Path(card), b, 0o644)
}

func TestPassphraseTwoComputers(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	a.addServer("Home", "https://music.example", "SECRET-home")
	a.on()
	a.m.env.Cfg.Podcasts.Subscribe("Paid", "https://pods.example/x?token=SECRET-t")
	a.m.env.Cfg.Save()
	a.look()
	a.press("v")
	a.shows("only on this computer: there's no passphrase", "Not on the player:", "podcast Paid: its address has a login in it")
	a.shot("No passphrase yet")

	a.choose("Create a passphrase")
	a.shot("Create a passphrase")
	a.press("too short", "enter")
	a.shows("too short: use at least 12")
	a.press(testPass, "enter")
	a.shows("The same again")
	a.press("something else", "enter")
	a.shows("weren't the same")
	a.press(testPass, "enter", testPass, "enter")
	a.shows("are on the player too, encrypted", "enter the passphrase once")
	a.hides("Not on the player:")
	a.shot("Everything is on the player")

	// another computer: a line on Home, no pop-up
	b := newPC(t, f)
	b.look()
	b.shows("v enter the passphrase · x not now")
	if len(b.m.stack) != 1 {
		t.Fatal("it interrupted")
	}
	b.shot("Home, with a locked player")
	b.press("x")
	b.hides("x not now")
	b.look()
	b.hides("x not now")
	b.press("v")
	b.shows("enter the passphrase once")
	b.shot("Locked")
	b.choose("Enter the passphrase")
	b.shot("Enter the passphrase")
	b.press("not the right one", "enter")
	b.shows("isn't this player's passphrase")
	b.press(testPass, "enter")
	b.shows("are on the player too, encrypted", "It won't ask again")
	if got := b.password("https://music.example"); got != "SECRET-home" {
		t.Errorf("B's password: %q", got)
	}
	if len(b.m.env.Cfg.Servers) != 1 || len(b.m.env.Cfg.Podcasts.Subscriptions) != 1 {
		t.Error("the UI doesn't have what came")
	}
	b.home()
	b.shows("Sync to player: everything")

	// changed on A: B has to be given the new one
	named(t, f.card, "zz-laptop")
	a.look()
	a.choose("Change the passphrase")
	a.shows("On zz-laptop: they go on working", "y go on")
	a.shot("Change the passphrase")
	a.press("n")
	a.shows("Change the passphrase…")
	a.choose("Change the passphrase")
	a.press("y", testPass2, "enter", testPass2, "enter")
	a.shows("The passphrase is changed.")
	b.look()
	b.shows("v enter the passphrase · x not now")
	b.press("v") // straight to the prompt
	b.shows("The passphrase of Test H2")
	b.press("esc")
	b.shows("was changed on another computer")
	b.choose("Enter the passphrase")
	b.press(testPass, "enter")
	b.shows("isn't this player's")
	b.press(testPass2, "enter")
	b.shows("encrypted (")

	// nothing of it in the logs, the settings or the card
	for _, dir := range []string{os.Getenv("QUAVER_LOG_DIR"), a.dir, b.dir, f.card} {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				x, _ := os.ReadFile(p)
				if strings.Contains(string(x), testPass) || strings.Contains(string(x), testPass2) {
					t.Error("the passphrase is in", p)
				}
			}
			return nil
		})
	}
}

func TestGeneratedPassphraseShownOnce(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press("typed before", "ctrl+g")
	s := a.m.top().(*passphrase)
	first := s.made
	a.shows(first, "isn't shown again")
	a.m.View()
	a.press("ctrl+g")
	if s.made == first {
		t.Error("the same one")
	}
	made := s.made
	a.never = append(a.never, first)
	a.press("x") // typing doesn't change it
	a.shows(made)
	a.shot("A passphrase made here")
	a.never = append(a.never, made)
	a.press("enter")
	a.shows("encrypted")
	a.home()

	b := newPC(t, f)
	b.look()
	b.press("v")
	b.never = append(b.never, made)
	b.press(made, "enter")
	b.shows("It won't ask again")
}

func TestForgottenPassphrase(t *testing.T) {
	f := newFixture(t)
	a, b := newPC(t, f), newPC(t, f)
	a.addServer("Home", "https://music.example", "SECRET-home")
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	b.addServer("Work", "https://work.example", "SECRET-work")
	b.look()
	b.press("v", "esc")
	b.choose("Forgotten it?")
	b.shows("is gone from the player", "choose a new passphrase on that one instead")
	b.shot("Forgotten")
	b.press("y", testPass2, "enter", testPass2, "enter")
	b.shows("A new passphrase is set.")
	a.look()
	a.shows("another passphrase than this computer's")
	a.choose("Enter the passphrase")
	a.press(testPass2, "enter")
	if a.password("https://work.example") != "SECRET-work" || a.password("https://music.example") != "SECRET-home" {
		t.Error("the two weren't put together")
	}
}

func TestDamagedVault(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	a.addServer("Home", "https://music.example", "SECRET-home")
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	os.WriteFile(vault.Path(f.card), []byte("{"), 0o644)
	os.Remove(config.BackupPath(vault.Path(f.card)))
	a.look()
	a.shows("damaged and can't be read")
	a.shot("Damaged")
	a.choose("Write them again")
	a.shows("are written again", "encrypted (")
}

func TestRemoveServerEverywhereTUI(t *testing.T) {
	f := newFixture(t)
	a, b := newPC(t, f), newPC(t, f)
	const url = "https://music.example"
	a.addServer("Home", url, "SECRET-home")
	a.look()
	a.press("s", "x")
	a.shows("Can't remove it everywhere from here: it needs a passphrase")
	a.shot("Servers, without a passphrase")
	a.press("esc", "v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	b.look()
	b.press("s", "x")
	b.shows("hasn't been entered on this computer")
	b.home()
	b.press("v", testPass, "enter")
	named(t, f.card, "zz-laptop")
	a.home()
	a.press("s", "x")
	a.shows("Remove Home everywhere?", "from zz-laptop when they next see the player", "y remove everywhere")
	a.shot("Remove everywhere")
	a.press("esc")
	a.shows("Kept.")
	if len(a.m.env.Cfg.Servers) != 1 || len(a.m.stack) != 2 {
		t.Fatal("esc did something")
	}
	a.press("x", "y")
	a.shows("Home is removed here.", "No servers yet")
	if a.password(url) != "" {
		t.Error("A has the password")
	}
	b.look()
	if len(b.m.env.Cfg.Servers) != 0 || b.password(url) != "" {
		t.Error("B has it still")
	}

	// d is this computer's only
	a.addServer("Home", url, "SECRET-home")
	a.look()
	b.look()
	a.press("d")
	b.look()
	if a.password(url) != "" || b.password(url) != "SECRET-home" {
		t.Error("signing out isn't one computer's own")
	}
}

// Everything but entering a player's passphrase works without the player.
func TestPlayerUnplugged(t *testing.T) {
	f := newFixture(t)
	a, b := newPC(t, f), newPC(t, f)
	const url = "https://music.example"
	a.addServer("Home", url, "SECRET-home")
	away := f.unplug(t)
	a.look()
	a.press("v")
	a.shows("No player is plugged in", "the next time it's plugged in")
	a.shot("Unplugged, no passphrase")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	a.shows("go to the player, encrypted, the next time it's plugged in", "in this computer's copy too, encrypted")
	a.choose("Change the passphrase")
	a.press("y", testPass2, "enter", testPass2, "enter")
	a.shows("The passphrase is changed. It goes to the player the next time")
	a.shot("Unplugged")

	f.plug(t, away)
	a.look()
	a.shows("Test H2 · plugged in", "are on the player too")
	b.look()
	b.press("v", testPass2, "enter")
	if b.password(url) != "SECRET-home" {
		t.Error("B doesn't have the password")
	}

	away = f.unplug(t)
	a.home()
	a.press("s", "x")
	a.shows("It goes to the player the next time it's plugged in.")
	a.press("y")
	a.shows("Home is removed here.")
	f.plug(t, away)
	a.look()
	b.look()
	if len(b.m.env.Cfg.Servers) != 0 || b.password(url) != "" {
		t.Error("B has it still")
	}
}

// Unplugged while it's being typed: nothing is written where the player was.
func TestUnpluggedWhileTyping(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass)
	f.unplug(t)
	a.press("enter")
	a.shows("the player was unplugged: nothing was changed")
	if _, err := os.Stat(f.card); err == nil {
		t.Error("something was written where the player was")
	}
}

func TestPlayerScreenSettingsOff(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	off := false
	a.on()
	a.m.env.Cfg.SyncSettings = &off
	if err := a.m.env.Cfg.Save(); err != nil {
		t.Fatal(err)
	}
	a.look()
	a.shows("Sync to player: off")
	a.press("v")
	a.shows("stay on this computer")
	if n := len(a.m.top().(*playerScreen).acts); n != 0 {
		t.Errorf("%d actions", n)
	}
}

func TestInTUI(t *testing.T) {
	a := cardsettings.LeftOffFix(vault.None)
	if got := inTUI(a); strings.Contains(got, "quaver vault") || !strings.Contains(got, "press v on Home") {
		t.Error(got)
	}
	ps := &cardsettings.Profiles{Enabled: "1", Waiting: []string{"update_feed"}, List: []profile.Profile{{ID: "1", Name: "My Mac"}}}
	if got := inTUI(ps.WaitingNote()); strings.Contains(got, "quaver profile") || !strings.HasSuffix(got, "press v on Home, then Profiles") {
		t.Error(got)
	}
}
