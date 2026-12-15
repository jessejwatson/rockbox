// SPDX-License-Identifier: GPL-2.0-or-later
package tui

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	"quaver/internal/firmware"
	"quaver/internal/subsonic"
	qsync "quaver/internal/sync"
)

// TestHelperUpdatesSlowSync is the child process of
// TestUpdateDuringSyncInAnotherProcess: a slow sync on $QUAVER_TEST_UPD_CARD.
func TestHelperUpdatesSlowSync(t *testing.T) {
	card := os.Getenv("QUAVER_TEST_UPD_CARD")
	if card == "" {
		t.Skip("child process of TestUpdateDuringSyncInAnotherProcess")
	}
	s := fakesub.New()
	defer s.Close()
	for i := 1; i <= 8; i++ { // more files than download workers
		id := fmt.Sprintf("p%02d", i)
		s.Songs = append(s.Songs, fakesub.Song{Folder: "1", Song: subsonic.Song{ID: id, Title: "Song " + id,
			Artist: "Pause", AlbumArtist: "Pause", Album: "Many", AlbumID: "al-Many", Track: i, DiscNumber: 1,
			Year: 2022, Size: 2000, Suffix: "flac", Duration: 100, BitRate: 900}})
	}
	var one gosync.Mutex
	s.OnFile = func(string) bool { one.Lock(); defer one.Unlock(); time.Sleep(300 * time.Millisecond); return true }
	deps := qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Notify: func(string, string) {}, Eject: func(string) error { return errors.New("no eject in tests") }}
	sess, err := qsync.Open(context.Background(), card, s.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := sess.Execute(context.Background())
	sess.Finish(false, r, err)
	if err != nil {
		t.Fatal(err)
	}
}

// fakeRelease serves a firmware zip and its SHA256SUMS.
func fakeRelease(t *testing.T) *firmware.Release {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{".rockbox/rockbox.erosq": "firmware 9.9.9", ".rockbox/quaver.version": "9.9.9+abc1234\n"} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	z := buf.Bytes()
	sum := sha256.Sum256(z)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/quaver-9.9.9-erosq.zip":
			w.Write(z)
		case "/SHA256SUMS":
			fmt.Fprintf(w, "%s  quaver-9.9.9-erosq.zip\n", hex.EncodeToString(sum[:]))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &firmware.Release{Tag: "v9.9.9", ZipName: "quaver-9.9.9-erosq.zip", ZipURL: srv.URL + "/quaver-9.9.9-erosq.zip", SumsURL: srv.URL + "/SHA256SUMS"}
}

