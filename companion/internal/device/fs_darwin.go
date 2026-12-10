// SPDX-License-Identifier: GPL-2.0-or-later
//go:build darwin

package device

import (
	"errors"
	"syscall"
)

func cstr(b []int8) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		out = append(out, byte(c))
	}
	return string(out)
}

// FSType returns the filesystem type (msdos, exfat, ntfs, apfs...).
func FSType(path string) (string, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return "", err
	}
	return cstr(s.Fstypename[:]), nil
}

func mountDevice(path string) (string, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return "", err
	}
	if d := cstr(s.Mntfromname[:]); d != "" {
		return d, nil
	}
	return "", errors.New("unknown device")
}

// FreeSpace returns bytes available to the user.
func FreeSpace(path string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, err
	}
	return s.Bavail * uint64(s.Bsize), nil
}
