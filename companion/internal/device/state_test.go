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

// savedTwice is a card whose state was saved twice: state.json has two
// songs, state.json.bak one.
func savedTwice(t *testing.T) string {
	m := t.TempDir()
	s, _ := LoadState(m)
	s.Songs["a"] = SongState{Path: "Music/A/a.flac", Size: 10}
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	s.Songs["b"] = SongState{Path: "Music/B/b.flac", Size: 20}
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
	return m
}

// B1-T71: a damaged state.json is read from the backup.
func TestStateFromBackup(t *testing.T) {
	for name, bad := range map[string]string{
		"truncated": `{"version": 1, "songs": {"a": {"path": "Mus`,
		"empty":     "",
		"nuls":      "\x00\x00\x00\x00\x00\x00",
	} {
		m := savedTwice(t)
		os.WriteFile(StatePath(m), []byte(bad), 0o644)
		s, ld, err := LoadStateFrom(m)
		if err != nil || len(s.Songs) != 1 || s.Songs["a"].Size != 10 || ld.From != config.BackupPath(StatePath(m)) ||
			ld.Damaged == nil || ld.BackupDamaged != nil {
			t.Fatalf("%s: %+v %+v %v", name, s, ld, err)
		}
		if s, err := LoadState(m); err != nil || len(s.Songs) != 1 { // read-only callers too
			t.Fatalf("%s: %v", name, err)
		}
		// moved aside, then saved: the good backup is kept
		moved, err := MoveDamagedState(m, ld, time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
		if err != nil || len(moved) != 1 || !strings.HasSuffix(moved[0], "state.json.broken-20261217T090000Z") {
			t.Fatal(moved, err)
		}
		if b, _ := os.ReadFile(moved[0]); string(b) != bad {
			t.Fatalf("%s: moved %q", name, b)
		}
		s.Songs["c"] = SongState{Path: "Music/C/c.flac"}
		s.Save(m)
		if _, ld, _ := LoadStateFrom(m); ld.From != StatePath(m) {
			t.Fatal(ld)
		}
		os.Remove(StatePath(m))
		if s, _ := LoadState(m); len(s.Songs) != 1 {
			t.Fatalf("%s: backup %v", name, s.Songs)
		}
	}
	// a save stopped between its two renames: no state.json, the backup
	m := savedTwice(t)
	os.Remove(StatePath(m))
	if s, ld, err := LoadStateFrom(m); err != nil || len(s.Songs) != 1 || ld.Damaged != nil {
		t.Fatal(s, ld, err)
	}
	// a card never synced: empty, no error
	if s, ld, err := LoadStateFrom(t.TempDir()); err != nil || len(s.Songs) != 0 || ld.From != "" {
		t.Fatal(s, ld, err)
	}
}

// Both damaged: ErrStateDamaged, with an empty state to rebuild.
func TestStateBothDamaged(t *testing.T) {
	m := savedTwice(t)
	os.WriteFile(StatePath(m), []byte(`{"songs": {`), 0o644)
	os.WriteFile(config.BackupPath(StatePath(m)), nil, 0o644)
	s, ld, err := LoadStateFrom(m)
	if !errors.Is(err, ErrStateDamaged) || s == nil || len(s.Songs) != 0 || s.Songs == nil || ld.Damaged == nil || ld.BackupDamaged == nil {
		t.Fatal(s, ld, err)
	}
	if !strings.Contains(err.Error(), "state.json: unexpected end of JSON input") {
		t.Fatal(err)
	}
	moved, err := MoveDamagedState(m, ld, time.Now())
	if err != nil || len(moved) != 2 {
		t.Fatal(moved, err)
	}
	if ents, _ := os.ReadDir(filepath.Dir(StatePath(m))); len(ents) != 2 {
		t.Fatal(ents)
	}
	if s, ld, err := LoadStateFrom(m); err != nil || len(s.Songs) != 0 || ld.From != "" {
		t.Fatal(s, ld, err)
	}
	// unreadable for another reason (here: a folder): the error as it is
	m2 := t.TempDir()
	os.MkdirAll(StatePath(m2), 0o755)
	if _, _, err := LoadStateFrom(m2); err == nil || errors.Is(err, ErrStateDamaged) {
		t.Fatal(err)
	}
}
