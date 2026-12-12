// SPDX-License-Identifier: GPL-2.0-or-later
package control

import "syscall"

// syscallUmask sets the umask, so the socket is created user-only.
func syscallUmask(mask int) int { return syscall.Umask(mask) }
