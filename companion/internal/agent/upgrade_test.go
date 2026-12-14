// SPDX-License-Identifier: GPL-2.0-or-later

package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"quaver/internal/config"
)

// install puts a fake installed quaver at path that says version, as brew
// upgrade does: a new file in place of the old one (here a rename; brew
// moves the opt symlink to a new keg).
func install(t *testing.T, path, version string) {
	t.Helper()
	tmp := path + ".new"
	script := "#!/bin/sh\n[ \"$1\" = version ] && echo 'quaver " + version + " (channel beta)' && echo 'sync agent: running'\n"
	if err := os.WriteFile(tmp, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

type runResult struct {
	err error
	at  time.Time
}

func start(t *testing.T, a *Agent) (<-chan runResult, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan runResult, 1)
	go func() { err := a.Run(ctx); done <- runResult{err, time.Now()} }()
	return done, cancel
}

// An idle agent exits (ErrUpgraded: a clean exit) within the check
// interval of another version being installed; one of the same version
// (a reinstall) doesn't restart it.
func TestIdleAgentExitsAfterUpgrade(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "quaver")
	install(t, bin, "0.2.0-beta.98")
	logs := newLogged()
	a := &Agent{Roots: func() []string { return []string{t.TempDir()} }, Interval: 5 * time.Millisecond,
		UpgradeEvery: 100 * time.Millisecond, Log: slog.New(logs),
		Upgrade: NewInstalled(bin, "0.2.0-beta.98"),
		Sync:    func(context.Context, string) bool { t.Error("synced"); return false }}
	done, _ := start(t, a)

	install(t, bin, "0.2.0-beta.98") // reinstalled, same version
	time.Sleep(350 * time.Millisecond)
	select {
	case r := <-done:
		t.Fatalf("exited after a reinstall of the same version: %v", r.err)
	default:
	}

	install(t, bin, "0.2.0-beta.99")
	changed := time.Now()
	select {
	case r := <-done:
		if !errors.Is(r.err, ErrUpgraded) {
			t.Fatalf("Run: %v", r.err)
		}
		if took := r.at.Sub(changed); took > a.UpgradeEvery+200*time.Millisecond {
			t.Fatalf("exited %v after the upgrade; the check interval is %v", took, a.UpgradeEvery)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent didn't exit after the upgrade")
	}
	if logs.count("upgrade installed: the agent restarts once no sync is running") != 1 ||
		logs.count("agent exiting to restart as the installed version (brew services starts it)") != 1 {
		t.Fatalf("logs: %v", logs.n)
	}
}

// An agent in the middle of a sync exits only after the sync ends, and
// starts no other sync meanwhile (the new version syncs that card).
func TestAgentMidSyncExitsAfterTheSync(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "quaver")
	install(t, bin, "1.0")
	root := t.TempDir()
	first, second := filepath.Join(root, "H2"), filepath.Join(root, "H2b")
	config.NewDevice("x").Save(first)
	release := make(chan struct{})
	var started, synced atomic.Int32
	var ended atomic.Int64
	logs := newLogged()
	a := &Agent{Roots: func() []string { return []string{root} }, Interval: 5 * time.Millisecond, Settle: time.Millisecond,
		UpgradeEvery: 20 * time.Millisecond, Log: slog.New(logs), Upgrade: NewInstalled(bin, "1.0"),
		Sync: func(_ context.Context, m string) bool {
			started.Add(1)
			if m == second {
				t.Errorf("started a sync after the upgrade was noticed")
			}
			<-release
			synced.Add(1)
			ended.Store(time.Now().UnixNano())
			return false
		}}
	done, _ := start(t, a)
	waitFor(t, "the sync to start", func() bool { return started.Load() == 1 })

	install(t, bin, "1.1")
	waitFor(t, "the agent to notice the upgrade", func() bool {
		return logs.count("upgrade installed: the agent restarts once no sync is running") == 1
	})
	config.NewDevice("y").Save(second) // plugged in now: left to the new version
	time.Sleep(200 * time.Millisecond) // ten check intervals
	select {
	case r := <-done:
		t.Fatalf("exited in the middle of a sync: %v", r.err)
	default:
	}

	close(release)
	select {
	case r := <-done:
		if !errors.Is(r.err, ErrUpgraded) || synced.Load() != 1 || r.at.UnixNano() < ended.Load() {
			t.Fatalf("Run: %v, %d syncs finished", r.err, synced.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent didn't exit after its sync")
	}
	if started.Load() != 1 {
		t.Fatalf("%d syncs started", started.Load())
	}
}

// A sync this process runs for a client (Busy) holds the restart too.
func TestUpgradeWaitsForBusy(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "quaver")
	install(t, bin, "1.0")
	var busy atomic.Bool
	busy.Store(true)
	a := &Agent{Roots: func() []string { return nil }, Interval: 5 * time.Millisecond, UpgradeEvery: 10 * time.Millisecond,
		Upgrade: NewInstalled(bin, "1.0"), Busy: busy.Load}
	done, _ := start(t, a)
	install(t, bin, "1.1")
	time.Sleep(150 * time.Millisecond)
	select {
	case r := <-done:
		t.Fatalf("exited while busy: %v", r.err)
	default:
	}
	busy.Store(false)
	select {
	case r := <-done:
		if !errors.Is(r.err, ErrUpgraded) {
			t.Fatal(r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("didn't exit once idle")
	}
}

// A check is a stat: the executable only runs at the first check and when
// the file changed. One
// that doesn't say its version (half-written) is tried again later.
func TestInstalledChanged(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "quaver")
	install(t, bin, "1.0")
	in := NewInstalled(bin, "1.0")
	calls := 0
	in.VersionOf = func(ctx context.Context, p string) (string, error) { calls++; return runVersion(ctx, p) }
	log := slog.New(newLogged())
	ctx := context.Background()
	if _, ok := in.Changed(ctx, log); ok || calls != 1 { // the first check reads the version
		t.Fatalf("first: %v, %d runs", ok, calls)
	}
	if _, ok := in.Changed(ctx, log); ok || calls != 1 { // then a stat
		t.Fatalf("unchanged: %v, %d runs", ok, calls)
	}
	os.WriteFile(bin+".new", []byte("#!/bin/sh\nexit 1\n"), 0o755)
	os.Rename(bin+".new", bin)
	if _, ok := in.Changed(ctx, log); ok || calls != 2 {
		t.Fatalf("broken: %v, %d runs", ok, calls)
	}
	install(t, bin, "1.1")
	if v, ok := in.Changed(ctx, log); !ok || v != "1.1" || calls != 3 {
		t.Fatalf("upgraded: %q %v, %d runs", v, ok, calls)
	}
	if _, ok := in.Changed(ctx, log); ok || calls != 3 { // checked already: the agent remembers it
		t.Fatalf("after: %v, %d runs", ok, calls)
	}
	os.Remove(bin)
	if _, ok := in.Changed(ctx, log); ok {
		t.Fatal("a missing executable is an upgrade")
	}
	for out, want := range map[string]string{"quaver 0.2.0-beta.99 (channel beta)\nsync agent: running\n": "0.2.0-beta.99",
		"quaver dev (channel stable)": "dev"} {
		if v, err := ParseVersion(out); err != nil || v != want {
			t.Fatalf("%q: %q %v", out, v, err)
		}
	}
	if _, err := ParseVersion("Usage: something"); err == nil {
		t.Fatal("parsed junk")
	}
}

// An upgrade that lands before the agent's first check (between its start
// and the first look) is still noticed: the first check reads the version.
func TestUpgradeBeforeFirstCheck(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "quaver")
	install(t, bin, "1.0")
	in := NewInstalled(bin, "1.0")
	install(t, bin, "1.1")
	if v, ok := in.Changed(context.Background(), slog.New(newLogged())); !ok || v != "1.1" {
		t.Fatalf("%q %v", v, ok)
	}
}
