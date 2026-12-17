// SPDX-License-Identifier: GPL-2.0-or-later

package keychain

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	gosync "sync"
	"time"

	"github.com/zalando/go-keyring"

	"quaver/internal/config"
)

// B1-T55: a headless Linux server has no keyring: go-keyring needs the
// Secret Service on a D-Bus session bus. Auto, the store Quaver uses, keeps
// a credential in the keyring when there is one, and otherwise in a file
// only its user can read (File), saying so once. QUAVER_PASSWORD_FILE or
// QUAVER_PASSWORD (Env) override both, for a service manager's secrets.

// FileName is the fallback store's file, in the config folder.
const FileName = "credentials.json"

// FilePath is the fallback store's file.
func FilePath() string { return filepath.Join(config.Dir(), FileName) }

// File keeps credentials in a JSON file readable only by its owner (0600):
// {"<account>": "<kind>:<value>"}.
type File struct {
	Path string
	mu   gosync.Mutex
}

func (f *File) read() (map[string]string, error) {
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", f.Path, err)
	}
	return m, nil
}

func (f *File) write(m map[string]string) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	if err := config.WriteAtomic(f.Path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Chmod(f.Path, 0o600) // WriteAtomic's chmod is best effort
}

// Get reads a credential.
func (f *File) Get(account string) (Secret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return Secret{}, err
	}
	v, ok := m[account]
	if !ok {
		return Secret{}, ErrNotFound
	}
	return decode(v), nil
}

// Set stores a credential.
func (f *File) Set(account string, s Secret) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	m[account] = encode(s)
	return f.write(m)
}

// Delete removes a credential (the file goes with the last one).
func (f *File) Delete(account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	if _, ok := m[account]; !ok {
		return nil
	}
	delete(m, account)
	if len(m) == 0 {
		if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return f.write(m)
}

// Env variables that give the credential for every server, for a service
// manager (a systemd unit's LoadCredential or EnvironmentFile): the file's
// contents, or the value. "apikey:<key>" is an API key; anything else a
// password.
const (
	EnvPasswordFile = "QUAVER_PASSWORD_FILE"
	EnvPassword     = "QUAVER_PASSWORD"
)

// FromEnv is the credential the environment gives, if any.
func FromEnv(getenv func(string) string) (Secret, bool, error) {
	if p := getenv(EnvPasswordFile); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return Secret{}, false, fmt.Errorf("%s: %w", EnvPasswordFile, err)
		}
		return decode(strings.TrimRight(string(b), "\r\n")), true, nil
	}
	if v := getenv(EnvPassword); v != "" {
		return decode(v), true, nil
	}
	return Secret{}, false, nil
}

// Unavailable reports whether a keyring error means there's no keyring to
// use (no D-Bus session bus, or no Secret Service on it), rather than a
// failure of one that's there.
func Unavailable(err error) bool {
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return false
	}
	if errors.Is(err, keyring.ErrUnsupportedPlatform) {
		return true
	}
	if runtime.GOOS != "linux" {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, w := range []string{"dbus", "d-bus", "session bus", "org.freedesktop.secrets", "secret service",
		"secrets", "no such interface", "not provided by any .service", "x11", "$display"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// Auto is the store Quaver uses: the environment's credential if it gives
// one, else the OS keyring, else (no keyring: a headless server) File.
type Auto struct {
	Keyring Store // OS{} by default
	File    *File // FilePath() by default
	Getenv  func(string) string

	mu      gosync.Mutex
	noticed bool   // the file's notice was given
	pending string // the notice, until TakeNotice
}

// Default is the store the CLI, the TUI and the agent use.
var Default = &Auto{}

func (a *Auto) keyring() Store {
	if a.Keyring == nil {
		return OS{}
	}
	return a.Keyring
}

func (a *Auto) file() *File {
	if a.File == nil {
		a.File = &File{Path: FilePath()}
	}
	return a.File
}

func (a *Auto) getenv(k string) string {
	if a.Getenv == nil {
		return os.Getenv(k)
	}
	return a.Getenv(k)
}

// FallbackNotice is what Auto says when it saves to the file.
func FallbackNotice(path string) string {
	return "No system keyring: the password is stored in " + path + ", readable only by you."
}

func (a *Auto) notice() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.noticed {
		a.noticed, a.pending = true, FallbackNotice(a.file().Path)
	}
}

// TakeNotice is the notice of the first credential saved to the file, once
// ("" after, or if none was): the caller shows it where it says that the
// server was saved.
func (a *Auto) TakeNotice() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := a.pending
	a.pending = ""
	return n
}

