// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"quaver/internal/agent"
	"quaver/internal/config"
	"quaver/internal/device"
	qsync "quaver/internal/sync"
)

// TestHelperStuckSync is the child process of the force-stop tests: an
// unresponsive sync, like a pre-B1-T09 one stuck in a long download. It
// holds the card's lock, publishes a live status, never pauses, and ignores
// SIGTERM.
func TestHelperStuckSync(t *testing.T) {
	card, id := os.Getenv("QUAVER_TEST_STUCK_CARD"), os.Getenv("QUAVER_TEST_STUCK_ID")
	if card == "" {
		t.Skip("child process of the force-stop tests")
	}
	signal.Ignore(syscall.SIGTERM)
	if _, err := device.Lock(card); err != nil {
		t.Fatal(err)
	}
	host, _ := os.Hostname()
	started := time.Now().Add(-time.Minute)
	for {
		now := time.Now()
		b, _ := json.Marshal(qsync.Status{DeviceID: id, Mount: card, PID: os.Getpid(), Host: host,
			Started: started, Updated: now, Stage: qsync.StageRunning,
			Event: qsync.Event{Phase: "download", File: "Music/huge.flac", Total: 9}})
		config.WriteAtomic(qsync.StatusPath(id), b, 0o644)
		time.Sleep(200 * time.Millisecond)
	}
}

// stuckSyncChild starts an unresponsive sync on a new card.
func stuckSyncChild(t *testing.T) (card string, child *exec.Cmd, exited chan struct{}) {
	t.Helper()
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	card = t.TempDir()
	d := config.NewDevice("Stuck")
	if err := d.Save(card); err != nil {
		t.Fatal(err)
	}
	child = exec.Command(os.Args[0], "-test.run=^TestHelperStuckSync$")
	child.Env = append(os.Environ(), "QUAVER_TEST_STUCK_CARD="+card, "QUAVER_TEST_STUCK_ID="+d.ID)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited = make(chan struct{})
	go func() { child.Wait(); close(exited) }()
	t.Cleanup(func() { child.Process.Kill() })
	waitCond(t, "the stuck sync to lock the card", func() bool {
		st, _ := qsync.ReadStatus(d.ID)
		return device.ReadLock(card) != nil && st != nil && st.PID == child.Process.Pid
	})
	return card, child, exited
}

