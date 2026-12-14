// SPDX-License-Identifier: GPL-2.0-or-later
package sync

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"time"

	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/firmware"
	"quaver/internal/subsonic"
)

func pauseEnv(t *testing.T) *env {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	oldPoll, oldTimeout, oldStale := PausePoll, PauseTimeout, PauseStale
	t.Cleanup(func() { PausePoll, PauseTimeout, PauseStale = oldPoll, oldTimeout, oldStale })
	PausePoll = 10 * time.Millisecond
	return newEnv(t)
}

// moreSongs adds n songs to the synced library, so a sync has more files
// than download workers.
func moreSongs(srv *fakesub.Server, n int) {
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("p%02d", i)
		srv.Songs = append(srv.Songs, fakesub.Song{Folder: "1", Song: subsonic.Song{ID: id, Title: "Song " + id,
			Artist: "Pause", AlbumArtist: "Pause", Album: "Many", AlbumID: "al-Many", CoverArt: "al-Many", Track: i,
			DiscNumber: 1, Year: 2022, Size: 2000, Suffix: "flac", Duration: 100, BitRate: 900}})
	}
}

// fwZip writes a firmware zip with the given .rockbox files.
func fwZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fw.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
	return p
}

// checkCard fails if state.json and the card disagree: every recorded song is
// on the card at its recorded size, every music file is recorded, and no
// partial download is left.
func checkCard(t *testing.T, e *env) *device.State {
	t.Helper()
	st := e.state()
	recorded := map[string]bool{}
	for id, s := range st.Songs {
		fi, err := os.Stat(filepath.Join(e.card, s.Path))
		if err != nil || fi.Size() != s.Size {
			t.Fatalf("state.json has %s at %s (%d bytes); card: %v %v", id, s.Path, s.Size, fi, err)
		}
		recorded[s.Path] = true
	}
	for _, p := range e.musicFiles() {
		if !recorded[p] && !strings.HasSuffix(p, ".jpg") && !strings.HasSuffix(p, ".lrc") {
			t.Fatalf("%s is on the card but not in state.json", p)
		}
	}
	if parts := partials(e); len(parts) > 0 {
		t.Fatalf("partial files left: %v", parts)
	}
	return st
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A firmware install during a slow sync pauses it at a file boundary,
// installs, and the sync then completes with a correct state.json.
func TestInstallPausesSyncAtFileBoundary(t *testing.T) {
	e := pauseEnv(t)
	moreSongs(e.srv, 8)
	var one gosync.Mutex
	var hold atomic.Bool // set: downloads wait (none can finish) until it's cleared
	e.srv.OnFile = func(string) bool {
		one.Lock()
		defer one.Unlock()
		time.Sleep(150 * time.Millisecond)
		for hold.Load() {
			time.Sleep(5 * time.Millisecond)
		}
		return true
	}
	var phases []string
	var pmu gosync.Mutex
	deps := e.deps()
	deps.Progress = func(ev Event) {
		pmu.Lock()
		if len(phases) == 0 || phases[len(phases)-1] != ev.Phase {
			phases = append(phases, ev.Phase)
		}
		pmu.Unlock()
	}
	s, err := Open(context.Background(), e.card, e.srv.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
		s.Close()
		done <- err
	}()
	waitFor(t, "the first download", func() bool {
		st, _ := ReadStatus(e.dev.ID)
		return st != nil && st.Event.Phase == "download" && st.Event.Done >= 1
	})

	said := ""
	release, err := HoldForInstall(context.Background(), e.card, func(msg string) { said = msg })
	if err != nil {
		t.Fatal(err)
	}
	if said != "Pausing the sync…" {
		t.Fatalf("waiting message %q", said)
	}
	st, _ := ReadStatus(e.dev.ID)
	if st.Stage != StagePaused || st.Note != PausedFor || st.Finished {
		t.Fatalf("status while paused: %+v", st)
	}
	if device.ReadLock(e.card) == nil {
		t.Fatal("the paused sync should still hold the lock")
	}
	// paused at a boundary: state.json matches the card, nothing half written,
	// and nothing moves while paused
	before := checkCard(t, e)
	n := len(e.musicFiles())
	if n == 0 || n == 12 {
		t.Fatalf("expected a sync part way through, %d files on the card", n)
	}
	time.Sleep(400 * time.Millisecond) // > two downloads
	if len(e.musicFiles()) != n || len(e.state().Songs) != len(before.Songs) {
		t.Fatal("the sync kept going while paused")
	}
	z := fwZip(t, map[string]string{".rockbox/rockbox.erosq": "new firmware", ".rockbox/quaver.version": "9.9.9+abc\n"})
	if _, err := firmware.Install(e.card, z, ""); err != nil {
		t.Fatal(err)
	}
	// the status leaves paused at once, not at the next finished file, so
	// a later installer can't take a stale "paused" for an acknowledgement.
	// No download can finish until the status has left paused (hold), so
	// this waits for the condition, not for a fixed time (B1-T12: a slow CI
	// runner took 153 ms, over the old 100 ms limit).
	hold.Store(true)
	release()
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left after release")
	}
	waitFor(t, "the status to leave paused before another file finishes", func() bool {
		st, _ := ReadStatus(e.dev.ID)
		return st.Stage == StageRunning && st.Note == ""
	})
	if got := len(e.musicFiles()); got != n {
		t.Fatalf("%d files on the card when the status left paused, %d before", got, n)
	}
	hold.Store(false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	final := checkCard(t, e)
	if len(final.Songs) != 12 || final.LastSync.IsZero() {
		t.Fatalf("final state: %d songs, last sync %v", len(final.Songs), final.LastSync)
	}
	if device.FirmwareVersion(e.card) != "9.9.9+abc" {
		t.Fatal("firmware not installed")
	}
	pmu.Lock()
	got := strings.Join(phases, ",")
	pmu.Unlock()
	if !strings.Contains(got, "download,paused,download") {
		t.Fatalf("phases %s", got)
	}
	if st, _ := ReadStatus(e.dev.ID); !st.Finished || st.Err != "" || st.Event.Phase != "done" {
		t.Fatalf("final status %+v", st)
	}
}

func writePause(t *testing.T, id string, r PauseRequest) {
	b, _ := json.Marshal(r)
	os.MkdirAll(filepath.Dir(PausePath(id)), 0o755)
	if err := os.WriteFile(PausePath(id), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func deadPID(t *testing.T) int {
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Skip("no true command:", err)
	}
	return c.Process.Pid
}

// A request from a crashed installer, or an old one, doesn't stop syncing.
func TestStalePauseRequestIgnored(t *testing.T) {
	host, _ := os.Hostname()
	for name, r := range map[string]PauseRequest{
		"dead installer": {Kind: claimInstall, PID: deadPID(t), Host: host, Time: time.Now()},
		"too old":        {Kind: claimInstall, PID: os.Getpid(), Host: host, Time: time.Now().Add(-11 * time.Minute)},
		"unreadable":     {},
	} {
		t.Run(name, func(t *testing.T) {
			e := pauseEnv(t)
			if name == "unreadable" {
				writePause(t, e.dev.ID, r)
				os.WriteFile(PausePath(e.dev.ID), []byte("{"), 0o644)
				old := time.Now().Add(-time.Hour)
				os.Chtimes(PausePath(e.dev.ID), old, old)
			} else {
				writePause(t, e.dev.ID, r)
			}
			paused := false
			deps := e.deps()
			deps.Progress = func(ev Event) { paused = paused || ev.Phase == PhasePaused }
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s, err := Open(ctx, e.card, e.srv.Client(), deps, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Prepare(ctx); err != nil {
				t.Fatal(err)
			}
			_, err = s.Execute(ctx)
			s.Close()
			if err != nil || paused {
				t.Fatalf("err %v, paused %v", err, paused)
			}
			// and an installer replaces it
			release, err := HoldForInstall(context.Background(), e.card, nil)
			if err != nil {
				t.Fatal(err)
			}
			release()
		})
	}
}

// A lock holder that can't pause (older quaver, another computer, stuck
// lock) gives a clear error at once, and nothing is left behind.
func TestHoldForInstallUnacknowledgedLock(t *testing.T) {
	e := pauseEnv(t)
	PauseTimeout = time.Hour // must not be what ends it
	unlock, err := device.Lock(e.card)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = HoldForInstall(context.Background(), e.card, func(string) { t.Error("waited for a lock holder that can't pause") })
	if !errors.Is(err, ErrNotPaused) || !errors.Is(err, device.ErrLocked) || !strings.Contains(err.Error(), "doesn't report progress") ||
		!strings.Contains(err.Error(), "Nothing was installed") {
		t.Fatalf("err = %v", err)
	}
	unlock()
	if time.Since(start) > 5*time.Second {
		t.Fatal("too slow")
	}
	// another computer
	b, _ := json.Marshal(device.LockInfo{PID: 42, Host: "elsewhere.local", Time: time.Now()})
	os.WriteFile(device.LockPath(e.card), b, 0o644)
	_, err = HoldForInstall(context.Background(), e.card, nil)
	if !errors.Is(err, ErrNotPaused) || !strings.Contains(err.Error(), "another computer") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left")
	}
	if b2, _ := os.ReadFile(device.LockPath(e.card)); string(b2) != string(b) {
		t.Fatal("someone else's lock was touched")
	}
}

// liveStatus publishes a running sync's status that never pauses.
func liveStatus(t *testing.T, id, mount string) func() {
	unlock, err := device.Lock(mount)
	if err != nil {
		t.Fatal(err)
	}
	w := newStatusWriter(id, mount, time.Now)
	w.start()
	w.event(Event{Phase: "download", Done: 1, Total: 9})
	return func() { w.finish(nil, nil); unlock() }
}

// A sync that never acknowledges times out; Ctrl-C while waiting gives up.
// Either way nothing is installed and the request is removed.
func TestHoldForInstallTimeoutAndCancel(t *testing.T) {
	e := pauseEnv(t)
	stop := liveStatus(t, e.dev.ID, e.card)
	defer stop()
	PauseTimeout = 100 * time.Millisecond
	_, err := HoldForInstall(context.Background(), e.card, nil)
	if !errors.Is(err, ErrNotPaused) || !strings.Contains(err.Error(), "didn't pause within") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left after the timeout")
	}
	PauseTimeout = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		waitFor(t, "the request", func() bool { _, err := os.Stat(PausePath(e.dev.ID)); return err == nil })
		cancel()
	}()
	if _, err := HoldForInstall(ctx, e.card, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left after Ctrl-C")
	}
}

