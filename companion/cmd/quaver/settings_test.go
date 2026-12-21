// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/devsettings"
)

func TestSettingsCommand(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	dev := config.NewDevice("Kitchen")
	if err := dev.Save(card); err != nil {
		t.Fatal(err)
	}
	cfgPath := devsettings.ConfigPath(card)
	os.MkdirAll(filepath.Dir(cfgPath), 0o755)
	os.WriteFile(cfgPath, []byte("appearance theme: line\nshuffle: on\nwps: /.rockbox/wps/x.wps\n"), 0o644)

	run := func(args ...string) (string, error) {
		var b strings.Builder
		err := settingsRun(&b, append([]string{"--device", card}, args...))
		return b.String(), err
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}

	if out := must("set", "theme", "Orbit"); !strings.Contains(out, "Theme: Orbit (pending") {
		t.Fatal(out)
	}
	must("set", "start in screen", "WPS") // a Rockbox name, quoted in the shell
	if _, err := run("set", "start", "in", "screen", "wps"); err == nil {
		t.Fatal(`unquoted "start in screen" taken as a name`)
	}
	if _, err := run("set", "accent", "red"); err == nil {
		t.Fatal("unknown name accepted")
	}
	if _, err := run("set", "light-from", "07:10"); err == nil {
		t.Fatal("bad time accepted")
	}
	if out := must("get", "theme"); out != "Orbit (pending)\n" {
		t.Fatalf("%q", out)
	}
	if out := must("get", "dark-from"); out != "19:00 (default)\n" {
		t.Fatalf("%q", out)
	}
	// PT-T01, PT-T06: the Pomodoro's settings, with the player's labels
	if out := must("get", "pomodoro-end"); out != "Chime and fade music (default)\n" {
		t.Fatalf("%q", out)
	}
	if out := must("get", "pomodoro-max"); out != "2h (default)\n" {
		t.Fatalf("%q", out)
	}
	if out := must("set", "pomodoro-max", "1h"); !strings.Contains(out, "Pomodoro › Maximum: 1h (pending") {
		t.Fatal(out)
	}
	if _, err := run("set", "pomodoro-max", "45"); err == nil {
		t.Fatal("off-step maximum accepted")
	}
	out := must()
	for _, want := range []string{"Kitchen", "Appearance", "Light / Dark", "Theme", "Orbit  (pending)", "Behaviour",
		"Behaviour › Screen", "Timeout", "Resume on Power On", "Sound", "ReplayGain", "Advanced (Rockbox names)", "shuffle", "/.rockbox/wps/x.wps",
		"pending: the player applies"} {
		if !strings.Contains(out, want) {
			t.Errorf("list has no %q:\n%s", want, out)
		}
	}
	// the Scheduled times show only when Light/Dark is Scheduled
	if strings.Contains(out, "Light from") {
		t.Fatalf("times shown while not Scheduled:\n%s", out)
	}
	must("set", "light-dark", "Scheduled")
	if out := must(); !strings.Contains(out, "Scheduled  (pending)") || !strings.Contains(out, "Light from") ||
		strings.Contains(out, "appearance light from") {
		t.Fatalf("Scheduled:\n%s", out)
	}
	must("discard", "light-dark")
	if b, _ := os.ReadFile(cfgPath); !strings.HasPrefix(string(b), "appearance theme: line\n") {
		t.Fatal("config.cfg changed")
	}

	// export, then import on a second card
	file := filepath.Join(t.TempDir(), "kitchen.cfg")
	must("export", file)
	card2 := t.TempDir()
	config.NewDevice("Car").Save(card2)
	var b strings.Builder
	if err := settingsRun(&b, []string{"import", file, "--device=" + card2}); err != nil {
		t.Fatal(err, b.String())
	}
	if !strings.Contains(b.String(), "Queued") {
		t.Fatal(b.String())
	}
	p, _ := devsettings.Load(devsettings.PendingPath(card2))
	if v, _ := p.Get("appearance theme"); v != "orbit" {
		t.Fatalf("imported %q", p)
	}

	// discard, profile
	must("discard", "theme")
	if out := must("get", "theme"); out != "Line\n" {
		t.Fatalf("%q", out)
	}
	if out := must("save-profile"); !strings.Contains(out, devsettings.ProfilePath(dev.ID)) {
		t.Fatal(out)
	}
	must("discard")
	if _, err := os.Stat(devsettings.PendingPath(card)); !os.IsNotExist(err) {
		t.Fatal("pending left after discard")
	}
	if out := must("restore-profile"); !strings.Contains(out, "Queued") {
		t.Fatal(out)
	}

	// applied result
	os.WriteFile(devsettings.AppliedPath(card), []byte(`{"time":"2026-12-12T09:00:00Z","applied":["shuffle"],"rejected":[{"name":"volume","reason":"out of range"}]}`), 0o644)
	if out := must("list"); !strings.Contains(out, "rejected volume: out of range") {
		t.Fatal(out)
	}

	if _, err := run("frobnicate"); err == nil {
		t.Fatal("unknown subcommand accepted")
	}
	if _, err := run("get"); err == nil {
		t.Fatal("get without a name accepted")
	}
	if err := settingsRun(&b, []string{"--device"}); err == nil {
		t.Fatal("--device without a path accepted")
	}
	if err := settingsRun(&b, []string{"list", "--device", t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not set up") {
		t.Fatal(err)
	}
}

// The help lists every plain name the spec accepts (B1-T18): it's built
// from devsettings.Items, so scrolling and power-button can't drift out.
func TestSettingsHelpListsEveryKey(t *testing.T) {
	var b strings.Builder
	if err := settingsRun(&b, []string{"help"}); err != nil {
		t.Fatal(err)
	}
	help := b.String()
	flat := strings.Join(strings.Fields(help), " ")
	for _, it := range devsettings.Items {
		if !strings.Contains(flat, " "+it.Key+",") && !strings.Contains(flat, " "+it.Key+")") &&
			!strings.Contains(flat, "("+it.Key+",") {
			t.Errorf("help doesn't list %q", it.Key)
		}
	}
	for _, line := range strings.Split(settingsNamesHelp(), "\n") {
		if len(line) > 80 {
			t.Errorf("help line over 80 columns: %q", line)
		}
	}
}
