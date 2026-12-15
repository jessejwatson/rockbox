// SPDX-License-Identifier: GPL-2.0-or-later

package sync

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/firmware"
	"quaver/internal/usbstatus"
)

// B1-T16: a sync writes its progress to the card's USB status block.

type usbLog struct {
	mu     gosync.Mutex
	blocks []usbstatus.Block
	seqs   []uint32
}

func (l *usbLog) all() ([]usbstatus.Block, []uint32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]usbstatus.Block(nil), l.blocks...), append([]uint32(nil), l.seqs...)
}

// usbCard gives the card a status file, as the firmware makes it, and
// records the blocks a sync writes. every is usbstatus.Every for the test.
func usbCard(t *testing.T, e *env, every time.Duration) *usbLog {
	t.Helper()
	os.MkdirAll(filepath.Join(e.card, ".quaver"), 0o755)
	if err := os.WriteFile(usbstatus.Path(e.card), make([]byte, usbstatus.FileSize), 0o644); err != nil {
		t.Fatal(err)
	}
	return recordUSB(t, every)
}

func recordUSB(t *testing.T, every time.Duration) *usbLog {
	l := &usbLog{}
	oldOpen, oldEvery := openUSB, usbstatus.Every
	t.Cleanup(func() { openUSB, usbstatus.Every = oldOpen, oldEvery })
	usbstatus.Every = every
	openUSB = func(mount string, log *slog.Logger) *usbstatus.Writer {
		w, _ := usbstatus.OpenLog(mount, log)
		if w != nil {
			w.OnWrite = func(p []byte) {
				b, seq, err := usbstatus.Decode(p)
				if err != nil {
					t.Error(err)
				}
				l.mu.Lock()
				l.blocks, l.seqs = append(l.blocks, b), append(l.seqs, seq)
				l.mu.Unlock()
			}
		}
		return w
	}
	return l
}

