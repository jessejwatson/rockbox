// SPDX-License-Identifier: GPL-2.0-or-later

package device

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	gosync "sync"
)

// B1-T55: on a Linux computer without a desktop (a headless server), nothing
// mounts the player when it's plugged in: it's only a block device. The
// agent finds it and mounts it with udisks (udisksctl), as a desktop's
// automounter would, under /media/<user> or /run/media/<user> (roots it
// watches anyway). A card a desktop already mounted is left as it is.
//
// The player is its USB id (PlayerUSBID), or a FAT volume labelled QUAVER
// (the name `quaver install` and the docs give a card). Any other FAT
// volume on a USB or removable disk is mounted to look, and unmounted
// again unless it has .rockbox/ or .quaver/ (a reader with the player's
// card in it). The block devices are read from sysfs and the udev
// database, which need no root.

// PlayerUSBID is the H2's USB vendor:product in mass storage mode.
const PlayerUSBID = "c502:0023"

// BlockDev is a block device with a filesystem: a partition, or a whole
// disk without a partition table.
type BlockDev struct {
	Name      string // "sdb1"
	Dev       string // "/dev/sdb1"
	Disk      string // the whole disk: "sdb"
	FSType    string // from udev: "vfat"; "" not known
	Label     string
	UUID      string
	USBID     string // vendor:product of the USB device it's on, "" if none
	Removable bool   // the disk's removable flag
	Mount     string // where it's mounted, "" if not
	// Seq is the disk's sequence number (diskseq, Linux 5.15+): another
	// each time a disk is plugged in, so a card unplugged and plugged in
	// again between two looks is told from one that stayed. "" if not known.
	Seq string
}

// Sys is where block devices are read from: sysfs, the udev database and
// /proc/mounts under Root ("" is /; tests use a folder).
type Sys struct{ Root string }

func (s Sys) path(p string) string { return filepath.Join(or(s.Root, "/"), p) }

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Blocks lists the block devices with a filesystem (or that could have
// one: a partition, a disk without partitions), with what udev knows of
// them and where they're mounted.
func (s Sys) Blocks() ([]BlockDev, error) {
	cls := s.path("/sys/class/block")
	ents, err := os.ReadDir(cls)
	if err != nil {
		return nil, err
	}
	mounts := s.mounts()
	hasParts := map[string]bool{}
	var out []BlockDev
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "zram") ||
			strings.HasPrefix(name, "dm-") || strings.HasPrefix(name, "md") {
			continue
		}
		dir, err := filepath.EvalSymlinks(filepath.Join(cls, name))
		if err != nil {
			continue
		}
		b := BlockDev{Name: name, Dev: "/dev/" + name, Disk: name}
		if _, err := os.Stat(filepath.Join(dir, "partition")); err == nil {
			b.Disk = filepath.Base(filepath.Dir(dir))
			hasParts[b.Disk] = true
		}
		b.Removable = readTrim(filepath.Join(cls, b.Disk, "removable")) == "1"
		b.Seq = readTrim(filepath.Join(cls, b.Disk, "diskseq"))
		b.USBID = usbID(dir)
		if devno := readTrim(filepath.Join(dir, "dev")); devno != "" {
			u := udevProps(s.path("/run/udev/data/b" + devno))
			b.FSType, b.Label, b.UUID = u["ID_FS_TYPE"], u["ID_FS_LABEL"], u["ID_FS_UUID"]
		}
		b.Mount = mounts[b.Dev]
		out = append(out, b)
	}
	// a disk with partitions has its filesystems on them
	kept := out[:0]
	for _, b := range out {
		if b.Name == b.Disk && hasParts[b.Name] {
			continue
		}
		kept = append(kept, b)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Name < kept[j].Name })
	return kept, nil
}

// usbID is the vendor:product of the USB device above a block device's
// sysfs folder, if it's on one.
func usbID(dir string) string {
	for d := dir; d != "/" && d != "." && strings.Contains(d, "/devices/"); d = filepath.Dir(d) {
		v, p := readTrim(filepath.Join(d, "idVendor")), readTrim(filepath.Join(d, "idProduct"))
		if v != "" && p != "" {
			return strings.ToLower(v + ":" + p)
		}
	}
	return ""
}

// udevProps reads the E: lines of a udev database entry.
func udevProps(p string) map[string]string {
	m := map[string]string{}
	f, err := os.Open(p)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimPrefix(sc.Text(), "E:"), "="); ok && strings.HasPrefix(sc.Text(), "E:") {
			m[k] = v
		}
	}
	return m
}

