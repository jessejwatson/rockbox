// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/devsettings"
	"quaver/internal/known"
)

// B1-T54: settings saved for a card while it was unplugged are written to
// it before the plan; a dry run plans with them and writes nothing; the
// result is recorded in the list of cards.
func TestSavedSettingsAppliedBeforePlan(t *testing.T) {
	e := newEnv(t)
	reg := &known.Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	if _, err := reg.Seen(e.card); err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Get(e.dev.ID)
	ed := c.PendingDevice()
	ed.Playlists.Mode = "none"
	if err := reg.QueueDevice(e.dev.ID, ed); err != nil {
		t.Fatal(err)
	}
	if err := reg.QueuePlayer(e.dev.ID, devsettings.File{{Name: "backlight timeout", Value: "30"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	deps := e.deps()
	deps.Cards = reg

	dry, err := Open(ctx, e.card, e.srv.Client(), deps, true)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Dev.Playlists.Mode != "none" {
		t.Fatalf("dry run planned without the saved settings: %s", dry.Dev.Playlists.Mode)
	}
	dry.Close()
	if d, _ := config.LoadDevice(e.card); d.Playlists.Mode != "selected" {
		t.Fatal("dry run wrote device.yaml")
	}
	if c, _ := reg.Get(e.dev.ID); !c.HasPending() {
		t.Fatal("dry run cleared the saved settings")
	}

	s, err := Open(ctx, e.card, e.srv.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Dev.Playlists.Mode != "none" {
		t.Fatalf("session device: %s", s.Dev.Playlists.Mode)
	}
	if d, _ := config.LoadDevice(e.card); d.Playlists.Mode != "none" {
		t.Fatal("device.yaml not written before the plan")
	}
	if st, _ := devsettings.Read(e.card); len(st.Pending) != 1 {
		t.Fatalf("pending-settings.cfg: %v", st.Pending)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := s.Execute(ctx)
	s.Finish(false, res, err)
	s.Close()
	c, _ = reg.Get(e.dev.ID)
	if c.HasPending() || c.LastFailed || !strings.HasPrefix(c.LastResult, "added ") || c.LastSync.IsZero() {
		t.Fatalf("recorded: %+v", c)
	}
}

// B1-T73: Open replaces the session's device with the card's once the saved
// settings are on it; the watcher for pauses and stops reads it, so it must
// not be running yet. Fails under go test -race if it is.
func TestOpenDoesNotRaceItsWatcher(t *testing.T) {
	e := pauseEnv(t)
	deps := e.deps()
	deps.Cards = &known.Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	for range 20 {
		s, err := Open(context.Background(), e.card, e.srv.Client(), deps, false)
		if err != nil {
			t.Fatal(err)
		}
		if !s.PauseFor(PausedFor, PauseTimeout) { // pausing works from the start
			t.Fatal("not paused")
		}
		s.Close()
	}
}
