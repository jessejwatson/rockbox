// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
)

func TestCommands(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	for _, c := range [][]string{{"version"}, {"help"}, {"status"}} {
		if err := run(c); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
	}
	if err := run([]string{"nope"}); err == nil {
		t.Fatal("unknown command accepted")
	}
	if err := run([]string{"sync", "--device", t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not set up") {
		t.Fatal(err)
	}
	card := t.TempDir()
	config.NewDevice("x").Save(card)
	// no server profile: clear error, no lock left behind
	if err := run([]string{"sync", "--device", card, "--dry-run"}); err == nil || !strings.Contains(err.Error(), "no server profile") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(card, ".quaver", "sync.lock")); !os.IsNotExist(err) {
		t.Fatal("lock left")
	}
	if err := run([]string{"install"}); err == nil {
		t.Fatal("install without path accepted")
	}
}
