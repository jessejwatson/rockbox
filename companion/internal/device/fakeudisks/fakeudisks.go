// SPDX-License-Identifier: GPL-2.0-or-later

// Package fakeudisks is a headless Linux server's block devices for tests:
// a sysfs, udev database and /proc/mounts in a folder (device.Sys{Root}),
// and a udisksctl that mounts into it (device.Mounter.Run). The terminal UI
// and the commands' tests use it as well as the device package's (B1-T70).
package fakeudisks

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// PlayerUSBID is device.PlayerUSBID (this package doesn't import device,
// whose own tests use it).
const PlayerUSBID = "c502:0023"

// Sys has the system's NVMe disk to start with; Player and Stick plug in
// the player and another USB stick.
type Sys struct {
	Root  string
	Media string // where Udisks mounts: <Root>/media/me
	t     testing.TB
	mu    sync.Mutex
	seq   int // the last diskseq
}

// New makes a Sys in a temporary folder.
func New(t testing.TB) *Sys {
	f := &Sys{Root: t.TempDir(), t: t}
	f.Media = filepath.Join(f.Root, "media", "me")
	for _, d := range []string{"sys/class/block", "run/udev/data", "proc", "dev/disk/by-uuid"} {
		os.MkdirAll(filepath.Join(f.Root, d), 0o755)
	}
	f.Write("proc/mounts", "/dev/nvme0n1p1 / ext4 rw 0 0\nproc /proc proc rw 0 0\n")
	f.Disk("pci0000:00/0000:00:1d.0/nvme/nvme0", "nvme0n1", "259:0", "", false, []Part{{"nvme0n1p1", "259:1", "ext4", "", "aaaa"}})
	return f
}

// Part is a partition: its name, dev number, filesystem, label and uuid.
type Part struct{ Name, Devno, FSType, Label, UUID string }

// Write writes a file under Root.
func (f *Sys) Write(rel, s string) {
	p := filepath.Join(f.Root, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// Disk adds a disk under /sys/devices/<parent> with its partitions; usb is
// "vendor:product" for a USB device ("" not USB).
func (f *Sys) Disk(parent, name, devno, usb string, removable bool, parts []Part) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dev := "sys/devices/" + parent
	if usb != "" {
		v, p, _ := strings.Cut(usb, ":")
		f.Write(dev+"/idVendor", v+"\n")
		f.Write(dev+"/idProduct", p+"\n")
		dev += "/1-1:1.0/host3/target3:0:0/3:0:0:0"
	}
	dir := dev + "/block/" + name
	rm := "0"
	if removable {
		rm = "1"
	}
	f.Write(dir+"/removable", rm+"\n")
	f.seq++
	f.Write(dir+"/diskseq", fmt.Sprint(f.seq)+"\n")
	f.Write(dir+"/dev", devno+"\n")
	f.link(name, dir)
	f.Write("dev/"+name, "")
	for _, p := range parts {
		f.Write("dev/"+p.Name, "")
		if p.UUID != "" {
			os.Symlink("../../"+p.Name, filepath.Join(f.Root, "dev/disk/by-uuid", p.UUID))
		}
		f.Write(dir+"/"+p.Name+"/partition", "1\n")
		f.Write(dir+"/"+p.Name+"/dev", p.Devno+"\n")
		f.link(p.Name, dir+"/"+p.Name)
		if p.FSType != "" {
			f.Write("run/udev/data/b"+p.Devno, fmt.Sprintf("S:disk/by-uuid/%s\nE:ID_FS_TYPE=%s\nE:ID_FS_LABEL=%s\nE:ID_FS_UUID=%s\nG:systemd\n",
				p.UUID, p.FSType, p.Label, p.UUID))
		}
	}
}

// link is /sys/class/block/<name>, a relative link as sysfs has.
func (f *Sys) link(name, target string) {
	if err := os.Symlink("../../../"+target, filepath.Join(f.Root, "sys/class/block", name)); err != nil {
		f.t.Fatal(err)
	}
}

// Unplug removes block devices.
func (f *Sys) Unplug(names ...string) {
	for _, n := range names {
		os.Remove(filepath.Join(f.Root, "sys/class/block", n))
	}
}

// Player plugs in the player: sdb, a FAT partition sdb1 labelled QUAVER.
func (f *Sys) Player() {
	f.Disk("pci0000:00/0000:00:14.0/usb1/1-1", "sdb", "8:16", PlayerUSBID, true, []Part{{"sdb1", "8:17", "vfat", "QUAVER", "1234-ABCD"}})
}

// Stick plugs in a USB stick: sdc, a FAT partition sdc1 labelled STICK.
func (f *Sys) Stick() {
	f.Disk("pci0000:00/0000:00:14.0/usb1/1-2", "sdc", "8:32", "0781:5581", true, []Part{{"sdc1", "8:33", "vfat", "STICK", "5555-0000"}})
}

// Mount adds a mount to /proc/mounts, as something else (a desktop, the
// agent) mounting dev at mp.
func (f *Sys) Mount(dev, mp string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := os.ReadFile(filepath.Join(f.Root, "proc/mounts"))
	f.Write("proc/mounts", string(b)+dev+" "+strings.ReplaceAll(mp, " ", `\040`)+" vfat rw 0 0\n")
}

// Unmount removes dev's mounts from /proc/mounts.
func (f *Sys) Unmount(dev string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := os.ReadFile(filepath.Join(f.Root, "proc/mounts"))
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, dev+" ") {
			keep = append(keep, l)
		}
	}
	f.Write("proc/mounts", strings.Join(keep, "\n")+"\n")
}