// No sync running: the installer takes the lock, as before.
func TestHoldForInstallNoSync(t *testing.T) {
	e := pauseEnv(t)
	release, err := HoldForInstall(context.Background(), e.card, func(string) { t.Error("waited with no sync") })
	if err != nil {
		t.Fatal(err)
	}
	if device.ReadLock(e.card) == nil {
		t.Fatal("no lock taken")
	}
	if _, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false); !errors.Is(err, device.ErrLocked) {
		t.Fatalf("a sync started during the install: %v", err)
	}
	release()
	if device.ReadLock(e.card) != nil {
		t.Fatal("lock left")
	}
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left")
	}
	// a card that isn't set up for syncing: just the lock
	bare := t.TempDir()
	release, err = HoldForInstall(context.Background(), bare, nil)
	if err != nil || device.ReadLock(bare) == nil {
		t.Fatal(err)
	}
	release()
}

// The end-of-sync eject never happens during an install, and an install
// never starts during the eject.
func TestEjectNeverDuringInstall(t *testing.T) {
	e := pauseEnv(t)
	e.dev.EjectWhenDone = true
	e.save()
	ejected := 0
	ejecting := make(chan bool)
	deps := e.deps()
	deps.Eject = func(string) error { ejected++; <-ejecting; return nil }
	var claimAtDone func()
	deps.Progress = func(ev Event) {
		if ev.Phase == "done" && claimAtDone != nil {
			claimAtDone()
		}
	}
	run := func() {
		s, err := Open(context.Background(), e.card, e.srv.Client(), deps, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.Prepare(context.Background()); err != nil {
			t.Fatal(err)
		}
		r, err := s.Execute(context.Background())
		s.Finish(false, r, err)
	}
	// an install asks for the card after the sync's last pause point: the
	// sync finishes without ejecting
	unclaim := func() {}
	claimAtDone = func() {
		var err error
		if unclaim, err = claimPause(e.dev.ID, claimInstall, time.Now()); err != nil {
			t.Error(err)
		}
	}
	run()
	unclaim()
	claimAtDone = nil
	if ejected != 0 {
		t.Fatal("ejected during an install")
	}
	// while the sync ejects, an install is refused
	finished := make(chan bool)
	go func() { run(); finished <- true }()
	waitFor(t, "the eject", func() bool { r := readPause(e.dev.ID); return r != nil && r.Kind == claimEject })
	_, err := HoldForInstall(context.Background(), e.card, nil)
	if err == nil || !strings.Contains(err.Error(), "ejecting the card") {
		t.Fatalf("err = %v", err)
	}
	ejecting <- true
	<-finished
	if ejected != 1 {
		t.Fatalf("ejected %d times", ejected)
	}
	if _, err := os.Stat(PausePath(e.dev.ID)); !os.IsNotExist(err) {
		t.Fatal("eject claim left")
	}
}

// A dry run never pauses (it writes nothing).
func TestDryRunIgnoresPause(t *testing.T) {
	e := pauseEnv(t)
	unclaim, err := claimPause(e.dev.ID, claimInstall, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer unclaim()
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
}

// An installer that dies while the sync is paused (killed, crashed) doesn't
// leave it paused: the sync notices and carries on.
func TestSyncResumesWhenInstallerDies(t *testing.T) {
	e := pauseEnv(t)
	installer := exec.Command("sleep", "60")
	if err := installer.Start(); err != nil {
		t.Skip("no sleep command:", err)
	}
	defer installer.Process.Kill()
	host, _ := os.Hostname()
	writePause(t, e.dev.ID, PauseRequest{Kind: claimInstall, PID: installer.Process.Pid, Host: host, Time: time.Now()})
	done := make(chan error, 1)
	go func() { _, err := e.sync(context.Background()); done <- err }()
	waitFor(t, "the pause", func() bool {
		st, _ := ReadStatus(e.dev.ID)
		return st != nil && st.Stage == StagePaused
	})
	select {
	case err := <-done:
		t.Fatalf("sync ended while paused: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	installer.Process.Kill()
	installer.Wait()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := checkCard(t, e); len(st.Songs) != 4 || st.LastSync.IsZero() {
		t.Fatalf("final state %+v", st)
	}
}
