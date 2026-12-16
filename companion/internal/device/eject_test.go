// SPDX-License-Identifier: GPL-2.0-or-later
package device

import (
	"errors"
	"strings"
	"testing"
)

// fakeEject records the commands an eject runs; fail makes a command (by
// "name sub") fail.
type fakeEject struct {
	calls []string
	fail  map[string]bool
	none  map[string]bool // not installed
}

func (f *fakeEject) ejecter(goos string) *ejecter {
	return &ejecter{goos: goos,
		run: func(name string, args ...string) ([]byte, error) {
			f.calls = append(f.calls, name+" "+strings.Join(args, " "))
			if f.fail[name+" "+args[0]] {
				return []byte("Error: GDBus.Error:org.freedesktop.UDisks2.Error.Failed"), errors.New("exit status 1")
			}
			if name == "busctl" && args[0] == "get-property" {
				return []byte(`o "/org/freedesktop/UDisks2/drives/Rockbox_Internal_Storage_1234"` + "\n"), nil
			}
			return nil, nil
		},
		lookPath: func(n string) (string, error) {
			if f.none[n] {
				return "", errors.New("not found")
			}
			return "/usr/bin/" + n, nil
		},
		mountDevice: func(string) (string, error) { return "/dev/sdb1", nil },
	}
}

const (
	unmount  = "udisksctl unmount -b /dev/sdb1 --no-user-interaction"
	getDrive = "busctl get-property --system org.freedesktop.UDisks2 /org/freedesktop/UDisks2/block_devices/sdb1 org.freedesktop.UDisks2.Block Drive"
	ejectBus = "busctl call --system org.freedesktop.UDisks2 /org/freedesktop/UDisks2/drives/Rockbox_Internal_Storage_1234 " +
		"org.freedesktop.UDisks2.Drive Eject a{sv} 1 auth.no_user_interaction b true"
	powerOff = "udisksctl power-off -b /dev/sdb --no-user-interaction"
)

// B1-T72: after a sync, Linux unmounts and ejects the media (the player
// then says "Safe to unplug") but never powers the drive off (the player
// would leave its USB screen).
func TestEjectLinux(t *testing.T) {
	f := &fakeEject{}
	if err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, "\n"); got != strings.Join([]string{unmount, getDrive, ejectBus}, "\n") {
		t.Fatalf("ran:\n%s", got)
	}
	// quaver eject --power-off: and then off the bus
	f = &fakeEject{}
	if err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{PowerOff: true}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, "\n"); got != strings.Join([]string{unmount, getDrive, ejectBus, powerOff}, "\n") {
		t.Fatalf("ran:\n%s", got)
	}
}

// The media eject failing: unmounted all the same (safe to unplug), and
// said so; never a power-off instead.
func TestEjectLinuxEjectFails(t *testing.T) {
	f := &fakeEject{fail: map[string]bool{"busctl call": true}}
	err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{})
	if !errors.Is(err, ErrNotEjected) {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "power-off") {
			t.Fatalf("powered off: %q", f.calls)
		}
	}
	// the unmount failing: gio (a desktop's mount), then the eject
	f = &fakeEject{fail: map[string]bool{"udisksctl unmount": true}}
	if err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{}); err != nil {
		t.Fatal(err)
	}
	if f.calls[1] != "gio mount -u /media/me/QUAVER" || f.calls[3] != ejectBus {
		t.Fatalf("%q", f.calls)
	}
	// both failing: the unmount's error
	f = &fakeEject{fail: map[string]bool{"udisksctl unmount": true, "gio mount": true}}
	if err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{}); err == nil || !strings.Contains(err.Error(), "udisksctl unmount") ||
		len(f.calls) != 2 {
		t.Fatal(err, f.calls)
	}
	// no udisks: unmounted with gio, not ejected
	f = &fakeEject{none: map[string]bool{"udisksctl": true}}
	if err := f.ejecter("linux").eject("/media/me/QUAVER", EjectOptions{}); !errors.Is(err, ErrNotEjected) || len(f.calls) != 1 {
		t.Fatal(err, f.calls)
	}
}

func TestEjectMac(t *testing.T) {
	f := &fakeEject{}
	if err := f.ejecter("darwin").eject("/Volumes/QUAVER", EjectOptions{}); err != nil || len(f.calls) != 1 ||
		f.calls[0] != "diskutil eject /Volumes/QUAVER" {
		t.Fatal(err, f.calls)
	}
}

func TestWholeDiskAndEscape(t *testing.T) {
	for in, want := range map[string]string{"/dev/sdb1": "/dev/sdb", "/dev/sdb": "/dev/sdb", "/dev/mmcblk0p1": "/dev/mmcblk0",
		"/dev/mmcblk0": "/dev/mmcblk0", "/dev/nvme0n1p2": "/dev/nvme0n1", "/dev/sdaa12": "/dev/sdaa"} {
		if got := wholeDisk(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if got := udisksEscape("sdb1"); got != "sdb1" {
		t.Error(got)
	}
	if got := udisksEscape("dm-0"); got != "dm_2d0" {
		t.Error(got)
	}
}
