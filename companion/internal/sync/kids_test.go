// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"fmt"
	"os"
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
		for _, p := range []string{"/Music/Alpha/First (2019)", "/Music/Zed/Gone"} {
			if err := s.Allow(kids.Album, p); err != nil {
				return err
			}
		}
		return s.Allow(kids.Artist, "/Music/Gamma")
	}); err != nil {
		t.Fatal(err)
	}
	edit := fmt.Sprintf("%d add playlist /Playlists/Gym.m3u8\n%d remove artist /Music/Gamma\n", time.Now().Unix()-60, time.Now().Unix()-30)
	if err := os.WriteFile(kids.EditsPath(e.card), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	b, err := os.ReadFile(kids.CfgPath(e.card))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(b)
	for _, want := range []string{"pin_hash: ", "album: /Music/Alpha/First (2019)\n", "playlist: /Playlists/Gym.m3u8\n"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("kids.cfg hasn't %q:\n%s", want, cfg)
		}
	}
	for _, not := range []string{"Gone", "Gamma", "1357"} {
		if strings.Contains(cfg, not) {
			t.Errorf("kids.cfg has %q:\n%s", not, cfg)
		}
	}
	if e.exists(".quaver/kids-edits.txt") {
		t.Error("the edits are still on the card")
	}
	s, _ := kids.Load()
	if !s.Allows(kids.Album, "/Music/Zed/Gone") || !s.Allows(kids.Playlist, "/Playlists/Gym.m3u8") || s.Allows(kids.Artist, "/Music/Gamma") {
		t.Errorf("settings after the sync: %+v", s.Allowed)
	}
}
