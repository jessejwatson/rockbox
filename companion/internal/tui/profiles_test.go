// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"os"
	"strings"
	"testing"

	"quaver/internal/briefing"

	"quaver/internal/config"
)

func (c *pc) feed(url string) {
	c.t.Helper()
	c.on()
	c.m.env.Cfg.UpdateFeed = url
	if err := c.m.env.Cfg.Save(); err != nil {
		c.t.Fatal(err)
	}
}

func (c *pc) brief(yaml string) {
	c.t.Helper()
	c.on()
	if err := os.WriteFile(briefing.Path(), []byte(yaml), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *pc) briefing() string {
	c.on()
	b, _ := os.ReadFile(briefing.Path())
	return string(b)
}

func (c *pc) updateFeed() string {
	c.on()
	cfg, _ := config.Load()
	return cfg.UpdateFeed
}

// selectProfile puts the cursor on a profile.
func (c *pc) selectProfile(name string) {
	c.t.Helper()
	s := c.m.top().(*profilesScreen)
	for i, p := range s.ps.List {
		if p.Name == name {
			s.cursor = i
			return
		}
	}
	c.t.Fatalf("no %s in:\n%s", name, c.m.View())
}

func TestProfilesTwoComputers(t *testing.T) {
	f := newFixture(t)
	a, b := newPC(t, f), newPC(t, f)
	a.feed("https://updates.example/a.json")
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	b.look()
	b.press("v", testPass, "enter")

	// A names its profile; B sees it, and what it would change there
	a.home()
	a.press("v")
	a.choose("Profiles")
	a.shot("Profiles")
	a.press("n")
	a.press("Studio", "enter")
	a.shows("This computer now uses its own profile, Studio", "● Studio")
	b.home()
	b.press("v")
	b.choose("Profiles")
	b.selectProfile("Studio")
	b.press("enter")
	b.shows("Where updates come from", "https://updates.example/a.json", "y enable it here")
	b.shot("A profile, before it's enabled")
	b.press("esc")
	if b.updateFeed() != "" {
		t.Fatal("looking enabled it")
	}
	b.press("enter", "y")
	b.shows("This computer now uses Studio")
	if b.updateFeed() != "https://updates.example/a.json" {
		t.Fatalf("not enabled: %q", b.updateFeed())
	}
	b.shows("used by this computer")

	// A changes where updates come from: B is asked
	a.feed("https://updates.example/new.json")
	a.look()
	b.home()
	b.shows("wait for your OK")
	b.press("v")
	b.shows("changes wait for your OK")
	b.choose("Profiles")
	b.shows("waiting for your OK (enter)")
	b.selectProfile("Studio")
	b.press("enter")
	b.shows("These wait for your OK on this one", "https://updates.example/new.json", "y agree")
	b.shot("Waiting for an OK")
	if b.updateFeed() == "https://updates.example/new.json" {
		t.Fatal("taken without an OK")
	}
	b.press("y")
	b.shows("Agreed")
	if b.updateFeed() != "https://updates.example/new.json" {
		t.Error("not agreed")
	}

	// a program A's briefing runs: the same, and its command line is shown
	a.brief("sections: [{id: backup, kind: command, title: Backup, enabled: true, command: [/opt/backup, --quiet]}]")
	a.look()
	b.look()
	if strings.Contains(b.briefing(), "/opt/backup") {
		t.Fatal("the program was taken without an OK")
	}
	b.press("esc", "esc")
	b.home()
	b.press("v")
	b.choose("Profiles")
	b.selectProfile("Studio")
	b.press("enter")
	b.shows("Programs it runs", "/opt/backup --quiet", "y agree")
	b.shot("A program waits for an OK")
	b.press("y")
	if !strings.Contains(b.briefing(), "/opt/backup") {
		t.Error("not agreed")
	}

	// copy, rename, delete
	b.selectProfile("Studio")
	b.press("c")
	b.press("Spare", "enter")
	b.shows("Copied to Spare.")
	b.selectProfile("Spare")
	b.press("r")
	for range len("Spare") {
		b.press("backspace")
	}
	b.press("Old", "enter")
	b.shows("Renamed to Old.")
	b.selectProfile("Studio")
	b.press("d")
	b.shows("This computer uses Studio")
	b.selectProfile("Old")
	b.press("d")
	b.shows("Delete Old from the player?")
	b.press("n")
	b.shows("Kept.", "Old")
	b.press("d", "y")
	b.shows("Deleted Old.")
	b.hides("Old ")
}

// Profiles work without the player too.
func TestProfilesUnplugged(t *testing.T) {
	f := newFixture(t)
	a := newPC(t, f)
	a.look()
	a.press("v")
	a.choose("Create a passphrase")
	a.press(testPass, "enter", testPass, "enter")
	away := f.unplug(t)
	a.home()
	a.press("v")
	a.choose("Profiles")
	a.shows("No player is plugged in")
	a.press("n", "Travel", "enter")
	a.shows("This computer now uses its own profile, Travel", "It goes to the player the next time")
	f.plug(t, away)
	a.look()
	b := newPC(t, f)
	b.look()
	b.press("v", testPass, "enter")
	b.choose("Profiles")
	b.shows("Travel", "used by")
}
