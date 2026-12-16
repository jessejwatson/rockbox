// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"reflect"
	"testing"
)

// DB-T07: held for a scheduled briefing, a card is unmounted, not ejected,
// and mounted again at the time.
func TestUnmountAndMountAgainLinux(t *testing.T) {
	f := &fakeEject{}
	e := f.ejecter("linux")
	run := e.run
	e.run = func(name string, args ...string) ([]byte, error) {
		out, err := run(name, args...)
		if name == "udisksctl" && args[0] == "mount" {
			return []byte("Mounted /dev/sdb1 at /media/me/QUAVER.\n"), nil
		}
		return out, err
	}
	dev, err := e.unmount("/media/me/QUAVER")
	if err != nil || dev != "/dev/sdb1" {
		t.Fatal(dev, err)
	}
	mp, err := e.mountAgain(dev)
	if err != nil || mp != "/media/me/QUAVER" {
		t.Fatal(mp, err)
	}
	if want := []string{unmount, "udisksctl mount -b /dev/sdb1 --no-user-interaction"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("%q", f.calls) // no eject
	}
	f2 := &fakeEject{none: map[string]bool{"udisksctl": true}}
	if _, err := f2.ejecter("linux").unmount("/media/me/QUAVER"); err == nil || len(f2.calls) != 0 {
		t.Fatal("unmounted without udisks, so it couldn't be mounted again", err)
	}
}

func TestUnmountAndMountAgainMac(t *testing.T) {
	f := &fakeEject{}
	e := f.ejecter("darwin")
	e.mountDevice = func(string) (string, error) { return "/dev/disk4s1", nil }
	run := e.run
	e.run = func(name string, args ...string) ([]byte, error) {
		out, err := run(name, args...)
		if name == "diskutil" && args[0] == "info" {
			return []byte("   Device Node:              /dev/disk4s1\n   Mount Point:              /Volumes/QUAVER\n"), nil
		}
		return out, err
	}
	dev, err := e.unmount("/Volumes/QUAVER")
	if err != nil || dev != "/dev/disk4s1" {
		t.Fatal(dev, err)
	}
	mp, err := e.mountAgain(dev)
	if err != nil || mp != "/Volumes/QUAVER" {
		t.Fatal(mp, err)
	}
	if want := []string{"diskutil unmount /Volumes/QUAVER", "diskutil mount /dev/disk4s1", "diskutil info /dev/disk4s1"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("%q", f.calls)
	}
}