// run is a sync as the agent and the CLI run it: Finish, then Close.
func (e *env) run(ctx context.Context) (*Result, error) {
	s, err := Open(ctx, e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	var r *Result
	if err = s.Prepare(ctx); err == nil {
		r, err = s.Execute(ctx)
	}
	s.Finish(false, r, err)
	return r, err
}

func (e *env) onCard() (usbstatus.Block, uint32) {
	e.t.Helper()
	b, err := os.ReadFile(usbstatus.Path(e.card))
	if err != nil || len(b) != usbstatus.FileSize {
		e.t.Fatalf("the status file: %d bytes, %v", len(b), err)
	}
	blk, seq, err := usbstatus.Decode(b)
	if err != nil {
		e.t.Fatal(err)
	}
	return blk, seq
}

// planning → syncing (seq and percent going up) → done.
func TestUSBStatusSync(t *testing.T) {
	e := newEnv(t)
	e.many(10)
	e.srv.OnFile = func(string) bool { time.Sleep(20 * time.Millisecond); return true }
	l := usbCard(t, e, 0) // every block, to see them all
	r, err := e.run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bs, seqs := l.all()
	if len(bs) < 5 {
		t.Fatalf("%d blocks", len(bs))
	}
	for i, s := range seqs {
		if s != uint32(i+1) {
			t.Fatalf("seq %v", seqs)
		}
	}
	if bs[0].State != usbstatus.Planning {
		t.Fatalf("first block %+v", bs[0])
	}
	order := map[usbstatus.State]int{usbstatus.Planning: 0, usbstatus.Syncing: 1, usbstatus.Done: 2}
	var last usbstatus.Block
	syncing, titled := 0, false
	for i, b := range bs {
		if o, ok := order[b.State]; !ok || o < order[last.State] {
			t.Fatalf("block %d: state %d after %d", i, b.State, last.State)
		}
		if b.State == usbstatus.Syncing {
			syncing++
			if b.Percent < last.Percent && last.State == usbstatus.Syncing || b.FilesDone < last.FilesDone {
				t.Fatalf("block %d went back: %+v after %+v", i, b, last)
			}
			if b.FilesTotal != uint32(r.Added) || b.BytesTotal == 0 {
				t.Fatalf("block %d totals: %+v, %d added", i, b, r.Added)
			}
			titled = titled || strings.Contains(b.Title, " – Many ") || strings.Contains(b.Title, " – Song ")
		}
		last = b
	}
	if syncing < 3 || !titled {
		t.Fatalf("%d syncing blocks, a song title %v", syncing, titled)
	}
	end, seq := e.onCard()
	if end.State != usbstatus.Done || end.Percent != 10000 || seq != uint32(len(bs)) ||
		end.Message != fmt.Sprintf("Done: %d added, 0 removed", r.Added) || end.FilesDone != uint32(r.Added) {
		t.Fatalf("on the card: %+v seq %d", end, seq)
	}
	// the next sync carries on from that seq, and a sync with nothing to
	// do still ends done
	l2 := recordUSB(t, 0)
	if _, err := e.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	bs2, seqs2 := l2.all()
	if seqs2[0] != seq+1 || bs2[len(bs2)-1].State != usbstatus.Done || bs2[len(bs2)-1].Percent != 10000 {
		t.Fatalf("second sync: %+v seqs %v", bs2, seqs2)
	}
}

// The progress agrees with the status file the TUI shows.
func TestUSBStatusAgreesWithStatus(t *testing.T) {
	st := &Status{Stage: StageRunning, Event: Event{Phase: "download"},
		Plan: &PlanInfo{Add: 9, Replace: 1, AddBytes: 4000}}
	dl := Event{Phase: "download", Done: 3, Total: 10, Bytes: 1000, TotalBytes: 4000, Song: "Alpha – Song s1"}
	b := usbBlock(st, dl)
	want := usbstatus.Block{State: usbstatus.Syncing, Percent: 2500, FilesDone: 3, FilesTotal: 10, BytesDone: 1000,
		BytesTotal: 4000, Title: "Alpha – Song s1", Message: "Downloading"}
	if b != want {
		t.Fatalf("%+v", b)
	}
	// before the first download: the plan's totals
	b = usbBlock(&Status{Stage: StageRunning, Event: Event{Phase: "remove"}, Plan: st.Plan}, Event{})
	if b.FilesTotal != 10 || b.BytesTotal != 4000 || b.Percent != 0 || b.Message != "Removing songs" {
		t.Fatalf("%+v", b)
	}
	// paused: the progress stays, with why
	st.Stage, st.Note = StagePaused, PausedFor
	if b = usbBlock(st, dl); b.State != usbstatus.Paused || b.Message != "Paused for firmware update" || b.Percent != 2500 {
		t.Fatalf("%+v", b)
	}
	// after the downloads: all done
	st.Stage, st.Note, st.Event.Phase = StageRunning, "", "lyrics"
	if b = usbBlock(st, dl); b.Percent != 10000 || b.Message != "Lyrics" {
		t.Fatalf("%+v", b)
	}
	// B1-T40: reading the podcast feeds, before the plan
	if b = usbBlock(&Status{Stage: StagePreparing, Event: Event{Phase: "podcasts"}}, Event{}); b.Message != "Reading podcast feeds" {
		t.Fatalf("%+v", b)
	}
	// no sizes: by files
	if b = usbBlock(&Status{Stage: StageRunning}, Event{Done: 1, Total: 4}); b.Percent != 2500 {
		t.Fatalf("%+v", b)
	}
}

func TestUSBStatusPaused(t *testing.T) {
	e := newEnv(t)
	l := usbCard(t, e, 0)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.PublishStage(StagePaused, PausedByUser)
	s.PublishStage(StageRunning, "")
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	s.Close()
	bs, _ := l.all()
	var states []usbstatus.State
	for _, b := range bs {
		if len(states) == 0 || states[len(states)-1] != b.State {
			states = append(states, b.State)
		}
		if b.State == usbstatus.Paused && b.Message != "Paused" {
			t.Fatalf("paused block %+v", b)
		}
	}
	want := []usbstatus.State{usbstatus.Planning, usbstatus.Paused, usbstatus.Syncing, usbstatus.Done}
	if len(states) != len(want) {
		t.Fatalf("states %v", states)
	}
	for i := range want {
		if states[i] != want[i] {
			t.Fatalf("states %v", states)
		}
	}
}

// A failed sync ends with error and the problem: its cause and next step.
func TestUSBStatusError(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	e := newEnv(t)
	e.many(40)
	e.srv.Type = "navidrome"
	e.srv.FileError = func(id string) (int, int, string) {
		return 500, 0, "Internal Server Error: open /music/Alpha/" + id + ".flac: permission denied"
	}
	usbCard(t, e, time.Second)
	if _, err := e.run(context.Background()); err == nil {
		t.Fatal("no error")
	}
	b, _ := e.onCard()
	if b.State != usbstatus.Error || !strings.HasPrefix(b.Message, "Server problem. Check the music folder permissions on the server") ||
		!strings.HasSuffix(b.Message, "…") || len(b.Message) > usbstatus.TextMax {
		t.Fatalf("on the card: %+v", b)
	}
	// a server that can't be reached, as the sync opens
	e2 := newEnv(t)
	usbCard(t, e2, time.Second)
	e2.srv.Close()
	if _, err := e2.run(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if b, _ := e2.onCard(); b.State != usbstatus.Error || !strings.HasPrefix(b.Message, "Can't reach the server. ") {
		t.Fatalf("unreachable: %+v", b)
	}
}

// A stopped or cancelled sync, or one quit at the plan, ends with none.
func TestUSBStatusStopped(t *testing.T) {
	e := newEnv(t)
	l := usbCard(t, e, 0)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.Close() // quit at the plan
	if b, _ := e.onCard(); b.State != usbstatus.None || b.Message != "" {
		t.Fatalf("quit at the plan: %+v", b)
	}
	if st, _ := ReadStatus(e.dev.ID); st == nil || st.Problem != nil || !strings.Contains(st.Err, "ended before syncing") {
		t.Fatalf("status after a quit at the plan: %+v", st)
	}
	if bs, _ := l.all(); bs[len(bs)-2].State != usbstatus.Planning {
		t.Fatalf("blocks %+v", bs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.srv.OnFile = func(string) bool { cancel(); return true }
	os.RemoveAll(filepath.Join(e.card, "Music"))
	e.many(5)
	if _, err := e.run(ctx); err == nil {
		t.Fatal("not cancelled")
	}
	if b, _ := e.onCard(); b.State != usbstatus.None {
		t.Fatalf("cancelled: %+v", b)
	}
}

// Without the file, or with one of another size (older firmware), the
// sync runs as before and the card isn't touched.
func TestUSBStatusNoFile(t *testing.T) {
	e := newEnv(t)
	l := recordUSB(t, 0)
	e.mustSync()
	if _, err := os.Stat(usbstatus.Path(e.card)); !os.IsNotExist(err) {
		t.Fatal("the sync made the status file")
	}
	old := bytes.Repeat([]byte{0xab}, 2048)
	os.WriteFile(usbstatus.Path(e.card), old, 0o644)
	e.srv.Stars["s5"] = true
	e.mustSync()
	if b, _ := os.ReadFile(usbstatus.Path(e.card)); !bytes.Equal(b, old) {
		t.Fatal("a 2048-byte status file was changed")
	}
	if bs, _ := l.all(); len(bs) != 0 {
		t.Fatalf("%d blocks written", len(bs))
	}
}

// At most one write a second of the same state (and every state change).
func TestUSBStatusThrottled(t *testing.T) {
	e := newEnv(t)
	e.many(30)
	e.srv.OnFile = func(string) bool { time.Sleep(15 * time.Millisecond); return true }
	l := usbCard(t, e, 300*time.Millisecond)
	start := time.Now()
	if _, err := e.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	bs, _ := l.all()
	syncing := 0
	for _, b := range bs {
		if b.State == usbstatus.Syncing {
			syncing++
		}
	}
	// first at once, then one per 300 ms at most
	if max := 1 + int(took/(300*time.Millisecond)) + 1; syncing > max || syncing < 1 {
		t.Fatalf("%d syncing writes in %s (at most %d)", syncing, took, max)
	}
	if end, _ := e.onCard(); end.State != usbstatus.Done {
		t.Fatalf("end %+v", end)
	}
}

// A long pause keeps writing, with a new seq, so the player doesn't take
// the sync for gone.
func TestUSBStatusHeartbeat(t *testing.T) {
	old := usbstatus.Heartbeat
	usbstatus.Heartbeat = 40 * time.Millisecond
	t.Cleanup(func() { usbstatus.Heartbeat = old })
	e := newEnv(t)
	l := usbCard(t, e, 10*time.Millisecond)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.PublishStage(StagePaused, PausedByUser)
	// nothing happens meanwhile but the heartbeat: wait for its writes, not
	// a fixed time (B1-T63: a loaded runner may write fewer in 300 ms)
	waitFor(t, "4 paused heartbeat writes", func() bool {
		bs, _ := l.all()
		paused := 0
		for _, b := range bs {
			if b.State == usbstatus.Paused {
				paused++
			}
		}
		return paused >= 4
	})
	s.PublishStage(StageRunning, "")
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	s.Close()
	bs, seqs := l.all()
	paused := 0
	for i, b := range bs {
		if b.State == usbstatus.Paused {
			paused++
		}
		if seqs[i] != uint32(i+1) {
			t.Fatalf("seqs %v", seqs)
		}
	}
	if paused < 4 {
		t.Fatalf("%d paused writes with a 40 ms heartbeat", paused)
	}
	if end, _ := e.onCard(); end.State != usbstatus.Done {
		t.Fatalf("end %+v", end)
	}
}

// The player's USB block, the terminal UI and `quaver sync` say the same
// words for a firmware install's pause (B1-T18).
func TestPausedWordingMatchesTerminal(t *testing.T) {
	if got, want := pausedMessage(PausedFor), "Paused for firmware update"; got != want {
		t.Fatalf("USB block says %q, the terminal %q", got, want)
	}
}

// lockedBuf is a log a sync's goroutines write to while the test reads it.
type lockedBuf struct {
	mu gosync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *lockedBuf) String() string               { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// B1-T19: the sync's own log (quaver.log) says what the USB status writer
// found and did: the block found, each state, the close; or why it was
// skipped.
func TestUSBStatusLogged(t *testing.T) {
	for _, withFile := range []bool{true, false} {
		e := newEnv(t)
		e.many(3)
		if withFile {
			os.MkdirAll(filepath.Join(e.card, ".quaver"), 0o755)
			os.WriteFile(usbstatus.Path(e.card), make([]byte, usbstatus.FileSize), 0o644)
		}
		var log lockedBuf
		deps := e.deps()
		deps.Log = slog.New(slog.NewTextHandler(&log, nil))
		ctx := context.Background()
		s, err := Open(ctx, e.card, e.srv.Client(), deps, false)
		if err != nil {
			t.Fatal(err)
		}
		var r *Result
		if err = s.Prepare(ctx); err == nil {
			r, err = s.Execute(ctx)
		}
		s.Finish(false, r, err)
		s.Close()
		if err != nil {
			t.Fatal(err)
		}
		out := log.String()
		if !withFile {
			if !strings.Contains(out, `msg="usb status: block skipped" path=`+usbstatus.Path(e.card)+" found=false size=-1 why=") ||
				strings.Contains(out, "usb status: state") {
				t.Fatalf("no file:\n%s", out)
			}
			continue
		}
		for _, want := range []string{`msg="usb status: block found" path=` + usbstatus.Path(e.card) + " found=true size=4096",
			`msg="usb status: state" state=planning`, `msg="usb status: state" state=syncing`,
			`msg="usb status: state" state=done seq=`, `msg="usb status: closed"`} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q in:\n%s", want, out)
			}
		}
		if n := strings.Count(out, "usb status:"); n > 12 {
			t.Fatalf("%d usb status lines for a 3-song sync:\n%s", n, out)
		}
	}
}

// B1-T53: a sync paused for a firmware install doesn't write the block
// (no paused block, no heartbeat): the installer shows its progress. It
// writes again at once when it carries on.
func TestUSBStatusYieldsToInstall(t *testing.T) {
	old := usbstatus.Heartbeat
	usbstatus.Heartbeat = 40 * time.Millisecond
	t.Cleanup(func() { usbstatus.Heartbeat = old })
	e := newEnv(t)
	l := usbCard(t, e, 10*time.Millisecond)
	s, err := Open(context.Background(), e.card, e.srv.Client(), e.deps(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	before, _ := l.all()
	s.PublishStage(StagePaused, PausedFor)
	// the installer's block, as quaver install writes it
	inst := OpenInstallUSB(e.card, nil)
	inst.Progress(firmware.Progress{Step: firmware.StepCopy, Text: "Copying 3 of 9 files", Fraction: 0.5})
	time.Sleep(300 * time.Millisecond)
	during, _ := l.all()
	if onCard, _ := e.onCard(); onCard.Kind != usbstatus.KindFirmware || onCard.Title != "Updating firmware: Copying 3 of 9 files" || onCard.Percent != 5000 {
		t.Fatalf("the install's block was overwritten: %+v", onCard)
	}
	inst.Finish("0.3.0", nil)
	s.PublishStage(StageRunning, "")
	r, err := s.Execute(context.Background())
	s.Finish(false, r, err)
	s.Close()
	for _, b := range during[len(before):] {
		if b.State == usbstatus.Paused {
			t.Fatalf("the paused sync wrote %+v", b)
		}
	}
	if end, _ := e.onCard(); end.State != usbstatus.Done || end.Kind != usbstatus.KindSync {
		t.Fatalf("end %+v", end)
	}
}
