// SPDX-License-Identifier: GPL-2.0-or-later

package keychain

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The time of each change is kept beside the keyring, with nothing of the
// credential.
func TestTimes(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	a := &Auto{Keyring: &File{Path: filepath.Join(t.TempDir(), "k.json")}, File: &File{Path: filepath.Join(t.TempDir(), "f.json")}}
	if at, _ := a.Changed("x"); !at.IsZero() {
		t.Error(at)
	}
	start := time.Now()
	if err := a.Set("x", Secret{Kind: KindPassword, Value: "hunter2"}); err != nil {
		t.Fatal(err)
	}
	at, deleted := a.Changed("x")
	if at.Before(start.Add(-time.Second)) || deleted {
		t.Error(at, deleted)
	}
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a.SetAt("x", Secret{Kind: KindPassword, Value: "hunter3"}, old)
	if err := a.Move("x", "y"); err != nil {
		t.Fatal(err)
	}
	if at, deleted := a.Changed("y"); !at.Equal(old) || deleted {
		t.Error(at, deleted)
	}
	if at, _ := a.Changed("x"); !at.IsZero() {
		t.Error("a move is a removal")
	}
	if s, err := a.Stored("y"); err != nil || s.Value != "hunter3" {
		t.Error(s, err)
	}
	a.Delete("nothing")
	if _, deleted := a.Changed("nothing"); deleted {
		t.Error("removed what wasn't there")
	}
	a.Delete("y")
	if _, deleted := a.Changed("y"); !deleted {
		t.Error("the removal isn't kept")
	}
	b, err := os.ReadFile(TimesPath())
	if err != nil || bytes.Contains(b, []byte("hunter")) {
		t.Errorf("%v %s", err, b)
	}
	if fi, _ := os.Stat(TimesPath()); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
	os.WriteFile(TimesPath(), []byte("{"), 0o600)
	if at, _ := a.Changed("y"); !at.IsZero() {
		t.Error("read from a damaged file")
	}
}
