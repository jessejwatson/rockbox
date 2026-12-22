// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"syscall"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
)

// B1-T22: a CLI command ends with "quaver X is available: brew upgrade
// quaver" (stderr) when the cached check found a newer release. Commands
// only read the cache; a stale one is refreshed by a detached quaver
// update-check, so no command waits for the network. Never in the agent
// (it restarts itself after an upgrade, B1-T20); it notifies once per
// version instead.

// selfCheck is this build's check, or nil when it's off.
func selfCheck() *firmware.SelfCheck {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return firmware.NewSelfCheck(cfg, Version, serviceName())
}

// startUpdateCheck is the check for a CLI command, nil for none, and
// starts a background refresh when the cache is stale.
func startUpdateCheck(cmd string) *firmware.SelfCheck {
	switch cmd {
	case "agent", "update-check", "": // the TUI checks by itself
		return nil
	}
	c := selfCheck()
	refreshInBackground(c)
	return c
}

// refreshInBackground starts a detached quaver update-check if the cache
// is stale. The claim stops other commands meanwhile starting one too.
func refreshInBackground(c *firmware.SelfCheck) {
	if c == nil || !c.Stale() {
		return
	}
	c.Claim()
	if err := spawnRefresh(); err != nil {
		return // the next command after SelfRetryEvery tries again
	}
}

// spawnRefresh starts quaver update-check, detached: its own process
// group (Ctrl-C on the command doesn't stop it), no output. A variable
// for tests.
var spawnRefresh = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "update-check")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// updateCheckCmd is quaver update-check: ask the feed now and cache the
// answer (what refreshInBackground runs). It prints the notice, or why
// there's none.
func updateCheckCmd(w io.Writer) error {
	c := selfCheck()
	if c == nil {
		fmt.Fprintln(w, "The update check is off (a dev build, "+firmware.NoUpdateCheckEnv+", or update_check: false).")
		return nil
	}
	n, err := c.Refresh(context.Background())
	switch {
	case err != nil:
		return fmt.Errorf("checking for a newer quaver: %w", err)
	case n != "":
		fmt.Fprintln(w, n)
	default:
		fmt.Fprintf(w, "quaver %s is up to date (%s channel).\n", Version, config.BuildChannel())
	}
	return nil
}

// printUpdateNotice ends a CLI command with the notice, on a terminal only
// (not in scripts or logs).
func printUpdateNotice(w io.Writer, c *firmware.SelfCheck, terminal bool) {
	if !terminal {
		return
	}
	if n := c.Notice(); n != "" {
		fmt.Fprintln(w, n)
	}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// agentUpdateNotices tells once per version, by notification, that a newer
// quaver is available (the agent never prints the notice). It checks a
// minute after the start, then hourly plus up to agentJitter (the feed
// itself at most daily, and not before a rate limit's reset: BRA-T12), so
// the computers behind one address don't all ask at once.
func agentUpdateNotices(ctx context.Context, log *slog.Logger, notify func(title, msg string)) {
	t := time.NewTimer(agentUpdateFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		agentUpdateOnce(ctx, log, notify)
		t.Reset(time.Hour + time.Duration(rand.Int64N(int64(agentJitter))))
	}
}

// agentUpdateFirst is the wait before the agent's first check (for tests).
var agentUpdateFirst = time.Minute

// agentJitter is the most added to the hour between the agent's checks.
const agentJitter = 15 * time.Minute

func agentUpdateOnce(ctx context.Context, log *slog.Logger, notify func(title, msg string)) {
	c := selfCheck()
	if c == nil {
		return
	}
	if c.Stale() {
		if _, err := c.Refresh(ctx); err != nil {
			log.Debug("update check failed", "err", err)
			return
		}
	}
	n := c.NotifyOnce()
	if n == "" {
		return
	}
	log.Info("a newer quaver is available", "notice", n)
	if cfg, err := config.Load(); err == nil && cfg.Agent.Notify {
		notify("Quaver update available", n)
	}
}
