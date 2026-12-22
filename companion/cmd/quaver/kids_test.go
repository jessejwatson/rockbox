// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/kids"
)

// KM-T03: quaver kids sets up Kids Mode; the PIN is asked twice and only
// its hash kept.
func TestKidsCommand(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	if err := config.NewDevice("Kids").Save(card); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"Podcasts/Story Time", "Playlists"} {
		if err := os.MkdirAll(filepath.Join(card, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st := &device.State{Songs: map[string]device.SongState{"s1": {Path: "Music/a.flac", Artist: "The Beatles", Album: "Abbey Road"}}}
	if err := st.Save(card); err != nil {
		t.Fatal(err)
	}
	// B1-T95: it failed once in a full go test ./... and never since, with
	// only the FAIL line kept. On a failure, every command, its output and
	// error, and kids.yaml are shown, so the next one names its cause.
	var transcript strings.Builder
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		b, err := os.ReadFile(kids.Path())
		t.Logf("commands run:\n%s\nkids.yaml (%v):\n%s", transcript.String(), err, b)
	})
	run := func(in string, args ...string) (string, error) {
		t.Helper()
		old := kidsIn
		kidsIn = strings.NewReader(in)
		defer func() { kidsIn = old }()
		var w bytes.Buffer
		err := kidsCmd(&w, args)
		fmt.Fprintf(&transcript, "$ quaver kids %s\n%s(error: %v)\n", strings.Join(args, " "), w.String(), err)
		return w.String(), err
	}
	ok := func(in string, args ...string) string {
		t.Helper()
		out, err := run(in, args...)
		if err != nil {
			t.Fatalf("quaver kids %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}

	if out := ok("", "status"); !strings.Contains(out, "isn't set up") {
		t.Errorf("status before:\n%s", out)
	}
	ok("", "daily", "60")
	if out := ok("", "status"); !strings.Contains(out, "No PIN: Kids Mode can't be turned on") {
		t.Errorf("status before:\n%s", out)
	}
	if _, err := run("1234\n4321\n", "pin", "set"); err == nil {
		t.Error("different PINs were accepted")
	}
	if _, err := run("12\n12\n", "pin", "set"); err == nil {
		t.Error("a short PIN was accepted")
	}
	if _, err := run("86420\n86420\n", "pin", "set"); err == nil {
		t.Error("a 5-digit PIN was accepted")
	}
	out := ok("8642\n8642\n", "pin", "set")
	if strings.Contains(out, "8642") || !strings.Contains(out, "PIN set") {
		t.Errorf("pin set said:\n%s", out)
	}
	if out := ok("8642\n8642\n", "pin", "set"); !strings.Contains(out, "PIN changed") {
		t.Errorf("a second pin set (a reset) said:\n%s", out)
	}
	ok("", "allow", "album", "abbey road", "--device", card)
	ok("", "--device", card, "allow", "podcast", "Story Time")
	if out := ok("", "allow", "artist", "The Wiggles"); !strings.Contains(out, "Not checked: no card is plugged in") {
		t.Errorf("an artist allowed with no card:\n%s", out)
	}
	if out := ok("", "allow", "album", "The Wiggles/Hot Potato", "--device", card); !strings.Contains(out, "Not on the card: Hot Potato, The Wiggles") {
		t.Errorf("an album not on the card:\n%s", out)
	}
	if _, err := run("", "allow", "album", "Big Red Car", "--device", card); err == nil {
		t.Error("an album with no artist, not on the card, was allowed")
	}
	if _, err := run("", "allow", "song", "x", "--device", card); err == nil {
		t.Error("a song kind was accepted")
	}
	ok("", "remove", "artist", "wiggles") // by name, from what's allowed
	ok("", "remove", "album", "hot potato", "--device", card)
	ok("", "volume", "-18dB")
	ok("", "daily", "1h30m")
	ok("", "bedtime", "19:30", "06:45")

	s, err := kids.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !s.PIN.Matches("8642") || *s.VolumeMax != -18 || s.DailyMinutes != 90 || s.Bedtime.String() != "19:30-06:45" {
		t.Errorf("settings %+v", s)
	}
	if out := ok("", "list"); !strings.Contains(out, "Abbey Road, The Beatles") || !strings.Contains(out, "Story Time") || strings.Contains(out, "Wiggles") {
		t.Errorf("list:\n%s", out)
	}
	b, _ := os.ReadFile(kids.Path())
	if strings.Contains(string(b), "8642") {
		t.Errorf("kids.yaml has the PIN:\n%s", b)
	}

	if err := os.WriteFile(kids.StatePath(card), []byte("quaver-kids-state 1\non 1\ndate 2026-12-17\nused 2700\nextra 15\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = ok("", "status", "--device", card)
	for _, want := range []string{"PIN:           set", "Allowed:       2", "-18 dB", "1 h 30 min a day", "19:30 to 06:45", "Kids Mode on, played 45 min on 2026-12-17 (15 min added with the PIN)"} {
		if !strings.Contains(out, want) {
			t.Errorf("status hasn't %q:\n%s", want, out)
		}
	}
	if out := ok("", "available", "--device", card); !strings.Contains(out, "* album     Abbey Road, The Beatles") {
		t.Errorf("available:\n%s", out)
	}
	ok("", "volume", "off")
	ok("", "bedtime", "off")
	ok("", "daily", "off")
	s, _ = kids.Load()
	if s.VolumeMax != nil || s.Bedtime != nil || s.DailyMinutes != 0 {
		t.Errorf("not off: %+v", s)
	}
}
