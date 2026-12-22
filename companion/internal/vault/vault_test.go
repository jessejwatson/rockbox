// SPDX-License-Identifier: GPL-2.0-or-later

package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/keychain"
)

const pass, pass2 = "correct horse battery", "another long phrase"

// keys is a computer's keychain.
type keys struct{ keychain.Memory }

func (k *keys) Stored(a string) (keychain.Secret, error) { return k.Get(a) }

func card(t *testing.T) string {
	m := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(m)), 0o755); err != nil {
		t.Fatal(err)
	}
	return m
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var t0 = time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)

func create(t *testing.T, m string, k Keys, data string) *Vault {
	t.Helper()
	v := must(New(m, pass, k, t0))(t)
	ok(t, v.Write([]byte(data)))
	return v
}

func state(t *testing.T, m string, k Keys, want State) *Vault {
	t.Helper()
	v := must(Load(m, k))(t)
	if v.State != want {
		t.Fatalf("state %v, want %v", v.State, want)
	}
	return v
}

func TestVault(t *testing.T) {
	m, a, b := card(t), &keys{}, &keys{}
	state(t, m, a, None)
	if _, err := Unlock(m, pass, b); err != ErrNone {
		t.Error(err)
	}
	if _, err := New(m, "too short", a, t0); err == nil {
		t.Error("a short passphrase was taken")
	}
	create(t, m, a, `{"x":"SECRET"}`)
	if v := state(t, m, a, Open); string(v.Data) != `{"x":"SECRET"}` || v.Stale {
		t.Errorf("%s %v", v.Data, v.Stale)
	}
	raw := must(os.ReadFile(Path(m)))(t)
	if bytes.Contains(raw, []byte("SECRET")) {
		t.Error("readable")
	}
	if v := state(t, m, b, Locked); v.Changed || v.Data != nil {
		t.Error("B has been given nothing")
	}
	if _, err := Unlock(m, "not the passphrase", b); err != ErrPassphrase {
		t.Error(err)
	}
	if HasKey(b, state(t, m, b, Locked).ID) {
		t.Error("a key was kept")
	}
	// é as one character and as two
	v := must(Unlock(m, pass, b))(t)
	if v.State != Open {
		t.Error(v.State)
	}
	if !bytes.Equal((kdf{Salt: make([]byte, 16), Time: 1, MemoryKiB: 8192, Threads: 1}).key("café"), (kdf{Salt: make([]byte, 16), Time: 1, MemoryKiB: 8192, Threads: 1}).key("café")) {
		t.Error("é differs")
	}
	// each write has its own nonce
	ok(t, v.Write(v.Data))
	if again := must(os.ReadFile(Path(m)))(t); bytes.Equal(raw, again) {
		t.Error("the same nonce")
	}
	for _, k := range []*keys{a, b} {
		s, _ := k.Get(accountPrefix + v.ID)
		if strings.Contains(s.Value, pass) {
			t.Error("the passphrase is in the keychain")
		}
	}
}

// Anything changed in the file is noticed.
func TestTampered(t *testing.T) {
	m, a := card(t), &keys{}
	create(t, m, a, `{"x":1}`)
	good := must(os.ReadFile(Path(m)))(t)
	edit := func(fn func(map[string]any)) []byte {
		d := map[string]any{}
		ok(t, json.Unmarshal(good, &d))
		fn(d)
		return must(json.Marshal(d))(t)
	}
	k := func(d map[string]any) map[string]any { return d["kdf"].(map[string]any) }
	// One base64 character changed to the next in the alphabet: the field
	// still decodes, to other bytes. (A bump in byte order could make it
	// invalid base64, so a random salt with a '9' or '+' there made the file
	// Damaged, not Locked, about 1 run in 32: B1-T93.)
	const b64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	flip := func(s any) string {
		b := []byte(s.(string))
		b[4] = b64[(strings.IndexByte(b64, b[4])+1)%len(b64)]
		return string(b)
	}
	for name, c := range map[string]struct {
		b    []byte
		want State
	}{
		"ciphertext":    {edit(func(d map[string]any) { d["ciphertext"] = flip(d["ciphertext"]) }), Damaged},
		"nonce":         {edit(func(d map[string]any) { d["nonce"] = flip(d["nonce"]) }), Damaged},
		"cut short":     {good[:len(good)/2], Damaged},
		"empty":         {nil, Damaged},
		"time":          {edit(func(d map[string]any) { k(d)["time"] = 2 }), Locked},
		"salt":          {edit(func(d map[string]any) { k(d)["salt"] = flip(k(d)["salt"]) }), Locked},
		"id":            {edit(func(d map[string]any) { d["id"] = "other" }), Locked},
		"another field": {edit(func(d map[string]any) { d["note"] = "hello" }), Damaged},
		"memory":        {edit(func(d map[string]any) { k(d)["memory_kib"] = 4000000000 }), Damaged},
		"long":          {edit(func(d map[string]any) { k(d)["time"] = 1000000 }), Damaged},
		"no threads":    {edit(func(d map[string]any) { k(d)["threads"] = 0 }), Damaged},
		"no kdf":        {edit(func(d map[string]any) { delete(d, "kdf") }), Damaged},
		"newer":         {edit(func(d map[string]any) { d["version"] = 2; d["more"] = 1 }), Newer},
		"other format":  {edit(func(d map[string]any) { d["format"] = formatLocal }), Damaged},
	} {
		t.Run(name, func(t *testing.T) {
			ok(t, os.WriteFile(Path(m), c.b, 0o644))
			state(t, m, a, c.want)
			if _, err := Unlock(m, pass, a); err == nil {
				t.Error("unlocked")
			}
			if got := must(os.ReadFile(Path(m)))(t); !bytes.Equal(got, c.b) {
				t.Error("the file was changed")
			}
		})
	}
}

