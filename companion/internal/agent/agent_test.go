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
		Sync: func(_ context.Context, m string) { mu.Lock(); calls[m]++; mu.Unlock() }}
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
