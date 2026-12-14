// SPDX-License-Identifier: GPL-2.0-or-later
package firmware_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"quaver/internal/config"
	"quaver/internal/firmware"
	"quaver/internal/firmware/fakefeed"
)

// B1-T22: the newer-quaver notice, against a fake feed.

func selfCheck(t *testing.T, f *fakefeed.Feed, c *clock, channel, current, formula string) *firmware.SelfCheck {
	return &firmware.SelfCheck{HTTP: http.DefaultClient, Feed: f.URL(), Channel: channel, Current: current,
		Formula: formula, Cache: filepath.Join(t.TempDir(), "update-check.json"), Now: c.now}
}

func TestSelfCheckNewer(t *testing.T) {
	cases := []struct{ channel, formula, current, tag, want string }{
		{config.ChannelStable, "quaver", "0.2.0", "v0.2.1", "quaver 0.2.1 is available: brew upgrade quaver"},
		{config.ChannelBeta, "quaver-beta", "0.2.0-beta.9", "v0.2.0-beta.10", "quaver 0.2.0-beta.10 is available: brew upgrade quaver-beta"},
		{config.ChannelBeta, "quaver-beta", "0.2.0-beta.105", "v0.2.0", "quaver 0.2.0 is available: brew upgrade quaver-beta"},
		{config.ChannelStable, "quaver", "0.2.1", "v0.2.1", ""},                   // same
		{config.ChannelStable, "quaver", "0.3.0", "v0.2.1", ""},                   // older
		{config.ChannelBeta, "quaver-beta", "0.2.0", "v0.2.0-beta.110", ""},       // a beta of the same release
		{config.ChannelBeta, "quaver-beta", "0.2.0-beta.10", "v0.2.0-beta.9", ""}, // numeric, not text order
	}
	for _, tc := range cases {
		f := fakefeed.New(t, tc.tag)
		c := selfCheck(t, f, &clock{time.Now()}, tc.channel, tc.current, tc.formula)
		if c.Notice() != "" || !c.Stale() {
			t.Fatalf("%+v: before the check: %q, stale %v", tc, c.Notice(), c.Stale())
		}
		got, err := c.Refresh(context.Background())
		if err != nil || got != tc.want || c.Notice() != tc.want {
			t.Fatalf("%+v: %q (cached %q), %v", tc, got, c.Notice(), err)
		}
	}
}

// The feed is asked once a day; the cached answer shows meanwhile.
func TestSelfCheckCache(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	cl := &clock{time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	c := selfCheck(t, f, cl, config.ChannelStable, "0.2.0", "quaver")
	if _, err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	cl.t = cl.t.Add(23 * time.Hour)
	if c.Stale() || c.Notice() == "" {
		t.Fatalf("within the day: stale %v, %q", c.Stale(), c.Notice())
	}
	cl.t = cl.t.Add(2 * time.Hour)
	if !c.Stale() || c.Notice() == "" { // still shown until refreshed
		t.Fatalf("after a day: stale %v, %q", c.Stale(), c.Notice())
	}
	// a claim (a background refresh starting) holds others off for an hour
	c.Claim()
	if c.Stale() {
		t.Fatal("stale right after a claim")
	}
	if checks, _ := f.Counts(); checks != 1 {
		t.Fatalf("%d checks", checks)
	}
	// another feed or channel is another question
	c2 := *c
	c2.Channel = config.ChannelBeta
	if !c2.Stale() || c2.Notice() != "" {
		t.Fatalf("other channel: stale %v, %q", c2.Stale(), c2.Notice())
	}
	// a clock set back doesn't freeze it
	cl.t = cl.t.Add(-72 * time.Hour)
	if !c.Stale() {
		t.Fatal("a check from the future is fresh")
	}
}

// Offline: nothing shown, and no new try for an hour.
func TestSelfCheckOffline(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	cl := &clock{time.Now()}
	c := selfCheck(t, f, cl, config.ChannelStable, "0.2.0", "quaver")
	f.Close()
	if n, err := c.Refresh(context.Background()); err == nil || n != "" || c.Notice() != "" {
		t.Fatalf("offline: %q, %v", n, err)
	}
	if c.Stale() {
		t.Fatal("retried at once")
	}
	cl.t = cl.t.Add(61 * time.Minute)
	if !c.Stale() {
		t.Fatal("not retried after an hour")
	}
}

// A slow feed: one check gives up after SelfCheckTimeout.
func TestSelfCheckTimeout(t *testing.T) {
	old := firmware.SelfCheckTimeout
	firmware.SelfCheckTimeout = 100 * time.Millisecond
	t.Cleanup(func() { firmware.SelfCheckTimeout = old })
	f := fakefeed.New(t, "v0.2.1")
	f.Delay = time.Second
	c := selfCheck(t, f, &clock{time.Now()}, config.ChannelStable, "0.2.0", "quaver")
	start := time.Now()
	if _, err := c.Refresh(context.Background()); err == nil || time.Since(start) > 900*time.Millisecond {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}

func TestSelfCheckOptOut(t *testing.T) {
	cfg := config.Defaults()
	cfg.UpdateFeed = "https://api.github.com/repos/o/r/releases/latest"
	if firmware.NewSelfCheck(cfg, "0.2.0", "quaver") == nil {
		t.Fatal("on by default")
	}
	if firmware.NewSelfCheck(cfg, "dev", "quaver") != nil {
		t.Fatal("a dev build checks")
	}
	t.Setenv(firmware.NoUpdateCheckEnv, "1")
	if firmware.NewSelfCheck(cfg, "0.2.0", "quaver") != nil {
		t.Fatal("QUAVER_NO_UPDATE_CHECK=1 checks")
	}
	t.Setenv(firmware.NoUpdateCheckEnv, "0")
	off := false
	cfg.UpdateCheck = &off
	if firmware.NewSelfCheck(cfg, "0.2.0", "quaver") != nil {
		t.Fatal("update_check: false checks")
	}
	var nilCheck *firmware.SelfCheck
	if nilCheck.Notice() != "" || nilCheck.Stale() || nilCheck.NotifyOnce() != "" {
		t.Fatal("a nil check says something")
	}
}

// The agent's notification: once per version.
func TestSelfCheckNotifyOnce(t *testing.T) {
	f := fakefeed.New(t, "v0.2.1")
	cl := &clock{time.Now()}
	c := selfCheck(t, f, cl, config.ChannelStable, "0.2.0", "quaver")
	if c.NotifyOnce() != "" {
		t.Fatal("told before a check")
	}
	c.Refresh(context.Background())
	if n := c.NotifyOnce(); n != "quaver 0.2.1 is available: brew upgrade quaver" {
		t.Fatalf("first: %q", n)
	}
	if n := c.NotifyOnce(); n != "" {
		t.Fatalf("again: %q", n)
	}
	f.Lock()
	f.Tag = "v0.2.2"
	f.Unlock()
	cl.t = cl.t.Add(25 * time.Hour)
	c.Refresh(context.Background())
	if n := c.NotifyOnce(); n != "quaver 0.2.2 is available: brew upgrade quaver" {
		t.Fatalf("next version: %q", n)
	}
}