// The copy before is used when a write was cut short.
func TestBackup(t *testing.T) {
	m, a, b := card(t), &keys{}, &keys{}
	v := create(t, m, a, `{"x":1}`)
	ok(t, v.Write([]byte(`{"x":2}`)))
	ok(t, os.WriteFile(Path(m), []byte(`{"format":"quaver-va`), 0o644))
	if v := state(t, m, a, Open); !v.Stale || !v.Repaired || string(v.Data) != `{"x":1}` {
		t.Errorf("%+v", v)
	}
	if v := must(Unlock(m, pass, b))(t); !v.Repaired {
		t.Error("B didn't read the backup")
	}
	// the write stopped between the two renames
	ok(t, os.Remove(Path(m)))
	v = state(t, m, a, Open)
	ok(t, v.Write([]byte(`{"x":3}`)))
	if v := state(t, m, b, Open); v.Stale || string(v.Data) != `{"x":3}` {
		t.Errorf("%+v", v)
	}
}

func TestChangePassphrase(t *testing.T) {
	m, second, a, b := card(t), card(t), &keys{}, &keys{}
	v := create(t, m, a, `{"x":1}`)
	ok(t, v.Write([]byte(`{"x":2}`))) // so there's a backup
	must(Unlock(m, pass, b))(t)
	raw := must(os.ReadFile(Path(m)))(t)
	ok(t, os.WriteFile(Path(second), raw, 0o644)) // another card with the vault

	n := must(state(t, m, a, Open).ChangePassphrase(pass2, t0))(t) // the clock stood still
	if s := state(t, m, a, Open); s.Stale {
		t.Error("changed before Write")
	}
	ok(t, n.Write(n.Data))
	if s := state(t, m, a, Open); s.ID != v.ID || s.Stale {
		t.Errorf("%+v", s)
	}
	if _, err := os.Stat(config.BackupPath(Path(m))); err == nil {
		t.Error("the old passphrase still opens the backup")
	}
	if s := state(t, m, b, Locked); !s.Changed {
		t.Error("B isn't told why")
	}
	if _, err := Unlock(m, pass, b); err != ErrPassphrase {
		t.Error("the old passphrase:", err)
	}
	must(Unlock(m, pass2, b))(t)

	// the second card has the old one: whoever knows both moves it on
	s := state(t, second, a, Open)
	if !s.Stale {
		t.Error("not to be written")
	}
	ok(t, s.Write(s.Data))
	if _, err := Unlock(second, pass, &keys{}); err != ErrPassphrase {
		t.Error("the second card still opens with the old passphrase:", err)
	}
	// and a computer that learns the old one after the new one doesn't go back
	c := &keys{}
	must(Unlock(m, pass2, c))(t)
	ok(t, os.WriteFile(Path(second), raw, 0o644))
	if s := must(Unlock(second, pass, c))(t); !s.Stale || !s.set.Equal(n.set) {
		t.Error("went back to the old passphrase")
	}
	if s := state(t, m, c, Open); s.Stale {
		t.Error("the first card would go back")
	}
}

// A write that fails leaves the card's vault and the keychain as they were.
func TestFailedWrite(t *testing.T) {
	m, a := card(t), &keys{}
	v := create(t, m, a, `{"x":1}`)
	before, raw := must(a.Get(accountPrefix+v.ID))(t), must(os.ReadFile(Path(m)))(t)
	n := must(v.ChangePassphrase(pass2, t0.Add(time.Hour)))(t)
	rename := config.Rename
	config.Rename = func(string, string) error { return errors.New("unplugged") }
	err := n.Write(n.Data)
	config.Rename = rename
	if err == nil {
		t.Fatal("no error")
	}
	if after := must(a.Get(accountPrefix + v.ID))(t); after != before {
		t.Error("the keychain changed")
	}
	if !bytes.Equal(raw, must(os.ReadFile(Path(m)))(t)) {
		t.Error("the card changed")
	}
	state(t, m, a, Open)
}

func TestLocal(t *testing.T) {
	a := &keys{}
	b := must(SealLocal(a, []byte(`{"x":"SECRET"}`)))(t)
	if bytes.Contains(b, []byte("SECRET")) {
		t.Error("readable")
	}
	if d := must(OpenLocal(a, b))(t); string(d) != `{"x":"SECRET"}` {
		t.Error(string(d))
	}
	if _, err := OpenLocal(&keys{}, b); err != ErrNoKey {
		t.Error(err)
	}
	// a copy of it on a card isn't a card's vault
	m := card(t)
	ok(t, os.WriteFile(Path(m), b, 0o644))
	state(t, m, a, Damaged)
}

func TestGenerate(t *testing.T) {
	a, b := Generate(), Generate()
	if a == b || len(strings.Fields(a)) != GeneratedWords {
		t.Errorf("%q %q", a, b)
	}
	ok(t, CheckPassphrase(a))
	if CheckPassphrase("  twelve chars  ") != nil || CheckPassphrase("ééééééééééé") == nil || CheckPassphrase("           x") == nil {
		t.Error("length")
	}
}
