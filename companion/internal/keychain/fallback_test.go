// SPDX-License-Identifier: GPL-2.0-or-later
package keychain

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// broken is a keyring that fails as a headless server's does.
type broken struct{ err error }

func (b broken) Get(string) (Secret, error) { return Secret{}, b.err }
func (b broken) Set(string, Secret) error   { return b.err }
func (b broken) Delete(string) error        { return b.err }

var noBus = errors.New(`exec: "dbus-launch": executable file not found in $PATH`)

func noEnv(string) string { return "" }

// B1-T55: no keyring: the credential goes to a 0600 file, said once, and
// is read back from it.
func TestAutoFallsBackToFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "quaver", FileName)
	a := &Auto{Keyring: broken{noBus}, File: &File{Path: p}, Getenv: noEnv}
	acct := Account("me", "https://music.example/")
	if _, err := a.Get(acct); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := a.Set(acct, Secret{Kind: KindPassword, Value: "s3cret:with:colons"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi.Mode(), err)
	}
	if dir, _ := os.Stat(filepath.Dir(p)); dir.Mode().Perm()&0o077 != 0 {
		t.Fatalf("folder %v", dir.Mode())
	}
	n := a.TakeNotice()
	if !strings.Contains(n, "No system keyring") || !strings.Contains(n, p) || !strings.Contains(n, "readable only by you") {
		t.Fatal(n)
	}
	if err := a.Set(Account("other", "https://x"), Secret{Kind: KindAPIKey, Value: "k"}); err != nil || a.TakeNotice() != "" {
		t.Fatal("said twice")
	}
	if s, err := a.Get(acct); err != nil || s != (Secret{KindPassword, "s3cret:with:colons"}) {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := a.Get(Account("other", "https://x")); err != nil || s.Kind != KindAPIKey {
		t.Fatalf("%+v %v", s, err)
	}
	// a new process (another Auto) reads the same file
	b := &Auto{Keyring: broken{noBus}, File: &File{Path: p}, Getenv: noEnv}
	if s, err := b.Get(acct); err != nil || s.Value != "s3cret:with:colons" {
		t.Fatalf("%+v %v", s, err)
	}
	if err := a.Delete(acct); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(Account("other", "https://x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("the file stays with no credentials in it")
	}
}

// With a keyring, nothing changes: the file isn't written, and a copy
// left there while it was away goes once the keyring has the credential.
func TestAutoKeyringFirst(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	mem := &Memory{}
	f := &File{Path: p}
	f.Set("a@x", Secret{KindPassword, "old"})
	a := &Auto{Keyring: mem, File: f, Getenv: noEnv}
	if s, err := a.Get("a@x"); err != nil || s.Value != "old" { // saved while the keyring was away
		t.Fatalf("%+v %v", s, err)
	}
	if err := a.Set("a@x", Secret{KindPassword, "new"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := mem.Get("a@x"); s.Value != "new" {
		t.Fatal(s)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("the file's copy stayed")
	}
	if a.TakeNotice() != "" {
		t.Fatal("a notice with a keyring")
	}
	if !strings.Contains(a.Where(), "system keyring") {
		t.Fatal(a.Where())
	}
}

// A keyring that's there but fails (locked, refused) is an error, not the
// file.
func TestAutoKeyringErrorIsAnError(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	a := &Auto{Keyring: broken{errors.New("the user dismissed the prompt")}, File: &File{Path: p}, Getenv: noEnv}
	if err := a.Set("a@x", Secret{KindPassword, "p"}); err == nil {
		t.Fatal("saved to the file")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("file written")
	}
}

// QUAVER_PASSWORD_FILE and QUAVER_PASSWORD override both stores.
func TestAutoEnvironment(t *testing.T) {
	dir := t.TempDir()
	pw := filepath.Join(dir, "pw")
	os.WriteFile(pw, []byte("from-file\n"), 0o600)
	env := map[string]string{EnvPasswordFile: pw, EnvPassword: "from-env"}
	a := &Auto{Keyring: &Memory{}, File: &File{Path: filepath.Join(dir, FileName)}, Getenv: func(k string) string { return env[k] }}
	if s, err := a.Get("any@x"); err != nil || s != (Secret{KindPassword, "from-file"}) {
		t.Fatalf("%+v %v", s, err)
	}
	if !strings.Contains(a.Where(), EnvPasswordFile) {
		t.Fatal(a.Where())
	}
	delete(env, EnvPasswordFile)
	env[EnvPassword] = "apikey:k123"
	if s, err := a.Get("any@x"); err != nil || s != (Secret{KindAPIKey, "k123"}) {
		t.Fatalf("%+v %v", s, err)
	}
	env[EnvPasswordFile] = filepath.Join(dir, "missing")
	if _, err := a.Get("any@x"); err == nil || !strings.Contains(err.Error(), EnvPasswordFile) {
		t.Fatal(err)
	}
}

func TestUnavailable(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{keyring.ErrNotFound, false},
		{noBus, true},
		{errors.New("dbus: couldn't determine address of session bus"), true},
		{errors.New("The name org.freedesktop.secrets was not provided by any .service files"), true},
		{errors.New("exit status 1: Autolaunch requires X11: $DISPLAY is not set"), true},
		{errors.New("the user dismissed the prompt"), false},
	} {
		want := c.want && runtime.GOOS == "linux" // only Linux falls back
		if got := Unavailable(c.err); got != want {
			t.Errorf("%v: %v", c.err, got)
		}
	}
}
