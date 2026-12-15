// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"quaver/internal/config"
	"quaver/internal/devsettings"
)

// fakeClock is the fixture's clock for B1-T54 (last seen ... ago).
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

// knownFixture is the fixture with a fake clock, the card's player
// settings, and a place to put the card when it's "unplugged".
func knownFixture(t *testing.T) (*fixture, *fakeClock, *Model) {
	f := newFixture(t)
	clk := &fakeClock{t: time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)}
	f.env.Now = clk.now
	os.MkdirAll(filepath.Dir(devsettings.ConfigPath(f.card)), 0o755)
	os.WriteFile(devsettings.ConfigPath(f.card), []byte("appearance theme: line\n"), 0o644)
	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	drive(t, m, m.Init())
	return f, clk, m
}

// probeHome is one tick of Home's poll (env.Poll; off in tests).
func probeHome(t *testing.T, m *Model) {
	t.Helper()
	drive(t, m, func() tea.Msg { return probe(m.env) })
}

// unplug moves the card out of the watched root; plug puts it back.
func (f *fixture) unplug(t *testing.T) string {
	away := filepath.Join(t.TempDir(), "H2")
	if err := os.Rename(f.card, away); err != nil {
		t.Fatal(err)
	}
	return away
}

func (f *fixture) plug(t *testing.T, away string) {
	if err := os.Rename(away, f.card); err != nil {
		t.Fatal(err)
	}
}

// selectCard puts Home's cursor on a card by name.
func selectCard(t *testing.T, m *Model, name string) {
	t.Helper()
	h := m.stack[0].(*home)
	i := slices.IndexFunc(h.cards, func(c cardInfo) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no %s on Home:\n%s", name, m.View())
	}
	h.cursor = i
}

func TestHomePollsEverySecond(t *testing.T) {
	e := &Env{Cfg: config.Defaults()}
	e.defaults()
	if e.Poll != time.Second {
		t.Fatalf("poll %v", e.Poll)
	}
}

func TestHomeShowsPlugAndUnplugLive(t *testing.T) {
	f, clk, m := knownFixture(t)
	if v := m.View(); !strings.Contains(v, "Test H2") || !strings.Contains(v, "● connected") {
		t.Fatalf("home:\n%s", v)
	}
	// a probe with nothing changed doesn't rescan
	h := m.stack[0].(*home)
	sig := h.sig
	probeHome(t, m)
	if h.sig != sig {
		t.Fatal("signature changed with nothing plugged in")
	}

	away := f.unplug(t)
	probeHome(t, m) // no keypress
	v := m.View()
	if !strings.Contains(v, "Test H2") || !strings.Contains(v, "○ last seen just now") || strings.Contains(v, "● connected · "+f.card) {
		t.Fatalf("after unplug:\n%s", v)
	}
	clk.t = clk.t.Add(5 * time.Minute)
	if v := m.View(); !strings.Contains(v, "last seen 5 min ago") {
		t.Fatalf("fake clock:\n%s", v)
	}
	// a screen above Home: the probe waits for Home
	press(t, m, "s")
	f.plug(t, away)
	probeHome(t, m)
	if _, ok := m.top().(*servers); !ok {
		t.Fatalf("top is %T", m.top())
	}
	press(t, m, "esc") // back on Home: rescans
	if v := m.View(); !strings.Contains(v, "● connected · "+f.card) {
		t.Fatalf("after plug:\n%s", v)
	}

	// the last sync's result shows on Home (recorded by the sync)
	if err := m.env.Cards.Synced(f.card, mustID(t, f.card), "added 2, removed 0", false); err != nil {
		t.Fatal(err)
	}
	press(t, m, "r")
	if v := m.View(); !strings.Contains(v, "(added 2, removed 0)") {
		t.Fatalf("result:\n%s", v)
	}
}