// The done-when of B1-T08 for the TUI: installing from the Updates screen
// during a slow sync in another process pauses it at a file boundary, says
// so, installs, and the sync resumes and completes with a correct state.json.
func TestUpdateDuringSyncInAnotherProcess(t *testing.T) {
	f := newFixture(t)
	d, err := config.LoadDevice(f.card)
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestHelperUpdatesSlowSync$", "-test.v")
	child.Env = append(os.Environ(), "QUAVER_TEST_UPD_CARD="+f.card) // QUAVER_LOG_DIR is inherited
	out := &strings.Builder{}
	child.Stdout, child.Stderr = out, out
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	t.Cleanup(func() { child.Process.Kill() })
	deadline := time.Now().Add(20 * time.Second)
	for {
		st, _ := qsync.ReadStatus(d.ID)
		if st != nil && st.PID == child.Process.Pid && st.Event.Phase == "download" && st.Event.Done >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child never started downloading:\n" + out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	m := New(f.env)
	u := newUpdates(m, f.card)
	u.rel = fakeRelease(t)
	cmd := u.update(m, key("enter"))
	if cmd == nil || !strings.Contains(u.busy, "Downloading and verifying") {
		t.Fatalf("enter: busy %q", u.busy)
	}
	cmd = u.update(m, settle(t, u, m, cmd)) // downloaded and verified: the sync is still running
	if cmd == nil || !strings.Contains(u.busy, "Pausing the sync") || !strings.Contains(u.view(m), "Pausing the sync") {
		t.Fatalf("after download: busy %q err %v", u.busy, u.err)
	}
	msg := settle(t, u, m, cmd)
	if im, ok := msg.(installedMsg); !ok || im.err != nil || !im.paused {
		t.Fatalf("install: %#v", msg)
	}
	u.update(m, msg)
	if v := u.view(m); u.err != nil || !strings.Contains(v, "Installed 9.9.9+abc1234") || !strings.Contains(v, "The sync carries on") {
		t.Fatalf("err %v\n%s", u.err, v)
	}
	if b, _ := os.ReadFile(filepath.Join(f.card, ".rockbox", "rockbox.erosq")); string(b) != "firmware 9.9.9" {
		t.Fatalf("firmware not installed: %q", b)
	}
	if _, err := os.Stat(qsync.PausePath(d.ID)); !os.IsNotExist(err) {
		t.Fatal("pause request left")
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("child: %v\n%s", err, out)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the sync never finished:\n" + out.String())
	}
	st, err := device.LoadState(f.card)
	if err != nil || len(st.Songs) < 9 || st.LastSync.IsZero() {
		t.Fatalf("state.json: %v %+v", err, st)
	}
	for id, s := range st.Songs {
		if fi, err := os.Stat(filepath.Join(f.card, s.Path)); err != nil || fi.Size() != s.Size {
			t.Fatalf("%s: %s recorded at %d bytes: %v", id, s.Path, s.Size, err)
		}
	}
	if parts, _ := filepath.Glob(filepath.Join(f.card, ".quaver", "tmp", "*")); len(parts) > 0 {
		t.Fatalf("partial files left: %v", parts)
	}
	if st, _ := qsync.ReadStatus(d.ID); st == nil || !st.Finished || st.Err != "" {
		t.Fatalf("final status %+v", st)
	}
}

// A lock no running quaver acknowledges: the Updates screen shows why and
// installs nothing.
func TestUpdateUnacknowledgedLock(t *testing.T) {
	f := newFixture(t)
	unlock, err := device.Lock(f.card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	m := New(f.env)
	u := newUpdates(m, f.card)
	u.rel = fakeRelease(t)
	cmd := u.update(m, key("enter"))
	cmd = u.update(m, settle(t, u, m, cmd))
	u.update(m, settle(t, u, m, cmd))
	if v := u.view(m); !errors.Is(u.err, qsync.ErrNotPaused) || !strings.Contains(v, "Nothing was installed") {
		t.Fatalf("err %v\n%s", u.err, v)
	}
	if device.FirmwareVersion(f.card) != "" {
		t.Fatal("installed anyway")
	}
}

// settle runs cmd and the install's progress messages after it (B1-T53),
// and returns the first message that isn't progress. The progress seen is
// checked: never going back, 100% only at the end.
func settle(t *testing.T, u *updates, m *Model, cmd tea.Cmd) tea.Msg {
	t.Helper()
	last := -1
	for {
		msg := cmd()
		pm, ok := msg.(fwProgressMsg)
		if !ok {
			return msg
		}
		if pct := pm.p.Percent(); pct < last {
			t.Fatalf("the bar went back: %d after %d", pct, last)
		} else {
			last = pct
		}
		cmd = u.update(m, msg)
		if v := u.view(m); !strings.Contains(v, pm.p.Text) || !strings.Contains(v, fmt.Sprintf("%d%%", pm.p.Percent()/100)) {
			t.Fatalf("the screen doesn't show %+v:\n%s", pm.p, v)
		}
	}
}

// B1-T53: the sync screen shows the automatic update's bar while it
// installs, with its percent and step.
func TestSyncScreenFirmwareProgress(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	s := newSyncScreen(m, f.card)
	s.st.Stage = qsync.StagePreparing
	s.st.Event = qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepCopy, Text: "Copying 412 of 980 files", Fraction: 0.4213})
	var b strings.Builder
	s.render(&b, 100)
	v := b.String()
	for _, want := range []string{"Updating firmware on the player, before the sync", "42%  Copying 412 of 980 files", "█"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, v)
		}
	}
	s.st.Event = qsync.Event{Phase: qsync.PhaseFirmware} // still checking: no bar
	b.Reset()
	s.render(&b, 100)
	if v := b.String(); !strings.Contains(v, "Preparing (firmware)") || strings.Contains(v, "%") {
		t.Fatalf("checking:\n%s", v)
	}
}

// B1-T56: the sync screen's heading is "Updating firmware" while the
// automatic update installs, and "Syncing" before (the check) and after,
// as on the player's USB screen. A watched background sync's too.
func TestSyncScreenTitleUpdatingFirmware(t *testing.T) {
	f := newFixture(t)
	m := New(f.env)
	for _, watched := range []bool{false, true} {
		s := newSyncScreen(m, f.card)
		if watched {
			s.stage, s.live, s.watched = "watching", true, true
		}
		for _, c := range []struct {
			stage string
			ev    qsync.Event
			want  string
		}{
			{qsync.StagePreparing, qsync.Event{Phase: qsync.PhaseFirmware}, "Syncing"}, // checking for one
			{qsync.StagePreparing, qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepDownload, Text: "Downloading 2 of 6 MB", Fraction: 0.1}), "Updating firmware"},
			{qsync.StagePreparing, qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepCopy, Text: "Copying 3 of 9 files", Fraction: 0.6}), "Updating firmware"},
			{qsync.StagePreparing, qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepDone, Text: "Installed 0.3.0 (9 files)", Fraction: 1}), "Updating firmware"},
			{qsync.StagePreparing, qsync.Event{Phase: "upload"}, "Syncing"}, // the sync proper
			{qsync.StageRunning, qsync.Event{Phase: "download", Done: 1, Total: 3}, "Syncing"},
			{qsync.StagePaused, qsync.Event{Phase: qsync.PhasePaused}, "Paused"},
			{qsync.StageDone, qsync.Event{}, "Sync"},
		} {
			s.st.Stage, s.st.Event = c.stage, c.ev
			if got := s.title(); got != c.want {
				t.Errorf("watched %v, %s %+v: %q, want %q", watched, c.stage, c.ev, got, c.want)
			}
		}
	}
	// in the breadcrumb
	s := newSyncScreen(m, f.card)
	s.st.Event = qsync.FirmwareEvent(firmware.Progress{Step: firmware.StepCopy, Text: "Copying", Fraction: 0.5})
	m.stack = append(m.stack, s)
	if v := m.View(); !strings.Contains(v, "Home › Updating firmware") {
		t.Fatal(v)
	}
}
