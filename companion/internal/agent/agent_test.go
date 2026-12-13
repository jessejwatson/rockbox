// SPDX-License-Identifier: GPL-2.0-or-later
package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"quaver/internal/config"
)

func TestAgentDetectsFakeMount(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	calls := map[string]int{}
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 10 * time.Millisecond, Settle: 20 * time.Millisecond,
		Sync: func(_ context.Context, m string) bool { mu.Lock(); calls[m]++; mu.Unlock(); return false }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	count := func(m string) int { mu.Lock(); defer mu.Unlock(); return calls[m] }
	wait := func(m string, n int) {
		t.Helper()
		for i := 0; i < 200 && count(m) < n; i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if count(m) != n {
			t.Fatalf("%s: want %d syncs, got %d", m, n, count(m))
		}
	}
	card := filepath.Join(root, "H2")
	unmanaged := filepath.Join(root, "NEW")
	os.MkdirAll(filepath.Join(unmanaged, ".rockbox"), 0o755)
	config.NewDevice("x").Save(card)
	wait(card, 1)
	time.Sleep(80 * time.Millisecond)
	wait(card, 1) // no re-sync while still mounted
	if count(unmanaged) != 0 {
		t.Fatal("unmanaged card synced")
	}
	os.RemoveAll(card)
	time.Sleep(40 * time.Millisecond)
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
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 5 * time.Millisecond, Settle: time.Millisecond,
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
	for n() < 1 {
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if n() != 1 {
		t.Fatalf("synced %d times before the first wait was over", n())
	}
	if next, fails := a.Waiting(card); fails != 1 || next.Before(start.Add(150*time.Millisecond)) {
		t.Fatalf("waiting until %v after %d", next, fails)
	}
	// plugged in again during the wait: still waits
	os.RemoveAll(card)
	time.Sleep(20 * time.Millisecond)
	config.NewDevice("x").Save(card)
	time.Sleep(30 * time.Millisecond)
	if n() != 1 {
		t.Fatal("synced again at once when plugged in again")
	}
	deadline := time.Now().Add(3 * time.Second)
	for n() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	got := append([]time.Time(nil), at...)
	mu.Unlock()
	if len(got) != 3 || got[1].Sub(got[0]) < 150*time.Millisecond || got[2].Sub(got[1]) < 300*time.Millisecond {
		t.Fatalf("syncs at %v", got)
	}
	time.Sleep(100 * time.Millisecond)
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
