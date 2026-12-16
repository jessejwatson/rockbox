// SPDX-License-Identifier: GPL-2.0-or-later

package device

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// B1-T70: the agent isn't the only one to mount the card on a Linux server.
// Someone following the install steps runs the terminal UI (or quaver sync)
// before the agent is installed, plugs in the player, and nothing mounts it.
// So the terminal UI and the commands that look for cards mount it too,
// with the same Mounter, unless the agent is running: it does it then,
// and two mounters would only race. (They can anyway, around the agent's
// start: a mount that finds the card AlreadyMounted uses it where it is.)
//
// When no card is found, Disks says what was seen and why each wasn't
// used, and NoCards turns that into the fix: install udisks2, add the
// polkit rule, label a blank card, or (only for a card mounted where
// quaver doesn't look) watch_paths.

// Why a disk isn't a card here (Disk.Why).
const (
	WhyNoUdisks      = "udisksctl not found" // ErrNoUdisks
	WhyNotAuthorized = "not authorized"      // polkit refused the mount
	WhyNotQuaver     = "not a Quaver card"   // mounted to look: no .rockbox/ or .quaver/
	WhyEjected       = "ejected"             // unmounted since: not mounted again until replugged
	WhyNotFAT        = "not FAT"
	WhyNoFS          = "no filesystem"
	WhyNotTried      = "not mounted" // nothing tried: auto-mount off, or the agent mounts
)

// Disk is a USB or removable disk's filesystem, and why it isn't a card
// here: one of the Why constants, or what udisks said when a mount failed.
// Why is "" when it's mounted (Mount).
type Disk struct {
	BlockDev
	Why string
}

// Disks lists the filesystems on USB and removable disks plugged in, with
// why each isn't mounted. Without a Scan before it, those that could be
// mounted are WhyNotTried (or WhyNoUdisks when there's no udisksctl).
func (m *Mounter) Disks() ([]Disk, error) {
	blocks, err := m.Sys.Blocks()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Disk
	for _, b := range blocks {
		if b.USBID == "" && !b.Removable && !b.Player() {
			continue
		}
		d := Disk{BlockDev: b}
		s, skip := m.skip[b.Dev]
		switch {
		case b.Mount != "":
		case skip:
			d.Why = s.why
		case b.mountable():
			d.Why = WhyNotTried
			if m.Run == nil {
				if _, err := exec.LookPath("udisksctl"); err != nil {
					d.Why = WhyNoUdisks
				}
			}
		case b.FSType == "":
			d.Why = WhyNoFS
		default:
			d.Why = WhyNotFAT
		}
		out = append(out, d)
	}
	return out, nil
}

// LocalMount is auto-mount in a terminal UI or command (B1-T70).
type LocalMount struct {
	M *Mounter
	// On: Linux, with agent.auto_mount on.
	On bool
	// Agent reports whether the agent is running: it mounts the cards then.
	Agent func() bool
	// AutoMountOff: on Linux, auto_mount is off (said when a disk isn't
	// mounted).
	AutoMountOff bool
}

// NewLocalMount is auto-mount on this computer: on Linux with autoMount
// (agent.auto_mount), when the agent isn't running. QUAVER_SYS_ROOT puts
// /sys, /run/udev and /proc/mounts under a folder, as for the agent.
func NewLocalMount(goos string, autoMount bool, agent func() bool) *LocalMount {
	l := &LocalMount{M: &Mounter{Sys: Sys{Root: os.Getenv("QUAVER_SYS_ROOT")}}, Agent: agent}
	if goos == "linux" {
		l.On, l.AutoMountOff = autoMount, !autoMount
	} else {
		l.M = nil
	}
	return l
}

// Mounts reports whether this process mounts cards: auto-mount is on and
// the agent isn't running.
func (l *LocalMount) Mounts() bool {
	return l != nil && l.On && l.M != nil && (l.Agent == nil || !l.Agent())
}

// Scan mounts the cards plugged in that nothing mounted, if Mounts.
func (l *LocalMount) Scan(ctx context.Context) {
	if l.Mounts() {
		l.M.Scan(ctx)
	}
}

