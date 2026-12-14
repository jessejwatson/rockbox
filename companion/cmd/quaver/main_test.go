// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
	"quaver/internal/fakesub"
	qsync "quaver/internal/sync"
	"quaver/internal/usbstatus"
)

func TestCommands(t *testing.T) {
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	for _, c := range [][]string{{"version"}, {"help"}, {"status"}} {
		if err := run(c); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
	}
	if err := run([]string{"nope"}); err == nil {
		t.Fatal("unknown command accepted")
	}
	if err := run([]string{"sync", "--device", t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not set up") {
		t.Fatal(err)
	}
	card := t.TempDir()
	config.NewDevice("x").Save(card)
	// no server profile: clear error, no lock left behind
	if err := run([]string{"sync", "--device", card, "--dry-run"}); err == nil || !strings.Contains(err.Error(), "no server profile") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(card, ".quaver", "sync.lock")); !os.IsNotExist(err) {
		t.Fatal("lock left")
	}
	if err := run([]string{"install"}); err == nil {
		t.Fatal("install without path accepted")
	}
}

// B1-T06: `quaver sync` on a card another sync holds says what it's doing.
func TestPrintBackground(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	card := t.TempDir()
	unlock, err := device.Lock(card)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	var b strings.Builder
	printBackground(&b, "dev", card)
	if !strings.Contains(b.String(), "doesn't report progress") {
		t.Fatal(b.String())
	}
	host, _ := os.Hostname()
	st := qsync.Status{DeviceID: "dev", PID: os.Getpid(), Host: host, Started: time.Now(), Updated: time.Now(),
		Event: qsync.Event{Phase: "download", Done: 2, Total: 9, File: "Music/a.flac"}}
	j, _ := json.Marshal(st)
	os.WriteFile(qsync.StatusPath("dev"), j, 0o644)
	b.Reset()
	printBackground(&b, "dev", card)
	if !strings.Contains(b.String(), "a background sync is running") || !strings.Contains(b.String(), "download 2/9") {
		t.Fatal(b.String())
	}
}

// syncWriter is a strings.Builder safe for a writer and a reader goroutine.
type syncWriter struct {
	mu gosync.Mutex
	b  strings.Builder
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}
func (w *syncWriter) String() string { w.mu.Lock(); defer w.mu.Unlock(); return w.b.String() }

// B1-T07: `quaver sync` on a card a background sync holds prints its plan
// and live progress, the way it prints its own, until it's done.
func TestFollowBackground(t *testing.T) {
	t.Setenv("QUAVER_LOG_DIR", t.TempDir())
	srv := fakesub.New()
	defer srv.Close()
	card := t.TempDir()
	d := config.NewDevice("H2")
	d.Server, d.Username, d.Libraries, d.EjectWhenDone, d.ReserveMB = srv.URL, srv.User, []string{"1"}, false, 1
	d.Save(card)
	release := make(chan bool)
	srv.OnFile = func(string) bool { return <-release }
	defer func() { // never leave downloads blocked
		go func() {
			for {
				select {
				case release <- true:
				case <-time.After(time.Second):
					return
				}
			}
		}()
	}()
	deps := qsync.Deps{FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Notify: func(string, string) {}, Eject: func(string) error { return nil }}
	bg, err := qsync.Open(context.Background(), card, srv.Client(), deps, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bg.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := &syncWriter{}
	followed := make(chan bool)
	go func() {
		followBackground(context.Background(), out, d.ID, card, 10*time.Millisecond)
		close(followed)
	}()
	ran := make(chan *qsync.Result)
	go func() {
		r, err := bg.Execute(context.Background())
		bg.Finish(false, r, err)
		bg.Close()
		ran <- r
	}()
	release <- true
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "download 1/") {
		if time.Now().After(deadline) {
			t.Fatalf("no live progress:\n%q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	for i := 0; i < 2; i++ {
		release <- true
	}
	r := <-ran
	select {
	case <-followed:
	case <-time.After(5 * time.Second):
		t.Fatalf("still following:\n%q", out.String())
	}
	got := out.String()
	for _, want := range []string{"a background sync is running", "Songs wanted: 3", "Add: 3", "download 1/3",
		"The background sync is done: " + r.String()} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%q", want, got)
		}
	}
}

func TestPrintPaused(t *testing.T) {
	var b strings.Builder
	p := cliProgress(&b)
	p(qsync.Event{Phase: "download", Done: 1, Total: 3})
	p(qsync.Event{Phase: qsync.PhasePaused, File: "firmware update"}) // never throttled
	if !strings.HasSuffix(b.String(), "Paused for firmware update") {
		t.Fatalf("%q", b.String())
	}
}