// mounts maps mounted devices to their (first) mount point.
func (s Sys) mounts() map[string]string {
	m := map[string]string{}
	f, err := os.Open(s.path("/proc/mounts"))
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) < 2 || !strings.HasPrefix(fl[0], "/dev/") {
			continue
		}
		dev := fl[0]
		// /dev/disk/by-uuid/… → /dev/sdb1
		if r, err := filepath.EvalSymlinks(s.path(dev)); err == nil {
			if rel, err := filepath.Rel(s.path("/dev"), r); err == nil && !strings.HasPrefix(rel, "..") {
				dev = "/dev/" + rel
			}
		}
		if _, ok := m[dev]; !ok {
			m[dev] = strings.ReplaceAll(fl[1], `\040`, " ")
		}
	}
	return m
}

// fat reports whether a filesystem type is FAT ("" unknown: maybe).
func fat(t string) bool { return t == "" || t == "vfat" || t == "msdos" || t == "fat" }

// Player reports whether b is the player, or a card labelled as Quaver's.
func (b BlockDev) Player() bool {
	return b.USBID == PlayerUSBID || strings.EqualFold(b.Label, "QUAVER") && fat(b.FSType)
}

// mountable reports whether the agent mounts b: the player, or a FAT
// volume on a USB or removable disk (to look for a card on it).
func (b BlockDev) mountable() bool {
	switch {
	case b.Mount != "":
		return false
	case b.Player():
		return true
	}
	return b.FSType != "" && fat(b.FSType) && (b.USBID != "" || b.Removable)
}

// Mounter mounts the player's card when it's plugged in (Scan, from the
// agent's poll) and says where (Roots).
type Mounter struct {
	Sys Sys
	// Run runs a command and returns its combined output (exec by default).
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	Log *slog.Logger

	mu      gosync.Mutex
	mounted map[string]string  // dev → mount point, mounted by Scan
	skip    map[string]skipped // devices not mounted, until they're unplugged
	warned  map[string]bool
}

// skipped is a device Scan doesn't mount, and why, until it's unplugged.
type skipped struct{ why, seq string }

// ErrNoUdisks is udisksctl missing.
var ErrNoUdisks = errors.New("udisksctl not found")

// errNotAuthorized is polkit refusing a mount.
var errNotAuthorized = errors.New("not authorized")

// noUdisks reports whether err is udisksctl missing (a Run of tests can
// return exec's error).
func noUdisks(err error) bool { return errors.Is(err, ErrNoUdisks) || errors.Is(err, exec.ErrNotFound) }

// PolkitInstall installs the polkit rule for this user, from GitHub: it
// works without a checkout (brew install) (B1-T70).
const PolkitInstall = `curl -fsSL https://raw.githubusercontent.com/jessejwatson/rockbox/quaver-beta/packaging/linux/50-quaver.rules | ` +
	`sed "s/@USER@/$USER/" | sudo tee /etc/polkit-1/rules.d/50-quaver.rules`

// UdisksInstall installs udisks.
const UdisksInstall = "sudo apt install udisks2 (Fedora: sudo dnf install udisks2)"

// Polkit note: what to do when udisks refuses a mount from a session that
// isn't a desktop's.
const PolkitNote = "udisks only lets a desktop's user mount without a password. On a server, allow it for this " +
	"user with the polkit rule (INSTALL.md, Linux server): " + PolkitInstall + " (or mount the card with the udev rule there)"

func (m *Mounter) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if m.Run != nil {
		return m.Run(ctx, name, args...)
	}
	if _, err := exec.LookPath(name); err != nil {
		return nil, ErrNoUdisks
	}
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (m *Mounter) log() *slog.Logger {
	if m.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return m.Log
}

// warnOnce logs a problem once per kind (not at every poll).
func (m *Mounter) warnOnce(kind, msg string, args ...any) {
	if m.warned[kind] {
		return
	}
	m.warned[kind] = true
	m.log().Warn(msg, args...)
}

