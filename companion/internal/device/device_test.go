// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
)

func TestDetect(t *testing.T) {
	root := t.TempDir()
	managed := filepath.Join(root, "H2")
	fresh := filepath.Join(root, "NEW")
	other := filepath.Join(root, "USB")
	config.NewDevice("x").Save(managed)
	os.MkdirAll(filepath.Join(fresh, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(fresh, ".rockbox", "quaver.version"), []byte("1.0.0+abc\n"), 0o644)
	os.MkdirAll(other, 0o755)
	cards := Detect([]string{root, filepath.Join(root, "missing")})
	if len(cards) != 2 || cards[0].Mount != managed || !cards[0].Managed || cards[1].Managed || !cards[1].HasRockbox {
		t.Fatalf("%+v", cards)
	}
	if cards[1].Firmware != "1.0.0+abc" {
		t.Fatal(cards[1].Firmware)
	}
	if _, err := FreeSpace(root); err != nil {
		t.Fatal(err)
	}
}

func TestFSWarning(t *testing.T) {
	if FSWarning("vfat") != "" || FSWarning("msdos") != "" {
		t.Fatal("fat warned")
	}
	if w := FSWarning("exfat"); !strings.Contains(w, "FAT32") || !strings.Contains(w, "never formats") {
		t.Fatal(w)
	}
}

func TestLock(t *testing.T) {
	m := t.TempDir()
	un, err := Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(m); !errors.Is(err, ErrLocked) {
		t.Fatal("double lock", err)
	}
	un()
	un2, err := Lock(m)
	if err != nil {
		t.Fatal(err)
	}
	// held by a dead process on this host
	host, _ := os.Hostname()
	un2()
	os.WriteFile(LockPath(m), []byte(`{"pid":999999999,"host":"`+host+`","time":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o644)
	if _, err := Lock(m); err != nil {
		t.Fatal("dead-pid lock not replaced", err)
	}
	os.Remove(LockPath(m))
	// stale
	old := time.Now().Add(-2 * time.Hour)
	os.WriteFile(LockPath(m), []byte(`{"pid":1,"host":"x","time":"`+old.UTC().Format(time.RFC3339)+`"}`), 0o644)
	if _, err := Lock(m); err != nil {
		t.Fatal("stale lock not replaced", err)
	}
}

func TestStateRoundTrip(t *testing.T) {
	m := t.TempDir()
	s, _ := LoadState(m)
	s.DeviceID = "d"
	s.Songs["a"] = SongState{Path: "Music/A/B/01-01 C.flac", Size: 3, Source: "library"}
	s.FavouritesBase = []string{"a"}
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	s2, err := LoadState(m)
	if err != nil || s2.Songs["a"].Path != s.Songs["a"].Path || s2.FavouritesBase[0] != "a" || s2.Version != 1 {
		t.Fatalf("%+v %v", s2, err)
	}
	ents, _ := os.ReadDir(filepath.Join(m, ".quaver"))
	if len(ents) != 1 {
		t.Fatal("temp file left behind")
	}
}

func TestEjectCommands(t *testing.T) {
	if c := EjectCommands("darwin", "/Volumes/H2"); c[0][0] != "diskutil" {
		t.Fatal(c)
	}
	if c := EjectCommands("linux", "/media/H2"); len(c) != 2 || c[1][0] != "gio" {
		t.Fatal(c)
	}
}

func TestReadLock(t *testing.T) {
	card := t.TempDir()
	if li := ReadLock(card); li != nil {
		t.Fatalf("unlocked card: %+v", li)
	}
	unlock, err := Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	if li := ReadLock(card); li == nil || li.PID != os.Getpid() || li.Time.IsZero() {
		t.Fatalf("locked: %+v", li)
	}
	unlock()
	os.MkdirAll(filepath.Dir(LockPath(card)), 0o755)
	os.WriteFile(LockPath(card), []byte("garbage"), 0o644)
	if li := ReadLock(card); li == nil || li.PID != 0 || li.Time.IsZero() {
		t.Fatalf("unreadable lock: %+v", li)
	}
}
