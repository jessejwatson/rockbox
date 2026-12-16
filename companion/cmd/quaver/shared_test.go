// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
)

// DB-T08: quaver settings status, push and pull between two computers.
func TestSharedSettingsCmd(t *testing.T) {
	card := t.TempDir()
	if err := config.NewDevice("H2").Save(card); err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		var out bytes.Buffer
		var err error
		if args[0] == "podcast" {
			c, _ := config.Load()
			c.Podcasts.Subscribe(args[1], "https://p.example/"+args[1])
			err = c.Save()
		} else {
			err = settingsRun(&out, append([]string{"--device", card}, args...))
		}
		if err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	has := func(got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("no %q in:\n%s", w, got)
			}
		}
	}
	run(a, "podcast", "History")
	has(run(a, "status"), "no settings on it yet", "Never merged")
	if _, err := os.Stat(cardsettings.Path(card)); err == nil {
		t.Error("status wrote to the card")
	}
	has(run(a, "push"), "Changed on the card: podcast History")
	has(run(b, "status"), "podcast History: newer on the card")
	has(run(b, "pull"), "Changed here: podcast History")
	has(run(b, "status"), "They're the same", "from the card: podcast History")
	has(run(b, "push"), "Nothing to change")
	run(b, "podcast", "News")
	has(run(b, "status"), "podcast News: newer here")

	// --no-about: off the card, and it stays off
	os.WriteFile(filepath.Join(a, "briefing.yaml"), []byte("enabled: true\nprofile: {about: cyclist}\n"), 0o644)
	run(a, "push")
	if raw, _ := os.ReadFile(cardsettings.Path(card)); !bytes.Contains(raw, []byte("cyclist")) {
		t.Error("About me isn't on the card")
	}
	run(a, "push", "--no-about")
	has(run(a, "status"), "About me stays on this computer")
	for _, p := range []string{cardsettings.Path(card), config.BackupPath(cardsettings.Path(card))} {
		if raw, _ := os.ReadFile(p); bytes.Contains(raw, []byte("cyclist")) {
			t.Error("About me is still in " + p)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(a, "briefing.yaml")); !bytes.Contains(raw, []byte("cyclist")) {
		t.Error("About me was lost here")
	}
}
