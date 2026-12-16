// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quaver/internal/device/fakeudisks"
)

func localMount(f *fakeudisks.Sys, u *fakeudisks.Udisks, agent bool) *LocalMount {
	return &LocalMount{M: &Mounter{Sys: Sys{Root: f.Root}, Run: u.Run}, On: true, Agent: func() bool { return agent }}
}

// B1-T70: a terminal UI or command mounts the card when the agent isn't
// running; when it is, it leaves it to the agent.
func TestLocalMountMountsUnlessTheAgentRuns(t *testing.T) {
	ctx := context.Background()
	f := fakeudisks.New(t)
	f.Player()
	u := &fakeudisks.Udisks{Sys: f}
	l := localMount(f, u, true)
	l.Scan(ctx)
	if len(u.Calls()) != 0 || f.Mounted("/dev/sdb1") != "" {
		t.Fatalf("mounted while the agent runs: %q", u.Calls())
	}
	if s := l.NoCards([]string{f.Media}); !strings.Contains(s, "/dev/sdb1 (QUAVER, the player): not mounted yet. The agent mounts it") {
		t.Fatal(s)
	}
	l = localMount(f, u, false)
	l.Scan(ctx)
	mp := filepath.Join(f.Media, "sdb1")
	if f.Mounted("/dev/sdb1") != mp || len(u.Calls()) != 1 {
		t.Fatalf("not mounted: %q", u.Calls())
	}
	if r := l.Roots(); len(r) != 1 || r[0] != f.Media {
		t.Fatal(r)
	}
	// a card without Quaver on it yet, where quaver looks
	if s := l.NoCards([]string{f.Media}); !strings.Contains(s, "mounted at "+mp+", without Quaver on it") ||
		!strings.Contains(s, "quaver install "+mp) || strings.Contains(s, "watch_paths") {
		t.Fatal(s)
	}
	// off (auto_mount: false), or not Linux: nothing mounted
	f.Unplug("sdb", "sdb1")
	f.Unmount("/dev/sdb1")
	l.Scan(ctx)
	f.Player()
	off := NewLocalMount("linux", false, func() bool { return false })
	off.M.Sys.Root, off.M.Run = f.Root, u.Run
	n := len(u.Calls())
	off.Scan(ctx)
	if len(u.Calls()) != n {
		t.Fatal("mounted with auto_mount off")
	}
	if s := off.NoCards(nil); !strings.Contains(s, "auto_mount is off: mount it (udisksctl mount -b /dev/sdb1)") {
		t.Fatal(s)
	}
	mac := NewLocalMount("darwin", true, nil)
	mac.Scan(ctx)
	if s := mac.NoCards(nil); strings.Contains(s, "watch_paths") || !strings.Contains(s, "USB mode") || len(u.Calls()) != n {
		t.Fatal(s)
	}
}

// The agent mounting the card between a look and the mount (it started
// meanwhile): the card is used where the agent mounted it.
func TestLocalMountRacesTheAgent(t *testing.T) {
	f := fakeudisks.New(t)
	f.Player()
	u := &fakeudisks.Udisks{Sys: f}
	l := localMount(f, u, false)
	agentMount := filepath.Join(f.Media, "QUAVER")
	os.MkdirAll(agentMount, 0o755)
	l.M.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] == "mount" && f.Mounted("/dev/sdb1") == "" {
			f.Mount("/dev/sdb1", agentMount) // the agent, just before us
		}
		return u.Run(ctx, name, args...)
	}
	if mps := l.M.Scan(context.Background()); len(mps) != 1 || mps[0] != agentMount {
		t.Fatalf("%v %q", mps, u.Calls())
	}
	// a stick both looked at: whoever unmounts second isn't an error
	f.Stick()
	l.M.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] == "unmount" {
			f.Unmount(args[2]) // the agent, just before us
		}
		return u.Run(ctx, name, args...)
	}
	l.M.Scan(context.Background())
	if f.Mounted("/dev/sdc1") != "" {
		t.Fatal("stick left mounted")
	}
	ds, _ := l.M.Disks()
	if len(ds) != 2 || ds[1].Why != WhyNotQuaver {
		t.Fatalf("%+v", ds)
	}
}

// When no card is found: the fix for each reason.
func TestNoCardsSaysWhy(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		setup func(f *fakeudisks.Sys, u *fakeudisks.Udisks)
		want  []string
		not   []string
	}{
		{"nothing plugged in", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) {},
			[]string{"no USB disk is plugged in", "USB mode", "lsblk"}, []string{"watch_paths", "udisks"}},
		{"no udisks", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) { f.Player(); u.Missing = true },
			[]string{"/dev/sdb1 (QUAVER, the player): not mounted: udisksctl isn't installed", "sudo apt install udisks2"},
			[]string{"watch_paths", "polkit"}},
		{"polkit refused", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) { f.Player(); u.Deny = true },
			[]string{"udisks refused", PolkitInstall, "raw.githubusercontent.com/jessejwatson/rockbox/quaver-beta/packaging/linux/50-quaver.rules"},
			[]string{"watch_paths", "apt install"}},
		{"a stick", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) { f.Stick() },
			[]string{"/dev/sdc1 (STICK): mounted to look", "sudo fatlabel /dev/sdc1 QUAVER"}, []string{"watch_paths"}},
		{"mounted somewhere unusual", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) {
			f.Player()
			os.MkdirAll(filepath.Join(f.Root, "mnt/player/.rockbox"), 0o755)
			f.Mount("/dev/sdb1", filepath.Join(f.Root, "mnt/player"))
		}, []string{"where quaver doesn't look", "/mnt to watch_paths under agent:"}, []string{"udisks"}},
		{"ext4", func(f *fakeudisks.Sys, u *fakeudisks.Udisks) {
			f.Disk("pci0000:00/0000:00:14.0/usb1/1-3", "sdd", "8:48", "1234:5678", false,
				[]fakeudisks.Part{{Name: "sdd1", Devno: "8:49", FSType: "ext4", Label: "BACKUP", UUID: "bbbb"}})
		}, []string{"/dev/sdd1 (BACKUP): ext4, not FAT32"}, []string{"watch_paths"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := fakeudisks.New(t)
			u := &fakeudisks.Udisks{Sys: f}
			c.setup(f, u)
			l := localMount(f, u, false)
			l.Scan(ctx)
			s := l.NoCards([]string{f.Media})
			for _, w := range c.want {
				if !strings.Contains(s, w) {
					t.Errorf("no %q in:\n%s", w, s)
				}
			}
			for _, w := range c.not {
				if strings.Contains(s, w) {
					t.Errorf("%q in:\n%s", w, s)
				}
			}
		})
	}
}