// Get reads a credential: the environment's, the keyring's, then the
// file's (one saved there while the keyring was away is found too).
func (a *Auto) Get(account string) (Secret, error) {
	if s, ok, err := FromEnv(a.getenv); ok || err != nil {
		return s, err
	}
	return a.Stored(account)
}

// Stored is Get without the environment's credential, which is the music
// server's: for any other secret (a briefing section's token), which must
// not be answered with the server's password (DB-T06).
func (a *Auto) Stored(account string) (Secret, error) {
	s, err := a.keyring().Get(account)
	if err == nil {
		return s, nil
	}
	if !errors.Is(err, ErrNotFound) && !Unavailable(err) {
		return Secret{}, err
	}
	fs, ferr := a.file().Get(account)
	if ferr == nil {
		return fs, nil
	}
	if errors.Is(ferr, ErrNotFound) {
		return Secret{}, ErrNotFound
	}
	return Secret{}, ferr
}

// Set stores a credential in the keyring, or in the file when there's no
// keyring (saying so once), and the time.
func (a *Auto) Set(account string, s Secret) error { return a.SetAt(account, s, time.Now()) }

// SetAt is Set for a credential that was changed at another time: one that
// came from another computer (SET-T01).
func (a *Auto) SetAt(account string, s Secret, at time.Time) error {
	if err := a.set(account, s); err != nil {
		return err
	}
	a.note(account, &change{At: at.UTC()})
	return nil
}

func (a *Auto) set(account string, s Secret) error {
	err := a.keyring().Set(account, s)
	if err == nil {
		_ = a.file().Delete(account) // the keyring's back: no copy left in the file
		return nil
	}
	if !Unavailable(err) {
		return err
	}
	if err := a.file().Set(account, s); err != nil {
		return err
	}
	a.notice()
	return nil
}

// Delete removes a credential from the keyring and the file, and keeps the
// time.
func (a *Auto) Delete(account string) error {
	_, had := a.Stored(account)
	if err := a.remove(account); err != nil {
		return err
	}
	if had == nil {
		a.note(account, &change{At: time.Now().UTC(), Deleted: true})
	}
	return nil
}

// Move renames a credential's account. That isn't a change of it, nor a
// removal.
func (a *Auto) Move(from, to string) error {
	s, err := a.Stored(from)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := a.set(to, s); err != nil {
		return err
	}
	at, _ := a.Changed(from)
	if at.IsZero() {
		a.note(to, nil)
	} else {
		a.note(to, &change{At: at})
	}
	if err := a.remove(from); err != nil {
		return err
	}
	a.note(from, nil)
	return nil
}

func (a *Auto) remove(account string) error {
	err := a.keyring().Delete(account)
	if err != nil && !Unavailable(err) {
		return err
	}
	return a.file().Delete(account)
}

// Where says where credentials are kept now, for quaver agent status:
// the environment, the keyring, or the file.
func (a *Auto) Where() string {
	if _, ok, err := FromEnv(a.getenv); ok || err != nil {
		if p := a.getenv(EnvPasswordFile); p != "" {
			return EnvPasswordFile + " (" + p + ")"
		}
		return EnvPassword
	}
	if _, err := a.keyring().Get("quaver-probe@" + Service); err == nil || !Unavailable(err) {
		return "the system keyring"
	}
	return a.file().Path + " (no system keyring)"
}
