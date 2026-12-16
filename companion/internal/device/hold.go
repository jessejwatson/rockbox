// SPDX-License-Identifier: GPL-2.0-or-later

package device

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// DB-T07: a card held for a scheduled briefing is unmounted (written,
// flushed, safe to unplug) but not ejected, so it can be mounted again at
// the time without being plugged in again: the firmware takes an eject
// (SCSI START STOP UNIT) but not a load. Unmount and MountAgain do that.

// Unmount unmounts a card without ejecting it and returns its device
// (/dev/sdb1, /dev/disk4s1), for MountAgain.
func Unmount(mount string) (string, error) {
	return (&ejecter{goos: runtime.GOOS, run: runCmd, lookPath: exec.LookPath, mountDevice: mountDevice}).unmount(mount)
}

// MountAgain mounts a device Unmount left, and returns where.
func MountAgain(dev string) (string, error) {
	return (&ejecter{goos: runtime.GOOS, run: runCmd, lookPath: exec.LookPath, mountDevice: mountDevice}).mountAgain(dev)
}

func (e *ejecter) unmount(mount string) (string, error) {
	dev, err := e.mountDevice(mount)
	if err != nil {
		return "", err
	}
	if e.goos == "darwin" {
		// the volume only: the disk stays attached (diskutil eject would
		// eject it)
		return dev, e.cmd("diskutil", "unmount", mount)
	}
	if _, err := e.lookPath("udisksctl"); err != nil {
		return "", fmt.Errorf("%w: it can't be mounted again without udisks", ErrNoUdisks)
	}
	return dev, e.cmd("udisksctl", "unmount", "-b", dev, "--no-user-interaction")
}

func (e *ejecter) mountAgain(dev string) (string, error) {
	if e.goos == "darwin" {
		if err := e.cmd("diskutil", "mount", dev); err != nil {
			return "", err
		}
		out, err := e.run("diskutil", "info", dev)
		if err != nil {
			return "", fmt.Errorf("diskutil info: %v", err)
		}
		for _, l := range strings.Split(string(out), "\n") {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "Mount Point" {
				if v = strings.TrimSpace(v); filepath.IsAbs(v) {
					return v, nil
				}
			}
		}
		return "", fmt.Errorf("%s mounted, but where?", dev)
	}
	out, err := e.run("udisksctl", "mount", "-b", dev, "--no-user-interaction")
	text := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("udisksctl mount: %v: %s", err, text)
	}
	// "Mounted /dev/sdb1 at /media/me/QUAVER" (some versions end with ".")
	_, mp, ok := strings.Cut(text, " at ")
	mp = strings.TrimSuffix(strings.TrimSpace(mp), ".")
	if !ok || !filepath.IsAbs(mp) {
		return "", errors.New("mount point unknown: " + text)
	}
	return mp, nil
}
