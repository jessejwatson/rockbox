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

// B1-T54: --card, settings for a card that isn't plugged in, quaver cards.
func TestCardFlagAndUnpluggedSettings(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	root := t.TempDir()
	cfg := config.Defaults()
	cfg.Agent.WatchPaths = []string{root}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(root, "KITCHEN")
	dev := config.NewDevice("Kitchen")
	if err := dev.Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(devsettings.ConfigPath(card)), 0o755)
	os.WriteFile(devsettings.ConfigPath(card), []byte("appearance theme: line\n"), 0o644)

	var b strings.Builder
	settings := func(args ...string) (string, error) {
		b.Reset()
		err := settingsRun(&b, args)
		return b.String(), err
	}
	cards := func(in string, args ...string) string {
		t.Helper()
		b.Reset()
		if err := cardsCmd(&b, strings.NewReader(in), args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return b.String()
	}

	// plugged in: --card finds it by name, wherever it's mounted
	if out := cards("", "list"); !strings.Contains(out, "Kitchen\t"+dev.ID+"\tplugged in at "+card) {
		t.Fatal(out)
	}
	if out, err := settings("--card", "kitchen", "get", "theme"); err != nil || out != "Line\n" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := settings("--card", "Kitchen", "--device", card); err == nil {
		t.Fatal("both --card and --device accepted")
	}

	// unplugged: changes are saved here for its next sync
	away := filepath.Join(t.TempDir(), "KITCHEN")
	os.Rename(card, away)
	out, err := settings("--card=Kitchen", "set", "theme", "orbit")
	if err != nil || !strings.Contains(out, "isn't plugged in") ||
		!strings.Contains(out, "Theme: Orbit (saved on this computer: written to Kitchen at its next sync)") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := os.Stat(devsettings.PendingPath(away)); !os.IsNotExist(err) {
		t.Fatal("wrote the card")
	}
	out, _ = settings("--card", "Kitchen", "list")
	if !strings.Contains(out, "Orbit  (pending)") || !strings.Contains(out, "written to Kitchen at its next sync") {
		t.Fatal(out)
	}
	if _, err := settings("--card", "Kitchen", "set", "theme", "nonsense"); err == nil {
		t.Fatal("invalid value saved")
	}
	if out := cards("", "list"); !strings.Contains(out, "last seen") || !strings.Contains(out, "saved for its next sync: appearance theme") {
		t.Fatal(out)
	}
	if err := syncCmd([]string{"--card", "Kitchen", "--dry-run"}); err == nil || !strings.Contains(err.Error(), "isn't plugged in") {
		t.Fatalf("sync of an unplugged card: %v", err)
	}
	if _, err := pickMount(cfg, "", "Nobody"); err == nil {
		t.Fatal("unknown card accepted")
	}

	// plugged in again (another mount name): written as it's seen
	card2 := filepath.Join(root, "KITCHEN 1")
	os.Rename(away, card2)
	if out := cards("", "list"); !strings.Contains(out, "Wrote the 1 player setting saved on this computer to Kitchen.") ||
		!strings.Contains(out, "plugged in at "+card2) {
		t.Fatal(out)
	}
	p, _ := devsettings.Load(devsettings.PendingPath(card2))
	if v, _ := p.Get("appearance theme"); v != "orbit" {
		t.Fatalf("pending-settings.cfg: %v", p)
	}

	// remove: asks; the card is never touched
	if out := cards("n\n", "remove", "Kitchen"); !strings.Contains(out, "Kept.") {
		t.Fatal(out)
	}
	if out := cards("", "remove", "Kitchen", "--yes"); !strings.Contains(out, "Removed Kitchen") {
		t.Fatal(out)
	}
	if _, err := os.Stat(config.DevicePath(card2)); err != nil {
		t.Fatal("remove touched the card")
	}
	if cs, _ := cardsRegistry().Cards(); len(cs) != 0 {
		t.Fatalf("still known: %d", len(cs))
	}
}