// Scan mounts the cards plugged in and not mounted yet, and returns the
// mount points of the cards it mounted (this time or before) that are
// still there.
func (m *Mounter) Scan(ctx context.Context) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mounted == nil {
		m.mounted, m.skip, m.warned = map[string]string{}, map[string]skipped{}, map[string]bool{}
	}
	blocks, err := m.Sys.Blocks()
	if err != nil {
		m.warnOnce("sysfs", "auto-mount: can't list block devices", "err", err)
		return nil
	}
	here := map[string]BlockDev{}
	for _, b := range blocks {
		here[b.Dev] = b
	}
	for dev, mp := range m.mounted { // unplugged or unmounted (ejected) since
		b, ok := here[dev]
		switch {
		case !ok:
			m.log().Info("auto-mount: card unplugged", "dev", dev, "mount", mp)
		case b.Mount == "":
			// ejected but still there (a reader that doesn't power
			// off): not mounted again until it's plugged in again
			m.log().Info("auto-mount: card ejected; mounted again when it's plugged in again", "dev", dev, "mount", mp)
			m.skip[dev] = skipped{WhyEjected, b.Seq}
		default:
			continue
		}
		delete(m.mounted, dev)
	}
	for dev, s := range m.skip {
		if b, ok := here[dev]; !ok || b.Seq != s.seq {
			delete(m.skip, dev) // looked at again when it's plugged in again
		}
	}
	for _, b := range blocks {
		if _, skip := m.skip[b.Dev]; skip || !b.mountable() {
			continue
		}
		mp, err := m.mount(ctx, b)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			m.skip[b.Dev] = skipped{err.Error(), b.Seq}
			continue
		}
		if !b.Player() {
			c := Inspect(mp)
			_, qerr := os.Stat(filepath.Join(mp, ".quaver"))
			if !c.Managed && !c.HasRockbox && qerr != nil {
				m.log().Info("auto-mount: not a Quaver card; unmounted", "dev", b.Dev, "label", b.Label)
				// NotMounted: another quaver (the agent, a terminal UI)
				// looked at it at the same time and unmounted it first
				if out, err := m.run(ctx, "udisksctl", "unmount", "-b", b.Dev, "--no-user-interaction"); err != nil &&
					!strings.Contains(string(out), "NotMounted") {
					m.log().Warn("auto-mount: unmount failed", "dev", b.Dev, "err", err, "output", strings.TrimSpace(string(out)))
				}
				m.skip[b.Dev] = skipped{WhyNotQuaver, b.Seq}
				continue
			}
		}
		m.mounted[b.Dev] = mp
	}
	var out []string
	for _, mp := range m.mounted {
		out = append(out, mp)
	}
	sort.Strings(out)
	return out
}

// mount mounts b with udisks and returns where.
func (m *Mounter) mount(ctx context.Context, b BlockDev) (string, error) {
	out, err := m.run(ctx, "udisksctl", "mount", "-b", b.Dev, "--no-user-interaction")
	text := strings.TrimSpace(string(out))
	switch {
	case noUdisks(err):
		m.warnOnce("udisks", "auto-mount: udisksctl not found, so the card isn't mounted. Install udisks2 "+
			"("+UdisksInstall+"), or mount it with the udev rule in INSTALL.md (Linux server)",
			"dev", b.Dev)
		return "", ErrNoUdisks
	case err != nil && strings.Contains(text, "AlreadyMounted"):
		// another quaver (the agent, a terminal UI) mounted it between
		// our look and this mount (B1-T70): use it where it is
		if mp := m.Sys.mounts()[b.Dev]; mp != "" {
			m.log().Info("auto-mount: already mounted", "dev", b.Dev, "mount", mp)
			return mp, nil
		}
		return "", errors.New(text)
	case err != nil && (strings.Contains(text, "NotAuthorized") || strings.Contains(text, "Not authorized")):
		m.warnOnce("polkit", "auto-mount: udisks refused to mount the card. "+PolkitNote, "dev", b.Dev, "output", text)
		return "", errNotAuthorized
	case err != nil:
		m.log().Warn("auto-mount: mount failed", "dev", b.Dev, "err", err, "output", text)
		return "", errors.New(text)
	}
	// "Mounted /dev/sdb1 at /media/me/QUAVER" (some versions end with ".")
	_, mp, ok := strings.Cut(text, " at ")
	mp = strings.TrimSuffix(strings.TrimSpace(mp), ".")
	if !ok || !filepath.IsAbs(mp) {
		if mp = m.Sys.mounts()[b.Dev]; mp == "" {
			m.log().Warn("auto-mount: mounted, but where?", "dev", b.Dev, "output", text)
			return "", errors.New("mount point unknown: " + text)
		}
	}
	m.log().Info("auto-mount: mounted", "dev", b.Dev, "mount", mp, "label", b.Label, "usb", b.USBID, "player", b.Player())
	return mp, nil
}

// Roots are the folders the cards it mounted are in, for the agent to
// watch with the usual ones (udisks mounts under /media/<user> or
// /run/media/<user>, which it watches anyway).
func (m *Mounter) Roots() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, mp := range m.mounted {
		if d := filepath.Dir(mp); !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}
