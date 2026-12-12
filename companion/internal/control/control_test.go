// SPDX-License-Identifier: GPL-2.0-or-later
package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

type fixture struct {
	srv  *fakesub.Server
	card string
	dev  *config.Device
	opts Options
	gate chan struct{} // closed: downloads go through
	once gosync.Once
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	old := FrameEvery
	FrameEvery = 10 * time.Millisecond
	t.Cleanup(func() { FrameEvery = old })
	s := fakesub.New()
	t.Cleanup(s.Close)
	for i := 1; i <= 6; i++ {
		id := fmt.Sprintf("p%02d", i)
		s.Songs = append(s.Songs, fakesub.Song{Folder: "1", Song: subsonic.Song{ID: id, Title: "Song " + id,
			Artist: "Ctl", AlbumArtist: "Ctl", Album: "Many", AlbumID: "al-Many", Track: i, DiscNumber: 1,
			Year: 2022, Size: 2000, Suffix: "flac", Duration: 100, BitRate: 900}})
	}
	card := t.TempDir()
	d := config.NewDevice("Ctl")
	d.Server, d.Username, d.Libraries, d.ReserveMB, d.ArtSize, d.EjectWhenDone = s.URL, s.User, []string{"1"}, 1, 0, false
	if err := d.Save(card); err != nil {
		t.Fatal(err)
	}
	f := &fixture{srv: s, card: card, dev: d, gate: make(chan struct{})}
	s.OnFile = func(string) bool { <-f.gate; return true }
	t.Cleanup(f.open)
	deps := qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Notify: func(string, string) {}, Eject: func(string) error { return nil }}
	f.opts = Options{Path: filepath.Join(t.TempDir(), "c.sock"), Version: "1.0", Kind: "tui", IdleClose: 50 * time.Millisecond,
		Owner: Config{Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
			return qsync.Open(ctx, mount, s.Client(), deps, false)
		}}}
	return f
}

// open lets the downloads through.
func (f *fixture) open() { f.once.Do(func() { close(f.gate) }) }

// until reads frames until cond holds.
func until(t *testing.T, s *Stream, what string, cond func(Frame) bool) Frame {
	t.Helper()
	done := make(chan Frame, 1)
	go func() {
		for {
			fr, err := s.Next()
			if err != nil {
				close(done)
				return
			}
			if cond(fr) {
				done <- fr
				return
			}
		}
	}()
	select {
	case fr, ok := <-done:
		if !ok {
			t.Fatalf("stream ended before %s", what)
		}
		return fr
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	return Frame{}
}

func checkState(t *testing.T, card string, want int) {
	t.Helper()
	st, err := device.LoadState(card)
	if err != nil || len(st.Songs) != want || st.LastSync.IsZero() {
		t.Fatalf("state.json: %d songs, last sync %v, %v", len(st.Songs), st.LastSync, err)
	}
}

// No owner: the first client becomes one and serves the socket; a second
// client (another TUI) follows the same sync; the plan is confirmed over
// the socket; the local owner stops serving once idle.
func TestLocalOwnerTwoClientsConfirmViaSocket(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	if a.Local == nil || a.Hello.PID != os.Getpid() || a.Hello.Kind != "tui" {
		t.Fatalf("A should own the syncs: %+v", a.Hello)
	}
	sa, err := a.Sync(f.card, true)
	if err != nil || !sa.Started {
		t.Fatalf("sync: %v %+v", err, sa)
	}
	plan := until(t, sa, "the plan", func(fr Frame) bool { return fr.Await })
	if plan.Status.Stage != qsync.StagePlanned || plan.Status.Plan == nil || plan.Status.Plan.Add != 9 {
		t.Fatalf("plan frame %+v", plan.Status)
	}

	b, err := Connect(f.opts)
	if err != nil || b.Local != nil || b.Hello.PID != os.Getpid() {
		t.Fatalf("B should be a client of A: %v %+v", err, b)
	}
	sb, err := b.Sync(f.card, true)
	if err != nil || sb.Started {
		t.Fatalf("B should follow A's sync: %v %+v", err, sb)
	}
	until(t, sb, "B sees the plan", func(fr Frame) bool { return fr.Await })

	if err := b.Confirm(f.card); err != nil { // either client may confirm
		t.Fatal(err)
	}
	f.open()
	for _, s := range []*Stream{sa, sb} {
		last, err := Wait(s, nil)
		if err != nil || !last.End || last.Status.Err != "" || last.Status.Result == nil || last.Status.Result.Added != 9 {
			t.Fatalf("last frame %+v %v", last.Status, err)
		}
		s.Close()
	}
	checkState(t, f.card, 9)
	b.Close()
	a.Close()
	select {
	case <-a.Local.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the local owner kept serving")
	}
	if _, err := Dial(f.opts.Path, "1.0"); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("socket still served: %v", err)
	}
}

