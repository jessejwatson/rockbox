// SPDX-License-Identifier: GPL-2.0-or-later

package device

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// B1-T72: ejecting a card after a sync leaves the player on its USB
// screen's "Sync complete · Safe to unplug". The firmware says "Safe to
// unplug" once the host has ejected the media (SCSI START STOP UNIT with
// the eject bit: firmware/usbstack/usb_storage.c, quaver_usb_msc_ejected),
// and "Eject on your computer, then unplug" until then. macOS's diskutil
// eject does that. On Linux, udisksctl has no eject: the card is unmounted
// with udisksctl, then its drive ejected with udisks' Drive.Eject over
// D-Bus (busctl, part of systemd), which runs util-linux eject: the SCSI
// eject the firmware sees. Powering the drive off (udisksctl power-off)
// detaches it from the USB bus: the player takes that as the cable
// unplugged and leaves its USB screen for Home. So a sync never does; only
// quaver eject --power-off.

// EjectOptions are how a card is ejected.
type EjectOptions struct {
	// PowerOff powers the drive off after ejecting it (Linux): it leaves
	// the USB bus, and the player its USB screen.
	PowerOff bool
}

// ErrNotEjected is a card unmounted but not ejected: the player says
// "Eject on your computer, then unplug", though it's safe to unplug.
var ErrNotEjected = errors.New("unmounted, but not ejected")

// Eject unmounts a card and ejects its media, as after a sync: the player
// stays on its USB screen and says it's safe to unplug.
func Eject(mount string) error { return EjectWith(mount, EjectOptions{}) }

// EjectWith is Eject with options.
func EjectWith(mount string, o EjectOptions) error {
	return (&ejecter{goos: runtime.GOOS, run: runCmd, lookPath: exec.LookPath, mountDevice: mountDevice}).eject(mount, o)
}

func runCmd(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// ejecter runs the commands that eject a card (tests fake them).
type ejecter struct {
	goos        string
	run         func(name string, args ...string) ([]byte, error)
	lookPath    func(string) (string, error)
	mountDevice func(string) (string, error)
}

func (e *ejecter) eject(mount string, o EjectOptions) error {
	if e.goos == "darwin" {
		// unmounts and ejects (START STOP UNIT); the drive stays on the bus
		return e.cmd("diskutil", "eject", mount)
	}
	dev, err := e.mountDevice(mount)
	if err != nil {
		return err
	}
	if _, err := e.lookPath("udisksctl"); err != nil {
		// no udisks (a desktop without it?): unmount only
		if err := e.cmd("gio", "mount", "-u", mount); err != nil {
			return err
		}
		return fmt.Errorf("%w: udisksctl isn't installed", ErrNotEjected)
	}
	if err := e.cmd("udisksctl", "unmount", "-b", dev, "--no-user-interaction"); err != nil {
		if gerr := e.cmd("gio", "mount", "-u", mount); gerr != nil {
			return err
		}
	}
	var ejectErr error
	if drive, err := e.drive(dev); err != nil {
		ejectErr = err
	} else {
		ejectErr = e.cmd("busctl", "call", "--system", "org.freedesktop.UDisks2", drive, "org.freedesktop.UDisks2.Drive",
			"Eject", "a{sv}", "1", "auth.no_user_interaction", "b", "true")
	}
	if o.PowerOff {
		if err := e.cmd("udisksctl", "power-off", "-b", wholeDisk(dev), "--no-user-interaction"); err != nil {
			return err
		}
		return nil // off the bus: ejected whatever Eject said
	}
	if ejectErr != nil {
		return fmt.Errorf("%w: %v", ErrNotEjected, ejectErr)
	}
	return nil
}

// cmd runs a command; its error has the output.
func (e *ejecter) cmd(name string, args ...string) error {
	if out, err := e.run(name, args...); err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// drive is the udisks drive object of a block device ("/dev/sdb1"), from
// its block object's Drive property: busctl prints
// `o "/org/freedesktop/UDisks2/drives/<id>"`.
func (e *ejecter) drive(dev string) (string, error) {
	obj := "/org/freedesktop/UDisks2/block_devices/" + udisksEscape(filepath.Base(dev))
	out, err := e.run("busctl", "get-property", "--system", "org.freedesktop.UDisks2", obj, "org.freedesktop.UDisks2.Block", "Drive")
	if err != nil {
		return "", fmt.Errorf("busctl get-property: %v: %s", err, strings.TrimSpace(string(out)))
	}
	_, v, ok := strings.Cut(strings.TrimSpace(string(out)), " ")
	v = strings.Trim(v, `"`)
	if !ok || !strings.HasPrefix(v, "/org/freedesktop/UDisks2/drives/") {
		return "", fmt.Errorf("udisks has no drive for %s (%s)", dev, strings.TrimSpace(string(out)))
	}
	return v, nil
}

// udisksEscape is a name as udisks puts it in an object path: characters
// other than letters and digits as _xx (hex).
func udisksEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	return b.String()
}

// wholeDisk is the disk a partition is on: /dev/sdb1 → /dev/sdb,
// /dev/mmcblk0p1 → /dev/mmcblk0.
func wholeDisk(dev string) string {
	if m := pPart.FindStringSubmatch(dev); m != nil { // mmcblk0p1, nvme0n1p1
		return m[1]
	}
	if pDisk.MatchString(dev) { // mmcblk0, nvme0n1: a disk already
		return dev
	}
	if d := strings.TrimRight(dev, "0123456789"); d != "" && !strings.HasSuffix(d, "/") {
		return d // sdb1
	}
	return dev
}

var (
	pPart = regexp.MustCompile(`^(.*/(?:mmcblk\d+|nvme\d+n\d+))p\d+$`)
	pDisk = regexp.MustCompile(`/(?:mmcblk\d+|nvme\d+n\d+)$`)
)
