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
	"sort"
	"strconv"
	"strings"
	gosync "sync"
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
	// Sync runs one sync for a mount, once per insertion. It returns
	// backoff when the sync ended with a server or connection problem
	// (sync.Cause.Backoff): the agent then syncs that card again only after
	// the next Backoff wait, while it stays plugged in (or when it's
	// plugged in again after that), instead of straight away.
	Sync func(ctx context.Context, mount string) (backoff bool)
	Log  *slog.Logger
	// Backoff are the waits after 1, 2, 3, ... failed syncs in a row
	// (the last repeats). Default DefaultBackoff.
	Backoff []time.Duration
	Now     func() time.Time
	// Upgrade, if set, is the installed executable (B1-T20): when another
	// version is installed, the agent starts no more syncs, and once none
	// is running (its own, or Busy) Run returns ErrUpgraded, so the
	// service manager starts the new one.
	Upgrade *Installed
	// UpgradeEvery is how often it checks while idle; it also checks
	// before each sync. Default DefaultUpgradeEvery.
	UpgradeEvery time.Duration
	// Busy reports syncs this process runs that the agent didn't start
	// (the control socket's, for a terminal UI or quaver sync).
	Busy func() bool
	// Podcasts, if set, is the podcast cache check (B1-T42:
	// sync.PodcastCacheCheck.Run), given the Quaver cards plugged in. It
	// runs at the start and every PodcastEvery (default
	// DefaultPodcastEvery), one at a time, alongside any sync.
	Podcasts     func(ctx context.Context, mounts []string)
	PodcastEvery time.Duration
	// Seen, if set, is told when a managed card is plugged in (present)
	// or unplugged (B1-T54: the list of cards, known.Registry), before
	// the card's sync.
	Seen func(mount string, present bool)
	// Mount, if set, mounts the cards plugged in that nothing mounted
	// (B1-T55: device.Mounter.Scan on a Linux server), before each look
	// for cards.
	Mount func(ctx context.Context)
	// Scheduled, if set, is the scheduled briefing (DB-T07:
	// briefing.Scheduler.Tick), given the Quaver cards plugged in and idle
	// (synced since they were plugged in, no sync running or waiting to
	// retry). It runs every look for cards, one at a time, alongside any
	// sync; it compares the wall clock with the schedule, so a run missed
	// while the computer slept is made when it wakes.
	Scheduled func(ctx context.Context, idle []string)
	// Quiet, if set, reports a card mounted for a scheduled delivery
	// (DB-T07: a card held overnight, mounted again at the time): it isn't
	// synced, but counts as synced for this insertion.
	Quiet func(mount string) bool

	mu    gosync.Mutex
	cards map[string]*card
}

// DefaultPodcastEvery is how often the agent checks the podcast cache.
const DefaultPodcastEvery = time.Hour

// DefaultBackoff is the agent's wait after a sync that failed on the
// server's side or couldn't reach it: 5, 15, then every 60 minutes.
var DefaultBackoff = []time.Duration{5 * time.Minute, 15 * time.Minute, 60 * time.Minute}

// card is what the agent remembers about a card between syncs.
type card struct {
	fails   int       // syncs in a row that ended with a server or connection problem
	next    time.Time // not before then (zero: whenever)
	running bool
	synced  bool // synced since it was plugged in (and not waiting to again)
}

// Waiting returns when the agent syncs a card again after failed syncs,
// and how many failed in a row (zero: it isn't waiting).
func (a *Agent) Waiting(mount string) (time.Time, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.cards[mount]; c != nil {
		return c.next, c.fails
	}
	return time.Time{}, 0
}

// due reports whether a card may sync now, and marks it running if so.
func (a *Agent) due(mount string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.cards[mount]
	if c == nil {
		c = &card{}
		a.cards[mount] = c
	}
	switch {
	case c.running, !c.next.IsZero() && a.Now().Before(c.next):
		return false
	case c.synced && c.next.IsZero(): // once per insertion
		return false
	}
	c.running, c.synced = true, true
	return true
}

// quiet marks a card synced for this insertion without a sync.
func (a *Agent) quiet(mount string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.cards[mount]
	if c == nil {
		c = &card{}
		a.cards[mount] = c
	}
	if !c.running {
		c.synced = true
	}
}

// unmark undoes due for a sync that isn't started after all.
func (a *Agent) unmark(mount string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.cards[mount]; c != nil {
		c.running, c.synced = false, false
	}
}

// syncing reports whether one of the agent's syncs is running.
func (a *Agent) syncing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.cards {
		if c.running {
			return true
		}
	}
	return false
}

// removed forgets that a card was synced (it syncs again when plugged in),
// but not its back-off wait.
func (a *Agent) removed(mount string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.cards[mount]; c != nil {
		c.synced = false
	}
}

