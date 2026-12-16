// SPDX-License-Identifier: GPL-2.0-or-later
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSyncs records SyncFile and SyncDir, and the renames between them.
func fakeSyncs(t *testing.T) *[]string {
	var calls []string
	oldF, oldD, oldR := SyncFile, SyncDir, Rename
	SyncFile = func(f *os.File) error {
		b, _ := os.ReadFile(f.Name())
		calls = append(calls, "fsync file "+string(b))
		return f.Sync()
	}
	SyncDir = func(dir string) { calls = append(calls, "fsync dir "+filepath.Base(dir)) }
	Rename = func(a, b string) error {
		calls = append(calls, "rename "+strings.TrimLeft(filepath.Base(a), ".")[:3]+" → "+filepath.Base(b))
		return os.Rename(a, b)
	}
	t.Cleanup(func() { SyncFile, SyncDir, Rename = oldF, oldD, oldR })
	return &calls
}

// B1-T71: the file is flushed before it's renamed into place, and the
// folder after, so the rename is on the card too.
func TestWriteAtomicFlushesFileThenFolder(t *testing.T) {
	calls := fakeSyncs(t)
	dir := filepath.Join(t.TempDir(), ".quaver")
	p := filepath.Join(dir, "state.json")
	if err := WriteAtomic(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "fsync file {}|rename sta → state.json|fsync dir .quaver"
	if got := strings.Join(*calls, "|"); got != want {
		t.Fatalf("calls\n %s\nwant\n %s", got, want)
	}
	// a write that fails doesn't flush the folder, and leaves no temp file
	*calls = nil
	Rename = func(string, string) error { return os.ErrPermission }
	if err := WriteAtomic(p, []byte("{1}"), 0o644); err == nil {
		t.Fatal("no error")
	}
	if got := strings.Join(*calls, "|"); got != "fsync file {1}" {
		t.Fatal(got)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("%v", ents)
	}
}

// The copy before is kept as .bak; a damaged one doesn't replace it.
func TestWriteBackup(t *testing.T) {
	calls := fakeSyncs(t)
	p := filepath.Join(t.TempDir(), "state.json")
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if err := WriteBackup(p, []byte("1"), 0o644, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(BackupPath(p)); !os.IsNotExist(err) {
		t.Fatal("a backup of nothing")
	}
	WriteBackup(p, []byte("2"), 0o644, nil)
	if read(p) != "2" || read(BackupPath(p)) != "1" {
		t.Fatal(read(p), read(BackupPath(p)))
	}
	if !strings.Contains(strings.Join(*calls, "|"), "rename sta → state.json.bak|fsync file 2|rename sta → state.json|fsync dir") {
		t.Fatal(*calls)
	}
	os.WriteFile(p, []byte("{"), 0o644) // damaged
	good := func(b []byte) bool { return string(b) != "{" }
	WriteBackup(p, []byte("3"), 0o644, good)
	if read(p) != "3" || read(BackupPath(p)) != "1" {
		t.Fatal(read(p), read(BackupPath(p)))
	}
	moved, err := MoveAside(p, time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC))
	if err != nil || filepath.Base(moved) != "state.json.broken-20261217T093000Z" || read(moved) != "3" {
		t.Fatal(moved, err)
	}
}

// A damaged device.yaml (empty, NULs, garbled, its id cut off) is read
// from device.yaml.bak; without a backup it's an error, not a new card.
func TestDeviceYAMLFromBackup(t *testing.T) {
	m := t.TempDir()
	d := NewDevice("Kitchen")
	d.Libraries = []string{"1", "2"}
	if err := d.Save(m); err != nil {
		t.Fatal(err)
	}
	d.Name = "Kitchen 2"
	if err := d.Save(m); err != nil { // the first copy is the backup
		t.Fatal(err)
	}
	for name, bad := range map[string]string{"empty": "", "nuls": "\x00\x00\x00\x00", "garbled": "name: [Kit",
		"cut before the id": "name: Kitchen 2\n"} {
		os.WriteFile(DevicePath(m), []byte(bad), 0o644)
		got, from, err := LoadDeviceFrom(m)
		if err != nil || got.ID != d.ID || got.Name != "Kitchen" || len(got.Libraries) != 2 || from != BackupPath(DevicePath(m)) {
			t.Fatalf("%s: %+v %s %v", name, got, from, err)
		}
		// saving again keeps the good backup, not the damaged file
		got.Save(m)
		if b, _ := os.ReadFile(BackupPath(DevicePath(m))); !strings.Contains(string(b), d.ID) {
			t.Fatalf("%s: backup replaced by the damaged copy:\n%s", name, b)
		}
	}
	// no backup: an error (a damaged card's settings aren't replaced by
	// the defaults), except a hand-written file without an id
	m2 := t.TempDir()
	os.MkdirAll(filepath.Dir(DevicePath(m2)), 0o755)
	os.WriteFile(DevicePath(m2), nil, 0o644)
	if _, err := LoadDevice(m2); err != ErrDamagedDevice {
		t.Fatal(err)
	}
	os.WriteFile(DevicePath(m2), []byte("name: By hand\n"), 0o644)
	if got, err := LoadDevice(m2); err != nil || got.ID == "" || got.Name != "By hand" {
		t.Fatal(got, err)
	}
}
