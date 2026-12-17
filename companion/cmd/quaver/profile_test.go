// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
)

// SET-T02: quaver profile between two computers. The keyring is one for
// both (go-keyring's mock), as for two users of one machine.
func TestProfileCmd(t *testing.T) {
	keyring.MockInit()
	oldIn := stdin
	t.Cleanup(func() { stdin = oldIn })
	card, a, b := t.TempDir(), t.TempDir(), t.TempDir()
	if err := config.NewDevice("H2").Save(card); err != nil {
		t.Fatal(err)
	}
	try := func(dir, answer string, args ...string) (string, error) {
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		stdin = strings.NewReader(answer)
		var out bytes.Buffer
		err := profileRun(&out, append([]string{"--device", card}, args...))
		return out.String(), err
	}
	if _, err := try(a, ""); err == nil || !strings.Contains(err.Error(), "quaver vault create") {
		t.Errorf("no vault: %v", err)
	}
	if _, err := (&cardsettings.Store{}).CreateVault(card, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	run := func(dir, answer string, args ...string) string {
		t.Helper()
		out, err := try(dir, answer, args...)
		if err != nil {
			t.Fatal(args, err, out)
		}
		return out
	}
	has := func(got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("no %q in:\n%s", w, got)
			}
		}
	}
	feed := func(dir, url string) {
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		c, _ := config.Load()
		c.UpdateFeed = url
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(a, "briefing.yaml"), []byte("enabled: true\nsections:\n- {id: up, kind: command, title: Uptime, enabled: true, command: [/nowhere/uptime]}\nschedule: {at: \"05:30\"}\n"), 0o644)
	feed(a, "https://mine.example/latest")
	has(run(a, ""), "* ", "used by this computer")
	run(a, "", "new", "Server")
	has(run(a, "", "list"), "* Server: used by this computer")

	has(run(b, "", "show", "server"), "Briefing section Uptime: /nowhere/uptime")
	out, err := try(b, "n\n", "enable", "Server")
	if err == nil {
		t.Error("no was taken for yes")
	}
	has(out, "Where updates come from", "would be installed from: https://mine.example/latest", "Programs it runs", "/nowhere/uptime",
		"at 05:30 every day", "isn't on this computer", "each of these computers would make the briefing", "Continue? [y/N]")
	if strings.Index(out, "https://mine.example") > strings.Index(out, "/nowhere/uptime") {
		t.Error("the update address isn't first")
	}
	if cfg, _ := config.Load(); cfg.UpdateFeed == "https://mine.example/latest" {
		t.Fatal("said no, but it's used")
	}
	has(run(b, "y\n", "enable", "Server"), "now uses Server")
	if cfg, _ := config.Load(); cfg.UpdateFeed != "https://mine.example/latest" {
		t.Errorf("feed %q", cfg.UpdateFeed)
	}
	has(run(b, "", "enable", "Server"), "already")

	// another address from a waits here
	feed(a, "https://other.example/latest")
	run(a, "")
	has(run(b, ""), "This computer's profile, Server, has changes that wait for your OK here: where updates come from", `quaver profile enable "Server"`)
	if cfg, _ := config.Load(); cfg.UpdateFeed != "https://mine.example/latest" {
		t.Errorf("used without asking: %q", cfg.UpdateFeed)
	}
	has(run(b, "", "enable", "Server", "--yes"), "Waiting for your OK", "https://other.example/latest (now https://mine.example/latest)")
	if cfg, _ := config.Load(); cfg.UpdateFeed != "https://other.example/latest" {
		t.Errorf("agreed, feed %q", cfg.UpdateFeed)
	}

	run(b, "", "copy", "Server", "Laptop")
	has(run(b, ""), "  Laptop: not used")
	run(b, "", "rename", "Laptop", "Spare")
	if _, err := try(b, "", "delete", "Spare"); err == nil {
		t.Error("deleted without an answer")
	}
	run(b, "", "delete", "Spare", "--yes")
	if out := run(b, ""); strings.Contains(out, "Spare") {
		t.Errorf("still there:\n%s", out)
	}
	for _, args := range [][]string{{"enable"}, {"nope"}, {"new", "x", "--yes"}, {"delete", "Server", "--yes"}, {"show", "nobody"}} {
		if _, err := try(b, "", args...); err == nil {
			t.Errorf("%v worked", args)
		}
	}
}
