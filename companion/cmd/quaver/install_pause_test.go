// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// TestHelperSlowSync is the child process of the install-during-sync tests:
// a slow sync (one file at a time) on $QUAVER_TEST_SYNC_CARD.
func TestHelperSlowSync(t *testing.T) {
	card := os.Getenv("QUAVER_TEST_SYNC_CARD")
	if card == "" {
		t.Skip("child process of TestInstallDuringSyncInAnotherProcess")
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

// slowSyncChild sets up a card and starts a slow sync on it in another
// process; wait returns its error and output once it exits.
func slowSyncChild(t *testing.T) (card, deviceID string, wait func() (string, error)) {
	t.Helper()
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	card = t.TempDir()
	d := config.NewDevice("Pause")
	d.Server, d.Username = "http://fake", "jesse"
	d.Libraries = []string{"1"}
	d.Playlists = config.Playlists{Mode: "selected", Include: []string{"gym"}}
	d.ArtSize = 0
	d.ReserveMB = 1
	if err := d.Save(card); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(card, ".rockbox"), 0o755)
	os.WriteFile(filepath.Join(card, ".rockbox", "config.cfg"), []byte("mine"), 0o644)
	child := exec.Command(os.Args[0], "-test.run=^TestHelperSlowSync$", "-test.v")
	child.Env = append(os.Environ(), "QUAVER_TEST_SYNC_CARD="+card)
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
	return card, d.ID, func() (string, error) {
		select {
		case err := <-exited:
			return out.String(), err
		case <-time.After(30 * time.Second):
			return out.String(), errors.New("the child sync never finished")
		}
	}
}

// fakeFirmware writes a firmware zip and its SHA256SUMS; bad adds a file
// outside .rockbox/, which passes the checksum but fails the install.
func fakeFirmware(t *testing.T, bad bool) (zipPath, sums string) {
	dir := t.TempDir()
	zipPath = filepath.Join(dir, "quaver-9.9.9-erosq.zip")
	f, _ := os.Create(zipPath)
	zw := zip.NewWriter(f)
	files := map[string]string{".rockbox/rockbox.erosq": "firmware 9.9.9", ".rockbox/config.cfg": "default",
		".rockbox/quaver.version": "9.9.9+abc1234\n"}
	if bad {
		files["Music/evil.flac"] = "x"
	}
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
	b, _ := os.ReadFile(zipPath)
	sum := sha256.Sum256(b)
	sums = filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(sums, []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), filepath.Base(zipPath))), 0o644)
	return zipPath, sums
}

// checkSyncedCard fails unless the sync finished with a state.json that
// matches the card and no partial files.
func checkSyncedCard(t *testing.T, card string) {
	t.Helper()
	st, err := device.LoadState(card)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Songs) != 12 || st.LastSync.IsZero() {
		t.Fatalf("state.json: %d songs, last sync %v", len(st.Songs), st.LastSync)
	}
	n := 0
	for id, s := range st.Songs {
		fi, err := os.Stat(filepath.Join(card, s.Path))
		if err != nil || fi.Size() != s.Size {
			t.Fatalf("%s: %s recorded at %d bytes: %v %v", id, s.Path, s.Size, fi, err)
		}
	}
	filepath.Walk(filepath.Join(card, "Music"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && !strings.HasSuffix(p, ".lrc") {
			n++
		}
		return nil
	})
	if n != len(st.Songs) {
		t.Fatalf("%d music files on the card, %d in state.json", n, len(st.Songs))
	}
	if parts, _ := filepath.Glob(filepath.Join(card, ".quaver", "tmp", "*")); len(parts) > 0 {
		t.Fatalf("partial files left: %v", parts)
	}
}

// The done-when of B1-T08: `quaver install` during a slow sync in another
// process pauses it at a file boundary, installs the firmware, and the sync
// then resumes and completes with a correct state.json.
func TestInstallDuringSyncInAnotherProcess(t *testing.T) {
	card, id, wait := slowSyncChild(t)
	zp, sums := fakeFirmware(t, false)
	out := &strings.Builder{}
	oldOut := installOut
	installOut = out
	defer func() { installOut = oldOut }()
	if err := run([]string{"install", card, "--zip", zp, "--sums", sums}); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	for _, want := range []string{"Pausing the sync…", "Installed 9.9.9+abc1234", "The sync carries on"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(card, ".rockbox", "rockbox.erosq")); string(b) != "firmware 9.9.9" {
		t.Fatalf("firmware not installed: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(card, ".rockbox", "config.cfg")); string(b) != "mine" {
		t.Fatal("settings overwritten")
	}
	if _, err := os.Stat(qsync.PausePath(id)); !os.IsNotExist(err) {
		t.Fatal("pause request left")
	}
	childOut, err := wait()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, childOut)
	}
	checkSyncedCard(t, card)
	st, _ := qsync.ReadStatus(id)
	if st == nil || !st.Finished || st.Err != "" {
		t.Fatalf("final status %+v", st)
	}
}

// A failed install still lets the paused sync resume and finish.
func TestFailedInstallResumesSync(t *testing.T) {
	card, id, wait := slowSyncChild(t)
	zp, sums := fakeFirmware(t, true)
	out := &strings.Builder{}
	oldOut := installOut
	installOut = out
	defer func() { installOut = oldOut }()
	err := run([]string{"install", card, "--zip", zp, "--sums", sums})
	if err == nil || !strings.Contains(err.Error(), "unexpected path") || !strings.Contains(out.String(), "Pausing the sync…") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, err := os.Stat(qsync.PausePath(id)); !os.IsNotExist(err) {
		t.Fatal("pause request left after a failed install")
	}
	if childOut, err := wait(); err != nil {
		t.Fatalf("child: %v\n%s", err, childOut)
	}
	checkSyncedCard(t, card)
}

// A lock that no running quaver acknowledges: a clear message, no install.
func TestInstallUnacknowledgedLock(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	if err := config.NewDevice("Old").Save(card); err != nil {
		t.Fatal(err)
	}
	unlock, err := device.Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	zp, sums := fakeFirmware(t, false)
	err = run([]string{"install", card, "--zip", zp, "--sums", sums})
	if !errors.Is(err, qsync.ErrNotPaused) || !strings.Contains(err.Error(), "Nothing was installed") {
		t.Fatalf("err = %v", err)
	}
	if device.FirmwareVersion(card) != "" {
		t.Fatal("installed anyway")
	}
}