func mustID(t *testing.T, mount string) string {
	d, err := config.LoadDevice(mount)
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func TestUnpluggedSettingsSavedForNextSync(t *testing.T) {
	f, _, m := knownFixture(t)
	id := mustID(t, f.card)
	away := f.unplug(t)
	probeHome(t, m)

	// device settings: Lyrics off, saved on this computer
	selectCard(t, m, "Test H2")
	press(t, m, "e")
	s, ok := m.top().(*settings)
	if !ok || !s.unplugged {
		t.Fatalf("top %T (%s)", m.top(), m.err)
	}
	if v := m.View(); !strings.Contains(v, "isn't plugged in") {
		t.Fatal(v)
	}
	s.cursor = slices.IndexFunc(s.rows(m), func(r setting) bool { return r.label == "Lyrics" })
	press(t, m, " ", "w")
	if m.status != "Saved; applied at the next sync of Test H2." {
		t.Fatalf("status %q err %q", m.status, m.err)
	}
	if v := m.View(); !strings.Contains(v, "saved for the next sync: lyrics") {
		t.Fatal(v)
	}
	press(t, m, "esc")

	// player settings: Theme Line → Orbit
	selectCard(t, m, "Test H2")
	press(t, m, "p")
	ps := m.top().(*playerSettings)
	ps.cursor = slices.IndexFunc(ps.items(), func(it devsettings.Item) bool { return it.Name == "appearance theme" })
	if ps.cursor < 0 {
		t.Fatal("no theme row")
	}
	press(t, m, "l", "w")
	if m.status != "Saved; applied at the next sync of Test H2." {
		t.Fatalf("status %q err %q", m.status, m.err)
	}
	if v := m.View(); !strings.Contains(v, "● pending") || !strings.Contains(v, "written to Test H2 at its next sync") {
		t.Fatal(v)
	}
	press(t, m, "esc")
	if v := m.View(); !strings.Contains(v, "2 changes saved for its next sync") {
		t.Fatalf("home:\n%s", v)
	}
	// nothing touched the card meanwhile
	if d, _ := config.LoadDevice(away); !d.Lyrics {
		t.Fatal("wrote the unplugged card")
	}

	// plugged in again: written before anything else, then cleared
	f.plug(t, away)
	probeHome(t, m)
	d, _ := config.LoadDevice(f.card)
	if d.Lyrics {
		t.Fatal("device.yaml not written at connect")
	}
	st, _ := devsettings.Read(f.card)
	if v, _ := st.Pending.Get("appearance theme"); v != "orbit" {
		t.Fatalf("pending-settings.cfg: %v", st.Pending)
	}
	if c, _ := m.env.Cards.Get(id); c.HasPending() {
		t.Fatal("not cleared")
	}
	if !strings.Contains(m.status, "Wrote the 1 device setting and 1 player setting saved on this computer to Test H2.") {
		t.Fatalf("status %q", m.status)
	}
}

func TestCardUnpluggedWhileEditing(t *testing.T) {
	f, _, m := knownFixture(t)
	press(t, m, "e")
	s := m.top().(*settings)
	s.cursor = slices.IndexFunc(s.rows(m), func(r setting) bool { return r.label == "Lyrics" })
	away := f.unplug(t)
	press(t, m, " ", "w")
	if !strings.HasPrefix(m.status, "Saved; applied at the next sync") {
		t.Fatalf("status %q err %q", m.status, m.err)
	}
	if d, _ := config.LoadDevice(away); !d.Lyrics {
		t.Fatal("wrote the card")
	}
	// player settings opened while plugged in, then unplugged
	press(t, m, "esc")
	f.plug(t, away)
	probeHome(t, m)
	selectCard(t, m, "Test H2")
	press(t, m, "p")
	ps := m.top().(*playerSettings)
	if ps.ps.Unplugged() {
		t.Fatal("plugged in, yet unplugged")
	}
	ps.cursor = slices.IndexFunc(ps.items(), func(it devsettings.Item) bool { return it.Name == "appearance theme" })
	away = f.unplug(t)
	press(t, m, "l", "w")
	if m.status != "Saved; applied at the next sync of Test H2." {
		t.Fatalf("status %q err %q", m.status, m.err)
	}
	if _, err := os.Stat(devsettings.PendingPath(away)); !os.IsNotExist(err) {
		t.Fatal("wrote the card")
	}
}

func TestRemoveUnpluggedCard(t *testing.T) {
	f, _, m := knownFixture(t)
	away := f.unplug(t)
	probeHome(t, m)
	selectCard(t, m, "Test H2")
	press(t, m, "d")
	if v := m.View(); !strings.Contains(v, "Remove Test H2 from this computer?") {
		t.Fatal(v)
	}
	press(t, m, "n")
	if v := m.View(); !strings.Contains(v, "Test H2") || m.status != "Kept." {
		t.Fatal(v)
	}
	press(t, m, "d", "y")
	if v := m.View(); strings.Contains(v, "Test H2") {
		t.Fatalf("still listed:\n%s", v)
	}
	if _, err := os.Stat(config.DevicePath(away)); err != nil {
		t.Fatal("remove touched the card")
	}
	// a connected card can't be removed
	f.plug(t, away)
	probeHome(t, m)
	selectCard(t, m, "Test H2")
	press(t, m, "d")
	if !strings.HasPrefix(m.status, "Unplug Test H2 first") {
		t.Fatalf("status %q", m.status)
	}
}

func TestUnpluggedScreensRenderLightAndDark(t *testing.T) {
	for _, dark := range []bool{false, true} {
		lipgloss.SetHasDarkBackground(dark)
		f, _, m := knownFixture(t)
		f.unplug(t)
		probeHome(t, m)
		cs, _ := m.env.Cards.Cards()
		if len(cs) != 1 {
			t.Fatalf("cards %d", len(cs))
		}
		for _, s := range []screen{newCardSettings(m, cs[0]), newCardPlayerSettings(m, cs[0])} {
			m.stack = []screen{m.stack[0], s}
			if out := m.View(); !strings.Contains(out, s.title()) || !strings.Contains(out, "isn't plugged in") {
				t.Fatalf("%s:\n%s", s.title(), out)
			}
		}
	}
}
