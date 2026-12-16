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
	"sync/atomic"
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

	mu     gosync.Mutex
	owners []*Owner // every owner a test made: stopped before the temp dirs go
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
	// B1-T11: a run that ended (cancelled, stopped) still writes its status
	// file and log into QUAVER_LOG_DIR as it closes. Stop every owner and
	// wait for its runs before the temp dirs are removed (cleanups run
	// last-in first-out, so this runs before the TempDir ones above).
	t.Cleanup(f.shutdown)
	return f
}

// connect is Connect, remembering an in-process owner for the cleanup.
func (f *fixture) connect(o Options) (*Conn, error) {
	c, err := Connect(o)
	if err == nil && c.Local != nil {
		f.track(c.Local.Owner)
	}
	return c, err
}

// agent is ServeAgent, remembering the agent's owner for the cleanup.
func (f *fixture) agent(ctx context.Context, o Options, shutdown func()) *Owner {
	owner := ServeAgent(ctx, o, shutdown)
	f.track(owner)
	return owner
}

func (f *fixture) track(o *Owner) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owners = append(f.owners, o)
}

// shutdown stops every owner's syncs and waits for them to end.
func (f *fixture) shutdown() {
	f.open() // no download left waiting at the gate
	f.mu.Lock()
	owners := f.owners
	f.mu.Unlock()
	for _, o := range owners {
		o.Shutdown(10 * time.Second)
	}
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
	a, err := f.connect(f.opts)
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

	b, err := f.connect(f.opts)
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
	a, err := f.connect(f.opts)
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
	var inFlight atomic.Int32 // downloads that reached the server (they hang on the gate)
	gated := f.srv.OnFile
	f.srv.OnFile = func(id string) bool { inFlight.Add(1); return gated(id) }
	a, err := f.connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, _ := a.Sync(f.card, false)
	until(t, s, "downloading", func(fr Frame) bool { return fr.Status.Stage == qsync.StageRunning })
	waitFor(t, "a download in flight", func() bool { return inFlight.Load() > 0 })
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
	a, err := f.connect(f.opts)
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
	f.agent(ctx, o, func() {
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
	c, err := f.connect(o)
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
	c, err := f.connect(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Local == nil || !strings.Contains(out.String(), "brew services restart "+ServiceName()+"\n") {
		t.Fatalf("local %v\n%s", c.Local != nil, out.String())
	}
	if strings.Contains(out.String(), "(or quaver)") {
		t.Fatalf("names both formulas:\n%s", out.String())
	}
}

// The brew services name follows the build's channel (B1-T18): a beta
// build says quaver-beta, a stable one quaver.
func TestServiceNameFollowsBuildChannel(t *testing.T) {
	old := config.DefaultChannel
	defer func() { config.DefaultChannel = old }()
	for ch, want := range map[string]string{"beta": "quaver-beta", "": "quaver", "stable": "quaver"} {
		config.DefaultChannel = ch
		if got := ServiceName(); got != want {
			t.Errorf("channel %q: %q, want %q", ch, got, want)
		}
	}
}

// The agent waits while a terminal UI serves the socket, then takes over.
func TestAgentTakesOverFromIdleLocalOwner(t *testing.T) {
	f := newFixture(t)
	a, err := f.connect(f.opts)
	if err != nil || a.Local == nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := f.opts
	o.Version = "1.0"
	f.agent(ctx, o, cancel)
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
	a, err := f.connect(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	fi, err := os.Stat(f.opts.Path)
	if err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("socket mode %v %v", fi.Mode(), err)
	}
}

// B1-T11: serving the socket must not touch the process's umask. A sync in
// the same process creating folders meanwhile (the TUI's in-process owner)
// got them without the x bit, and then "mkdir ...: permission denied".
func TestListenLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(t.TempDir(), "c.sock")
	stop := make(chan struct{})
	made := make(chan string, 1)
	go func() {
		defer close(made)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			p := filepath.Join(dir, fmt.Sprint(i), "inner")
			if err := os.MkdirAll(p, 0o755); err != nil {
				made <- err.Error()
				return
			}
		}
	}()
	for i := 0; i < 200; i++ {
		l, err := listen(sock)
		if err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm()&0o077 != 0 {
			t.Fatalf("socket mode %v %v", fi.Mode(), err)
		}
		l.Close()
	}
	close(stop)
	if err, bad := <-made; bad {
		t.Fatalf("a folder made while serving: %s", err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		fi, _ := os.Stat(filepath.Join(dir, e.Name()))
		if fi.Mode().Perm()&0o700 != 0o700 {
			t.Fatalf("%s made with mode %v", e.Name(), fi.Mode())
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(sock), ".sock-*")); len(left) > 0 {
		t.Fatalf("bind folders left: %v", left)
	}
}

// B1-T14: Done means the local owner has stopped serving: the socket is
// gone, and a client that dials then gets ErrNoOwner (so it can become the
// owner), never a connection the closing listener drops ("broken pipe").
// Done used to be signalled before the listener closed.
func TestDoneMeansNotServing(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "c.sock")
	for i := range 20 {
		l, err := StartLocal(Options{Path: path, Version: "1.0", Kind: "tui", IdleClose: time.Millisecond,
			Owner: Config{Open: func(context.Context, string) (*qsync.Session, error) { return nil, errors.New("unused") }}})
		if err != nil {
			t.Fatal(i, err)
		}
		l.Release()
		select {
		case <-l.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("the local owner kept serving")
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("run %d: the socket is still there after Done: %v", i, err)
		}
		if _, err := Dial(path, "1.0"); !errors.Is(err, ErrNoOwner) {
			t.Fatalf("run %d: dial after Done: %v", i, err)
		}
	}
}

// B1-T12: a sync that fails as it opens (the server can't be reached, a
// bad login) reports its problem, with the right cause, in the last frame.
func TestOpenFailureProblem(t *testing.T) {
	for _, c := range []struct {
		name    string
		breakIt func(f *fixture, c *subsonic.Client)
		cause   qsync.Cause
	}{
		{"unreachable", func(f *fixture, c *subsonic.Client) { c.Retries = 0; f.srv.Close() }, qsync.CauseConnect},
		{"bad login", func(f *fixture, c *subsonic.Client) { c.Password = "wrong" }, qsync.CauseLogin},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.open()
			cl := f.srv.Client()
			c.breakIt(f, cl)
			o := NewOwner(Config{Log: f.opts.Owner.Log, Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
				return qsync.Open(ctx, mount, cl, qsync.Deps{Notify: func(string, string) {}}, false)
			}})
			f.track(o)
			fr := o.Run(context.Background(), f.card)
			p := fr.Status.Problem
			if !fr.End || fr.Status.Err == "" || p == nil || p.Cause != c.cause || fr.Status.Err != p.Summary() {
				t.Fatalf("frame %+v problem %+v", fr.Status, p)
			}
		})
	}
}

