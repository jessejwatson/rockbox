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
	// the player's sections and words; the times are hidden until Scheduled
	for _, want := range []string{"Appearance", "Light / Dark", "Dark", "Colours", "Original", "Theme", "Line", "Behaviour", "Resume on Power On",
		"Behaviour › Screen", "Brightness", "Timeout", "Behaviour › Power & battery", "Auto Power Off",
		"Power Button Double-Press", "Bluetooth Settings", // B1-T92
		"Behaviour › Pomodoro", "Keep screen on", "Behaviour › Lists & scrolling", "Jump Letter", "Sound", "Volume Limit",
		"Balance", "ReplayGain", "Crossfade", "Advanced"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, v)
		}
	}
	if strings.Contains(v, "Light from") {
		t.Fatalf("times shown while not Scheduled:\n%s", v)
	}

	// Light / Dark: Dark → Scheduled, shown as an edit, nothing written yet;
	// the times appear under it
	press(t, m, "l")
	v = m.View()
	if !strings.Contains(v, "Scheduled") || !strings.Contains(v, "not queued") || !strings.Contains(v, "Light from") {
		t.Fatal(v)
	}
	if _, err := os.Stat(devsettings.PendingPath(f.card)); !os.IsNotExist(err) {
		t.Fatal("written before w")
	}
	// Light from: two steps right (07:00 → 08:00); Colours: Original → Red;
	// Theme: Line → Orbit
	press(t, m, "j", "l", "l", "j", "j", "l", "j", "l", "w")
	p, _ := devsettings.Load(devsettings.PendingPath(f.card))
	want := devsettings.File{{Name: "appearance", Value: "auto"}, {Name: "appearance light from", Value: "480"},
		{Name: "appearance accent", Value: "red"}, {Name: "appearance theme", Value: "orbit"}}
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

	// x on Light from (row 1) drops that change only
	press(t, m, "k", "k", "k", "x")
	p, _ = devsettings.Load(devsettings.PendingPath(f.card))
	if len(p) != 3 || ps.cursor != 1 {
		t.Fatalf("pending %q cursor %d", p, ps.cursor)
	}
	// an unqueued change of Light / Dark back to Dark hides the times again
	press(t, m, "g", "h")
	if v := m.View(); strings.Contains(v, "Light from") {
		t.Fatalf("times shown after leaving Scheduled:\n%s", v)
	}
	press(t, m, "x") // drop the edit: Scheduled (pending) again
	if _, ok := ps.edits["appearance"]; ok || !strings.Contains(m.View(), "Light from") {
		t.Fatal("x didn't drop the edit")
	}

	// home shows the pending count
	press(t, m, "esc")
	if !strings.Contains(m.View(), "3 player settings pending") {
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
