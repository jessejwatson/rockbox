// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSys is a sysfs, udev database and /proc/mounts in a folder, as a
// headless server has them: the player (USB c502:0023, a FAT partition
// labelled QUAVER), another USB stick, and the system's NVMe disk.
type fakeSys struct {
	root  string
	t     *testing.T
	media string // where the fake udisks mounts
	seq   int    // the last diskseq
}

func newFakeSys(t *testing.T) *fakeSys {
	f := &fakeSys{root: t.TempDir(), t: t}
	f.media = filepath.Join(f.root, "media", "me")
	os.MkdirAll(filepath.Join(f.root, "sys/class/block"), 0o755)
	os.MkdirAll(filepath.Join(f.root, "run/udev/data"), 0o755)
	os.MkdirAll(filepath.Join(f.root, "proc"), 0o755)
	os.MkdirAll(filepath.Join(f.root, "dev/disk/by-uuid"), 0o755)
	f.write("proc/mounts", "/dev/nvme0n1p1 / ext4 rw 0 0\nproc /proc proc rw 0 0\n")
	f.disk("pci0000:00/0000:00:1d.0/nvme/nvme0", "nvme0n1", "259:0", "", false, []part{{"nvme0n1p1", "259:1", "ext4", "", "aaaa"}})
	return f
}

type part struct{ name, devno, fstype, label, uuid string }