func waitCond(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func shortTimeouts(t *testing.T) {
	oldP, oldF := qsync.PauseTimeout, ForceStopWait
	qsync.PauseTimeout, ForceStopWait = time.Second, time.Second
	t.Cleanup(func() { qsync.PauseTimeout, ForceStopWait = oldP, oldF })
}

func captureInstall(t *testing.T) *strings.Builder {
	out := &strings.Builder{}
	old := installOut
	installOut = out
	t.Cleanup(func() { installOut = old })
	return out
}

// An unresponsive sync: install says how to end it; --force-stop-sync ends
// it (SIGTERM ignored, so SIGKILL), clears its lock and installs.
func TestInstallForceStopSyncUnresponsive(t *testing.T) {
	shortTimeouts(t)
	card, child, exited := stuckSyncChild(t)
	zp, sums := fakeFirmware(t, false)
	out := captureInstall(t)

	err := run([]string{"install", card, "--zip", zp, "--sums", sums})
	if !errors.Is(err, qsync.ErrNotPaused) || !strings.Contains(err.Error(), "--force-stop-sync") ||
		!strings.Contains(err.Error(), "an older quaver") {
		t.Fatalf("without --force-stop-sync: %v", err)
	}
	if device.FirmwareVersion(card) != "" {
		t.Fatal("installed while the sync held the card")
	}

	if err := run([]string{"install", card, "--zip", zp, "--sums", sums, "--force-stop-sync"}); err != nil {
		t.Fatalf("--force-stop-sync: %v\n%s", err, out)
	}
	// the process itself, not exited: that's closed a moment after (B1-T73)
	if pidAlive(child.Process.Pid) {
		t.Fatalf("pid %d still running", child.Process.Pid)
	}
	<-exited
	for _, want := range []string{"didn't pause", "Ending the sync process", "killing it", "Installed 9.9.9+abc1234"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if device.ReadLock(card) != nil {
		t.Fatal("lock left after the install")
	}
}

// A lock from another computer is never touched, and says so.
func TestForceStopSyncOtherComputer(t *testing.T) {
	shortTimeouts(t)
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	if err := config.NewDevice("Shared").Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(card, ".quaver"), 0o755)
	b, _ := json.Marshal(device.LockInfo{PID: 4242, Host: "other-mac", Time: time.Now().UTC()})
	os.WriteFile(device.LockPath(card), b, 0o644)
	zp, sums := fakeFirmware(t, false)
	captureInstall(t)
	for _, args := range [][]string{{}, {"--force-stop-sync"}} {
		err := run(append([]string{"install", card, "--zip", zp, "--sums", sums}, args...))
		if !errors.Is(err, qsync.ErrOtherComputer) || !strings.Contains(err.Error(), "other-mac") ||
			strings.Contains(err.Error(), "--force-stop-sync") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if device.ReadLock(card) == nil || device.FirmwareVersion(card) != "" {
		t.Fatal("another computer's lock was removed, or installed anyway")
	}
}

// quaver sync pause|resume|stop work on a sync in another process.
func TestSyncPauseResumeStopCLI(t *testing.T) {
	card, id, wait := slowSyncChild(t)
	if err := run([]string{"sync", "pause", "--device", card}); err != nil {
		t.Fatal(err)
	}
	st, _ := qsync.ReadStatus(id)
	if st.Stage != qsync.StagePaused || st.Note != qsync.PausedByUser {
		t.Fatalf("after pause: %s %q", st.Stage, st.Note)
	}
	done := st.Event.Done
	time.Sleep(800 * time.Millisecond) // a download takes 300 ms: none while paused
	if st, _ := qsync.ReadStatus(id); st.Event.Done != done || st.Stage != qsync.StagePaused {
		t.Fatalf("still syncing while paused: %+v", st.Event)
	}
	if err := run([]string{"sync", "resume", "--device", card}); err != nil {
		t.Fatal(err)
	}
	if out, err := wait(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	checkSyncedCard(t, card)

	// stop: the sync ends cleanly; the card stays consistent
	card, id, wait = slowSyncChild(t)
	if err := run([]string{"sync", "stop", "--device", card}); err != nil {
		t.Fatal(err)
	}
	out, _ := wait()
	if !strings.Contains(out, "sync stopped") {
		t.Fatalf("child didn't report the stop:\n%s", out)
	}
	if st, _ := qsync.ReadStatus(id); !st.Finished || !strings.Contains(st.Err, "stopped") {
		t.Fatalf("status after stop: %+v", st)
	}
	if device.ReadLock(card) != nil {
		t.Fatal("lock left after stop")
	}
	state, _ := device.LoadState(card)
	for sid, s := range state.Songs {
		if fi, err := os.Stat(filepath.Join(card, s.Path)); err != nil || fi.Size() != s.Size {
			t.Fatalf("%s recorded but not on the card: %v", sid, err)
		}
	}
	if parts, _ := filepath.Glob(filepath.Join(card, ".quaver", "tmp", "*")); len(parts) > 0 {
		t.Fatalf("partial files left: %v", parts)
	}
}

// sync stop --force ends an unresponsive sync.
func TestSyncStopForce(t *testing.T) {
	shortTimeouts(t)
	old := qsync.ControlTimeout
	qsync.ControlTimeout = time.Second
	defer func() { qsync.ControlTimeout = old }()
	card, _, exited := stuckSyncChild(t)
	err := run([]string{"sync", "stop", "--device", card})
	if !errors.Is(err, qsync.ErrNoAnswer) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("stop without --force: %v", err)
	}
	if err := run([]string{"sync", "stop", "--device", card, "--force"}); err != nil {
		t.Fatal(err)
	}
	<-exited
	if device.ReadLock(card) != nil {
		t.Fatal("lock left")
	}
}

// An agent of another version (left running by brew upgrade) is asked to
// exit, and the one brew services starts is reported.
func TestAgentVersionMismatchRestarted(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	oldV, oldW := Version, AgentRestartWait
	Version, AgentRestartWait = "0.2.0-beta.67", 5*time.Second
	defer func() { Version, AgentRestartWait = oldV, oldW }()

	old := exec.Command("sleep", "30") // an agent from before B1-T09: agent.pid only
	if err := old.Start(); err != nil {
		t.Skip(err)
	}
	exited := make(chan struct{})
	go func() { old.Wait(); close(exited) }()
	os.MkdirAll(filepath.Dir(agent.PIDPath()), 0o755)
	os.WriteFile(agent.PIDPath(), []byte(itoa(old.Process.Pid)), 0o644)
	if l := agentLine(); !strings.Contains(l, "an older version") || !strings.Contains(l, "brew services restart") {
		t.Fatalf("agent line: %s", l)
	}
	go func() { <-exited; agent.WritePID(Version) }() // launchd's KeepAlive
	out := &strings.Builder{}
	checkAgent(out)
	if !strings.Contains(out.String(), "restarting it") || !strings.Contains(out.String(), "now runs quaver 0.2.0-beta.67") {
		t.Fatalf("checkAgent:\n%s", out)
	}
	if l := agentLine(); !strings.HasSuffix(l, "quaver 0.2.0-beta.67") {
		t.Fatalf("agent line after restart: %s", l)
	}
	out.Reset()
	checkAgent(out) // same version: left alone
	if out.Len() != 0 {
		t.Fatalf("restarted a matching agent:\n%s", out)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
