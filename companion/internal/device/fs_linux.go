// SPDX-License-Identifier: GPL-2.0-or-later
//go:build linux

package device

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// mountEntry finds the /proc/mounts entry with the longest prefix of path.
func mountEntry(path string) (dev, fstype string, err error) {
	path, _ = filepath.Abs(path)
	if p, e := filepath.EvalSymlinks(path); e == nil {
		path = p
	}
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	best := -1
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) < 3 {
			continue
		}
		mp := strings.ReplaceAll(fl[1], `\040`, " ")
		if (path == mp || strings.HasPrefix(path, strings.TrimRight(mp, "/")+"/")) && len(mp) > best {
			best, dev, fstype = len(mp), fl[0], fl[2]
		}
	}
	if best < 0 {
		return "", "", fmt.Errorf("no mount for %s", path)
	}
	return dev, fstype, nil
}

// FSType returns the filesystem type of the mount containing path.
func FSType(path string) (string, error) {
	_, t, err := mountEntry(path)
	return t, err
}

func mountDevice(path string) (string, error) {
	d, _, err := mountEntry(path)
	return d, err
}

// FreeSpace returns bytes available to the user.
func FreeSpace(path string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, err
	}
	return s.Bavail * uint64(s.Bsize), nil
}
