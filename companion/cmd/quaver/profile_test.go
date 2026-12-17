// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/cardsettings"
	"quaver/internal/config"
	"quaver/internal/profile"
)

type testVault struct{ items profile.Items }

func (v *testVault) Profiles() (profile.Items, error)  { return maps.Clone(v.items), nil }
func (v *testVault) PutProfiles(i profile.Items) error { v.items = maps.Clone(i); return nil }

// SET-T02: quaver profile between two computers.
func TestProfileCmd(t *testing.T) {
	v := &testVault{}
	oldOpen, oldIn := openProfiles, stdin
	t.Cleanup(func() { openProfiles, stdin = oldOpen, oldIn })
	openProfiles = func(string) (cardsettings.ProfileVault, error) { return v, nil }
	a, b := t.TempDir(), t.TempDir()
	try := func(dir, answer string, args ...string) (string, error) {
		t.Setenv("QUAVER_CONFIG_DIR", dir)
		stdin = strings.NewReader(answer)
		var out bytes.Buffer
		err := profileCmd(&out, t.TempDir(), args)
		return out.String(), err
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
	has(run(b, ""), "Another computer changed where updates come from in the profile Server", `quaver profile enable "Server"`)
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
