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
		for _, a := range []string{"Alpha\tFirst", "Zed\tGone"} {
			if err := s.Allow(kids.Album, a); err != nil {
				return err
			}
		}
		return s.Allow(kids.Artist, "Gamma")
	}); err != nil {
		t.Fatal(err)
	}
	edit := fmt.Sprintf("%d + allow playlist /Playlists/Gym.m3u8\n%d - allow artist Gamma\n", wall(-60*time.Second), wall(-30*time.Second))
	if err := os.WriteFile(kids.EditsPath(e.card), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	b, err := os.ReadFile(kids.CfgPath(e.card))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(b)
	for _, want := range []string{"quaver-kids 1\n", "\npin ", "allow album Alpha\tFirst\n", "allow playlist /Playlists/Gym.m3u8\n"} {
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
	if !s.Allows(kids.Album, "Zed\tGone") || !s.Allows(kids.Playlist, "/Playlists/Gym.m3u8") || s.Allows(kids.Artist, "Gamma") {
		t.Errorf("settings after the sync: %+v", s.Allowed)
	}
}

// wall is now+d as the player's clock says it: local wall-clock seconds.
func wall(d time.Duration) int64 {
	l := time.Now().Add(d)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC).Unix()
}
