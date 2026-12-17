// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"quaver/internal/config"
	"quaver/internal/keychain"
	"quaver/internal/vault"
)

// SET-T01: quaver vault between two computers. The keyring is one for both
// (go-keyring's mock), so B's is emptied first.
func TestVaultCmd(t *testing.T) {
	keyring.MockInit()
	card, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	if err := config.NewDevice("H2").Save(card); err != nil {
		t.Fatal(err)
	}
	in := vaultIn
	defer func() { vaultIn = in }()
	run := func(dir, stdin string, args ...string) (string, error) {
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		vaultIn = strings.NewReader(stdin)
		var out bytes.Buffer
		err := vaultCmd(&out, append([]string{"--device", card}, args...))
		got := out.String()
		if err != nil {
			got += err.Error()
		}
		for _, secret := range []string{"hunter2", "battery"} {
			if strings.Contains(got, secret) {
				t.Errorf("%v printed a secret: %s", args, got)
			}
		}
		return got, err
	}
	good := func(want string, dir, stdin string, args ...string) {
		t.Helper()
		if got, err := run(dir, stdin, args...); err != nil || !strings.Contains(got, want) {
			t.Errorf("%v: %v, no %q in:\n%s", args, err, want, got)
		}
	}
	bad := func(want string, dir, stdin string, args ...string) {
		t.Helper()
		if got, err := run(dir, stdin, args...); err == nil || !strings.Contains(got, want) {
			t.Errorf("%v: %v, no %q in:\n%s", args, err, want, got)
		}
	}
	const pass = "correct horse battery"
	t.Setenv("QUAVER_CONFIG_DIR", a)
	cfg, _ := config.Load()
	cfg.Servers = []config.Server{{Name: "Home", URL: "https://m.example", Username: "jo"}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	acc := keychain.Account("jo", "https://m.example")
	keychain.Default.Set(acc, keychain.Secret{Kind: keychain.KindPassword, Value: "hunter2"})

	good("has no vault", a, "")
	bad("no vault on this card yet", a, pass+"\n", "unlock")
	bad("at least 12 characters, several words for example, or have one made with --generate", a, "short\n", "create")
	bad("no passphrase", a, "\n", "create")
	bad("takes no argument", a, "", "create", pass)
	good("quaver vault unlock", a, pass+"\n", "create")
	bad("has a vault already", a, pass+"\n", "create")
	good("password of jo at https://m.example", a, "", "status")

	keyring.MockInit() // B
	good("locked on this computer", b, "")
	bad("wrong passphrase: nothing changed", b, "not this one at all\n", "unlock")
	bad("locked", b, pass+"\n", "change-passphrase")
	f := filepath.Join(t.TempDir(), "pass")
	os.WriteFile(f, []byte(pass+"\n"), 0o600)
	t.Setenv(envVaultPassphraseFile, f)
	good("open on this computer", b, "", "unlock")
	t.Setenv(envVaultPassphraseFile, "")
	if s, err := keychain.Default.Stored(acc); err != nil || s.Value != "hunter2" {
		t.Error("B's password:", err)
	}
	good("already", b, "", "unlock")
	good("locked out until", b, "a new long passphrase\n", "change-passphrase")
	bad("isn't damaged", b, "", "repair")
	os.WriteFile(vault.Path(card), []byte("{"), 0o644)
	good("damaged", b, "")
	good("written again", b, "", "repair")
	bad("--yes", b, "y\n", "reset")
	got, err := run(b, "", "reset", "--yes", "--generate")
	_, line, _ := strings.Cut(got, "The passphrase: ")
	line, _, _ = strings.Cut(line, "\n")
	if err != nil || len(strings.Fields(line)) != vault.GeneratedWords {
		t.Errorf("%v: %s", err, got)
	}
	keyring.MockInit()
	good("open on this computer", a, line+"\n", "unlock")

	// remove-server (SET-T04)
	bad("run it in a terminal to be asked, or add --yes", a, "y\n", "remove-server", "home")
	bad("no such server", a, "", "remove-server", "Work", "--yes")
	bad("usage", a, "", "remove-server", "--yes")
	good("Home (jo at https://m.example) is removed from H2", a, "", "remove-server", "home", "--yes")
	if _, err := keychain.Default.Stored(acc); err == nil {
		t.Error("the password is still here")
	}
	if c, _ := config.Load(); len(c.Servers) != 0 {
		t.Error("the server is still here")
	}
	keyring.MockInit()
	bad("locked on this computer", b, "", "remove-server", "home", "--yes")
	os.Remove(vault.Path(card))
	os.Remove(config.BackupPath(vault.Path(card)))
	bad("has no vault", b, "", "remove-server", "home", "--yes")

	// what's left off is named, without its address
	t.Setenv("QUAVER_CONFIG_DIR", b)
	cfg, _ = config.Load()
	cfg.Podcasts.Subscribe("Paid", "https://p.example/x?auth=hunter2")
	cfg.Save()
	good("podcast Paid: its address has a login in it", b, "", "status")

	// turned off, nothing is written
	t.Setenv("QUAVER_CONFIG_DIR", a)
	cfg, _ = config.Load()
	off := false
	cfg.SyncSettings = &off
	cfg.Save()
	bad("sync_settings_to_card on", a, pass+"\n", "create")
}
