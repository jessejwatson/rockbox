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