// B1-T73: the owner a client connected to stops serving (another quaver's,
// idle after its sync) before the client asks for its sync: the client
// becomes the owner, and the sync starts. It said "no quaver serves the
// control socket" instead.
func TestSyncAfterTheOwnerLeft(t *testing.T) {
	f := newFixture(t)
	f.open()
	old, err := StartLocal(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	f.track(old.Owner)
	var locals []*Local
	o := f.opts
	o.OnLocal = func(l *Local) { locals = append(locals, l); f.track(l.Owner) }
	c, err := Connect(o)
	if err != nil || c.Local != nil {
		t.Fatalf("not the old owner's client: %v", err)
	}
	old.Release()
	<-old.Done()
	if _, err := c.Client.Sync(f.card, false); !errors.Is(err, ErrNoOwner) { // what it got before
		t.Fatalf("the old owner answered: %v", err)
	}
	s, err := c.Sync(f.card, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(locals) != 1 || c.Local != locals[0] || !s.Started {
		t.Errorf("owners %v, started %v", locals, s.Started)
	}
	fr, err := Wait(s, nil)
	if err != nil || fr.Status.Err != "" {
		t.Fatalf("%v %q", err, fr.Status.Err)
	}
	c.Close()
	<-c.Local.Done()
}

// B1-T73: a server doesn't close while it takes a request for a sync, and
// takes none once it has closed.
func TestCloseIfIdle(t *testing.T) {
	f := newFixture(t)
	l, err := StartLocal(f.opts)
	if err != nil {
		t.Fatal(err)
	}
	f.track(l.Owner)
	if !l.Server.begin() || l.Server.CloseIfIdle() {
		t.Fatal("closed under a client asking for a sync")
	}
	l.Server.end()
	if !l.Server.CloseIfIdle() || l.Server.begin() {
		t.Fatal("still serving")
	}
	if _, err := Dial(f.opts.Path, "1.0"); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("dial: %v", err)
	}
	l.Release()
	<-l.Done()
}
