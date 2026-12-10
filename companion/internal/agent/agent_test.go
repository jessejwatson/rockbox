// SPDX-License-Identifier: GPL-2.0-or-later
package agent

import (
	"context"
	"os"
	"path/filepath"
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
	done, err := WritePID()
	if err != nil || !Running() {
		t.Fatal("not running", err)
	}
	done()
	if Running() {
		t.Fatal("still running")
	}
}
