// SPDX-License-Identifier: GPL-2.0-or-later

// Package agent watches mount roots and syncs managed cards when they appear.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// PIDPath is where the running agent records its pid (just the number, as
// every version has).
func PIDPath() string { return filepath.Join(config.LogDir(), "agent.pid") }

// InfoPath is where the running agent records its version (since B1-T09).
func InfoPath() string { return filepath.Join(config.LogDir(), "agent.json") }

// Info is what the running agent records about itself.
type Info struct {
	PID     int       `json:"pid"`
	Version string    `json:"version"` // "" for an agent from before B1-T09
	Started time.Time `json:"started"`
}

// WritePID records this process as the agent, and its version.
func WritePID(version string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(PIDPath()), 0o755); err != nil {
		return nil, err
	}
	pid := os.Getpid()
	if err := os.WriteFile(PIDPath(), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(Info{PID: pid, Version: version, Started: time.Now()})
	if err := config.WriteAtomic(InfoPath(), b, 0o644); err != nil {
		return nil, err
	}
	return func() {
		// only our own records: a newer agent may have replaced them
		if i := Read(); i != nil && i.PID == pid {
			os.Remove(PIDPath())
			os.Remove(InfoPath())
		}
	}, nil
}

// Read returns the running agent, or nil if none is alive. An agent from
// before B1-T09 has no version.
func Read() *Info {
	b, err := os.ReadFile(PIDPath())
	if err != nil {
		return nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || !alive(pid) {
		return nil
	}
	i := &Info{PID: pid}
	var j Info
	if b, err := os.ReadFile(InfoPath()); err == nil && json.Unmarshal(b, &j) == nil && j.PID == pid {
		i = &j
	}
	return i
}

// Running reports whether an agent process is alive.
func Running() bool { return Read() != nil }

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Restart asks a running agent to exit (SIGTERM: its sync stops cleanly,
// progress saved), so that its service manager (brew services: launchd's
// KeepAlive) starts the installed version. It waits up to wait for a new
// agent and returns it; nil if none came back (not run as a service).
func Restart(old *Info, wait time.Duration) (*Info, error) {
	if err := syscall.Kill(old.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return nil, fmt.Errorf("stop the agent (pid %d): %w", old.PID, err)
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if i := Read(); i != nil && i.PID != old.PID {
			return i, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, nil
}
