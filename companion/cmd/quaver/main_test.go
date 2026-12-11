// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/device"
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