func (f *fakeSys) write(rel, s string) {
	p := filepath.Join(f.root, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// disk adds a disk under /sys/devices/<parent> with its partitions; usb is
// "vendor:product" for a USB device ("" not USB).
func (f *fakeSys) disk(parent, name, devno, usb string, removable bool, parts []part) {
	dev := "sys/devices/" + parent
	if usb != "" {
		v, p, _ := strings.Cut(usb, ":")
		f.write(dev+"/idVendor", v+"\n")
		f.write(dev+"/idProduct", p+"\n")
		dev += "/1-1:1.0/host3/target3:0:0/3:0:0:0"
	}
	dir := dev + "/block/" + name
	rm := "0"
	if removable {
		rm = "1"
	}
	f.write(dir+"/removable", rm+"\n")
	f.seq++
	f.write(dir+"/diskseq", fmt.Sprint(f.seq)+"\n")
	f.write(dir+"/dev", devno+"\n")
	f.link(name, dir)
	f.write("dev/"+name, "")
	for _, p := range parts {
		f.write("dev/"+p.name, "")
		if p.uuid != "" {
			os.Symlink("../../"+p.name, filepath.Join(f.root, "dev/disk/by-uuid", p.uuid))
		}
		f.write(dir+"/"+p.name+"/partition", "1\n")
		f.write(dir+"/"+p.name+"/dev", p.devno+"\n")
		f.link(p.name, dir+"/"+p.name)
		if p.fstype != "" {
			f.write("run/udev/data/b"+p.devno, fmt.Sprintf("S:disk/by-uuid/%s\nE:ID_FS_TYPE=%s\nE:ID_FS_LABEL=%s\nE:ID_FS_UUID=%s\nG:systemd\n",
				p.uuid, p.fstype, p.label, p.uuid))
		}
	}
}

// link is /sys/class/block/<name>, a relative link as sysfs has.
func (f *fakeSys) link(name, target string) {
	if err := os.Symlink("../../../"+target, filepath.Join(f.root, "sys/class/block", name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSys) unplug(names ...string) {
	for _, n := range names {
		os.Remove(filepath.Join(f.root, "sys/class/block", n))
	}
}

func (f *fakeSys) player() {
	f.disk("pci0000:00/0000:00:14.0/usb1/1-1", "sdb", "8:16", PlayerUSBID, true, []part{{"sdb1", "8:17", "vfat", "QUAVER", "1234-ABCD"}})
}

func (f *fakeSys) stick() {
	f.disk("pci0000:00/0000:00:14.0/usb1/1-2", "sdc", "8:32", "0781:5581", true, []part{{"sdc1", "8:33", "vfat", "STICK", "5555-0000"}})
}

func TestBlocks(t *testing.T) {
	f := newFakeSys(t)
	f.player()
	f.stick()
	bs, err := Sys{Root: f.root}.Blocks()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]BlockDev{}
	for _, b := range bs {
		got[b.Name] = b
	}
	if len(bs) != 3 || got["sdb"].Name != "" || got["nvme0n1"].Name != "" {
		t.Fatalf("%+v", bs)
	}
	p := got["sdb1"]
	if p.Dev != "/dev/sdb1" || p.Disk != "sdb" || p.USBID != PlayerUSBID || !p.Removable || p.FSType != "vfat" ||
		p.Label != "QUAVER" || p.UUID != "1234-ABCD" || p.Mount != "" || !p.Player() || !p.mountable() {
		t.Fatalf("player %+v", p)
	}
	s := got["sdc1"]
	if s.USBID != "0781:5581" || s.Player() || !s.mountable() {
		t.Fatalf("stick %+v", s)
	}
	n := got["nvme0n1p1"]
	if n.USBID != "" || n.Mount != "/" || n.mountable() {
		t.Fatalf("nvme %+v", n)
	}
}

// fakeUdisks mounts by making the folder (with a card's files for the
// player) and adding it to /proc/mounts.
type fakeUdisks struct {
	f     *fakeSys
	calls []string
	deny  bool
	card  map[string]bool // dev → has .rockbox
}

func (u *fakeUdisks) run(_ context.Context, name string, args ...string) ([]byte, error) {
	u.calls = append(u.calls, name+" "+strings.Join(args, " "))
	if name != "udisksctl" || len(args) < 3 {
		return nil, fmt.Errorf("unexpected %s %v", name, args)
	}
	dev := args[2]
	switch args[0] {
	case "mount":
		if u.deny {
			return []byte("Error mounting " + dev + ": GDBus.Error:org.freedesktop.UDisks2.Error.NotAuthorizedCanObtain: Not authorized to perform operation"), fmt.Errorf("exit status 1")
		}
		mp := filepath.Join(u.f.media, strings.TrimPrefix(dev, "/dev/"))
		os.MkdirAll(mp, 0o755)
		if u.card[dev] {
			os.MkdirAll(filepath.Join(mp, ".rockbox"), 0o755)
		}
		b, _ := os.ReadFile(filepath.Join(u.f.root, "proc/mounts"))
		u.f.write("proc/mounts", string(b)+dev+" "+mp+" vfat rw 0 0\n")
		return []byte("Mounted " + dev + " at " + mp + ".\n"), nil
	case "unmount":
		b, _ := os.ReadFile(filepath.Join(u.f.root, "proc/mounts"))
		var keep []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if !strings.HasPrefix(l, dev+" ") {
				keep = append(keep, l)
			}
		}
		u.f.write("proc/mounts", strings.Join(keep, "\n")+"\n")
		return []byte("Unmounted " + dev + ".\n"), nil
	}
	return nil, fmt.Errorf("unexpected %v", args)
}

// B1-T55: the player is mounted when it's plugged in, once; a stick
// without a card is mounted to look and unmounted; a card already mounted
// (a desktop's) is left alone; unplugged, it's mounted again next time.
func TestMounterMountsThePlayer(t *testing.T) {
	f := newFakeSys(t)
	u := &fakeUdisks{f: f, card: map[string]bool{}}
	var log bytes.Buffer
	m := &Mounter{Sys: Sys{Root: f.root}, Run: u.run, Log: slog.New(slog.NewTextHandler(&log, nil))}
	ctx := context.Background()
	if mps := m.Scan(ctx); len(mps) != 0 || len(u.calls) != 0 {
		t.Fatalf("nothing plugged in: %v %v", mps, u.calls)
	}
	f.player()
	f.stick()
	mps := m.Scan(ctx)
	want := filepath.Join(f.media, "sdb1")
	if len(mps) != 1 || mps[0] != want {
		t.Fatalf("mounts %v, calls %v\n%s", mps, u.calls, log.String())
	}
	if r := m.Roots(); len(r) != 1 || r[0] != f.media {
		t.Fatal(r)
	}
	wantCalls := []string{
		"udisksctl mount -b /dev/sdb1 --no-user-interaction",
		"udisksctl mount -b /dev/sdc1 --no-user-interaction",
		"udisksctl unmount -b /dev/sdc1 --no-user-interaction",
	}
	if strings.Join(u.calls, "|") != strings.Join(wantCalls, "|") {
		t.Fatalf("calls %q", u.calls)
	}
	// the next polls: nothing more
	m.Scan(ctx)
	m.Scan(ctx)
	if len(u.calls) != 3 {
		t.Fatalf("mounted again: %q", u.calls)
	}
	// ejected (unmounted) but still there: not mounted again
	u.run(ctx, "udisksctl", "unmount", "-b", "/dev/sdb1")
	n := len(u.calls)
	if mps := m.Scan(ctx); len(mps) != 0 || len(u.calls) != n {
		t.Fatalf("mounted an ejected card again: %v %q", mps, u.calls[n:])
	}
	// unplugged and plugged in again between two looks (a new diskseq):
	// mounted again
	f.unplug("sdb", "sdb1")
	f.player()
	if mps := m.Scan(ctx); len(mps) != 1 || len(u.calls) != n+1 {
		t.Fatalf("replugged between two looks: %v %q", mps, u.calls[n:])
	}
	u.run(ctx, "udisksctl", "unmount", "-b", "/dev/sdb1")
	m.Scan(ctx)
	// unplugged: forgotten; plugged in again: mounted again
	f.unplug("sdb", "sdb1", "sdc", "sdc1")
	if mps := m.Scan(ctx); len(mps) != 0 {
		t.Fatal(mps)
	}
	f.player()
	if mps := m.Scan(ctx); len(mps) != 1 {
		t.Fatalf("plugged in again: %v %q", mps, u.calls)
	}
	// a card the desktop mounted is left alone (/proc/mounts may name it
	// by a link)
	f2 := newFakeSys(t)
	f2.player()
	f2.write("proc/mounts", "/dev/disk/by-uuid/1234-ABCD /media/me/QUAVER vfat rw 0 0\n")
	u2 := &fakeUdisks{f: f2}
	m2 := &Mounter{Sys: Sys{Root: f2.root}, Run: u2.run}
	if mps := m2.Scan(ctx); len(mps) != 0 || len(u2.calls) != 0 {
		t.Fatalf("mounted an already mounted card: %v %v", mps, u2.calls)
	}
}

// udisks refusing (no polkit rule for a session that isn't a desktop's):
// said once, with what to do, and not tried at every poll.
func TestMounterNotAuthorized(t *testing.T) {
	f := newFakeSys(t)
	f.player()
	u := &fakeUdisks{f: f, deny: true}
	var log bytes.Buffer
	m := &Mounter{Sys: Sys{Root: f.root}, Run: u.run, Log: slog.New(slog.NewTextHandler(&log, nil))}
	for range 3 {
		if mps := m.Scan(context.Background()); len(mps) != 0 {
			t.Fatal(mps)
		}
	}
	if len(u.calls) != 1 || strings.Count(log.String(), "refused") != 1 || !strings.Contains(log.String(), "50-quaver.rules") {
		t.Fatalf("calls %q\n%s", u.calls, log.String())
	}
}

// No udisks: said once, with the install command and the alternative.
func TestMounterNoUdisks(t *testing.T) {
	f := newFakeSys(t)
	f.player()
	var log bytes.Buffer
	calls := 0
	m := &Mounter{Sys: Sys{Root: f.root}, Log: slog.New(slog.NewTextHandler(&log, nil)),
		Run: func(context.Context, string, ...string) ([]byte, error) { calls++; return nil, ErrNoUdisks }}
	m.Scan(context.Background())
	m.Scan(context.Background())
	if calls != 1 || !strings.Contains(log.String(), "apt install udisks2") {
		t.Fatalf("%d\n%s", calls, log.String())
	}
}

// Without a udev database (a minimal system), the player is still known by
// its USB id; another disk of unknown filesystem isn't touched.
func TestBlocksWithoutUdev(t *testing.T) {
	f := newFakeSys(t)
	f.player()
	f.stick()
	os.RemoveAll(filepath.Join(f.root, "run/udev"))
	bs, _ := Sys{Root: f.root}.Blocks()
	for _, b := range bs {
		switch b.Name {
		case "sdb1":
			if !b.mountable() || b.FSType != "" {
				t.Fatalf("%+v", b)
			}
		case "sdc1":
			if b.mountable() {
				t.Fatalf("%+v", b)
			}
		}
	}
}

func TestHasDesktop(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	for _, c := range []struct {
		env    map[string]string
		exists func(string) bool
		want   bool
	}{
		{map[string]string{}, yes, false},                                    // ssh to a server
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, yes, false}, // a lingering user service
		{map[string]string{"DISPLAY": ":0", "DBUS_SESSION_BUS_ADDRESS": "unix:x"}, no, true},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_RUNTIME_DIR": "/run/user/1000"}, yes, true},
		{map[string]string{"DISPLAY": ":0"}, no, false},
	} {
		if got := HasDesktop(env(c.env), c.exists); got != c.want {
			t.Errorf("%v: %v", c.env, got)
		}
	}
}