// Roots are where the cards this process mounted are.
func (l *LocalMount) Roots() []string {
	if l == nil || l.M == nil {
		return nil
	}
	return l.M.Roots()
}

// NoCards is the message when no card is found: what was seen and how to
// fix it.
func (l *LocalMount) NoCards(roots []string) string {
	if l == nil || l.M == nil { // not Linux: the system mounts it
		return "No cards found. Plug in your player (with USB mode on) or put the card in a reader."
	}
	disks, err := l.M.Disks()
	if err != nil || len(disks) == 0 {
		return "No cards found, and no USB disk is plugged in. Plug in your player and turn on USB mode on it, " +
			"or put the card in a reader (lsblk lists it once it's seen)."
	}
	lines := []string{"No cards found. USB disks seen:"}
	for _, d := range disks {
		lines = append(lines, "  "+l.Line(d, roots))
	}
	return strings.Join(lines, "\n")
}

// Line says what a disk is and why it isn't a card here, with the fix.
func (l *LocalMount) Line(d Disk, roots []string) string {
	what := d.Dev
	var about []string
	if d.Label != "" {
		about = append(about, d.Label)
	}
	if d.USBID == PlayerUSBID {
		about = append(about, "the player")
	}
	if len(about) > 0 {
		what += " (" + strings.Join(about, ", ") + ")"
	}
	switch d.Why {
	case "":
		watched := false
		for _, r := range roots {
			if filepath.Clean(r) == filepath.Dir(d.Mount) {
				watched = true
			}
		}
		c := Inspect(d.Mount)
		switch {
		case !fat(d.FSType):
			return fmt.Sprintf("%s: %s, mounted at %s: not a card (Rockbox needs FAT32)", what, d.FSType, d.Mount)
		case !watched:
			return fmt.Sprintf("%s: mounted at %s, where quaver doesn't look. If it's the player's card, add %s to "+
				"watch_paths under agent: in ~/.config/quaver/config.yaml", what, d.Mount, filepath.Dir(d.Mount))
		case c.Managed || c.HasRockbox:
			return fmt.Sprintf("%s: a Quaver card, mounted at %s", what, d.Mount)
		}
		return fmt.Sprintf("%s: mounted at %s, without Quaver on it (no .rockbox/ or .quaver/). If it's the "+
			"player's card: quaver install %s", what, d.Mount, d.Mount)
	case WhyNoUdisks:
		return fmt.Sprintf("%s: not mounted: udisksctl isn't installed. Install it: %s", what, UdisksInstall)
	case WhyNotAuthorized:
		return fmt.Sprintf("%s: not mounted: udisks refused (polkit lets only a desktop's user mount). Allow it "+
			"for this user:\n    %s", what, PolkitInstall)
	case WhyNotQuaver:
		return fmt.Sprintf("%s: mounted to look, but it has no .rockbox/ or .quaver/, so it was unmounted again. "+
			"For a new card, label it QUAVER (sudo fatlabel %s QUAVER), then unplug it and plug it in again", what, d.Dev)
	case WhyEjected:
		return fmt.Sprintf("%s: ejected; unplug it and plug it in again", what)
	case WhyNotFAT:
		return fmt.Sprintf("%s: %s, not FAT32: Rockbox needs FAT32 (INSTALL.md, 1. Card)", what, d.FSType)
	case WhyNoFS:
		return fmt.Sprintf("%s: no filesystem udev knows of (a blank card?): format it FAT32 (INSTALL.md, 1. Card)", what)
	case WhyNotTried:
		switch {
		case l.AutoMountOff:
			return fmt.Sprintf("%s: not mounted, and auto_mount is off: mount it (udisksctl mount -b %s), "+
				"or turn on auto_mount under agent: in ~/.config/quaver/config.yaml", what, d.Dev)
		case l.On:
			return fmt.Sprintf("%s: not mounted yet. The agent mounts it; if it doesn't, its log says why "+
				"(quaver agent status)", what)
		}
		return fmt.Sprintf("%s: not mounted", what)
	}
	return fmt.Sprintf("%s: couldn't be mounted: %s", what, d.Why)
}
