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

// SM-T10: Sound Mixes in Kids Mode from the command line.
func TestKidsMixesCommand(t *testing.T) {
	for _, v := range []string{"QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR", "QUAVER_CACHE_DIR"} {
		t.Setenv(v, t.TempDir())
	}
	card := t.TempDir()
	if err := config.NewDevice("Kids").Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(card, ".quaver"), 0o755)
	os.WriteFile(filepath.Join(card, ".quaver", "mixes.cfg"),
		[]byte("# Quaver mixes\nRainy Cabin|01 Fire.flac:60\nNight Train|01 Fire.flac:20\n"), 0o644)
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
		if err != nil || s.Allows(kids.Mix, name) != want {
			t.Fatalf("%q allowed: %v, %v", name, !want, err)
		}
	}
	ok("Allowed: mix Rainy Cabin.", "allow", "mix", "rainy")
	allows("Rainy Cabin", true)
	ok("  mix       Night Train", "available")
	ok("* mix       Rainy Cabin", "available")
	ok("It plays once a mix with that name is saved on the player.", "allow", "mix", "Bedtime")
	ok("Removed: mix Bedtime.", "remove", "mixes", "bedtime")
	ok("Allowed: all mixes, also those saved later.", "allow", "mixes")
	ok("* mix       Night Train", "available")
	ok("mix       all mixes", "list")
	ok("so it still plays", "remove", "mix", "rainy cabin")
	var w bytes.Buffer
	if err := kidsCmd(&w, []string{"remove", "mix", "Night", "--device", card}); err == nil || !strings.Contains(err.Error(), "all mixes are allowed") {
		t.Fatalf("%v", err)
	}
	ok("None is allowed now.", "remove", "mixes")
	allows(kids.AllMixes, false)
	// the card's kids.cfg after a sync has the player's words
	if err := kids.Update(func(s *kids.Settings) error { return s.Allow(kids.Mix, "Night Train") }); err != nil {
		t.Fatal(err)
	}
	avail, _ := kids.Available(card)
	if err := kids.Sync(card, avail, nil, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(kids.CfgPath(card))
	if !strings.Contains(string(b), "\nallow mix Night Train\n") {
		t.Fatalf("kids.cfg:\n%s", b)
	}
}
