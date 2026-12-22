// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/control"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

func TestMain(m *testing.M) {
	// never the user's real config folder (and control socket), nor their
	// log folder (B1-T96: the commands' log, quaver.log). A test's child
	// process (this binary again) keeps its parent's folders, which its
	// test may have set: QUAVER_TEST_HOME_DIRS marks them as the tests'.
	var dir string
	if os.Getenv("QUAVER_TEST_HOME_DIRS") == "" {
		dir, _ = os.MkdirTemp("", "quaver-cmd-test")
		os.Setenv("QUAVER_CONFIG_DIR", dir)
		os.Setenv("QUAVER_LOG_DIR", filepath.Join(dir, "logs"))
		os.Setenv("QUAVER_TEST_HOME_DIRS", "1")
	}
	// never the computer's real disks (B1-T70): mount_test.go's tests fake them
	localMount = func(*config.Config) *device.LocalMount { return &device.LocalMount{} }
	code := m.Run()
	if dir != "" {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

type ownerFixture struct {
	srv  *fakesub.Server
	card string
	sock string
	cfg  control.Config
	gate chan struct{}
	stop chan struct{}
}

// newOwnerFixture: a card, a fake server whose downloads wait for gate, and
// the owner config that syncs it.
func newOwnerFixture(t *testing.T) *ownerFixture {
	t.Helper()
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	old := control.FrameEvery
	control.FrameEvery = 10 * time.Millisecond
	t.Cleanup(func() { control.FrameEvery = old })
	f := &ownerFixture{srv: fakesub.New(), card: t.TempDir(), sock: filepath.Join(t.TempDir(), "c.sock"),
		gate: make(chan struct{}), stop: make(chan struct{})}
	t.Cleanup(f.srv.Close)
	t.Cleanup(func() { close(f.stop) }) // before the server's Close (cleanups run last-in first)
	for i := 1; i <= 4; i++ {
		id := fmt.Sprintf("o%02d", i)
		f.srv.Songs = append(f.srv.Songs, fakesub.Song{Folder: "1", Song: subsonic.Song{ID: id, Title: "Song " + id,
			Artist: "Own", AlbumArtist: "Own", Album: "Er", AlbumID: "al-Er", Track: i, DiscNumber: 1,
			Year: 2022, Size: 2000, Suffix: "flac", Duration: 100, BitRate: 900}})
	}
	f.srv.OnFile = func(string) bool {
		select {
		case <-f.gate:
			return true
		case <-f.stop:
			return false
		}
	}
	d := config.NewDevice("Own")
	d.Server, d.Username, d.Libraries, d.ReserveMB, d.ArtSize, d.EjectWhenDone = f.srv.URL, f.srv.User, []string{"1"}, 1, 0, false
	if err := d.Save(f.card); err != nil {
		t.Fatal(err)
	}
	deps := qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Notify: func(string, string) {}, Eject: func(string) error { return nil }}
	f.cfg = control.Config{Open: func(ctx context.Context, mount string) (*qsync.Session, error) {
		return qsync.Open(ctx, mount, f.srv.Client(), deps, false)
	}}
	oldPath := socketPath
	socketPath = func() string { return f.sock }
	t.Cleanup(func() { socketPath = oldPath })
	return f
}

func (f *ownerFixture) open() {
	select {
	case <-f.gate:
	default:
		close(f.gate)
	}
}

func syncedSongs(t *testing.T, card string) int {
	t.Helper()
	st, err := device.LoadState(card)
	if err != nil || st.LastSync.IsZero() {
		t.Fatalf("state.json not committed: %v", err)
	}
	return len(st.Songs)
}

// No agent: quaver sync owns the sync in-process and serves the socket
// meanwhile (another client finds it); the plan is confirmed on stdin,
// through the socket.
func TestCLISyncInProcessServesSocket(t *testing.T) {
	f := newOwnerFixture(t)
	stdin = strings.NewReader("y\n")
	defer func() { stdin = os.Stdin }()
	conn, err := control.Connect(control.Options{Path: f.sock, Version: Version, Kind: "cli", Owner: f.cfg})
	if err != nil || conn.Local == nil {
		t.Fatalf("expected to own the syncs: %v", err)
	}
	defer conn.Local.Shutdown(5 * time.Second)
	out := &strings.Builder{}
	type result struct {
		r   *qsync.Result
		err error
	}
	done := make(chan result, 1)
	go func() {
		r, err := syncViaOwner(context.Background(), out, conn, f.card, false)
		done <- result{r, err}
	}()
	// another client (an install, a TUI) finds this process as the owner
	waitCond(t, "the sync to run", func() bool {
		c, err := control.Dial(f.sock, Version)
		if err != nil || c.Hello.Kind != "cli" || c.Hello.PID != os.Getpid() {
			return false
		}
		runs, _ := c.Runs()
		st, _ := qsync.ReadStatus(mustDevice(t, f.card).ID)
		return len(runs) == 1 && st != nil && st.Stage == qsync.StageRunning
	})
	f.open()
	res := <-done
	if res.err != nil || res.r == nil || res.r.Added != 7 {
		t.Fatalf("sync: %+v %v\n%s", res.r, res.err, out)
	}
	if !strings.Contains(out.String(), "Continue? [y/N]") || !strings.Contains(out.String(), "Add: 7") {
		t.Fatal(out.String())
	}
	if n := syncedSongs(t, f.card); n != 7 {
		t.Fatalf("%d songs", n)
	}
}

func mustDevice(t *testing.T, card string) *config.Device {
	d, err := config.LoadDevice(card)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// With the agent running, quaver sync doesn't sync in-process: it follows
// the agent's sync of the card; ctrl-c stops watching, not the sync.
func TestCLIFollowsAgentSync(t *testing.T) {
	f := newOwnerFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner := control.ServeAgent(ctx, control.Options{Path: f.sock, Version: Version, Owner: f.cfg}, cancel)
	waitCond(t, "the agent", func() bool { c, err := control.Dial(f.sock, Version); return err == nil && c.Hello.Kind == "agent" })
	agentDone := make(chan control.Frame, 1)
	go func() { agentDone <- owner.Run(ctx, f.card) }()
	waitCond(t, "the agent's sync", func() bool {
		st, _ := qsync.ReadStatus(mustDevice(t, f.card).ID)
		return st != nil && st.Stage == qsync.StageRunning
	})

	conn, err := control.Connect(control.Options{Path: f.sock, Version: Version, Kind: "cli", Owner: f.cfg})
	if err != nil || conn.Local != nil {
		t.Fatalf("should be a client of the agent: %v", err)
	}
	out := &lockedBuf{}
	wctx, stopWatching := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := syncViaOwner(wctx, out, conn, f.card, false); done <- err }()
	waitCond(t, "following", func() bool { return strings.Contains(out.String(), "following it") })
	stopWatching() // ctrl-c
	<-done
	if !strings.Contains(out.String(), "the background agent") || !strings.Contains(out.String(), "the sync carries on") {
		t.Fatal(out.String())
	}
	f.open()
	if fr := <-agentDone; fr.Status.Err != "" || fr.Status.Result == nil || fr.Status.Result.Added != 7 {
		t.Fatalf("the agent's sync: %+v", fr.Status)
	}
}

// quaver install pauses the owner's sync through the socket, installs,
// and the sync carries on; quaver sync pause/resume/stop use the socket too.
func TestInstallAndSyncControlViaSocket(t *testing.T) {
	f := newOwnerFixture(t)
	l, err := control.StartLocal(control.Options{Path: f.sock, Version: Version, Kind: "tui", Owner: f.cfg})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Shutdown(5 * time.Second)
	c, err := control.Dial(f.sock, Version)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Sync(f.card, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id := mustDevice(t, f.card).ID
	waitCond(t, "downloading", func() bool { st, _ := qsync.ReadStatus(id); return st != nil && st.Stage == qsync.StageRunning })

	// quaver sync pause / resume, through the socket
	if err := run([]string{"sync", "pause", "--device", f.card}); err != nil {
		t.Fatal(err)
	}
	if st, _ := qsync.ReadStatus(id); st.Stage != qsync.StagePaused || st.Note != qsync.PausedByUser {
		t.Fatalf("after pause: %s %q", st.Stage, st.Note)
	}
	if err := run([]string{"sync", "resume", "--device", f.card}); err != nil {
		t.Fatal(err)
	}

	// quaver install: paused through the socket within moments
	zp, sums := fakeFirmware(t, false)
	out := captureInstall(t)
	start := time.Now()
	if err := run([]string{"install", f.card, "--zip", zp, "--sums", sums}); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("install took %v", took)
	}
	if device.FirmwareVersion(f.card) == "" || !strings.Contains(out.String(), "The sync carries on") {
		t.Fatalf("not installed:\n%s", out)
	}
	f.open()
	last, err := control.Wait(s, nil)
	if err != nil || last.Status.Err != "" {
		t.Fatalf("sync after the install: %+v %v", last.Status, err)
	}
	if n := syncedSongs(t, f.card); n != 7 {
		t.Fatalf("%d songs", n)
	}
}

// quaver checks the agent's version over the socket: one of another
// version is shut down and the new one (brew services) reported.
func TestCheckAgentRestartsViaSocket(t *testing.T) {
	f := newOwnerFixture(t)
	oldV, oldW := Version, AgentRestartWait
	Version, AgentRestartWait = "0.2.0-beta.70", 5*time.Second
	defer func() { Version, AgentRestartWait = oldV, oldW }()
	var startNew func()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	control.ServeAgent(ctx, control.Options{Path: f.sock, Version: "0.2.0-beta.69", Owner: f.cfg}, func() {
		cancel()
		time.Sleep(100 * time.Millisecond)
		startNew()
	})
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	startNew = func() {
		control.ServeAgent(ctx2, control.Options{Path: f.sock, Version: "0.2.0-beta.70", Owner: f.cfg}, cancel2)
	}
	waitCond(t, "the old agent", func() bool {
		c, err := control.Dial(f.sock, "x")
		return err == nil && c.Hello.Version == "0.2.0-beta.69"
	})
	out := &strings.Builder{}
	checkAgent(out)
	if !strings.Contains(out.String(), "runs quaver 0.2.0-beta.69, not 0.2.0-beta.70: restarting it") ||
		!strings.Contains(out.String(), "now runs quaver 0.2.0-beta.70") {
		t.Fatal(out.String())
	}
}

// lockedBuf is a strings.Builder safe to read while another goroutine writes.
type lockedBuf struct {
	mu gosync.Mutex
	b  strings.Builder
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
