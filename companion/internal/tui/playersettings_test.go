// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/devsettings"
)

func TestPlayerSettingsScreen(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	f := newFixture(t)
	cfgPath := devsettings.ConfigPath(f.card)
	os.MkdirAll(filepath.Dir(cfgPath), 0o755)
	orig := "appearance theme: line\nappearance: dark\nshuffle: on\n"
	os.WriteFile(cfgPath, []byte(orig), 0o644)
	os.WriteFile(devsettings.ResumePath(f.card), []byte("volume: -30\n"), 0o644)

	m := New(f.env)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	drive(t, m, m.Init())
	press(t, m, "p")
	ps, ok := m.top().(*playerSettings)
	if !ok {
		t.Fatalf("expected player settings, got %T (%s)", m.top(), m.err)
	}
	v := m.View()
	// the player's sections and words
	for _, want := range []string{"Appearance", "Theme", "Line", "Mode", "Dark", "Light from", "07:00",
		"Jump Letter", "Sound Settings", "Volume", "-30 dB", "Playback Settings", "Shuffle", "Yes", "Advanced"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, v)
		}
	}

	// Theme → Orbit: shown as an edit, nothing written yet
	press(t, m, "l")
	if !strings.Contains(m.View(), "not queued") {
		t.Fatal(m.View())
	}
	if _, err := os.Stat(devsettings.PendingPath(f.card)); !os.IsNotExist(err) {
		t.Fatal("written before w")
	}
	// Mode: one left from Dark is Light; Light from: two steps right
	press(t, m, "j", "h", "j", "l", "l", "w")
	p, _ := devsettings.Load(devsettings.PendingPath(f.card))
	want := devsettings.File{{Name: "appearance theme", Value: "orbit"}, {Name: "appearance", Value: "light"},
		{Name: "appearance light from", Value: "480"}}
	if !slices.Equal(p, want) {
		t.Fatalf("pending %q (%s)", p, m.err)
	}
	if b, _ := os.ReadFile(cfgPath); string(b) != orig {
		t.Fatal("config.cfg changed")
	}
	v = m.View()
	if strings.Count(v, "● pending") < 3 || !strings.Contains(v, "Orbit") || !strings.Contains(v, "08:00") {
		t.Fatalf("pending not shown:\n%s", v)
	}

	// x on Light from drops that change only
	press(t, m, "x")
	p, _ = devsettings.Load(devsettings.PendingPath(f.card))
	if len(p) != 2 || ps.cursor != 2 {
		t.Fatalf("pending %q cursor %d", p, ps.cursor)
	}
	// changing a row back to the player's value is not an edit
	press(t, m, "g", "l", "l") // Orbit → Tiles → Line? from pending Orbit: Tiles, then Line
	if _, ok := ps.edits["appearance theme"]; !ok {
		t.Fatal("Line over a pending Orbit should be an edit")
	}

	// home shows the pending count
	press(t, m, "esc")
	if !strings.Contains(m.View(), "2 player settings pending") {
		t.Fatal(m.View())
	}

	// the player applied them: the result shows on Home and on the screen
	os.Remove(devsettings.PendingPath(f.card))
	os.WriteFile(devsettings.AppliedPath(f.card), []byte(`{"time":"2026-12-12T09:00:00Z",`+
		`"applied":["appearance theme"],"rejected":[{"name":"appearance","reason":"not a choice"}]}`), 0o644)
	press(t, m, "r")
	if !strings.Contains(m.View(), "player rejected 1 setting") {
		t.Fatal(m.View())
	}
	press(t, m, "p")
	v = m.View()
	if !strings.Contains(v, "applied 1 setting") || !strings.Contains(v, "appearance: not a choice") {
		t.Fatal(v)
	}

	// profile: save a copy, then restore it as pending
	press(t, m, "s")
	if !strings.Contains(m.status, "Saved") {
		t.Fatal(m.status, m.err)
	}
	press(t, m, "o")
	if !strings.Contains(m.status, "Queued") {
		t.Fatal(m.status, m.err)
	}
}