// A client that started a sync and leaves at the plan cancels it.
func TestConfirmerLeavingCancels(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, _ := a.Sync(f.card, true)
	until(t, s, "the plan", func(fr Frame) bool { return fr.Await })
	s.Close()
	waitFor(t, "the lock to be released", func() bool { return device.ReadLock(f.card) == nil })
	st, _ := qsync.ReadStatus(f.dev.ID)
	if !st.Finished || !strings.Contains(st.Err, "ended before syncing") {
		t.Fatalf("status %+v", st)
	}
}

// A firmware install pauses the owner's sync over the socket, in the
// middle of a download; the sync then completes.
func TestInstallPausesViaSocket(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, _ := a.Sync(f.card, false)
	until(t, s, "downloading", func(fr Frame) bool { return fr.Status.Stage == qsync.StageRunning })
	time.Sleep(50 * time.Millisecond) // downloads in flight, hanging
	start := time.Now()
	if err := a.Pause(f.card, qsync.PausedFor); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("pause took %v", time.Since(start))
	}
	fr := until(t, s, "paused", func(fr Frame) bool { return fr.Status.Stage == qsync.StagePaused })
	if fr.Status.Note != qsync.PausedFor {
		t.Fatalf("note %q", fr.Status.Note)
	}
	f.open()
	if err := a.Resume(f.card, qsync.PausedFor); err != nil {
		t.Fatal(err)
	}
	last, err := Wait(s, nil)
	if err != nil || last.Status.Err != "" {
		t.Fatalf("%+v %v", last.Status, err)
	}
	checkState(t, f.card, 9)
}

// stop over the socket ends the sync cleanly.
func TestStopViaSocket(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, _ := a.Sync(f.card, false)
	until(t, s, "downloading", func(fr Frame) bool { return fr.Status.Stage == qsync.StageRunning })
	if err := a.Stop(f.card); err != nil {
		t.Fatal(err)
	}
	last, _ := Wait(s, nil)
	if !strings.Contains(last.Status.Err, "stopped") || device.ReadLock(f.card) != nil {
		t.Fatalf("after stop: %+v, lock %v", last.Status, device.ReadLock(f.card))
	}
}

// startAgent serves an agent of version v; shutdown ends it and, like
// launchd's KeepAlive, starts next (if any).
func startAgent(t *testing.T, f *fixture, v string, next func()) (cancel context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	o := f.opts
	o.Version = v
	ServeAgent(ctx, o, func() {
		cancel()
		if next != nil {
			time.Sleep(100 * time.Millisecond)
			next()
		}
	})
	waitFor(t, "agent "+v, func() bool { c, err := Dial(f.opts.Path, v); return err == nil && c.Hello.Version == v })
	return cancel
}

// A client of another version restarts the agent: it shuts down and the
// one its service manager starts serves the syncs.
func TestAgentRestartedOnVersionMismatch(t *testing.T) {
	f := newFixture(t)
	startAgent(t, f, "0.9", func() { startAgent(t, f, "1.0", nil) })
	o := f.opts
	var out strings.Builder
	o.Out, o.RestartWait = &out, 5*time.Second
	c, err := Connect(o)
	if err != nil {
		t.Fatal(err)
	}
	if c.Local != nil || c.Hello.Kind != "agent" || c.Hello.Version != "1.0" {
		t.Fatalf("connected to %+v (local %v)", c.Hello, c.Local != nil)
	}
	if !strings.Contains(out.String(), "runs quaver 0.9, not 1.0: restarting it") || !strings.Contains(out.String(), "now runs quaver 1.0") {
		t.Fatal(out.String())
	}
	// the new agent syncs
	f.open()
	s, err := c.Sync(f.card, false)
	if err != nil {
		t.Fatal(err)
	}
	if last, err := Wait(s, nil); err != nil || last.Status.Err != "" {
		t.Fatalf("%+v %v", last.Status, err)
	}
}

// An agent of another version that doesn't come back: this process owns
// the syncs, and says how to start the agent.
func TestAgentNotRestartedFallsBackToLocal(t *testing.T) {
	f := newFixture(t)
	startAgent(t, f, "0.9", nil)
	o := f.opts
	var out strings.Builder
	o.Out, o.RestartWait = &out, 500*time.Millisecond
	c, err := Connect(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Local == nil || !strings.Contains(out.String(), "brew services restart") {
		t.Fatalf("local %v\n%s", c.Local != nil, out.String())
	}
}

// The agent waits while a terminal UI serves the socket, then takes over.
func TestAgentTakesOverFromIdleLocalOwner(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil || a.Local == nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := f.opts
	o.Version = "1.0"
	ServeAgent(ctx, o, cancel)
	time.Sleep(100 * time.Millisecond)
	if c, _ := Dial(f.opts.Path, "1.0"); c == nil || c.Hello.Kind != "tui" {
		t.Fatal("the agent took the socket from a live local owner")
	}
	a.Close()
	waitFor(t, "the agent to serve", func() bool { c, err := Dial(f.opts.Path, "1.0"); return err == nil && c.Hello.Kind == "agent" })
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The socket is user-only.
func TestSocketPermissions(t *testing.T) {
	f := newFixture(t)
	a, err := Connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	fi, err := os.Stat(f.opts.Path)
	if err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("socket mode %v %v", fi.Mode(), err)
	}
}