// Mounted reports where dev is mounted, "" if it isn't.
func (f *Sys) Mounted(dev string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := os.ReadFile(filepath.Join(f.Root, "proc/mounts"))
	for _, l := range strings.Split(string(b), "\n") {
		if fl := strings.Fields(l); len(fl) >= 2 && fl[0] == dev {
			return strings.ReplaceAll(fl[1], `\040`, " ")
		}
	}
	return ""
}

// Udisks is udisksctl: mount makes the folder under Media (with .rockbox/
// on it for a device in Card) and adds it to /proc/mounts.
type Udisks struct {
	Sys *Sys
	// Deny is polkit refusing: what udisks says to a user logged in over
	// SSH without the rule.
	Deny bool
	// Missing is udisksctl not installed.
	Missing bool
	Card    map[string]bool // dev → has .rockbox/

	mu    sync.Mutex
	calls []string
}

// Calls are the commands run, "udisksctl mount -b /dev/sdb1 ...".
func (u *Udisks) Calls() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.calls...)
}

// Run is device.Mounter.Run.
func (u *Udisks) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	u.mu.Lock()
	u.calls = append(u.calls, name+" "+strings.Join(args, " "))
	u.mu.Unlock()
	if u.Missing {
		return nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	if name != "udisksctl" || len(args) < 3 {
		return nil, fmt.Errorf("unexpected %s %v", name, args)
	}
	dev := args[2]
	switch args[0] {
	case "mount":
		if u.Deny {
			return []byte("Error mounting " + dev + ": GDBus.Error:org.freedesktop.UDisks2.Error.NotAuthorizedCanObtain: Not authorized to perform operation"), fmt.Errorf("exit status 1")
		}
		if mp := u.Sys.Mounted(dev); mp != "" {
			return []byte("Error mounting " + dev + ": GDBus.Error:org.freedesktop.UDisks2.Error.AlreadyMounted: Device " + dev +
				" is already mounted at `" + mp + "'.\n"), fmt.Errorf("exit status 1")
		}
		mp := filepath.Join(u.Sys.Media, strings.TrimPrefix(dev, "/dev/"))
		os.MkdirAll(mp, 0o755)
		if u.Card[dev] {
			os.MkdirAll(filepath.Join(mp, ".rockbox"), 0o755)
		}
		u.Sys.Mount(dev, mp)
		return []byte("Mounted " + dev + " at " + mp + ".\n"), nil
	case "unmount":
		if u.Sys.Mounted(dev) == "" {
			return []byte("Error unmounting " + dev + ": GDBus.Error:org.freedesktop.UDisks2.Error.NotMounted: Device `" + dev +
				"' is not mounted\n"), fmt.Errorf("exit status 1")
		}
		u.Sys.Unmount(dev)
		return []byte("Unmounted " + dev + ".\n"), nil
	}
	return nil, fmt.Errorf("unexpected %v", args)
}
