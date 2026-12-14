// SPDX-License-Identifier: GPL-2.0-or-later

package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// B1-T20: after `brew upgrade`, the agent notices on its own that another
// version is installed and exits cleanly, between syncs, so that brew
// services (launchd's KeepAlive, systemd's Restart=always) starts the new
// one. Before this, only a newer `quaver` client restarted it, so an agent
// that synced on plug-in kept running the old code.

// ErrUpgraded is Run's error when the agent stopped because another
// version is installed: exit cleanly, the service manager starts it.
var ErrUpgraded = errors.New("another version of quaver is installed")

// DefaultUpgradeEvery is how often an idle agent checks for an upgrade.
// It also checks before each sync.
var DefaultUpgradeEvery = 5 * time.Minute

// Installed is the executable the service manager starts: its version is
// compared with the running one.
type Installed struct {
	// Path is the executable as launched (brew services:
	// $(brew --prefix)/opt/<formula>/bin/quaver, a symlink into the
	// current keg, which brew upgrade moves).
	Path string
	// Version is the running agent's version.
	Version string
	// VersionOf reads an executable's version (default: runs `PATH
	// version`). A variable for tests.
	VersionOf func(ctx context.Context, path string) (string, error)

	base   os.FileInfo // the file Path led to when last checked
	failed string      // the last problem logged, so it's logged once
}

// LaunchPath is the path this process was started from, as launched (not
// resolved, so a Homebrew opt symlink stays one): os.Args[0] when it's
// absolute, else the executable's path.
func LaunchPath() string {
	if len(os.Args) > 0 && filepath.IsAbs(os.Args[0]) {
		return os.Args[0]
	}
	p, _ := os.Executable()
	return p
}

// NewInstalled watches the executable at path, which runs version now.
func NewInstalled(path, version string) *Installed {
	return &Installed{Path: path, Version: version}
}

// Changed returns the installed version if it isn't the running one. It
// runs the executable at the first check, then only when the file at Path
// is another file than at the last check (a new keg, a new build), so a
// check is mostly a stat. (The first check reads the version, not just the
// file: an upgrade can land between the start and the first look.)
func (in *Installed) Changed(ctx context.Context, log *slog.Logger) (string, bool) {
	fi, err := os.Stat(in.Path)
	if err != nil {
		in.problem(log, "can't check for an upgrade: the installed quaver is missing", err)
		return "", false
	}
	if in.base != nil && os.SameFile(fi, in.base) && fi.ModTime().Equal(in.base.ModTime()) && fi.Size() == in.base.Size() {
		return "", false
	}
	versionOf := in.VersionOf
	if versionOf == nil {
		versionOf = runVersion
	}
	v, err := versionOf(ctx, in.Path)
	if err != nil {
		// maybe still being written: try again at the next check
		in.problem(log, "can't check for an upgrade: the installed quaver doesn't say its version", err)
		return "", false
	}
	in.base, in.failed = fi, ""
	if v == in.Version {
		return "", false
	}
	return v, true
}

func (in *Installed) problem(log *slog.Logger, msg string, err error) {
	if s := msg + err.Error(); s != in.failed {
		in.failed = s
		log.Warn(msg, "path", in.Path, "err", err)
	}
}

// runVersion runs `path version` and reads "quaver <version> (channel …)".
func runVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return "", err
	}
	return ParseVersion(string(out))
}

// ParseVersion reads the version from `quaver version`'s first line.
func ParseVersion(out string) (string, error) {
	line, _, _ := strings.Cut(out, "\n")
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "quaver" {
		return "", errors.New("unexpected output: " + strings.TrimSpace(line))
	}
	return f[1], nil
}
