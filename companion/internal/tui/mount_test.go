// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/device"
	"quaver/internal/device/fakeudisks"
)

// mountFixture is the fixture on a Linux server: no card under the roots,
// the player plugged in but not mounted, and udisks (fake).
func mountFixture(t *testing.T, agent *bool) (*fixture, *fakeudisks.Sys, *fakeudisks.Udisks, *Model) {
	f := newFixture(t)
	sys := fakeudisks.New(t)
	u := &fakeudisks.Udisks{Sys: sys, Card: map[string]bool{"/dev/sdb1": true}}
	f.env.Mount = &device.LocalMount{M: &device.Mounter{Sys: device.Sys{Root: sys.Root}, Run: u.Run}, On: true,
		Agent: func() bool { return *agent }}
	f.env.Roots = func() []string { return append([]string{sys.Media}, f.env.Mount.Roots()...) }
	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	return f, sys, u, m
}

// B1-T70: the terminal UI mounts the player when nothing did (a server,
// before the agent is installed): at the start, and as Home looks.
func TestHomeMountsTheCard(t *testing.T) {
	agent := false
	_, sys, u, m := mountFixture(t, &agent)
	drive(t, m, m.Init())
	if v := m.View(); !strings.Contains(v, "no USB disk is plugged in") {
		t.Fatalf("nothing plugged in:\n%s", v)
	}
	sys.Player()
	probeHome(t, m)
	if sys.Mounted("/dev/sdb1") == "" || len(u.Calls()) != 1 {
		t.Fatalf("not mounted: %q", u.Calls())
	}
	if v := m.View(); !strings.Contains(v, "sdb1") || !strings.Contains(v, "new card") || strings.Contains(v, "No cards found") {
		t.Fatalf("home:\n%s", v)
	}
	// already plugged in at the start
	_, sys2, u2, m2 := mountFixture(t, &agent)
	sys2.Player()
	drive(t, m2, m2.Init())
	if sys2.Mounted("/dev/sdb1") == "" || !strings.Contains(m2.View(), "new card") {
		t.Fatalf("not mounted at the start: %q\n%s", u2.Calls(), m2.View())
	}
}

// The agent running mounts the card: the terminal UI leaves it alone.
func TestHomeLeavesMountingToTheAgent(t *testing.T) {
	agent := true
	_, sys, u, m := mountFixture(t, &agent)
	sys.Player()
	drive(t, m, m.Init())
	probeHome(t, m)
	if len(u.Calls()) != 0 {
		t.Fatalf("mounted while the agent runs: %q", u.Calls())
	}
	if v := m.View(); !strings.Contains(v, "The agent mounts it") {
		t.Fatalf("home:\n%s", v)
	}
	// the agent stopped: this one mounts it
	agent = false
	probeHome(t, m)
	if len(u.Calls()) != 1 || !strings.Contains(m.View(), "new card") {
		t.Fatalf("%q\n%s", u.Calls(), m.View())
	}
}

// Why no card shows: polkit refused, or no udisks; watch_paths isn't the
// fix for either.
func TestHomeSaysWhyNoCard(t *testing.T) {
	agent := false
	_, sys, u, m := mountFixture(t, &agent)
	u.Deny = true
	sys.Player()
	drive(t, m, m.Init())
	v := m.View()
	if !strings.Contains(v, "udisks refused") || !strings.Contains(v, "50-quaver.rules") || strings.Contains(v, "watch_paths") {
		t.Fatalf("polkit:\n%s", v)
	}
	_, sys2, u2, m2 := mountFixture(t, &agent)
	u2.Missing = true
	sys2.Player()
	drive(t, m2, m2.Init())
	if v := m2.View(); !strings.Contains(v, "sudo apt install udisks2") || strings.Contains(v, "watch_paths") {
		t.Fatalf("no udisks:\n%s", v)
	}
}
