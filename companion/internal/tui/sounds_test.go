// SPDX-License-Identifier: GPL-2.0-or-later

package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/sounds"
)

func newSoundsModel(t *testing.T) (*Model, *fixture) {
	t.Helper()
	t.Setenv("QUAVER_CACHE_DIR", t.TempDir())
	old := sounds.Seconds
	sounds.Seconds = 5
	t.Cleanup(func() { sounds.Seconds = old })
	f := newFixture(t)
	f.env.SaveCfg = func() error { return f.env.Cfg.SaveTo(config.Path()) } // the sync reads it
	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 45})
	bpress(t, m, "n")
	if _, ok := m.top().(*soundsScreen); !ok {
		t.Fatalf("n opened %T", m.top())
	}
	return m, f
}

func soundRowAt(t *testing.T, m *Model, label string) {
	t.Helper()
	s := m.top().(*soundsScreen)
	for i, r := range s.rows(m) {
		if r.label == label {
			s.cursor = i
			return
		}
	}
	t.Fatalf("no row %q", label)
}

func cardSounds(t *testing.T, f *fixture) config.DeviceSounds {
	t.Helper()
	d, err := config.LoadDevice(f.card)
	if err != nil {
		t.Fatal(err)
	}
	return d.Sounds
}

// Off until turned on; then ticks, the folder, the total, and a sync.
func TestSoundsScreen(t *testing.T) {
	m, f := newSoundsModel(t)
	contains(t, capture(t, m, "1-sounds-off"), "off: space turns them on", "[ ] Brown noise", "0 chosen")
	if cardSounds(t, f).Enabled {
		t.Fatal("looking turned Sounds on")
	}
	soundRowAt(t, m, "Sounds")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "[x] Brown noise", "4 chosen", "after the next sync")

	own := t.TempDir()
	for _, n := range []string{"My rain.mp3", "Sea.flac", "Old.opus"} {
		os.WriteFile(filepath.Join(own, n), []byte("x"), 0o644)
	}
	soundRowAt(t, m, "Folder")
	bpress(t, m, "enter")
	typeText(t, m, own+"/none")
	bpress(t, m, "enter")
	contains(t, plain(m.View()), "✗")
	for range "/none" {
		bpress(t, m, "backspace")
	}
	bpress(t, m, "enter")
	contains(t, capture(t, m, "2-sounds-on"), "[x] My rain", "may tick faintly", "clicks each time", "7 chosen")
	soundRowAt(t, m, "Old")
	bpress(t, m, "space")
	soundRowAt(t, m, "White noise")
	bpress(t, m, "space")
	if s := cardSounds(t, f); !slices.Equal(s.Items, []string{"brown", "pink", "fan", "yours:My rain.mp3", "yours:Sea.flac"}) {
		t.Fatalf("%q", s.Items)
	}

	if r := runSync(t, f); r != "" {
		t.Fatal(r)
	}
	for p, want := range map[string]bool{"01 Brown noise.flac": true, "03 White noise.flac": false, "50 Sea.flac": true, "50 Old.opus": false, "credits.txt": true} {
		if _, err := os.Stat(filepath.Join(f.card, "Sounds", p)); (err == nil) != want {
			t.Errorf("%s on the card: %v", p, err == nil)
		}
	}
	bpress(t, m, "r")
	contains(t, capture(t, m, "3-sounds-synced"), "on the card", "5 chosen")
	soundRowAt(t, m, "Fan")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "on the card until the next sync")
	bpress(t, m, "esc")
	contains(t, capture(t, m, "4-home-sounds"), "Sounds: on for Test H2")
}

// p plays a sound, and p again stops it.
func TestSoundsPreview(t *testing.T) {
	m, f := newSoundsModel(t)
	var played string
	f.env.PlaySound = func(ctx context.Context, p string) error { played = p; return nil }
	soundRowAt(t, m, "Pink noise")
	bpress(t, m, "p")
	if filepath.Base(played) != "pink-1.flac" || m.err != "" || m.top().(*soundsScreen).busy != "" {
		t.Fatalf("played %q, err %q", played, m.err)
	}
	s := m.top().(*soundsScreen)
	f.env.PlaySound = func(ctx context.Context, p string) error { <-ctx.Done(); return ctx.Err() }
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	done := make(chan tea.Msg)
	go func() { done <- cmd() }()
	contains(t, plain(m.View()), "Playing 10 seconds of Pink noise")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	m.Update(<-done)
	if s.busy != "" || m.err != "" {
		t.Fatalf("after stopping: %q %q", s.busy, m.err)
	}
}

// A card that isn't plugged in: saved for its next sync.
func TestSoundsUnplugged(t *testing.T) {
	m, f := newSoundsModel(t)
	if _, err := f.env.Cards.Seen(f.card); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.card, t.TempDir()+"/away"); err != nil {
		t.Fatal(err)
	}
	bpress(t, m, "r")
	soundRowAt(t, m, "Sounds")
	bpress(t, m, "space")
	contains(t, plain(m.View()), "Saved on this computer for the next sync of Test H2.", "[x] Fan")
	cs, _ := f.env.Cards.Cards()
	if len(cs) != 1 || !cs[0].PendingDevice().Sounds.Enabled {
		t.Fatalf("%+v", cs)
	}
}

// A long folder fits the window.
func TestSoundsLongFolder(t *testing.T) {
	m, f := newSoundsModel(t)
	own := t.TempDir()
	for i := range 80 {
		os.WriteFile(filepath.Join(own, fmt.Sprintf("s%02d.flac", i)), []byte("x"), 0o644)
	}
	f.env.Cfg.Sounds.ExtraDir = own
	bpress(t, m, "r", "end")
	v := plain(m.View())
	contains(t, v, "s79", "more")
	if n := strings.Count(v, "\n"); n > 45 {
		t.Errorf("%d lines in a window of 45", n)
	}
}