// B1-T12: `quaver sync status` says how the last sync ended and why:
// the cause, the count and first example, the next step.
func TestPrintSyncStatusProblem(t *testing.T) {
	now := time.Now()
	p := &qsync.Problem{Cause: qsync.CauseServer, Message: "Navidrome couldn't read this file", Detail: "/music/a.flac",
		Next: "Check the music folder permissions on the server.", Count: 312, Example: "Music/A/01 a.flac", Stopped: true}
	st := &qsync.Status{Finished: true, Updated: now, Err: p.Summary(), Problem: p, Result: &qsync.Result{Failed: 312}}
	var b strings.Builder
	printSyncStatus(&b, "/Volumes/H2", st, now)
	for _, s := range []string{"/Volumes/H2: last sync", "Sync stopped: Server problem: Navidrome couldn't read this file (/music/a.flac)",
		"312 songs failed, first Music/A/01 a.flac", "The sync stopped early", "Check the music folder permissions",
		`marked "server problem"`} {
		if !strings.Contains(b.String(), s) {
			t.Errorf("no %q in\n%s", s, b.String())
		}
	}
	b.Reset()
	printSyncStatus(&b, "/Volumes/H2", nil, now)
	if !strings.Contains(b.String(), "no sync has run") {
		t.Error(b.String())
	}
}

// `quaver sync` ends with every warning, the same as `quaver sync status`
// (B1-T18), also when the result comes from the agent through the socket
// (as JSON).
func TestSyncPrintsWarnings(t *testing.T) {
	w := &qsync.Problem{Cause: qsync.CauseServer, Message: "Navidrome won't let you edit 'Gym' (it isn't yours)",
		Next: "Your changes are kept on the player."}
	res := &qsync.Result{Added: 2, Warnings: []*qsync.Problem{w}}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var back qsync.Result
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	printDone(&b, &back)
	want := "Warning: Server problem: Navidrome won't let you edit 'Gym' (it isn't yours). Your changes are kept on the player.\n"
	if !strings.HasPrefix(b.String(), "Done: ") || !strings.HasSuffix(b.String(), want) {
		t.Fatalf("%q", b.String())
	}
}

// `quaver sync status --usb` decodes the block (B1-T19): Dwight's sample,
// a card with it, a card without it, and one with a file that isn't a
// block.
func TestSyncStatusUSB(t *testing.T) {
	sample, err := os.ReadFile("../../internal/usbstatus/testdata/utl-t13-sample.bin")
	if err != nil {
		t.Fatal(err)
	}
	want := "  magic    QVUS\n  version  1\n  state    syncing (2)\n  seq      7\n  percent  40.00%\n" +
		"  files    48 of 120\n  bytes    1234567890 of 3086419725\n  title    Sigur Rós – Hoppípolla\n" +
		"  message  Syncing 48 of 120\n"
	var b strings.Builder
	if err := syncStatusCmd(&b, []string{"--usb", "../../internal/usbstatus/testdata/utl-t13-sample.bin"}); err != nil {
		t.Fatal(err)
	}
	if b.String() != "../../internal/usbstatus/testdata/utl-t13-sample.bin\n"+want {
		t.Fatalf("sample:\n%s", b.String())
	}

	card := t.TempDir()
	os.MkdirAll(filepath.Join(card, ".quaver"), 0o755)
	os.WriteFile(usbstatus.Path(card), append(sample, make([]byte, usbstatus.FileSize-len(sample))...), 0o644)
	for _, args := range [][]string{{"--usb", card}, {"--usb", "--device", card}} {
		b.Reset()
		if err := syncStatusCmd(&b, args); err != nil || b.String() != usbstatus.Path(card)+"\n"+want {
			t.Fatalf("%v: %v\n%s", args, err, b.String())
		}
	}

	b.Reset()
	none := t.TempDir()
	syncStatusCmd(&b, []string{"--usb", none})
	if !strings.Contains(b.String(), "no status file") {
		t.Fatalf("no file: %s", b.String())
	}
	b.Reset()
	os.WriteFile(usbstatus.Path(card), make([]byte, usbstatus.FileSize), 0o644)
	syncStatusCmd(&b, []string{"--usb", card})
	if !strings.Contains(b.String(), `not a status block (magic "\x00\x00\x00\x00", version 0)`) {
		t.Fatalf("zeros: %s", b.String())
	}
}
