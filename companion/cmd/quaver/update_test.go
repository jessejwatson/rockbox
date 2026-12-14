// SPDX-License-Identifier: GPL-2.0-or-later
package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
)

// B1-T22: the CLI's newer-quaver notice.

// updateEnv is a config whose feed is f, this build at version, and the
// background refresh counted instead of started.
func updateEnv(t *testing.T, f *fakefeed.Feed, version string) *atomic.Int32 {
	t.Helper()
	t.Setenv("QUAVER_CONFIG_DIR", t.TempDir())
	t.Setenv(firmware.NoUpdateCheckEnv, "")
	cfg := config.Defaults()
	cfg.UpdateFeed = f.URL()
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	oldV, oldSpawn := Version, spawnRefresh
	t.Cleanup(func() { Version, spawnRefresh = oldV, oldSpawn })
	Version = version
	var spawned atomic.Int32
	spawnRefresh = func() error { spawned.Add(1); return nil }
	return &spawned
}

func TestUpdateNoticeCLI(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	f.Delay = 2 * time.Second // a command never waits for the feed
	spawned := updateEnv(t, f, "0.2.0")

	start := time.Now()
	c := startUpdateCheck("status")
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("starting the check took %v", time.Since(start))
	}
	if spawned.Load() != 1 {
		t.Fatalf("%d refreshes started", spawned.Load())
	}
	var out bytes.Buffer
	printUpdateNotice(&out, c, true)
	if c, _ := f.Counts(); out.Len() != 0 || c != 0 {
		t.Fatalf("before an answer: %q, %d checks", out.String(), c)
	}
	// the next command meanwhile doesn't start another
	startUpdateCheck("status")
	if spawned.Load() != 1 {
		t.Fatal("a second refresh started")
	}

	// what the background process does
	f.Lock()
	f.Delay = 0
	f.Unlock()
	out.Reset()
	if err := updateCheckCmd(&out); err != nil || out.String() != "quaver 0.2.1 is available: brew upgrade quaver\n" {
		t.Fatalf("update-check: %q, %v", out.String(), err)
	}
	out.Reset()
	printUpdateNotice(&out, startUpdateCheck("sync"), true)
	if out.String() != "quaver 0.2.1 is available: brew upgrade quaver\n" || spawned.Load() != 1 {
		t.Fatalf("notice %q, %d refreshes", out.String(), spawned.Load())
	}
	// not in a pipe or a log
	out.Reset()
	printUpdateNotice(&out, startUpdateCheck("sync"), false)
	if out.Len() != 0 {
		t.Fatalf("not a terminal: %q", out.String())
	}
	// never for the agent or the TUI (it shows it on Home)
	if startUpdateCheck("agent") != nil || startUpdateCheck("") != nil {
		t.Fatal("agent or TUI checks")
	}
}

func TestUpdateNoticeUpToDate(t *testing.T) {
	for _, v := range []string{"0.2.1", "0.3.0"} {
		f := fakefeed.New(t, "v0.2.1")
		updateEnv(t, f, v)
		var out bytes.Buffer
		if err := updateCheckCmd(&out); err != nil || !strings.Contains(out.String(), "is up to date") {
			t.Fatalf("%s: %q, %v", v, out.String(), err)
		}
		out.Reset()
		printUpdateNotice(&out, startUpdateCheck("status"), true)
		if out.Len() != 0 {
			t.Fatalf("%s: %q", v, out.String())
		}
	}
}

func TestUpdateNoticeOffline(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	spawned := updateEnv(t, f, "0.2.0")
	f.Close()
	var out bytes.Buffer
	if err := updateCheckCmd(&out); err == nil {
		t.Fatal("no error offline")
	}
	printUpdateNotice(&out, startUpdateCheck("status"), true)
	if out.Len() != 0 || spawned.Load() != 0 { // the failed try counts for an hour
		t.Fatalf("offline: %q, %d refreshes", out.String(), spawned.Load())
	}
}

func TestUpdateNoticeOptOut(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	spawned := updateEnv(t, f, "0.2.0")
	t.Setenv(firmware.NoUpdateCheckEnv, "1")
	if c := startUpdateCheck("status"); c != nil || spawned.Load() != 0 {
		t.Fatal("QUAVER_NO_UPDATE_CHECK=1 checks")
	}
	t.Setenv(firmware.NoUpdateCheckEnv, "")
	if err := configRun(io.Discard, []string{"set", "update_check", "off"}); err != nil {
		t.Fatal(err)
	}
	if c := startUpdateCheck("status"); c != nil || spawned.Load() != 0 {
		t.Fatal("update_check off checks")
	}
	var out bytes.Buffer
	updateCheckCmd(&out)
	if !strings.Contains(out.String(), "off") {
		t.Fatalf("update-check when off: %q", out.String())
	}
	if err := configRun(io.Discard, []string{"set", "update_check", "on"}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := config.Load(); cfg.UpdateCheck != nil {
		t.Fatal("on isn't the default (unset)")
	}
	if startUpdateCheck("status") == nil || spawned.Load() != 1 {
		t.Fatal("on again doesn't check")
	}
	if c, _ := f.Counts(); c != 0 {
		t.Fatal("the feed was asked by a command")
	}
}

// The agent never prints: it notifies once per version.
func TestUpdateNoticeAgent(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	updateEnv(t, f, "0.2.0")
	var got []string
	notify := func(title, msg string) { got = append(got, title+": "+msg) }
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	agentUpdateOnce(context.Background(), log, notify)
	agentUpdateOnce(context.Background(), log, notify)
	if len(got) != 1 || got[0] != "Quaver update available: quaver 0.2.1 is available: brew upgrade quaver" {
		t.Fatalf("notifications %q", got)
	}
	if checks, _ := f.Counts(); checks != 1 {
		t.Fatalf("%d checks", checks)
	}
}
