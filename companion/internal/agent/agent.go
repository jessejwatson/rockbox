// SPDX-License-Identifier: GPL-2.0-or-later

// Package agent watches mount roots and syncs managed cards when they appear.
package agent

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
)

// Agent polls for cards.
type Agent struct {
	Roots    func() []string
	Interval time.Duration // default 3s
	Settle   time.Duration // default 2s
	// Sync runs one sync for a mount. It is called at most once per insertion.
	Sync func(ctx context.Context, mount string)
	Log  *slog.Logger
}

// Run polls until ctx is done.
func (a *Agent) Run(ctx context.Context) error {
	if a.Interval == 0 {
		a.Interval = 3 * time.Second
	}
	if a.Settle == 0 {
		a.Settle = 2 * time.Second
	}
	if a.Log == nil {
		a.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	present := map[string]bool{}
	t := time.NewTicker(a.Interval)
	defer t.Stop()
	for {
		seen := map[string]bool{}
		for _, c := range device.Detect(a.Roots()) {
			if !c.Managed {
				continue
			}
			seen[c.Mount] = true
			if present[c.Mount] {
				continue
			}
			present[c.Mount] = true
			a.Log.Info("card detected", "mount", c.Mount)
			go a.handle(ctx, c.Mount)
		}
		for m := range present {
			if !seen[m] {
				a.Log.Info("card removed", "mount", m)
				delete(present, m)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (a *Agent) handle(ctx context.Context, mount string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(a.Settle):
	}
	if _, err := os.Stat(config.DevicePath(mount)); err != nil {
		return // removed while settling
	}
	a.Sync(ctx, mount)
}

// PIDPath is where the running agent records its pid.
func PIDPath() string { return filepath.Join(config.LogDir(), "agent.pid") }

// WritePID records this process as the agent.
func WritePID() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(PIDPath()), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(PIDPath(), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		return nil, err
	}
	return func() { os.Remove(PIDPath()) }, nil
}

// Running reports whether an agent process is alive.
func Running() bool {
	b, err := os.ReadFile(PIDPath())
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}
