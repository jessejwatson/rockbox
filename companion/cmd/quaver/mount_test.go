// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/device/fakeudisks"
)

// fakeMount is a Linux server for localMount (B1-T70): its USB disks, a
// fake udisks, and whether the agent is running.
func fakeMount(t *testing.T, agent *bool) (*fakeudisks.Sys, *fakeudisks.Udisks) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	sys := fakeudisks.New(t)
	u := &fakeudisks.Udisks{Sys: sys}
	old := localMount
	localMount = func(cfg *config.Config) *device.LocalMount {
		return &device.LocalMount{M: &device.Mounter{Sys: device.Sys{Root: sys.Root}, Run: u.Run},
			On: cfg.Agent.AutoMount, AutoMountOff: !cfg.Agent.AutoMount, Agent: func() bool { return *agent }}
	}
	t.Cleanup(func() { localMount = old })
	return sys, u
}

// plugPlayer plugs in the player with a card set up for Quaver on it (what
// udisks shows once it's mounted).
func plugPlayer(t *testing.T, sys *fakeudisks.Sys) string {
	mp := filepath.Join(sys.Media, "sdb1")
	if err := config.NewDevice("Kitchen").Save(mp); err != nil {
		t.Fatal(err)
	}
	sys.Player()
	return mp
}

// quaver sync (pickMount) and quaver cards mount the card when the agent
// isn't running, and leave it to the agent when it is.
func TestSyncAndCardsMountTheCard(t *testing.T) {
	agent := false
	sys, u := fakeMount(t, &agent)
	mp := plugPlayer(t, sys)
	cfg := config.Defaults()
	cfg.Agent.WatchPaths = []string{sys.Media} // the fake's /media/<you>
	if err := cfg.Save(); err != nil {         // for quaver cards
		t.Fatal(err)
	}
	mount, err := pickMount(cfg, "", "")
	if err != nil || mount != mp {
		t.Fatalf("%q %v (calls %q)", mount, err, u.Calls())
	}
	if c := u.Calls(); len(c) != 1 || c[0] != "udisksctl mount -b /dev/sdb1 --no-user-interaction" {
		t.Fatalf("%q", c)
	}
	// mounted: not again
	if _, err := pickMount(cfg, "", ""); err != nil || len(u.Calls()) != 1 {
		t.Fatalf("%v %q", err, u.Calls())
	}
	var b bytes.Buffer
	if err := cardsCmd(&b, strings.NewReader(""), nil); err != nil || !strings.Contains(b.String(), "plugged in at "+mp) {
		t.Fatalf("%v\n%s", err, b.String())
	}

	// the agent running: it mounts the card, not quaver sync
	agent = true
	sys.Unmount("/dev/sdb1")
	os.Rename(mp, filepath.Join(t.TempDir(), "away")) // its files go with it
	sys.Unplug("sdb", "sdb1")
	sys.Player()
	_, err = pickMount(cfg, "", "")
	if err == nil || len(u.Calls()) != 1 || !strings.Contains(err.Error(), "The agent mounts it") {
		t.Fatalf("%v %q", err, u.Calls())
	}
	// auto_mount off: not mounted, and said so
	agent = false
	cfg.Agent.AutoMount = false
	_, err = pickMount(cfg, "", "")
	if err == nil || len(u.Calls()) != 1 || !strings.Contains(err.Error(), "auto_mount is off") {
		t.Fatalf("%v %q", err, u.Calls())
	}
}

// No card: the reason and its fix, not watch_paths.
func TestNoCardMessages(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(u *fakeudisks.Udisks)
		want  string
	}{
		{"no udisks", func(u *fakeudisks.Udisks) { u.Missing = true }, "udisksctl isn't installed. Install it: sudo apt install udisks2"},
		{"polkit refused", func(u *fakeudisks.Udisks) { u.Deny = true }, device.PolkitInstall},
	} {
		t.Run(c.name, func(t *testing.T) {
			agent := false
			sys, u := fakeMount(t, &agent)
			c.setup(u)
			sys.Player() // not mounted: nothing of the card's to see
			cfg := config.Defaults()
			cfg.Agent.WatchPaths = []string{sys.Media}
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			_, err := pickMount(cfg, "", "")
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "watch_paths") {
				t.Fatalf("sync: %v", err)
			}
			var b bytes.Buffer
			if err := cardsCmd(&b, strings.NewReader(""), []string{"list"}); err != nil ||
				!strings.Contains(b.String(), c.want) || strings.Contains(b.String(), "watch_paths") {
				t.Fatalf("cards: %v\n%s", err, b.String())
			}
			// quaver agent status lists the disk and why
			h := &fakeHost{linger: "yes"}
			var out bytes.Buffer
			s := h.svc(t, &out, "/usr/local/bin/quaver")
			s.mount = localMount
			if err := s.status(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "USB disks:\n  /dev/sdb1 (QUAVER, the player): ") || !strings.Contains(out.String(), c.want) {
				t.Fatalf("agent status:\n%s", out.String())
			}
		})
	}
	// nothing plugged in
	agent := false
	fakeMount(t, &agent)
	_, err := pickMount(config.Defaults(), "", "")
	if err == nil || !strings.Contains(err.Error(), "no USB disk is plugged in") || strings.Contains(err.Error(), "watch_paths") {
		t.Fatal(err)
	}
	h := &fakeHost{linger: "yes"}
	var out bytes.Buffer
	s := h.svc(t, &out, "/usr/local/bin/quaver")
	s.mount = localMount
	s.status()
	if !strings.Contains(out.String(), "USB disks: none plugged in") {
		t.Fatal(out.String())
	}
}
