// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/kids"
)

// KM-T03: a sync writes kids.cfg with the player's edits merged in, once
// the music is on the card, and only then removes the edits.
func TestSyncWritesKidsCfg(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	e := newEnv(t)
	e.mustSync()
	if e.exists(".quaver/kids.cfg") {
		t.Fatal("kids.cfg written where Kids Mode isn't set up")
	}
	// set up an hour ago; the player's edits are since
	old := kids.Now
	kids.Now = func() time.Time { return time.Now().Add(-time.Hour) }
	defer func() { kids.Now = old }()
	if err := kids.Update(func(s *kids.Settings) error {
		if err := s.SetPIN("1357"); err != nil {
			return err
		}
		for _, a := range []string{"Alpha\tFirst", "Zed\tGone"} {
			if err := s.Allow(kids.Album, a); err != nil {
				return err
			}
		}
		return s.Allow(kids.Artist, "Gamma")
	}); err != nil {
		t.Fatal(err)
	}
	e.mustSync() // generation 1
	// the player's clock years off, on generation 1
	edit := "4000000000 1 + allow playlist /Playlists/Gym.m3u8\n100 1 - allow artist Gamma\n" +
		"100 1 pin 0123456789abcdef 9e9bcfa3f86b647d\n" // 1234 (KM-T05)
	if err := os.WriteFile(kids.EditsPath(e.card), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	b, err := os.ReadFile(kids.CfgPath(e.card))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(b)
	for _, want := range []string{"quaver-kids 1\n", "\npin 0123456789abcdef 9e9bcfa3f86b647d\n", "allow album Alpha\tFirst\n", "allow playlist /Playlists/Gym.m3u8\n"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("kids.cfg hasn't %q:\n%s", want, cfg)
		}
	}
	for _, not := range []string{"Gone", "Gamma", "1357"} {
		if strings.Contains(cfg, not) {
			t.Errorf("kids.cfg has %q:\n%s", not, cfg)
		}
	}
	if b, err := os.ReadFile(filepath.Join(e.card, ".quaver", "settings.json")); err != nil || !strings.Contains(string(b), "9e9bcfa3f86b647d") {
		t.Errorf("settings.json hasn't the player's PIN (%v)", err)
	}
	if e.exists(".quaver/kids-edits.txt") {
		t.Error("the edits are still on the card")
	}
	s, _ := kids.Load()
	if !s.Allows(kids.Album, "Zed\tGone") || !s.Allows(kids.Playlist, "/Playlists/Gym.m3u8") || s.Allows(kids.Artist, "Gamma") || !s.PIN.Matches("1234") {
		t.Errorf("settings after the sync: %+v", s.Allowed)
	}
}
