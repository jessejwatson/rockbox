// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/known"
	"quaver/internal/sounds"
)

func TestSoundsCommand(t *testing.T) {
	for _, v := range []string{"QUAVER_CONFIG_DIR", "QUAVER_LOG_DIR", "QUAVER_CACHE_DIR"} {
		t.Setenv(v, t.TempDir())
	}
	oldReg, oldPlay, oldSecs := cardsRegistry, soundsPlay, sounds.Seconds
	defer func() { cardsRegistry, soundsPlay, sounds.Seconds = oldReg, oldPlay, oldSecs }()
	reg := &known.Registry{Path: filepath.Join(t.TempDir(), "cards.yaml")}
	cardsRegistry = func() *known.Registry { return reg }
	sounds.Seconds = 5
	card, own := t.TempDir(), t.TempDir()
	if err := config.NewDevice("Nano").Save(card); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(own, "My Rain.mp3"), []byte("rain"), 0o644)
	items := func() config.DeviceSounds {
		t.Helper()
		d, err := config.LoadDevice(card)
		if err != nil {
			t.Fatal(err)
		}
		return d.Sounds
	}
	run := func(args ...string) (string, error) {
		var w bytes.Buffer
		err := soundsCmd(&w, append(args, "--device", card))
		return w.String(), err
	}
	ok := func(want string, args ...string) {
		t.Helper()
		out, err := run(args...)
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("quaver sounds %q: %v\n%s\nwant %q", args, err, out, want)
		}
	}
	ok("Sounds for Nano: off (turn it on with: quaver sounds on)", "list")
	ok("Sounds for Nano: Pink noise", "add", "pink", "noise")
	if s := items(); !s.Enabled || !slices.Equal(s.Items, []string{"pink"}) {
		t.Fatalf("%+v", s)
	}
	ok("My Rain.mp3  may tick faintly", "folder", own)
	ok("Pink noise, Fan, My Rain", "add", "fan")
	ok("Note: My Rain may tick", "remove", "pink", "fan")
	if s := items(); !slices.Equal(s.Items, []string{"yours"}) {
		t.Fatalf("%q", s.Items)
	}
	ok("on the card after the next sync", "list")
	ok("No sounds are chosen", "remove", "my rain")
	ok("Sounds is off for Nano", "off")
	ok("Brown noise, Pink noise, White noise, Fan, My Rain", "on")
	if out, err := run("add", "whale"); err == nil || !strings.Contains(err.Error(), `no sound called "whale"`) {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := run("folder", filepath.Join(own, "none")); err == nil {
		t.Fatal("a folder that isn't there was taken")
	}

	// what's on the card, with one from another computer
	st := &device.State{Sounds: map[string]device.SoundState{"brown": {Name: "Brown noise", Size: 5 << 20},
		"yours:Sea.flac": {Name: "Sea", Size: 1 << 20, From: "mini"}}}
	if err := st.Save(card); err != nil {
		t.Fatal(err)
	}
	ok("Brown noise                     5.0 MB  on the card", "list")
	ok("Sea                             1.0 MB  Yours · from mini · on the card", "list")
	ok("Sounds for Nano", "remove", "sea")
	if sounds.Chosen(items().Items, "yours:Sea.flac") || !sounds.Chosen(items().Items, "yours:My Rain.mp3") {
		t.Fatalf("%q", items().Items)
	}

	var played string
	soundsPlay = func(_ context.Context, p string) error { played = p; return nil }
	ok("Playing 10 seconds of Fan", "preview", "fan")
	if b, err := os.ReadFile(played); err != nil || !bytes.HasPrefix(b, []byte("fLaC")) {
		t.Fatalf("played %q: %v", played, err)
	}
	ok("No folder of your own sounds now", "folder", "off")

	// not plugged in: saved for its next sync
	id := items()
	if err := os.RemoveAll(card); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := soundsCmd(&w, []string{"off", "--card", "Nano"}); err != nil || !strings.Contains(w.String(), "It isn't plugged in") {
		t.Fatalf("%v\n%s", err, w.String())
	}
	c, err := reg.Find("Nano")
	if err != nil || c.PendingDevice().Sounds.Enabled || !slices.Equal(c.PendingDevice().Sounds.Items, id.Items) {
		t.Fatalf("%v %+v", err, c)
	}
}