// done records a sync's outcome: a back-off wait, or none.
func (a *Agent) done(mount string, backoff bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.cards[mount]
	c.running = false
	if !backoff {
		c.fails, c.next = 0, time.Time{}
		return
	}
	c.fails++
	wait := a.Backoff[min(c.fails, len(a.Backoff))-1]
	c.next = a.Now().Add(wait)
	a.Log.Info("server or connection problem: syncing this card again later", "mount", mount,
		"failed_in_a_row", c.fails, "at", c.next.Format(time.Kitchen), "wait", wait.String())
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
	if len(a.Backoff) == 0 {
		a.Backoff = DefaultBackoff
	}
	if a.Now == nil {
		a.Now = time.Now
	}
	if a.UpgradeEvery == 0 {
		a.UpgradeEvery = DefaultUpgradeEvery
	}
	if a.PodcastEvery == 0 {
		a.PodcastEvery = DefaultPodcastEvery
	}
	nextPodcasts := a.Now() // at the start, then every PodcastEvery
	podcastsDone := make(chan struct{}, 1)
	podcastsRunning := false
	scheduledDone := make(chan struct{}, 1)
	scheduledRunning := false
	upgradeTo := "" // the installed version, once it isn't this one
	nextCheck := a.Now().Add(a.UpgradeEvery)
	checkUpgrade := func() {
		if a.Upgrade == nil || upgradeTo != "" {
			return
		}
		nextCheck = a.Now().Add(a.UpgradeEvery)
		if v, ok := a.Upgrade.Changed(ctx, a.Log); ok {
			upgradeTo = v
			a.Log.Info("upgrade installed: the agent restarts once no sync is running", "running", a.Upgrade.Version,
				"installed", v, "path", a.Upgrade.Path)
		}
	}
	a.mu.Lock()
	if a.cards == nil {
		a.cards = map[string]*card{}
	}
	a.mu.Unlock()
	present := map[string]bool{}
	t := time.NewTicker(a.Interval)
	defer t.Stop()
	for {
		if !a.Now().Before(nextCheck) {
			checkUpgrade()
		}
		seen := map[string]bool{}
		if a.Mount != nil {
			a.Mount(ctx)
		}
		for _, c := range device.Detect(a.Roots()) {
			if !c.Managed {
				continue
			}
			seen[c.Mount] = true
			if !present[c.Mount] {
				present[c.Mount] = true
				a.Log.Info("card detected", "mount", c.Mount)
				if a.Seen != nil {
					a.Seen(c.Mount, true)
				}
				if next, _ := a.Waiting(c.Mount); a.Now().Before(next) {
					a.Log.Info("not syncing yet: the last sync had a server or connection problem", "mount", c.Mount,
						"at", next.Format(time.Kitchen))
				}
			}
			if a.Quiet != nil && a.Quiet(c.Mount) {
				a.quiet(c.Mount)
				continue
			}
			// a new card, or one whose back-off wait is over
			if a.due(c.Mount) {
				checkUpgrade() // before each sync: the new version syncs it
				if upgradeTo != "" {
					a.unmark(c.Mount)
					continue
				}
				if fails := a.fails(c.Mount); fails > 0 {
					a.Log.Info("syncing again after a server or connection problem", "mount", c.Mount, "failed_in_a_row", fails)
				}
				go a.handle(ctx, c.Mount)
			}
		}
		for m := range present {
			if !seen[m] {
				a.Log.Info("card removed", "mount", m)
				delete(present, m)
				if a.Seen != nil {
					a.Seen(m, false)
				}
				a.removed(m)
			}
		}
		select {
		case <-podcastsDone:
			podcastsRunning = false
		default:
		}
		select {
		case <-scheduledDone:
			scheduledRunning = false
		default:
		}
		if a.Scheduled != nil && !scheduledRunning && upgradeTo == "" {
			scheduledRunning = true
			idle := a.idle(seen)
			go func() {
				a.Scheduled(ctx, idle)
				scheduledDone <- struct{}{}
			}()
		}
		if a.Podcasts != nil && !podcastsRunning && upgradeTo == "" && !a.Now().Before(nextPodcasts) {
			podcastsRunning, nextPodcasts = true, a.Now().Add(a.PodcastEvery)
			mounts := make([]string, 0, len(seen))
			for m := range seen {
				mounts = append(mounts, m)
			}
			sort.Strings(mounts)
			go func() {
				a.Podcasts(ctx, mounts)
				podcastsDone <- struct{}{}
			}()
		}
		// never in the middle of a sync: they finish first
		if upgradeTo != "" && !a.syncing() && (a.Busy == nil || !a.Busy()) {
			a.Log.Info("agent exiting to restart as the installed version (its service starts it)",
				"running", a.Upgrade.Version, "installed", upgradeTo)
			return ErrUpgraded
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// idle are the cards seen that were synced since they were plugged in and
// aren't syncing or waiting to retry, in order.
func (a *Agent) idle(seen map[string]bool) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for m := range seen {
		if c := a.cards[m]; c != nil && c.synced && !c.running && c.next.IsZero() {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func (a *Agent) fails(mount string) int {
	_, n := a.Waiting(mount)
	return n
}

// handle runs one sync of a card (once per insertion, or after a back-off
// wait), then records whether to back off.
func (a *Agent) handle(ctx context.Context, mount string) {
	backoff := false
	defer func() { a.done(mount, backoff) }()
	select {
	case <-ctx.Done():
		return
	case <-time.After(a.Settle):
	}
	if _, err := os.Stat(config.DevicePath(mount)); err != nil {
		return // removed while settling
	}
	backoff = a.Sync(ctx, mount)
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
	// The pid last: Read finds the agent by it, and would take an agent whose
	// version isn't written yet for one from before B1-T09 (B1-T73).
	b, _ := json.Marshal(Info{PID: pid, Version: version, Started: time.Now()})
	if err := config.WriteAtomic(InfoPath(), b, 0o644); err != nil {
		return nil, err
	}
	if err := config.WriteAtomic(PIDPath(), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return nil, err
	}
	return func() {
		// only our own records: a newer agent may have replaced them
		if i := Read(); i != nil && i.PID == pid {
			os.Remove(PIDPath())
			if i.Version != "" { // else the version is a newer agent's, about to write its pid
				os.Remove(InfoPath())
			}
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
