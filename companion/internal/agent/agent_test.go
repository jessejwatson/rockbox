// SPDX-License-Identifier: GPL-2.0-or-later
package agent

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"quaver/internal/config"
)

// logged counts the agent's log messages by text, so a test can wait for
// what the agent saw ("card removed", "card detected") instead of sleeping
// for a guess at it (B1-T15).
type logged struct {
	mu sync.Mutex
	n  map[string]int
}

func newLogged() *logged { return &logged{n: map[string]int{}} }

func (l *logged) Enabled(context.Context, slog.Level) bool { return true }
func (l *logged) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n[r.Message]++
	return nil
}
func (l *logged) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logged) WithGroup(string) slog.Handler      { return l }
func (l *logged) count(msg string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n[msg]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestAgentDetectsFakeMount(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	calls := map[string]int{}
	logs := newLogged()
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 10 * time.Millisecond, Settle: 20 * time.Millisecond,
		Log:  slog.New(logs),
		Sync: func(_ context.Context, m string) bool { mu.Lock(); calls[m]++; mu.Unlock(); return false }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	count := func(m string) int { mu.Lock(); defer mu.Unlock(); return calls[m] }
	wait := func(m string, n int) {
		t.Helper()
		waitFor(t, fmt.Sprintf("%d syncs of %s", n, m), func() bool { return count(m) >= n })
		if count(m) != n {
			t.Fatalf("%s: want %d syncs, got %d", m, n, count(m))
		}
	}
	card := filepath.Join(root, "H2")
	unmanaged := filepath.Join(root, "NEW")
	os.MkdirAll(filepath.Join(unmanaged, ".rockbox"), 0o755)
	config.NewDevice("x").Save(card)
	wait(card, 1)
	time.Sleep(80 * time.Millisecond) // a negative check: nothing happens meanwhile
	wait(card, 1)                     // no re-sync while still mounted
	if count(unmanaged) != 0 {
		t.Fatal("unmanaged card synced")
	}
	os.RemoveAll(card)
	waitFor(t, "the agent to see the card go", func() bool { return logs.count("card removed") >= 1 })
	config.NewDevice("x").Save(card)
	wait(card, 2) // re-inserted
}

// B1-T12: after a sync with a server or connection problem, the agent
// syncs the card again only after each back-off wait (not in a tight loop),
// also when it's plugged in again meanwhile; a good sync ends the waits.
func TestAgentBacksOff(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	var at []time.Time
	logs := newLogged()
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 5 * time.Millisecond, Settle: time.Millisecond,
		Log:     slog.New(logs),
		Backoff: []time.Duration{150 * time.Millisecond, 300 * time.Millisecond},
		Sync: func(_ context.Context, m string) bool {
			mu.Lock()
			defer mu.Unlock()
			at = append(at, time.Now())
			return len(at) <= 2 // the first two fail on the server's side
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	card := filepath.Join(root, "H2")
	config.NewDevice("x").Save(card)
	start := time.Now()
	go a.Run(ctx)
	n := func() int { mu.Lock(); defer mu.Unlock(); return len(at) }
	waitFor(t, "the first sync", func() bool { return n() >= 1 })
	waitFor(t, "the first back-off", func() bool { _, fails := a.Waiting(card); return fails >= 1 })
	mu.Lock()
	first := at[0]
	mu.Unlock()
	// A second sync is wrong only while the first wait (150 ms) lasts. A slow
	// runner can be past it by the time a check runs, so each check asks
	// "too many syncs, and still inside the wait"; the times at the end
	// check the spacing whatever the runner's speed (B1-T15).
	early := func(c int) bool { return c > 1 && time.Since(first) < 150*time.Millisecond }
	time.Sleep(60 * time.Millisecond) // a negative check: nothing happens meanwhile
	if c := n(); early(c) {
		t.Fatalf("synced %d times before the first wait was over", c)
	}
	if next, fails := a.Waiting(card); fails < 1 || next.Before(start.Add(150*time.Millisecond)) {
		t.Fatalf("waiting until %v after %d", next, fails)
	}
	// plugged in again during the wait: still waits
	os.RemoveAll(card)
	waitFor(t, "the agent to see the card go", func() bool { return logs.count("card removed") >= 1 })
	config.NewDevice("x").Save(card)
	waitFor(t, "the agent to see the card again", func() bool { return logs.count("card detected") >= 2 })
	if c := n(); early(c) {
		t.Fatal("synced again at once when plugged in again")
	}
	waitFor(t, "three syncs", func() bool { return n() >= 3 })
	mu.Lock()
	got := append([]time.Time(nil), at...)
	mu.Unlock()
	if len(got) != 3 || got[1].Sub(got[0]) < 150*time.Millisecond || got[2].Sub(got[1]) < 300*time.Millisecond {
		t.Fatalf("syncs at %v", got)
	}
	time.Sleep(100 * time.Millisecond) // a negative check: nothing happens meanwhile
	if n() != 3 {
		t.Fatal("synced again after a good sync")
	}
	if _, fails := a.Waiting(card); fails != 0 {
		t.Fatal("still backing off after a good sync")
	}
}

func TestPID(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	if Running() {
		t.Fatal("running before start")
	}
	done, err := WritePID("1.2.3")
	if err != nil || !Running() {
		t.Fatal("not running", err)
	}
	if i := Read(); i == nil || i.Version != "1.2.3" || i.PID != os.Getpid() {
		t.Fatalf("agent info %+v", i)
	}
	done()
	if Running() {
		t.Fatal("still running")
	}
}

// An agent from before B1-T09 writes agent.pid only: running, no version.
func TestOldAgentHasNoVersion(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	os.WriteFile(PIDPath(), []byte(strconv.Itoa(os.Getpid())), 0o644)
	if i := Read(); i == nil || i.Version != "" {
		t.Fatalf("old agent: %+v", i)
	}
}

// Restart sends SIGTERM and waits for the service manager's new agent.
// B1-T73: whoever reads while a new agent writes its records sees the one
// before or the new one with its version, never the new one without.
func TestReadDuringWritePID(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	before := []byte(strconv.Itoa(os.Getppid()))
	for n := 0; n < 100; n++ {
		os.WriteFile(PIDPath(), before, 0o644)
		os.Remove(InfoPath())
		wrote := make(chan error, 1)
		go func() { _, err := WritePID("new"); wrote <- err }()
		for {
			i := Read()
			if i == nil {
				t.Fatal("no agent")
			}
			if i.PID == os.Getpid() {
				if i.Version != "new" {
					t.Fatalf("the new agent without its version: %+v", i)
				}
				break
			}
		}
		if err := <-wrote; err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestartWaitsForNewAgent(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	os.WriteFile(PIDPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
	go func() { // the "service manager"
		<-exited
		WritePID("new")
	}()
	i, err := Restart(Read(), 5*time.Second)
	if err != nil || i == nil || i.Version != "new" {
		t.Fatalf("restart: %+v %v", i, err)
	}
	// nothing restarts it: nil, no error
	cmd2 := exec.Command("sleep", "30")
	cmd2.Start()
	go cmd2.Wait()
	os.WriteFile(PIDPath(), []byte(strconv.Itoa(cmd2.Process.Pid)), 0o644)
	if i, err := Restart(Read(), 600*time.Millisecond); err != nil || i != nil {
		t.Fatalf("no service manager: %+v %v", i, err)
	}
}

// DB-T07: the scheduled briefing's hook runs every look, given the cards
// that are idle: never one before or during its sync, nor one gone.
func TestAgentScheduledSeesIdleCards(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "H2")
	config.NewDevice("x").Save(card)
	release := make(chan struct{})
	var mu sync.Mutex
	var during, after []string
	syncing := false
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 5 * time.Millisecond, Settle: 5 * time.Millisecond,
		Sync: func(context.Context, string) bool {
			mu.Lock()
			syncing = true
			mu.Unlock()
			<-release
			mu.Lock()
			syncing = false
			mu.Unlock()
			return false
		},
		Scheduled: func(_ context.Context, idle []string) {
			mu.Lock()
			defer mu.Unlock()
			if syncing {
				during = append(during, idle...)
			} else {
				after = append(after, idle...)
			}
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	waitFor(t, "the sync", func() bool { mu.Lock(); defer mu.Unlock(); return syncing })
	time.Sleep(30 * time.Millisecond)
	close(release)
	waitFor(t, "the card idle", func() bool { mu.Lock(); defer mu.Unlock(); return len(after) > 0 })
	mu.Lock()
	if len(during) != 0 || after[len(after)-1] != card {
		t.Fatal(during, after)
	}
	mu.Unlock()
	// unplugged: no longer given
	os.RemoveAll(card)
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	n := len(after)
	mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(after) != n {
		t.Fatal("a gone card still given:", after[n:])
	}
}

// DB-T07: a card the scheduler mounted again for a delivery (Quiet) isn't
// synced, and is given to Scheduled as idle.
func TestAgentQuietCardNotSynced(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "H2")
	config.NewDevice("x").Save(card)
	var mu sync.Mutex
	syncs, idleSeen := 0, false
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 5 * time.Millisecond, Settle: 5 * time.Millisecond,
		Sync:  func(context.Context, string) bool { mu.Lock(); syncs++; mu.Unlock(); return false },
		Quiet: func(m string) bool { return m == card },
		Scheduled: func(_ context.Context, idle []string) {
			mu.Lock()
			defer mu.Unlock()
			idleSeen = idleSeen || len(idle) == 1
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	waitFor(t, "the card idle", func() bool { mu.Lock(); defer mu.Unlock(); return idleSeen })
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if syncs != 0 {
		t.Fatal("synced", syncs)
	}
}
