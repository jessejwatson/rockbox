// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/kids"
)

// SFS-T04: sounds in Kids Mode from the command line.
func TestKidsSoundsCommand(t *testing.T) {
	for _, v := range []string{"QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR", "QUAVER_CACHE_DIR"} {
		t.Setenv(v, t.TempDir())
	}
	card := t.TempDir()
	if err := config.NewDevice("Kids").Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(card, "Sounds"), 0o755)
	for _, f := range []string{"01 Brown noise.flac", "50 Rain.mp3"} {
		os.WriteFile(filepath.Join(card, "Sounds", f), []byte("x"), 0o644)
	}
	ok := func(want string, args ...string) {
		t.Helper()
		var w bytes.Buffer
		if err := kidsCmd(&w, append(args, "--device", card)); err != nil || !strings.Contains(w.String(), want) {
			t.Fatalf("quaver kids %q: %v\n%s\nwant %q", args, err, w.String(), want)
		}
	}
	allows := func(name string, want bool) {
		t.Helper()
		s, err := kids.Load()
		if err != nil || s.Allows(kids.Sound, name) != want {
			t.Fatalf("%q allowed: %v, %v", name, !want, err)
		}
	}
	ok("Allowed: sound Brown noise.", "allow", "sound", "brown")
	ok("Not on the card: Fan.", "allow", "sound", "fan") // the computer has it: its name in full
	allows("Fan", true)
	ok("Whale", "allow", "sound", "50 Whale.ogg") // neither has it: as the player will show it
	allows("Whale", true)
	ok("* sound     Brown noise", "available")
	ok("Removed: sound Fan.", "remove", "sound", "fan")
	ok("Allowed: all sounds", "allow", "sounds")
	ok("* sound     Rain", "available")
	ok("sound     all sounds", "list")
	ok("so it still plays", "remove", "sound", "whale")
	var w bytes.Buffer
	if err := kidsCmd(&w, []string{"remove", "sound", "Rain", "--device", card}); err == nil || !strings.Contains(err.Error(), "all sounds are allowed") {
		t.Fatalf("%v", err)
	}
	ok("The 1 allowed by name still are", "remove", "sounds")
	allows(kids.AllSounds, false)
	allows("Brown noise", true)
}
